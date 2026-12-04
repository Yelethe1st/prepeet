//go:build integration

package interview_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// RTC-07's second box against real PostgreSQL: a practice candidate who ends
// the interview because the interviewer stopped responding is not recorded
// as somebody who chose to stop. The seal says the system failed, which is
// the clean interruption record the box asks for: whatever was not asked
// was not asked for a reason that has nothing to do with them.

func degraded(sequence int, interviewer string) interview.ControlEvent {
	return interview.ControlEvent{
		EventID: id.New().String(), Epoch: 1, Sequence: sequence,
		Type:       "connection.degraded",
		Payload:    json.RawMessage(`{"interviewer":"` + interviewer + `","connection":"stable"}`),
		OccurredAt: time.Date(2026, 8, 26, 12, 1, sequence, 0, time.UTC),
	}
}

func TestEndingWhileTheInterviewerIsGoneIsSealedAsAProviderFailure(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	events := interview.NewEvents(store)
	completer := interview.NewCompleter(store)
	session := runningSession(t)

	// runningSession leaves a gap at 4 and accepts up to 5; the absence is
	// recorded after it.
	if _, err := events.Ingest(ctx, session.ID, "practice", candidateID, "", 1,
		[]interview.ControlEvent{event(4, "turn.boundary"), degraded(6, "absent")}); err != nil {
		t.Fatalf("ingest: %v", err)
	}

	receipt, err := completer.Complete(ctx, session.ID, "practice", candidateID, "", 1, 6)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if receipt.SealedBy != interview.SealByProviderFailure {
		t.Fatalf("sealed by %q, want provider_failure", receipt.SealedBy)
	}
}

func TestAnInterviewerWhoCameBackLeavesTheEndingTheCandidates(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	events := interview.NewEvents(store)
	completer := interview.NewCompleter(store)
	session := runningSession(t)

	if _, err := events.Ingest(ctx, session.ID, "practice", candidateID, "", 1,
		[]interview.ControlEvent{
			event(4, "turn.boundary"), degraded(6, "absent"), degraded(7, "present"),
		}); err != nil {
		t.Fatalf("ingest: %v", err)
	}

	receipt, err := completer.Complete(ctx, session.ID, "practice", candidateID, "", 1, 7)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if receipt.SealedBy != interview.SealByCandidate {
		t.Fatalf("sealed by %q, want candidate", receipt.SealedBy)
	}
}

func TestAnAbsenceAfterTheFinalCursorDoesNotRewriteTheEnding(t *testing.T) {
	// The seal is about the interview the candidate ended, which is the one
	// under their cursor. A reading that arrived after it is not part of it.
	ctx := context.Background()
	store := interview.NewStore(pool)
	events := interview.NewEvents(store)
	completer := interview.NewCompleter(store)
	session := runningSession(t)

	if _, err := events.Ingest(ctx, session.ID, "practice", candidateID, "", 1,
		[]interview.ControlEvent{event(4, "turn.boundary"), degraded(6, "absent")}); err != nil {
		t.Fatalf("ingest: %v", err)
	}

	receipt, err := completer.Complete(ctx, session.ID, "practice", candidateID, "", 1, 5)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if receipt.SealedBy != interview.SealByCandidate {
		t.Fatalf("sealed by %q, want candidate", receipt.SealedBy)
	}
}
