//go:build integration

package evaluation_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// The assessment stage against real PostgreSQL: what it stores, what it
// refuses, what a retry does, and what the result carries afterwards.
//
// The property every case here defends is that the assessment is
// optional. A route that timed out, a judgement the law refused and a
// deployment with no model configured all leave the same thing behind:
// a published result with the floor's band, labelled as the floor's.

// richPin is the 2.0 rubric, pinned, as a session composed after the
// model phases would carry it.
func richPin() evaluation.RubricPin {
	return evaluation.RubricPin{
		Reference: "rubric/practice-default", Version: "2.0.0",
		Digest: "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Body: json.RawMessage(`{
			"schema_version":"2.0",
			"scope":{"modes":["practice"]},
			"sufficiency":{"min_supporting":2},
			"bands":[{"id":"developing","order":1,"min_ratio":0},
				{"id":"solid","order":2,"min_ratio":0.55},
				{"id":"strong","order":3,"min_ratio":0.8}],
			"confidence":{"high":{"min_supporting":4,"max_contradictory":0},
				"medium":{"min_supporting":2,"max_contradictory":1}},
			"default_criteria":[{"id":"specific_example","description":"Grounds the answer.",
				"required":true,
				"anchors":[{"band":"developing","description":"Generalities."},
					{"band":"solid","description":"One situation."},
					{"band":"strong","description":"Situation and decision."}]}],
			"competencies":[],
			"prohibited_inferences":["honesty","protected_characteristic"],
			"compatibility":{"supersedes":["rubric/practice-default@1.1.0"]}
		}`),
	}
}

// routedPolicy budgets and routes the assessment stage.
func routedPolicy() evaluation.PolicyPin {
	return evaluation.PolicyPin{
		Reference: "policy/practice-default", Version: "2.0.0",
		Digest: "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		Body: json.RawMessage(`{"schema_version":"2.0","stages":[
			{"id":"evidence","required":true,"budget_units":100},
			{"id":"assessment","required":false,"budget_units":80},
			{"id":"aggregation","required":true,"budget_units":20}],
			"routes":{"assessment":{"primary":"deployment-default","fallback":"aggregate-1",
				"timeout_seconds":60,"max_output_tokens":4000,
				"prompt_version":"cognitive-assessment-prompt-1"}}}`),
	}
}

type fakeAssessor struct {
	attempt evaluation.AssessmentAttempt
	err     error
	calls   int
	spans   []evaluation.StoredSpan
}

func (f *fakeAssessor) Assess(_ context.Context, _ evaluation.SessionRef, spans []evaluation.StoredSpan) (evaluation.AssessmentAttempt, error) {
	f.calls++
	f.spans = spans
	return f.attempt, f.err
}

// recommendation is a valid judgement over the honest session's spans,
// which are two supporting spans of one competency.
func recommendation(spans []evaluation.StoredSpan, band string) evaluation.AssessmentAttempt {
	ids := make([]string, 0, len(spans))
	for _, span := range spans {
		ids = append(ids, span.ID)
	}
	document, _ := json.Marshal(evaluation.Assessment{
		SchemaVersion: evaluation.AssessmentSchemaVersion,
		Competencies: []evaluation.CompetencyAssessment{{
			CompetencyID: "systems-design",
			CriterionAssessments: []evaluation.CriterionAssessment{{
				CriterionID: "specific_example", Status: evaluation.CriterionDemonstrated,
				RecommendedBand: band, SupportingEvidenceIDs: ids,
				LimitingEvidenceIDs: []string{},
				AssessmentBasis:     "Names the sharding and what it produced.",
				HigherAnchorGap:     "The alternative was not described.",
			}},
			RecommendedBand:     band,
			BandBasis:           "Meets the anchor on two passages.",
			UnresolvedQuestions: []string{"How was the sharding tested?"},
		}},
	})
	return evaluation.AssessmentAttempt{
		Document: document, AssessorVersion: "assessor-model-1",
		Route: "deployment-default", ModelVersion: "anthropic:claude-sonnet-5@rev",
		PromptVersion: "cognitive-assessment-prompt-1", PolicyVersion: "2.0.0",
		CostUnits: 3,
	}
}

// assessed runs extraction and the assessment for one fresh session.
func assessed(t *testing.T, assessor evaluation.Assessor, pins fakeRubrics) (string, *evaluation.Activities, []evaluation.StoredSpan) {
	t.Helper()
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	sessionID := id.New().String()
	sealed, spans := honestSession(sessionID)
	activities := evaluation.NewActivities(store, outbox.New(pool),
		&fakeExtractor{sealed: sealed, spans: spans}, pins)
	if assessor != nil {
		activities = activities.WithAssessor(assessor)
	}
	if _, err := activities.ExtractAndStore(ctx, activityInput(sessionID)); err != nil {
		t.Fatalf("extract: %v", err)
	}
	stored, err := store.List(ctx, evaluation.SessionRef{
		SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate,
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	return sessionID, activities, stored
}

func TestAValidRecommendationIsStoredAndPlacesTheBand(t *testing.T) {
	ctx := context.Background()
	pins := fakeRubrics{pin: richPin(), policy: routedPolicy()}
	assessor := &fakeAssessor{}
	sessionID, activities, spans := assessed(t, assessor, pins)
	assessor.attempt = recommendation(spans, "solid")

	status, err := activities.Assess(ctx, activityInput(sessionID))
	if err != nil || status != "assessed" {
		t.Fatalf("assess = %q, %v", status, err)
	}
	// The assessor was handed the stored evidence, identifiers included:
	// it reasons over what is stored and cannot mint an identifier.
	if len(assessor.spans) != 2 || assessor.spans[0].ID == "" {
		t.Fatalf("the assessor was handed %+v", assessor.spans)
	}

	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	store := evaluation.NewStore(pool)
	stored, err := store.AssessmentOf(ctx, ref)
	if err != nil {
		t.Fatalf("assessment: %v", err)
	}
	if stored.AssessorVersion != "assessor-model-1" || stored.Route != "deployment-default" {
		t.Fatalf("stored = %+v", stored)
	}
	if stored.EvidenceDigest != evaluation.EvidenceDigestOf(spans) {
		t.Fatal("the assessment does not record which evidence it read")
	}

	sealed, _ := honestSession(sessionID)
	outcome := evaluation.ExtractOutcome{
		ExtractionVersion: "evidence-1", Sealed: sealed, ModelVersion: "", Route: "evidence-1",
	}
	if err := activities.Aggregate(ctx, activityInput(sessionID), outcome); err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	result, err := store.ResultOf(ctx, ref)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	competency := result.Aggregation.Competencies[0]
	if competency.Band != "solid" || competency.BandSource != "assessor-model-1" {
		t.Fatalf("competency = %+v", competency)
	}
	if len(competency.Criteria) != 1 || competency.BandBasis == "" || len(competency.UnresolvedQuestions) != 1 {
		t.Fatalf("the assessor's reasoning did not reach the result: %+v", competency)
	}
	// The result names what judged it, so a session can say which model
	// placed its band and what it was allowed to spend.
	if result.ModelVersion != "anthropic:claude-sonnet-5@rev" || result.PolicyVersion != "2.0.0" {
		t.Fatalf("provenance = %q / %q", result.ModelVersion, result.PolicyVersion)
	}

	// The stage's own record carries what it spent.
	outcomes, err := store.StageOutcomes(ctx, ref)
	if err != nil {
		t.Fatalf("outcomes: %v", err)
	}
	standing, present := evaluation.Standing(outcomes, evaluation.StageAssessment)
	if !present || standing.Status != "completed" || standing.CostUnits != 3 || standing.Required {
		t.Fatalf("stage = %+v (%v)", standing, present)
	}
}

func TestARetriedAssessmentConvergesInsteadOfAccumulating(t *testing.T) {
	ctx := context.Background()
	pins := fakeRubrics{pin: richPin(), policy: routedPolicy()}
	assessor := &fakeAssessor{}
	sessionID, activities, spans := assessed(t, assessor, pins)
	assessor.attempt = recommendation(spans, "solid")

	for i := 0; i < 2; i++ {
		if status, err := activities.Assess(ctx, activityInput(sessionID)); err != nil || status != "assessed" {
			t.Fatalf("assess %d = %q, %v", i, status, err)
		}
	}

	// Counted under the owner's own scope, because an unscoped count
	// matches nothing under RLS and would answer zero however many rows
	// there are.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, evidenceCandidate); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM evaluation.assessments WHERE session_id = $1`,
		sessionID).Scan(&rows); err != nil {
		t.Fatalf("counting: %v", err)
	}
	if rows != 1 {
		t.Fatalf("%d assessments for one session and one assessor", rows)
	}
}

func TestARefusedRecommendationIsNotStoredAndTheResultStandsAtTheFloor(t *testing.T) {
	ctx := context.Background()
	pins := fakeRubrics{pin: richPin(), policy: routedPolicy()}
	assessor := &fakeAssessor{}
	sessionID, activities, spans := assessed(t, assessor, pins)

	// A band the evidence does not support: strong, on a criterion whose
	// anchors the recommendation contradicts by citing evidence of
	// another competency.
	attempt := recommendation(spans, "solid")
	var document evaluation.Assessment
	if err := json.Unmarshal(attempt.Document, &document); err != nil {
		t.Fatal(err)
	}
	document.Competencies[0].CriterionAssessments[0].SupportingEvidenceIDs = []string{"sp-invented"}
	attempt.Document, _ = json.Marshal(document)
	assessor.attempt = attempt

	status, err := activities.Assess(ctx, activityInput(sessionID))
	if err != nil {
		t.Fatalf("a refused judgement failed the stage: %v", err)
	}
	if status != "refused" {
		t.Fatalf("status = %q", status)
	}

	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	store := evaluation.NewStore(pool)
	if _, err := store.AssessmentOf(ctx, ref); err != evaluation.ErrNoAssessment {
		t.Fatalf("a refused judgement was stored: %v", err)
	}
	outcomes, _ := store.StageOutcomes(ctx, ref)
	standing, _ := evaluation.Standing(outcomes, evaluation.StageAssessment)
	if standing.Status != "failed" || standing.Reason != "ASSESSMENT_INVALID" {
		t.Fatalf("stage = %+v", standing)
	}

	// And the evaluation still publishes, at the floor, labelled.
	sealed, _ := honestSession(sessionID)
	if err := activities.Aggregate(ctx, activityInput(sessionID),
		evaluation.ExtractOutcome{ExtractionVersion: "evidence-1", Sealed: sealed}); err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	result, err := store.ResultOf(ctx, ref)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	competency := result.Aggregation.Competencies[0]
	if competency.Status != "assessed" || competency.BandSource != evaluation.AggregationVersion {
		t.Fatalf("competency = %+v", competency)
	}
	if len(competency.Criteria) != 0 {
		t.Fatal("a refused judgement left findings on the result")
	}
}

func TestAnAssessorFailureLeavesTheEvaluationIntact(t *testing.T) {
	ctx := context.Background()
	pins := fakeRubrics{pin: richPin(), policy: routedPolicy()}
	assessor := &fakeAssessor{err: &evaluation.ExtractFailure{
		Code: "FAILURE_CODE_PROVIDER_TIMEOUT", Retryable: false, Message: "no answer",
	}}
	sessionID, activities, _ := assessed(t, assessor, pins)

	status, err := activities.Assess(ctx, activityInput(sessionID))
	if err != nil || status != "failed" {
		t.Fatalf("assess = %q, %v", status, err)
	}
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	store := evaluation.NewStore(pool)
	outcomes, _ := store.StageOutcomes(ctx, ref)
	standing, present := evaluation.Standing(outcomes, evaluation.StageAssessment)
	if !present || standing.Status != "failed" || standing.Reason != "FAILURE_CODE_PROVIDER_TIMEOUT" {
		t.Fatalf("stage = %+v", standing)
	}

	sealed, _ := honestSession(sessionID)
	if err := activities.Aggregate(ctx, activityInput(sessionID),
		evaluation.ExtractOutcome{ExtractionVersion: "evidence-1", Sealed: sealed}); err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	if _, err := store.ResultOf(ctx, ref); err != nil {
		t.Fatalf("the timeout cost the candidate their result: %v", err)
	}
}

func TestAnUnroutedSessionNeverAsksAnAssessor(t *testing.T) {
	ctx := context.Background()
	// A 1.0 policy: the stage is not budgeted, so it cannot run.
	pins := fakeRubrics{pin: richPin(), policy: evaluation.PolicyPin{
		Reference: "policy/practice-default", Version: "1.0.0",
		Body: json.RawMessage(`{"stages":[{"id":"evidence","required":true,"budget_units":100},` +
			`{"id":"aggregation","required":true,"budget_units":20}]}`),
	}}
	assessor := &fakeAssessor{}
	sessionID, activities, _ := assessed(t, assessor, pins)

	status, err := activities.Assess(ctx, activityInput(sessionID))
	if err != nil || status != "omitted" {
		t.Fatalf("assess = %q, %v", status, err)
	}
	if assessor.calls != 0 {
		t.Fatalf("an unbudgeted stage called the assessor %d times", assessor.calls)
	}
}

func TestNoAssessorConfiguredIsNotAFailure(t *testing.T) {
	ctx := context.Background()
	pins := fakeRubrics{pin: richPin(), policy: routedPolicy()}
	sessionID, activities, _ := assessed(t, nil, pins)

	status, err := activities.Assess(ctx, activityInput(sessionID))
	if err != nil || status != "not_configured" {
		t.Fatalf("assess = %q, %v", status, err)
	}
}

func TestAnExhaustedAssessmentBudgetOmitsRatherThanFails(t *testing.T) {
	ctx := context.Background()
	pins := fakeRubrics{pin: richPin(), policy: routedPolicy()}
	assessor := &fakeAssessor{}
	sessionID, activities, spans := assessed(t, assessor, pins)
	assessor.attempt = recommendation(spans, "solid")

	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	store := evaluation.NewStore(pool)
	if err := store.RecordStage(ctx, ref, evaluation.StageOutcome{
		Stage: evaluation.StageAssessment, Status: "completed", CostUnits: 80,
	}); err != nil {
		t.Fatalf("recording spend: %v", err)
	}

	status, err := activities.Assess(ctx, activityInput(sessionID))
	if err != nil || status != "omitted" {
		t.Fatalf("assess = %q, %v", status, err)
	}
	if assessor.calls != 0 {
		t.Fatal("a stage out of budget still spent")
	}
	outcomes, _ := store.StageOutcomes(ctx, ref)
	standing, _ := evaluation.Standing(outcomes, evaluation.StageAssessment)
	if standing.Status != "omitted" || standing.Reason != evaluation.ReasonBudgetExhausted {
		t.Fatalf("stage = %+v", standing)
	}
}

func TestAnotherCandidatesAssessmentIsInvisible(t *testing.T) {
	ctx := context.Background()
	pins := fakeRubrics{pin: richPin(), policy: routedPolicy()}
	assessor := &fakeAssessor{}
	sessionID, activities, spans := assessed(t, assessor, pins)
	assessor.attempt = recommendation(spans, "solid")
	if _, err := activities.Assess(ctx, activityInput(sessionID)); err != nil {
		t.Fatalf("assess: %v", err)
	}

	store := evaluation.NewStore(pool)
	owner := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	if _, err := store.AssessmentOf(ctx, owner); err != nil {
		t.Fatalf("the owner cannot read their own assessment: %v", err)
	}
	stranger := evaluation.SessionRef{
		SessionID: sessionID, Mode: "practice",
		CandidateID: "00000000-0000-7000-8000-0000000000f9",
	}
	if _, err := store.AssessmentOf(ctx, stranger); err != evaluation.ErrNoAssessment {
		t.Fatalf("another candidate read the assessment: %v", err)
	}
	// And a tenant scope sees nothing: a practice assessment has no
	// tenant to match at all.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetTenant(ctx, tx, "00000000-0000-7000-8000-0000000000fa"); err != nil {
		t.Fatal(err)
	}
	var visible int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM evaluation.assessments WHERE session_id = $1`,
		sessionID).Scan(&visible); err != nil {
		t.Fatalf("counting under a tenant: %v", err)
	}
	if visible != 0 {
		t.Fatalf("a tenant scope read %d practice assessments", visible)
	}
}

func TestAStoredAssessmentDecodesBackIntoTheJudgementThatWasMade(t *testing.T) {
	ctx := context.Background()
	pins := fakeRubrics{pin: richPin(), policy: routedPolicy()}
	assessor := &fakeAssessor{}
	sessionID, activities, spans := assessed(t, assessor, pins)
	assessor.attempt = recommendation(spans, "solid")
	if _, err := activities.Assess(ctx, activityInput(sessionID)); err != nil {
		t.Fatalf("assess: %v", err)
	}

	stored, err := evaluation.NewStore(pool).AssessmentOf(ctx, evaluation.SessionRef{
		SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate,
	})
	if err != nil {
		t.Fatalf("assessment: %v", err)
	}
	assessment, err := stored.Assessment()
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if assessment.Competencies[0].RecommendedBand != "solid" {
		t.Fatalf("assessment = %+v", assessment)
	}
	// What was recommended survives whatever the law did with it, which
	// is what an appeal reads.
	if !strings.Contains(assessment.Competencies[0].BandBasis, "two passages") {
		t.Fatalf("basis = %q", assessment.Competencies[0].BandBasis)
	}
}
