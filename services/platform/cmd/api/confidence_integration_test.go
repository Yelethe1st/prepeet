//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// PRG-06's self-rated confidence against real PostgreSQL, through the
// adapter the API serves: the candidate's own practice session only, two
// phases, and a second answer replacing the first.

func confidenceAdapter() interviewAdapter {
	return interviewAdapter{sessions: interview.NewStore(usagePool), history: progression.NewStore(usagePool)}
}

func TestACandidateRatesTheirOwnConfidenceBeforeAndAfter(t *testing.T) {
	ctx := context.Background()
	candidate := freshCandidate(t)
	session := finishedPractice(t, candidate)
	adapter := confidenceAdapter()

	empty, err := adapter.Confidence(ctx, candidate, session.ID)
	if err != nil || empty.Before != nil || empty.After != nil {
		t.Fatalf("an unanswered session reads %+v, %v", empty, err)
	}
	if _, err := adapter.RecordConfidence(ctx, candidate, session.ID, "before", 2); err != nil {
		t.Fatalf("before: %v", err)
	}
	if _, err := adapter.RecordConfidence(ctx, candidate, session.ID, "before", 3); err != nil {
		t.Fatalf("correcting: %v", err)
	}
	both, err := adapter.RecordConfidence(ctx, candidate, session.ID, "after", 4)
	if err != nil {
		t.Fatalf("after: %v", err)
	}
	if both.Before == nil || both.Before.Rating != 3 || both.After == nil || both.After.Rating != 4 {
		t.Fatalf("ratings = before %+v, after %+v", both.Before, both.After)
	}
}

func TestNobodyRatesConfidenceOnASessionThatIsNotTheirPractice(t *testing.T) {
	ctx := context.Background()
	adapter := confidenceAdapter()
	owner := freshCandidate(t)
	session := finishedPractice(t, owner)

	// Another candidate's session.
	if _, err := adapter.RecordConfidence(ctx, freshCandidate(t), session.ID, "before", 3); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("a stranger rated another's session: %v", err)
	}
	if _, err := adapter.Confidence(ctx, freshCandidate(t), session.ID); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("a stranger read another's ratings: %v", err)
	}
	// The candidate's own screening interview: confidence is a practice
	// matter, and an employer's interview is not where it is asked.
	setup, screeningID := startedScreening(t)
	if _, err := adapter.RecordConfidence(ctx, setup.candidate, screeningID, "before", 3); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("a screening session took a rating: %v", err)
	}
}
