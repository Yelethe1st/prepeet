package main

import (
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// Judging a finished session's pinned personal requirements (PRG-06).
//
// The requirements come from the session's own config, where they were
// pinned at creation, so the outcome is reported against the version the
// candidate chose rather than whatever the requirement reads now. The
// comparison basis rides every outcome, and how the session ended decides
// whether a closing could have fitted.

const pinnedConfig = `{
	"role": "rl_swe", "shape": "shape_technical", "minutes": 40, "persona": "per_ama",
	"requirements": [
		{"requirement_id": "00000000-0000-7000-8000-0000000000a1", "version": 3, "intent": "Greet properly",
		 "criteria": [{"id": "greeting", "statement": "Open with a greeting.", "observable": "x"}]},
		{"requirement_id": "00000000-0000-7000-8000-0000000000a2", "version": 1, "intent": "Close well",
		 "criteria": [{"id": "closing", "statement": "Close clearly.", "observable": "x"}]}
	]
}`

func sealedSession() evaluation.SealedInput {
	return evaluation.SealedInput{
		SessionID: "ses-1",
		Turns: []evaluation.Turn{
			{Sequence: 4, Speaker: "interviewer", Text: "Welcome.", StartMs: 0, EndMs: 1_000},
			{Sequence: 6, Speaker: "candidate", Text: "Hello, thanks for having me.", StartMs: 2_000, EndMs: 4_000},
			{Sequence: 9, Speaker: "interviewer", Text: "That is all from me.", StartMs: 5_000, EndMs: 6_000},
			{Sequence: 11, Speaker: "candidate", Text: "Thank you, I look forward to the next steps.", StartMs: 7_000, EndMs: 9_000},
		},
	}
}

func TestEveryPinnedRequirementIsJudgedAtItsPinnedVersion(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	outcomes := requirementOutcomes("ses-1", []byte(pinnedConfig), sealedSession(), "interviewer", at)

	if len(outcomes) != 2 {
		t.Fatalf("outcomes = %+v", outcomes)
	}
	greeting := outcomes[0]
	if greeting.RequirementID != "00000000-0000-7000-8000-0000000000a1" || greeting.CriterionVersion != 3 {
		t.Fatalf("judged against the wrong pin: %+v", greeting)
	}
	if greeting.Outcome != progression.RequirementAchieved || greeting.Evidence[0] != "turn:6" {
		t.Fatalf("greeting = %+v", greeting)
	}
	if greeting.SessionID != "ses-1" || greeting.RoleID != "rl_swe" || greeting.ShapeID != "shape_technical" {
		t.Fatalf("the comparison basis is missing: %+v", greeting)
	}
	if !greeting.ObservedAt.Equal(at) {
		t.Fatalf("observed at %v", greeting.ObservedAt)
	}
	if outcomes[1].Outcome != progression.RequirementAchieved {
		t.Fatalf("closing = %+v", outcomes[1])
	}
}

func TestAnInterviewThatBrokeGaveNoChanceToClose(t *testing.T) {
	for _, origin := range []string{"provider_failure", "grace_expiry", "deadline"} {
		outcomes := requirementOutcomes("ses-1", []byte(pinnedConfig), sealedSession(), origin, time.Now())
		if outcomes[1].Outcome != progression.RequirementNotAssessable {
			t.Fatalf("%s: closing = %s; an interview that never reached its end left no room to close it",
				origin, outcomes[1].Outcome)
		}
	}
}

func TestASessionWithNothingPinnedJudgesNothing(t *testing.T) {
	if outcomes := requirementOutcomes("ses-1", []byte(`{"role":"rl_swe"}`), sealedSession(), "interviewer", time.Now()); outcomes != nil {
		t.Fatalf("outcomes from nowhere: %+v", outcomes)
	}
	if outcomes := requirementOutcomes("ses-1", []byte(`not json`), sealedSession(), "interviewer", time.Now()); outcomes != nil {
		t.Fatalf("an unreadable config judged something: %+v", outcomes)
	}
}
