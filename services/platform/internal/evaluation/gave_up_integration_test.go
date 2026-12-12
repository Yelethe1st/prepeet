//go:build integration

package evaluation_test

import (
	"context"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// What the delivery workflow writes when it stops retrying, against real
// PostgreSQL. The workflow tests prove RecordGaveUp is called with the right
// code; this proves the candidate's screen then stops waiting.

func TestADeliveryAnalysisGivenUpOnStopsReadingAsStillWorking(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	sessionID := id.New().String()
	completeEvaluation(t, sessionID)
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}

	// The last attempt failed in a way that could be retried, so until the
	// workflow says otherwise the screen polls for an analysis.
	if _, err := evaluation.NewArticulationActivities(store, fakeAnalyzer{
		err: &evaluation.ExtractFailure{Code: "FAILURE_CODE_PROVIDER_TIMEOUT", Retryable: true, Message: "later"},
	}).WithPolicy(fakeRubrics{pin: practicePin(), policy: practicePolicy()}).
		AnalyzeAndStore(ctx, activityInput(sessionID)); err == nil {
		t.Fatal("a retryable failure reported success")
	}

	if err := evaluation.NewArticulationActivities(store, nil).
		RecordGaveUp(ctx, activityInput(sessionID), "DELIVERY_ANALYSIS_FAILED"); err != nil {
		t.Fatalf("RecordGaveUp: %v", err)
	}

	outcomes, err := store.StageOutcomes(ctx, ref)
	if err != nil {
		t.Fatalf("reading the stages: %v", err)
	}
	standing, found := evaluation.Standing(outcomes, evaluation.StageArticulation)
	if !found || standing.Status != "failed" || standing.Retryable {
		t.Fatalf("standing = %+v, want failed and not to be retried", standing)
	}
	if standing.Reason != "DELIVERY_ANALYSIS_FAILED" || standing.Required {
		t.Fatalf("standing = %+v, want the workflow's code on an optional stage", standing)
	}
}

func TestGivingUpOnAScreeningSessionWritesNothing(t *testing.T) {
	// Screening never attempts delivery, so there is no screen waiting on it.
	// The activities hold no store: a write would panic rather than pass.
	input := evaluation.EvidenceInput{
		SessionID: id.New().String(), Mode: "screening",
		CandidateID: evidenceCandidate, TenantID: id.New().String(),
	}
	if err := evaluation.NewArticulationActivities(nil, nil).
		RecordGaveUp(context.Background(), input, "DELIVERY_ANALYSIS_FAILED"); err != nil {
		t.Fatalf("RecordGaveUp: %v", err)
	}
}
