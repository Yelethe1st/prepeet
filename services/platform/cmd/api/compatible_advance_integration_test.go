//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-19, through the adapter the internal endpoint calls: a question the
// agent generated during the pause in an answer, submitted after the answer's
// boundary folded, is admitted by the compatible-advance rule when the answer
// closed with the words the agent saw, and refused stale when it did not.
//
// This is what proves the two halves agree. The agent digests the answer as
// its assembler holds it; the server digests the turn as it assembles it from
// the stored events. Unit tests prove each side; only this proves they meet.

const pausedAnswer = "I led the booking rebuild."

func segmentEvent(speaker, text string, startMS, endMS int) interview.ControlEvent {
	payload, _ := json.Marshal(map[string]any{
		"speaker": speaker, "text": text, "start_ms": startMS, "end_ms": endMS, "confidence": 0.95,
		"words": []map[string]any{{"w": "x", "start_ms": startMS, "end_ms": startMS + 100, "confidence": 0.95}},
	})
	return interview.ControlEvent{
		EventID: id.New().String(), Type: "transcript.segment.final", Payload: payload, OccurredAt: time.Now(),
	}
}

func boundaryEvent() interview.ControlEvent {
	return interview.ControlEvent{
		EventID: id.New().String(), Type: "turn.boundary",
		Payload: json.RawMessage(`{"speaker":"candidate"}`), OccurredAt: time.Now(),
	}
}

// pausedSession seeds the question and the start of an answer, and answers
// the projection at that pause: what the agent generates from.
func pausedSession(t *testing.T, mode string) (interview.Session, interview.ControllerContext) {
	t.Helper()
	ctx := context.Background()
	session, _ := liveSession(t, mode)
	ingest(t, session, segmentEvent("interviewer", "And what did you trade off?", 6000, 8000),
		segmentEvent("candidate", pausedAnswer, 8500, 11000))

	document, err := controllerAdapter().ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting at the pause: %v", err)
	}
	encoded, _ := json.Marshal(document)
	var projected interview.ControllerContext
	if err := json.Unmarshal(encoded, &projected); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	return session, projected
}

func ingest(t *testing.T, session interview.Session, events ...interview.ControlEvent) {
	t.Helper()
	store := interview.NewStore(usagePool)
	if _, err := interview.NewEvents(store).IngestAsService(context.Background(), session.ID, session.Mode,
		agentCandidate, session.TenantID, events); err != nil {
		t.Fatalf("ingesting: %v", err)
	}
}

func TestAQuestionFromThePauseIsAdmittedAfterTheAnswerCloses(t *testing.T) {
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, atPause := pausedSession(t, mode)
		ingest(t, session, boundaryEvent())

		proposal := proposalFrom(atPause, "Why that trade, given your read traffic?")
		proposal.AnswersTurnDigest = interview.TurnDigest(pausedAnswer)
		outcome, err := controllerAdapter().SubmitProposal(ctx, session.ID, agentCandidate, proposal)
		if err != nil {
			t.Fatalf("submitting: %v", err)
		}
		if outcome.Result != string(interview.ProposalAccepted) || outcome.Directive == nil {
			t.Fatalf("result = %s (%s: %s)", outcome.Result, outcome.ReasonCode, outcome.Detail)
		}
		if outcome.AdmittedBy != interview.AdmittedByCompatibleAdvance {
			t.Fatalf("admitted by %q, want compatible_advance", outcome.AdmittedBy)
		}

		// And the record says so, for the reviewer who asks why a question
		// computed before the answer ended was allowed. Read as the owner,
		// because the outcome table is behind row-level security and this is
		// the reviewer's question, not the application's.
		owner, err := pgx.Connect(ctx, usageAdminURL)
		if err != nil {
			t.Fatalf("connecting as the owner: %v", err)
		}
		defer func() { _ = owner.Close(ctx) }()
		var admitted string
		if err := owner.QueryRow(ctx,
			`SELECT coalesce(admitted_by, '') FROM interview.proposal_outcome WHERE id = $1::uuid`,
			proposal.ProposalID).Scan(&admitted); err != nil {
			t.Fatalf("reading the outcome: %v", err)
		}
		if admitted != interview.AdmittedByCompatibleAdvance {
			t.Fatalf("recorded admitted_by = %q", admitted)
		}
	})
}

func TestAQuestionFromThePauseIsStaleWhenTheyKeptTalking(t *testing.T) {
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, atPause := pausedSession(t, mode)
		ingest(t, session, segmentEvent("candidate", "Mostly for read latency.", 11500, 13000), boundaryEvent())

		proposal := proposalFrom(atPause, "Why that trade, given your read traffic?")
		proposal.AnswersTurnDigest = interview.TurnDigest(pausedAnswer)
		outcome, err := controllerAdapter().SubmitProposal(ctx, session.ID, agentCandidate, proposal)
		if err != nil {
			t.Fatalf("submitting: %v", err)
		}
		if outcome.Result != string(interview.ProposalStaleRecompute) || outcome.Directive != nil {
			t.Fatalf("result = %s, want refused_stale_recompute with nothing to speak", outcome.Result)
		}
		if outcome.AdmittedBy != "" {
			t.Fatalf("a refusal says it was admitted by %q", outcome.AdmittedBy)
		}
	})
}
