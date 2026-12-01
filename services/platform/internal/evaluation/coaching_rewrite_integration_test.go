//go:build integration

package evaluation_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The coaching stage against real PostgreSQL: a rewrite is asked for once,
// stored once and never edited, a session whose policy routes no coaching is
// never asked about at all, and a stage that fails or is priced out leaves
// the evaluation exactly as it was.

type fakeRewriter struct {
	attempt evaluation.RewriteAttempt
	err     error
	calls   int
	spans   int
}

func (f *fakeRewriter) Rewrite(_ context.Context, _ evaluation.SessionRef, spans []evaluation.StoredSpan) (evaluation.RewriteAttempt, error) {
	f.calls++
	f.spans = len(spans)
	return f.attempt, f.err
}

// coachingPolicy routes the coaching stage, as DEC-30's fixture policy does.
func coachingPolicy(budget string) evaluation.PolicyPin {
	pin := practicePolicy()
	pin.Version = "2.1.0"
	pin.Body = json.RawMessage(`{"schema_version":"2.0","stages":[
		{"id":"evidence","required":true,"budget_units":100},
		{"id":"aggregation","required":true,"budget_units":20},
		{"id":"coaching","required":false,"budget_units":` + budget + `}
	],"routes":{"coaching":{"primary":"deployment-default","fallback":"coaching-2",
		"timeout_seconds":45,"max_output_tokens":3000,"prompt_version":"coaching-rewrite-prompt-1"}}}`)
	return pin
}

func modelRewrite() evaluation.RewriteAttempt {
	return evaluation.RewriteAttempt{
		Document: json.RawMessage(`{"schema_version":"coaching-rewrite-1","answers":[
			{"sequence":3,"rewrite":[{"kind":"quote","text":"latency fell 40 percent"}]}]}`),
		RewriterVersion: "rewrite-model-1", Route: "deployment-default",
		ModelVersion: "anthropic:claude-sonnet-5", PromptVersion: "coaching-rewrite-prompt-1",
		PolicyVersion: "2.1.0", InputDigest: "sha256:input", CostUnits: 9,
	}
}

func TestARewriteIsStoredOnceWithItsProvenanceAndNeverEdited(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	sessionID := id.New().String()
	completeEvaluation(t, sessionID)
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	rewriter := &fakeRewriter{attempt: modelRewrite()}
	activities := evaluation.NewCoachingActivities(store, rewriter).
		WithPolicy(fakeRubrics{pin: practicePin(), policy: coachingPolicy("40")})

	status, err := activities.RewriteAndStore(ctx, activityInput(sessionID))
	if err != nil || status != "rewritten" {
		t.Fatalf("status = %q, err = %v", status, err)
	}
	if rewriter.spans == 0 {
		t.Fatal("the rewriter was not given the stored evidence")
	}
	// A retried activity converges on the one row rather than asking again
	// for a different answer.
	if _, err := activities.RewriteAndStore(ctx, activityInput(sessionID)); err != nil {
		t.Fatalf("retry: %v", err)
	}
	stored, err := store.CoachingRewriteOf(ctx, ref)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	answers, err := evaluation.DecodeRewrite(stored.Document)
	if err != nil || len(answers) != 1 {
		t.Fatalf("answers = %+v, err = %v", answers, err)
	}
	if stored.RewriterVersion != "rewrite-model-1" || stored.ModelVersion == "" ||
		stored.PromptVersion != "coaching-rewrite-prompt-1" || stored.PolicyVersion != "2.1.0" ||
		stored.InputDigest != "sha256:input" || stored.Route != "deployment-default" {
		t.Fatalf("provenance = %+v", stored)
	}

	outcomes, _ := store.StageOutcomes(ctx, ref)
	coaching, found := evaluation.Standing(outcomes, evaluation.StageCoaching)
	if !found || coaching.Status != "completed" || coaching.Required || coaching.CostUnits != 9 {
		t.Fatalf("coaching stage = %+v", coaching)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx,
		`SELECT set_config('app.user_id', $1, true), set_config('app.tenant_id', '', true)`,
		evidenceCandidate); err != nil {
		t.Fatalf("scoping: %v", err)
	}
	tag, err := tx.Exec(ctx, `UPDATE evaluation.coaching_rewrite SET route = 'x' WHERE session_id = $1`, sessionID)
	if err == nil && tag.RowsAffected() == 0 {
		t.Fatal("the attack matched zero rows; the trigger was never exercised")
	}
	if err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("an edit to a stored rewrite was accepted or refused for the wrong reason: %v", err)
	}
}

func TestAFallbackIsStoredSoTheSessionSaysTheStageRan(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	sessionID := id.New().String()
	completeEvaluation(t, sessionID)
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	activities := evaluation.NewCoachingActivities(store, &fakeRewriter{attempt: evaluation.RewriteAttempt{
		Route: "coaching-2", AttemptedRoute: "deployment-default", FallbackUsed: true,
		FailureClass: "timeout", PolicyVersion: "2.1.0", InputDigest: "sha256:input",
	}}).WithPolicy(fakeRubrics{pin: practicePin(), policy: coachingPolicy("40")})

	status, err := activities.RewriteAndStore(ctx, activityInput(sessionID))
	if err != nil || status != "floor" {
		t.Fatalf("status = %q, err = %v", status, err)
	}
	stored, err := store.CoachingRewriteOf(ctx, ref)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !stored.FallbackUsed || stored.FailureClass != "timeout" || string(stored.Document) != "{}" {
		t.Fatalf("stored = %+v", stored)
	}
	if answers, err := evaluation.DecodeRewrite(stored.Document); err != nil || len(answers) != 0 {
		t.Fatalf("a fallback is no answers: %+v %v", answers, err)
	}
}

// Every session composed today pins a policy that routes no coaching. Those
// sessions must cost nothing and record nothing new: the rewriter is never
// asked and the stage record is unchanged.
func TestAnUnroutedPolicyNeverAsksAndRecordsNothing(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	sessionID := id.New().String()
	completeEvaluation(t, sessionID)
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	before, _ := store.StageOutcomes(ctx, ref)
	rewriter := &fakeRewriter{attempt: modelRewrite()}
	activities := evaluation.NewCoachingActivities(store, rewriter).
		WithPolicy(fakeRubrics{pin: practicePin(), policy: practicePolicy()})

	status, err := activities.RewriteAndStore(ctx, activityInput(sessionID))
	if err != nil || status != "unrouted" || rewriter.calls != 0 {
		t.Fatalf("status = %q, err = %v, calls = %d", status, err, rewriter.calls)
	}
	after, _ := store.StageOutcomes(ctx, ref)
	if len(after) != len(before) {
		t.Fatalf("an unrouted stage recorded something: %+v", after)
	}
	if _, err := store.CoachingRewriteOf(ctx, ref); !errors.Is(err, evaluation.ErrNoCoachingRewrite) {
		t.Fatalf("an unrouted stage stored a row: %v", err)
	}
}

func TestAPricedOutRewriteIsOmittedNotFailed(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	sessionID := id.New().String()
	completeEvaluation(t, sessionID)
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}
	rewriter := &fakeRewriter{attempt: modelRewrite()}
	activities := evaluation.NewCoachingActivities(store, rewriter).
		WithPolicy(fakeRubrics{pin: practicePin(), policy: coachingPolicy("0")})

	status, err := activities.RewriteAndStore(ctx, activityInput(sessionID))
	if err != nil || status != "omitted" || rewriter.calls != 0 {
		t.Fatalf("status = %q, err = %v, calls = %d", status, err, rewriter.calls)
	}
	outcomes, _ := store.StageOutcomes(ctx, ref)
	standing, found := evaluation.Standing(outcomes, evaluation.StageCoaching)
	if !found || standing.Status != "omitted" || standing.Reason != evaluation.ReasonBudgetExhausted {
		t.Fatalf("coaching = %+v", standing)
	}
}

func TestAFailedRewriteSaysSoAndTouchesNothingElse(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	sessionID := id.New().String()
	completeEvaluation(t, sessionID)
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: evidenceCandidate}

	terminal := evaluation.NewCoachingActivities(store, &fakeRewriter{err: &evaluation.ExtractFailure{
		Code: "FAILURE_CODE_INVALID_INPUT", Retryable: false, Message: "refused",
	}}).WithPolicy(fakeRubrics{pin: practicePin(), policy: coachingPolicy("40")})
	if _, err := terminal.RewriteAndStore(ctx, activityInput(sessionID)); err == nil {
		t.Fatal("a refused rewrite reported success")
	}
	outcomes, _ := store.StageOutcomes(ctx, ref)
	standing, _ := evaluation.Standing(outcomes, evaluation.StageCoaching)
	if standing.Status != "failed" || standing.Reason != "FAILURE_CODE_INVALID_INPUT" || standing.Retryable {
		t.Fatalf("coaching = %+v", standing)
	}

	plain := evaluation.NewCoachingActivities(store, &fakeRewriter{err: errors.New("network")})
	if _, err := plain.RewriteAndStore(ctx, activityInput(sessionID)); err == nil {
		t.Fatal("an untyped failure was swallowed")
	}
}

func TestNoEvidenceIsNothingToRewrite(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	rewriter := &fakeRewriter{attempt: modelRewrite()}
	activities := evaluation.NewCoachingActivities(store, rewriter)

	status, err := activities.RewriteAndStore(ctx, activityInput(id.New().String()))
	if err != nil || status != "no_evidence" || rewriter.calls != 0 {
		t.Fatalf("status = %q, err = %v, calls = %d", status, err, rewriter.calls)
	}
}

func TestScreeningIsNeverRewritten(t *testing.T) {
	ctx := context.Background()
	rewriter := &fakeRewriter{attempt: modelRewrite()}
	activities := evaluation.NewCoachingActivities(evaluation.NewStore(pool), rewriter)
	input := activityInput(id.New().String())
	input.Mode = "screening"
	if _, err := activities.RewriteAndStore(ctx, input); !errors.Is(err, evaluation.ErrCoachingRefused) {
		t.Fatalf("screening was not refused: %v", err)
	}
	if rewriter.calls != 0 {
		t.Fatal("a screening session was sent to the rewriter")
	}
}

func TestAnUnreadablePolicyStopsTheStage(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	broken := evaluation.NewCoachingActivities(store, &fakeRewriter{}).
		WithPolicy(fakeRubrics{policyErr: errors.New("registry down")})
	if _, err := broken.RewriteAndStore(ctx, activityInput(id.New().String())); err == nil {
		t.Fatal("a policy that could not be read was treated as unrouted")
	}
	incoherent := practicePolicy()
	incoherent.Body = json.RawMessage(`not json`)
	refusing := evaluation.NewCoachingActivities(store, &fakeRewriter{}).
		WithPolicy(fakeRubrics{policy: incoherent})
	if _, err := refusing.RewriteAndStore(ctx, activityInput(id.New().String())); err == nil {
		t.Fatal("an incoherent policy was treated as unrouted")
	}
}
