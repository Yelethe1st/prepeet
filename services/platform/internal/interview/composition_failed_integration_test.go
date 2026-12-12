//go:build integration

package interview_test

import (
	"context"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The composition workflow's last word when composing will not succeed,
// against real PostgreSQL. The workflow test proves MarkFailed is called; this
// proves what it does to the session, including when Temporal runs it twice.

// composingSession takes a new practice session to composing, where the
// workflow's job starts.
func composingSession(t *testing.T) interview.Session {
	t.Helper()
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := interview.Session{
		ID: id.New().String(), Mode: "practice",
		CandidateID: candidateID, BlueprintID: "bp_backend_v1",
	}
	if err := store.Create(ctx, session, candidate); err != nil {
		t.Fatalf("create: %v", err)
	}
	created, err := store.Get(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	composing, err := store.Transition(ctx, created, interview.StateComposing, interview.Effects{}, candidate)
	if err != nil {
		t.Fatalf("to composing: %v", err)
	}
	return composing
}

// compositionOf is the input the worker's composition route starts the
// workflow with. The actor is the candidate, as there: a practice session's
// audit rows are untenanted and admitted only as written by their owner.
func compositionOf(session interview.Session) interview.CompositionInput {
	return interview.CompositionInput{
		SessionID: session.ID, Mode: session.Mode, CandidateID: session.CandidateID,
		BlueprintID: session.BlueprintID, ActorID: session.CandidateID,
	}
}

func TestACompositionThatGaveUpLeavesTheSessionFailedWithItsCode(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := composingSession(t)

	// The code is what the candidate's screen explains the failure by, so it
	// must arrive as the workflow named it.
	if err := interview.NewActivities(store, nil).MarkFailed(ctx, compositionOf(session), "COMPOSER_UNAVAILABLE"); err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	failed, err := store.Get(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if failed.State != interview.StateCompositionFailed || failed.FailureCode != "COMPOSER_UNAVAILABLE" {
		t.Fatalf("session = %s with %q, want composition_failed with the workflow's code",
			failed.State, failed.FailureCode)
	}
}

func TestMarkingAFailureTwiceKeepsTheFirstAndRefusesNothing(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := composingSession(t)
	activities := interview.NewActivities(store, nil)

	if err := activities.MarkFailed(ctx, compositionOf(session), "COMPOSER_UNAVAILABLE"); err != nil {
		t.Fatalf("first attempt: %v", err)
	}
	// Temporal retries an activity whose result it never heard, so the
	// second run finds the work done. composition_failed to itself is not a
	// legal transition; refusing it would fail a workflow that had in fact
	// recorded its outcome.
	if err := activities.MarkFailed(ctx, compositionOf(session), "A_LATER_CODE"); err != nil {
		t.Fatalf("a retry of recorded work was refused: %v", err)
	}
	failed, err := store.Get(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if failed.FailureCode != "COMPOSER_UNAVAILABLE" {
		t.Fatalf("failure code = %q, want the first attempt's, unchanged", failed.FailureCode)
	}
}

func TestMarkingAFailureForAnUnknownSessionIsAnError(t *testing.T) {
	// Not swallowed: a workflow pointed at a session that does not exist is a
	// wiring fault, and Temporal should surface it rather than report success.
	unknown := interview.Session{ID: id.New().String(), Mode: "practice", CandidateID: candidateID}
	if err := interview.NewActivities(interview.NewStore(pool), nil).
		MarkFailed(context.Background(), compositionOf(unknown), "COMPOSER_UNAVAILABLE"); err == nil {
		t.Fatal("marking a session that does not exist succeeded")
	}
}
