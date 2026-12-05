//go:build integration

package interview_test

import (
	"context"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The hard deadline's activities against real PostgreSQL: the half of the
// timer hard_deadline_test.go leaves to this suite. The workflow decides when
// to look; these decide what is seen and what is done. An interview past its
// ceiling is sealed by the deadline, one inside it is left alone with the
// time it has left, and one that has already ended is not touched.

// fixedPlan answers one plan for every session, so a test sets the ceiling.
type fixedPlan struct{ plan interview.Plan }

func (f fixedPlan) PlanFor(context.Context, interview.Session) (interview.Plan, error) {
	return f.plan, nil
}

// ceilingOf is a plan whose hard deadline falls at target plus overrun.
func ceilingOf(targetMinutes, overrunSeconds int) fixedPlan {
	return fixedPlan{interview.Plan{Time: interview.PlanTime{
		TargetMinutes: targetMinutes, MaxOverrunSeconds: overrunSeconds,
	}}}
}

func deadlineInputFor(session interview.Session) interview.DeadlineInput {
	return interview.DeadlineInput{
		SessionID: session.ID, Mode: "practice", CandidateID: candidateID, ActorID: candidateID,
	}
}

// spendSeconds stretches the candidate's active clock: active time runs from
// the first event to the last, and the established event occurred one second
// past the minute, so the next event arriving at second n spends n-1.
func spendSeconds(t *testing.T, session interview.Session, atSecond int) {
	t.Helper()
	events := interview.NewEvents(interview.NewStore(pool))
	next := event(2, "preference.captions")
	next.OccurredAt = next.OccurredAt.Add(time.Duration(atSecond-2) * time.Second)
	if _, err := events.Ingest(context.Background(), session.ID, "practice", candidateID, "", 1,
		[]interview.ControlEvent{next}); err != nil {
		t.Fatalf("spending time: %v", err)
	}
}

func deadlineActivities(plans interview.PlanSource) (*interview.DeadlineActivities, *interview.Store, *interview.Completer) {
	store := interview.NewStore(pool)
	completer := interview.NewCompleter(store)
	return interview.NewDeadlineActivities(store, interview.NewEvents(store), completer, plans), store, completer
}

func TestAnInterviewPastItsCeilingIsSealedByTheDeadline(t *testing.T) {
	ctx := context.Background()
	// Zero target and two seconds of overrun: four seconds of active time is
	// past it.
	activities, store, completer := deadlineActivities(ceilingOf(0, 2))
	session := inProgressPractice(t)
	spendSeconds(t, session, 5)

	check, err := activities.RemainingUntilDeadline(ctx, deadlineInputFor(session))
	if err != nil {
		t.Fatalf("remaining: %v", err)
	}
	if !check.Running || check.RemainingSeconds != 0 {
		t.Fatalf("check = %+v, want running and due", check)
	}

	ended, err := activities.EnforceDeadline(ctx, deadlineInputFor(session))
	if err != nil || !ended {
		t.Fatalf("enforce = %v, %v; want the interview ended", ended, err)
	}
	// Sealed through the one completion path, at what was accepted, so the
	// candidate's last words are under the seal.
	receipt, err := completer.SealOf(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatalf("receipt: %v", err)
	}
	if receipt.SealedEpoch != 1 || receipt.SealedSequence != 2 {
		t.Fatalf("sealed at epoch %d seq %d, want 1/2", receipt.SealedEpoch, receipt.SealedSequence)
	}
	current, err := store.Get(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatal(err)
	}
	if current.State != interview.StateEvaluating {
		t.Fatalf("state = %s, want evaluating", current.State)
	}

	// Ended is ended: the timer's next look finds nothing to time, and a
	// redelivered enforcement converges without a second seal.
	if check, err := activities.RemainingUntilDeadline(ctx, deadlineInputFor(session)); err != nil || check.Running {
		t.Fatalf("after the end: %+v %v", check, err)
	}
	if ended, err := activities.EnforceDeadline(ctx, deadlineInputFor(session)); err != nil || !ended {
		t.Fatalf("second enforce = %v, %v", ended, err)
	}
}

func TestAnInterviewInsideItsCeilingIsLeftWithTheTimeItHas(t *testing.T) {
	ctx := context.Background()
	// One minute and two seconds of ceiling, four seconds spent.
	activities, store, _ := deadlineActivities(ceilingOf(1, 2))
	session := inProgressPractice(t)
	spendSeconds(t, session, 5)

	check, err := activities.RemainingUntilDeadline(ctx, deadlineInputFor(session))
	if err != nil {
		t.Fatalf("remaining: %v", err)
	}
	if !check.Running || check.RemainingSeconds != 58 {
		t.Fatalf("check = %+v, want 58 seconds left", check)
	}
	// A timer that woke early, because active time ran slower than the wall,
	// looks and goes back to sleep.
	ended, err := activities.EnforceDeadline(ctx, deadlineInputFor(session))
	if err != nil || ended {
		t.Fatalf("enforce = %v, %v; want the interview left running", ended, err)
	}
	if current, _ := store.Get(ctx, session.ID, "practice", candidateID, ""); current.State != interview.StateInProgress {
		t.Fatalf("state = %s, want the interview still running", current.State)
	}
}

func TestADeadlineForAnInterviewThatNeverStartedTouchesNothing(t *testing.T) {
	ctx := context.Background()
	activities, store, _ := deadlineActivities(ceilingOf(0, 0))
	draft := createPractice(t)

	check, err := activities.RemainingUntilDeadline(ctx, deadlineInputFor(draft))
	if err != nil || check.Running {
		t.Fatalf("check = %+v, %v; want nothing to time", check, err)
	}
	if ended, err := activities.EnforceDeadline(ctx, deadlineInputFor(draft)); err != nil || !ended {
		t.Fatalf("enforce = %v, %v; want the timer released", ended, err)
	}
	if current, _ := store.Get(ctx, draft.ID, "practice", candidateID, ""); current.State != interview.StateDraft {
		t.Fatalf("state = %s, want the draft untouched", current.State)
	}
}
