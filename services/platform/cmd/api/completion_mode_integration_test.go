//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-10, first: does a screening candidate's own completion work today?
//
// CompleteInterview passes a hardcoded "practice" and an empty tenant, which
// is the same shape as the defect ICT-01 fixed on the agent path. The
// candidate-owner policy admits a screening session, so the read succeeds and
// nothing refuses; whether everything downstream of it is correct is a
// question about scopes that only a real database can answer.
//
// This file exists to answer it rather than to assume it, in both modes.

func TestACandidateCanCompleteTheirOwnInterviewInEitherMode(t *testing.T) {
	eachAgentMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(usagePool)
		events := interview.NewEvents(store)

		// Something said, so the seal has a transcript rather than nothing.
		ack, err := events.IngestAsService(ctx, session.ID, session.Mode, agentCandidate, session.TenantID,
			[]interview.ControlEvent{{
				EventID: id.New().String(), Type: "transcript.segment.final",
				Payload: json.RawMessage(`{"speaker":"candidate","text":"I led the migration off the monolith.",
					"start_ms":0,"end_ms":2400,"confidence":0.94,
					"words":[{"w":"I","start_ms":0,"end_ms":120,"confidence":0.94}]}`),
				OccurredAt: time.Now(),
			}})
		if err != nil {
			t.Fatalf("seeding the transcript: %v", err)
		}

		// Running, which is the state completion applies to.
		live, err := store.Get(ctx, session.ID, session.Mode, agentCandidate, session.TenantID)
		if err != nil {
			t.Fatalf("reading: %v", err)
		}
		running, err := store.Transition(ctx, live, interview.StateInProgress, interview.Effects{},
			interview.Actor{ID: agentCandidate, Type: "user"})
		if err != nil {
			t.Fatalf("to in_progress: %v", err)
		}

		adapter := interviewAdapter{
			rollout:   drivingRollout(),
			sessions:  store,
			events:    events,
			completer: interview.NewCompleter(store),
		}
		// Each mode completes on its own route (IAM-06): the practice route
		// refuses a screening session.
		complete := adapter.CompleteInterview
		if session.Mode == "screening" {
			complete = adapter.CompleteScreening
		}
		receipt, err := complete(ctx, agentCandidate, session.ID,
			running.ConnectionEpoch, ack.Accepted)
		if err != nil {
			t.Fatalf("the candidate could not complete their own %s interview: %v", session.Mode, err)
		}
		if receipt.SealedSequence != ack.Accepted {
			t.Fatalf("sealed at %d, want the final cursor %d", receipt.SealedSequence, ack.Accepted)
		}

		// The seal is a hiring record for a screening session, so the tenant
		// has to be able to read it. A seal written under the candidate's own
		// authority would be invisible to the people who ran the campaign.
		if session.Mode == "screening" {
			if count := sealsVisibleToTenant(t, session.ID); count != 1 {
				t.Fatalf("the tenant sees %d seals for its own campaign's interview", count)
			}
		}

		// And the receipt is the same however many times it is asked for,
		// which is what makes every ending idempotent.
		again, err := complete(ctx, agentCandidate, session.ID,
			running.ConnectionEpoch, ack.Accepted)
		if err != nil {
			t.Fatalf("completing twice: %v", err)
		}
		if again.SealedSequence != receipt.SealedSequence ||
			again.TranscriptDigest != receipt.TranscriptDigest {
			t.Fatalf("two completions gave two receipts:\n%+v\n%+v", receipt, again)
		}
	})
}

// sealsVisibleToTenant counts a session's seals under the tenant's own scope,
// which for a screening session is the authority the seal must have landed
// with: a hiring record only the candidate can read is not a hiring record.
func sealsVisibleToTenant(t *testing.T, sessionID string) int {
	t.Helper()
	ctx := context.Background()
	tx, err := usagePool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetTenant(ctx, tx, usageTenant); err != nil {
		t.Fatalf("scope: %v", err)
	}
	var count int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM interview.seals WHERE session_id = $1`, sessionID).Scan(&count); err != nil {
		t.Fatalf("counting seals: %v", err)
	}
	return count
}
