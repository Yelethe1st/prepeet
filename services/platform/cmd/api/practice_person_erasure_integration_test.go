//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview/interviewtest"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// SEC-06's practice erasure (DEC-38) against real PostgreSQL. A person who
// practised and also screened for an employer asks for their data to be
// deleted: their practice goes, every last row of it; the employer's
// interview, the consent behind it and the account stay; nothing new is
// recorded while it runs; and the request is answered with what went and
// what stayed and why.

// fileEraser stands in for the object store, recording what it was asked
// to empty, and lets a test act while the person is frozen.
type fileEraser struct {
	emptied []string
	during  func()
	err     error
}

func (f *fileEraser) EmptyCandidate(_ context.Context, personID string) (int, error) {
	f.emptied = append(f.emptied, personID)
	if f.during != nil {
		f.during()
	}
	return 3, f.err
}

func operatorFor(t *testing.T) string {
	t.Helper()
	return freshCandidate(t) // any account; the operator is named, not privileged
}

func seedDocument(t *testing.T, person string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO candidate.documents (id, user_id, kind, version, storage_key, media_type, size_bytes, state)
		VALUES ($1, $2, 'cv', 1, $3, 'application/pdf', 1024, 'stored')`,
		id.New().String(), person, "candidate/"+person+"/document/cv.pdf"); err != nil {
		t.Fatalf("seeding a document: %v", err)
	}
}

// practisedAndScreened is a person with practice history and a screening
// interview, and their deletion request.
func practisedAndScreened(t *testing.T) (person, screeningID, requestID string) {
	t.Helper()
	ctx := context.Background()
	setup, screeningID := startedScreening(t)
	person = setup.candidate

	practised := finishedPractice(t, person)
	finishedPractice(t, person)
	observed(t, person, practised.ID, "systems-design", "solid")
	goalOn(t, person, "systems-design", "strong")
	if _, err := candidate.NewService(candidate.NewStore(usagePool)).SaveProfile(ctx, person,
		candidate.Profile{CareerContext: "Backend engineer, eight years."}); err != nil {
		t.Fatalf("profile: %v", err)
	}
	seedDocument(t, person)
	example, err := candidate.NewExample(candidate.ExampleInput{Title: "Duplicate orders", Situation: "it broke"})
	if err != nil {
		t.Fatal(err)
	}
	example.ID = id.New().String()
	if _, err := candidate.NewStore(usagePool).CreateExample(ctx, person, example); err != nil {
		t.Fatalf("example: %v", err)
	}

	filed, err := privacy.NewStore(usagePool).File(ctx, person, privacy.KindDeletion, "")
	if err != nil {
		t.Fatalf("filing: %v", err)
	}
	return person, screeningID, filed.ID
}

func TestAPersonsPracticeIsErasedAndTheEmployersRecordIsKept(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(usagePool)
	person, screeningID, requestID := practisedAndScreened(t)
	operator := operatorFor(t)

	plan, err := store.PlanDeletion(ctx, operator, requestID)
	if err != nil {
		t.Fatalf("planning: %v", err)
	}
	erase := map[string]int64{}
	for _, area := range plan.Erase {
		erase[area.Area] = area.Amount
	}
	keep := map[string]int64{}
	for _, area := range plan.Keep {
		keep[area.Area] = area.Amount
	}
	if erase["practice sessions"] != 2 || erase["goals"] != 1 || erase["profile"] != 1 ||
		erase["documents"] != 1 || erase["competency readings"] != 1 ||
		erase["evidence bank examples"] != 1 {
		t.Fatalf("plan erases %v", erase)
	}
	if keep["screening interviews (an employer's hiring record)"] != 1 || keep["the account"] != 1 {
		t.Fatalf("plan keeps %v", keep)
	}

	// While the files go, the person is frozen: nothing new is recorded.
	files := &fileEraser{during: func() {
		session := interviewtest.Practice(person, interviewtest.Blueprint("bp"))
		if err := interview.NewStore(usagePool).Create(ctx, session, interview.Actor{ID: person, Type: "user"}); err == nil {
			t.Error("a practice session was recorded for a person being erased")
		}
		planted, err := candidate.NewExample(candidate.ExampleInput{Title: "written mid-erasure"})
		if err != nil {
			t.Fatal(err)
		}
		planted.ID = id.New().String()
		if _, err := candidate.NewStore(usagePool).CreateExample(ctx, person, planted); err == nil {
			t.Error("an evidence bank example was written for a person being erased")
		}
	}}
	report, err := store.EraseDeletion(ctx, operator, requestID, files)
	if err != nil {
		t.Fatalf("erasing: %v", err)
	}
	if len(files.emptied) != 1 || files.emptied[0] != person || report.Objects != 3 {
		t.Fatalf("files: emptied %v, report %d", files.emptied, report.Objects)
	}

	for query, want := range map[string]int{
		`SELECT count(*) FROM interview.sessions WHERE candidate_id = $1 AND mode = 'practice'`:       0,
		`SELECT count(*) FROM interview.control_events WHERE candidate_id = $1 AND mode = 'practice'`: 0,
		`SELECT count(*) FROM progression.observations WHERE candidate_id = $1`:                       0,
		`SELECT count(*) FROM progression.goals WHERE candidate_id = $1`:                              0,
		`SELECT count(*) FROM candidate.profiles WHERE user_id = $1`:                                  0,
		`SELECT count(*) FROM candidate.evidence_examples WHERE user_id = $1`:                         0,
		`SELECT count(*) FROM candidate.documents WHERE user_id = $1 AND state <> 'deleted'`:          0,
		// Kept: the employer's interview, the consent behind it, the account.
		`SELECT count(*) FROM interview.sessions WHERE candidate_id = $1 AND mode = 'screening'`: 1,
		`SELECT count(*) FROM recruiting.consent_decision WHERE candidate_id = $1`:               1,
		`SELECT count(*) FROM identity.users WHERE id = $1`:                                      1,
		// A document row is marked, never destroyed (migration 0017).
		`SELECT count(*) FROM candidate.documents WHERE user_id = $1 AND state = 'deleted'`: 1,
		// The freeze is lifted: the person may practise again.
		`SELECT count(*) FROM privacy.freezes WHERE user_id = $1`: 0,
	} {
		if got := count(t, query, person); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	if count(t, `SELECT count(*) FROM interview.sessions WHERE id = $1`, screeningID) != 1 {
		t.Fatal("the screening interview was erased")
	}

	// Answered, with what went and what stayed, and evidence to keep.
	mine, err := store.Mine(ctx, person)
	if err != nil {
		t.Fatal(err)
	}
	var answered privacy.Request
	for _, request := range mine {
		if request.ID == requestID {
			answered = request
		}
	}
	if answered.State != privacy.StatePartlyCompleted || len(answered.Events) != 2 {
		t.Fatalf("the person sees %+v", answered)
	}
	if last := answered.Events[1]; last.Evidence == "" {
		t.Fatalf("no evidence to keep: %+v", last)
	}

	// Done once: running it again changes nothing.
	if _, err := store.EraseDeletion(ctx, operator, requestID, files); !errors.Is(err, privacy.ErrDeletionCompleted) {
		t.Fatalf("a second run = %v", err)
	}
}

func TestAFailedStepIsResumedNotRepeated(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(usagePool)
	person, _, requestID := practisedAndScreened(t)
	operator := operatorFor(t)
	if _, err := store.PlanDeletion(ctx, operator, requestID); err != nil {
		t.Fatal(err)
	}

	// The file store fails after the rows are erased.
	if _, err := store.EraseDeletion(ctx, operator, requestID, &fileEraser{err: errors.New("bucket unreachable")}); err == nil {
		t.Fatal("a failed file deletion was reported as done")
	}
	if count(t, `SELECT count(*) FROM privacy.freezes WHERE user_id = $1`, person) != 1 {
		t.Fatal("the freeze was lifted before the deletion finished")
	}
	if count(t, `SELECT count(*) FROM interview.sessions WHERE candidate_id = $1 AND mode = 'practice'`, person) != 0 {
		t.Fatal("the rows were not erased before the files failed")
	}

	// Rerun: the erase step is not repeated, and the report still says what
	// the first run erased.
	report, err := store.EraseDeletion(ctx, operator, requestID, &fileEraser{})
	if err != nil {
		t.Fatalf("resuming: %v", err)
	}
	erased := map[string]int64{}
	for _, area := range report.Erased {
		erased[area.Area] = area.Amount
	}
	if erased["practice sessions"] != 2 {
		t.Fatalf("the resumed report forgot the first run's erasure: %+v", report.Erased)
	}
	if count(t, `SELECT count(*) FROM privacy.deletion_steps WHERE request_id = $1 AND step = 'erase'`, requestID) != 1 {
		t.Fatal("the erase step ran twice")
	}
}

func TestErasingWaitsForARunningSession(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(usagePool)
	person := freshCandidate(t)
	kept := finishedPractice(t, person)
	running := interviewtest.Practice(person, interviewtest.Blueprint("bp"))
	sessions := interview.NewStore(usagePool)
	actor := interview.Actor{ID: person, Type: "user"}
	if err := sessions.Create(ctx, running, actor); err != nil {
		t.Fatal(err)
	}
	created, err := sessions.Get(ctx, running.ID, "practice", person, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.Transition(ctx, created, interview.StateComposing, interview.Effects{}, actor); err != nil {
		t.Fatal(err)
	}
	filed, err := store.File(ctx, person, privacy.KindDeletion, "")
	if err != nil {
		t.Fatal(err)
	}
	operator := operatorFor(t)
	plan, err := store.PlanDeletion(ctx, operator, filed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Running() != 1 {
		t.Fatalf("the plan does not show the running session: %+v", plan.Erase)
	}

	if _, err := store.EraseDeletion(ctx, operator, filed.ID, &fileEraser{}); !errors.Is(err, privacy.ErrPracticeRunning) {
		t.Fatalf("err = %v, want the erasure to wait", err)
	}
	// Nothing was erased: the whole erase step is one transaction.
	if count(t, `SELECT count(*) FROM interview.sessions WHERE id = $1`, kept.ID) != 1 {
		t.Fatal("a refused erasure deleted part of the history")
	}
}

func TestOnlyADeletionRequestIsPlanned(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(usagePool)
	filed, err := store.File(ctx, freshCandidate(t), privacy.KindExport, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PlanDeletion(ctx, operatorFor(t), filed.ID); !errors.Is(err, privacy.ErrNotADeletion) {
		t.Fatalf("err = %v", err)
	}
	if _, err := store.EraseDeletion(ctx, operatorFor(t), filed.ID, &fileEraser{}); !errors.Is(err, privacy.ErrNoPlan) {
		t.Fatalf("an unplanned erasure = %v, want ErrNoPlan", err)
	}
}

func TestTheErasureFunctionRefusesWithoutAPlanAndAFreeze(t *testing.T) {
	// The function is the last line: called directly, with no planned
	// deletion and no freeze, it erases nothing.
	ctx := context.Background()
	person := freshCandidate(t)
	finishedPractice(t, person)
	tx, err := usagePool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.operator_id', $1, true)`, operatorFor(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT * FROM privacy.erase_person_practice($1)`, person); err == nil {
		t.Fatal("the erasure ran with no plan and no freeze")
	}
}
