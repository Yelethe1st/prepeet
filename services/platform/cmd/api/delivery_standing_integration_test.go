//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// What the delivery screen is told while no analysis exists. "Not ready"
// makes it poll again, so that answer is only honest while something is
// still going to happen. Every recorded way of ending has to reach the
// screen as an ending, including the workflow giving up after its retries.

func TestTheDeliveryScreenIsToldWhenNoAnalysisIsComing(t *testing.T) {
	failed := func(retryable bool) evaluation.StageOutcome {
		return evaluation.StageOutcome{Stage: evaluation.StageArticulation, Status: "failed",
			Reason: "FAILURE_CODE_PROVIDER_TIMEOUT", Retryable: retryable}
	}
	for name, tc := range map[string]struct {
		recorded []evaluation.StageOutcome
		gaveUp   bool
		want     error
	}{
		"nothing recorded yet":     {want: api.ErrDeliveryNotReady},
		"a retry is on its way":    {recorded: []evaluation.StageOutcome{failed(true)}, want: api.ErrDeliveryNotReady},
		"refused outright":         {recorded: []evaluation.StageOutcome{failed(false)}, want: api.ErrDeliveryFailed},
		"the budget left no room":  {recorded: []evaluation.StageOutcome{{Stage: evaluation.StageArticulation, Status: "omitted", Reason: evaluation.ReasonBudgetExhausted}}, want: api.ErrDeliveryOmitted},
		"retries ran out":          {recorded: []evaluation.StageOutcome{failed(true), failed(true)}, gaveUp: true, want: api.ErrDeliveryFailed},
		"the plane was never seen": {gaveUp: true, want: api.ErrDeliveryFailed},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			store := evaluation.NewStore(usagePool)
			input := evaluation.EvidenceInput{SessionID: id.New().String(), Mode: "practice", CandidateID: freshCandidate(t)}
			for _, outcome := range tc.recorded {
				if err := store.RecordStage(ctx, evaluation.SessionRef(input), outcome); err != nil {
					t.Fatalf("recording: %v", err)
				}
			}
			if tc.gaveUp {
				if err := evaluation.NewArticulationActivities(store, nil).RecordGaveUp(ctx, input, "DELIVERY_ANALYSIS_FAILED"); err != nil {
					t.Fatalf("giving up: %v", err)
				}
			}

			got := interviewAdapter{results: store}.deliveryStanding(ctx, input.CandidateID, input.SessionID)
			if !errors.Is(got, tc.want) {
				t.Fatalf("standing = %v, want %v", got, tc.want)
			}
		})
	}
}
