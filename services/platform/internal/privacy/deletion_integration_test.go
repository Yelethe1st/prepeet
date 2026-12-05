//go:build integration

package privacy_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// SEC-06's practice erasure (DEC-38) against real PostgreSQL, from the
// store's own side. The end-to-end story, with a real interview walked to
// review, lives in cmd/api; these pin the store's own promises: a plan before
// any erasure, a rerun that resumes rather than repeats, a running session
// that stops it, and an answer that says what went and what stayed.

// files is an ObjectEraser that answers a fixed count, or fails.
type files struct {
	deleted int
	err     error
	calls   int
}

func (f *files) EmptyCandidate(context.Context, string) (int, error) {
	f.calls++
	return f.deleted, f.err
}

// practiceSession seeds one practice session in a state, as the migrator,
// because what the erasure is measured against is rows, not how they came.
func practiceSession(t *testing.T, candidateID, state string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO interview.sessions (id, mode, candidate_id, blueprint_id, state)
		VALUES ($1, 'practice', $2, 'bp_privacy', $3)`, id.New().String(), candidateID, state); err != nil {
		t.Fatalf("seeding a %s practice session: %v", state, err)
	}
}

// deletionRequest files a deletion for a new person and returns who asked
// and the request.
func deletionRequest(t *testing.T) (*privacy.Store, string, privacy.Request) {
	t.Helper()
	store := privacy.NewStore(pool)
	someone := person(t)
	filed, err := store.File(context.Background(), someone, privacy.KindDeletion, "")
	if err != nil {
		t.Fatal(err)
	}
	return store, someone, filed
}

func area(areas []privacy.Area, name string) int64 {
	for _, a := range areas {
		if a.Area == name {
			return a.Amount
		}
	}
	return -1
}

func TestAPlannedDeletionErasesThePracticeAndAnswersThePerson(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := deletionRequest(t)
	operator := person(t)
	practiceSession(t, someone, "review_ready")

	plan, err := store.PlanDeletion(ctx, operator, filed.ID)
	if err != nil {
		t.Fatalf("planning: %v", err)
	}
	if plan.PersonID != someone || plan.PlannedBy != operator ||
		area(plan.Erase, "practice sessions") != 1 || plan.Running() != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	// Planning again answers the stored plan rather than measuring anew.
	again, err := store.PlanDeletion(ctx, operator, filed.ID)
	if err != nil || !again.PlannedAt.Equal(plan.PlannedAt) {
		t.Fatalf("replanned: %+v %v", again, err)
	}

	eraser := &files{deleted: 3}
	report, err := store.EraseDeletion(ctx, operator, filed.ID, eraser)
	if err != nil {
		t.Fatalf("erasing: %v", err)
	}
	if area(report.Erased, "practice sessions") != 1 || report.Objects != 3 || len(report.Kept) != len(privacy.Kept) {
		t.Fatalf("report = %+v", report)
	}

	mine, err := store.Mine(ctx, someone)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 1 || mine[0].State != privacy.StatePartlyCompleted {
		t.Fatalf("the person sees %+v", mine)
	}
	last := mine[0].Events[len(mine[0].Events)-1]
	if !strings.Contains(last.Note, "1 practice sessions") || !strings.Contains(last.Note, "3 stored files") ||
		!strings.HasPrefix(last.Evidence, "Deletion report ") {
		t.Fatalf("the answer reads %q (evidence %q)", last.Note, last.Evidence)
	}

	// Done is done: a second run neither erases nor touches files.
	if _, err := store.EraseDeletion(ctx, operator, filed.ID, eraser); !errors.Is(err, privacy.ErrDeletionCompleted) {
		t.Fatalf("err = %v, want the completed deletion refused", err)
	}
	if eraser.calls != 1 {
		t.Fatalf("files emptied %d times", eraser.calls)
	}
}

func TestADeletionThatFailedOnTheFilesResumesThere(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := deletionRequest(t)
	operator := person(t)
	practiceSession(t, someone, "archived")
	if _, err := store.PlanDeletion(ctx, operator, filed.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := store.EraseDeletion(ctx, operator, filed.ID, &files{err: errors.New("bucket unreachable")}); err == nil {
		t.Fatal("a failure to delete the files reported success")
	}
	report, err := store.EraseDeletion(ctx, operator, filed.ID, &files{deleted: 2})
	if err != nil {
		t.Fatalf("resuming: %v", err)
	}
	// The rows went on the first run; the report still says so, read back
	// from that run's recorded step rather than from a second erasure that
	// found nothing.
	if area(report.Erased, "practice sessions") != 1 || report.Objects != 2 {
		t.Fatalf("report = %+v", report)
	}
}

func TestADeletionWithNothingToEraseSaysSo(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := deletionRequest(t)
	operator := person(t)
	if _, err := store.PlanDeletion(ctx, operator, filed.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EraseDeletion(ctx, operator, filed.ID, &files{}); err != nil {
		t.Fatal(err)
	}
	mine, err := store.Mine(ctx, someone)
	if err != nil {
		t.Fatal(err)
	}
	last := mine[0].Events[len(mine[0].Events)-1]
	if !strings.Contains(last.Note, "there was nothing to delete") {
		t.Fatalf("the answer reads %q", last.Note)
	}
}

func TestARunningPracticeSessionStopsTheErasure(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := deletionRequest(t)
	operator := person(t)
	practiceSession(t, someone, "in_progress")

	plan, err := store.PlanDeletion(ctx, operator, filed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Running() != 1 {
		t.Fatalf("the plan counts %d running sessions, want 1", plan.Running())
	}
	eraser := &files{}
	if _, err := store.EraseDeletion(ctx, operator, filed.ID, eraser); !errors.Is(err, privacy.ErrPracticeRunning) {
		t.Fatalf("err = %v, want the running session to stop the erasure", err)
	}
	if eraser.calls != 0 {
		t.Fatal("files were deleted while the session's rows stayed")
	}
}

func TestADeletionIsPlannedByANamedOperatorForARealDeletion(t *testing.T) {
	ctx := context.Background()
	store, _, filed := deletionRequest(t)
	operator := person(t)

	if _, err := store.PlanDeletion(ctx, " ", filed.ID); !errors.Is(err, privacy.ErrNoOperator) {
		t.Fatalf("unnamed planner: err = %v", err)
	}
	if _, err := store.EraseDeletion(ctx, "", filed.ID, &files{}); !errors.Is(err, privacy.ErrNoOperator) {
		t.Fatalf("unnamed eraser: err = %v", err)
	}
	if _, err := store.PlanDeletion(ctx, operator, id.New().String()); !errors.Is(err, privacy.ErrNoSuchRequest) {
		t.Fatalf("unknown request: err = %v", err)
	}
	if _, err := store.EraseDeletion(ctx, operator, filed.ID, &files{}); !errors.Is(err, privacy.ErrNoPlan) {
		t.Fatalf("unplanned erasure: err = %v", err)
	}

	_, _, export := exportRequest(t)
	if _, err := store.PlanDeletion(ctx, operator, export.ID); !errors.Is(err, privacy.ErrNotADeletion) {
		t.Fatalf("an export planned as a deletion: err = %v", err)
	}
}

func TestAnAnsweredRequestCannotBePlannedAsADeletion(t *testing.T) {
	ctx := context.Background()
	store, _, filed := deletionRequest(t)
	operator := person(t)
	if err := store.Record(ctx, operator, filed.ID, privacy.Progress{
		State: privacy.StateRefused, Note: "We could not verify that this request came from you.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.PlanDeletion(ctx, operator, filed.ID); !errors.Is(err, privacy.ErrAlreadyAnswered) {
		t.Fatalf("err = %v, want the answered request closed", err)
	}
}
