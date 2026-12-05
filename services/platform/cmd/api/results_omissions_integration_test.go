//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// T-20: the results page says what is missing from an evaluation and why.
//
// EVL-07 promised the candidate an omission in words rather than a silently
// thinner evaluation. The adapter built the list from the stages' own record
// and then never placed it in the view, so a priced-out delivery analysis
// looked exactly like one that had nothing to say. The HTTP layer and the
// results screen already render the list; this is the read that feeds them.

func TestTheResultsNameAnOptionalStageThatDidNotRun(t *testing.T) {
	ctx := context.Background()
	candidate := freshCandidate(t)
	session := finishedPractice(t, candidate)
	ref := evaluation.SessionRef{SessionID: session.ID, Mode: "practice", CandidateID: candidate}
	store := evaluation.NewStore(usagePool)

	pin := evaluation.RubricPin{
		Reference: "rubric/practice-default", Version: "1.0.0",
		Digest: "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Body: json.RawMessage(`{"sufficiency":{"min_supporting":2},"bands":[` +
			`{"id":"developing","min_ratio":0}],"confidence":{"high":{"min_supporting":4,` +
			`"max_contradictory":0},"medium":{"min_supporting":2,"max_contradictory":1}}}`),
	}
	rubric, err := evaluation.ParseRubric(pin.Body)
	if err != nil {
		t.Fatal(err)
	}
	aggregation := evaluation.Aggregate(rubric,
		[]evaluation.Competency{{ID: "systems-design", Name: "Systems design"}}, nil)
	if _, err := store.StoreResult(ctx, outbox.New(usagePool), ref, pin, "evidence-1",
		aggregation, nil, evaluation.Provenance{}); err != nil {
		t.Fatalf("storing the result: %v", err)
	}
	if err := store.RecordStage(ctx, ref, evaluation.StageOutcome{
		Stage: evaluation.StageArticulation, Status: "omitted",
		Reason: evaluation.ReasonBudgetExhausted, Retryable: false,
	}); err != nil {
		t.Fatalf("recording the omitted stage: %v", err)
	}

	adapter := liveAdapter()
	adapter.results = store
	view, err := adapter.Results(ctx, candidate, session.ID)
	if err != nil {
		t.Fatalf("results: %v", err)
	}
	if len(view.Omissions) != 1 {
		t.Fatalf("omissions = %+v, want the delivery analysis named", view.Omissions)
	}
	omission := view.Omissions[0]
	if omission.Stage != evaluation.StageArticulation ||
		omission.Reason != evaluation.ReasonBudgetExhausted || omission.Retryable {
		t.Fatalf("omission = %+v", omission)
	}
}
