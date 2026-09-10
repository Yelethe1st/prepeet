package evaluation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// The evidence workflow: EVL-01's durable stage.
//
// One activity does the whole read - fetch through the sealed input's own
// digest, extract, validate against the input, store by replacement - so
// no transcript content ever crosses the workflow boundary (ADR-0007's
// payload rule) and a worker death retries into identical rows. Fabricated
// evidence is a non-retryable refusal: retrying a liar produces the same
// lie, and the failure event is what surfaces it.

// TaskQueue is where the evaluation context's workflows run.
const TaskQueue = "prepeet-evaluation"

// Extractor is what the workflow asks of the intelligence plane, declared
// here per ADR-0005 and wired in cmd: the sealed input document and the
// spans the capability read from it.
type Extractor interface {
	Extract(ctx context.Context, ref SessionRef) (Extraction, error)
}

// Extraction is what the intelligence plane answered, with what it cost
// and which route produced it.
type Extraction struct {
	Sealed         SealedInput
	Spans          []Span
	Contradictions []Contradiction
	CostUnits      int
	// Route is what actually answered: a model route, or the name of the
	// deterministic floor. FallbackUsed and AttemptedRoute say when the
	// preferred route did not, so a fallback result is never read as a
	// first choice.
	Route          string
	AttemptedRoute string
	FallbackUsed   bool
	FailureClass   string
	ModelVersion   string
	PromptVersion  string
	Warnings       []string
}

// Assessor is the cognitive stage, declared here and wired in cmd: the
// stored evidence in, a recommendation out, or nothing when the session's
// policy routes no assessor or the route did not answer.
type Assessor interface {
	Assess(ctx context.Context, ref SessionRef, spans []StoredSpan) (AssessmentAttempt, error)
}

// AssessmentAttempt is what the assessor stage answered, whether or not a
// recommendation came with it. The provenance is recorded either way: a
// route that was tried and fell back is a fact an operator needs, and it
// is invisible if only successes are written down.
type AssessmentAttempt struct {
	// Document is empty when no recommendation was made. That is the
	// ordinary case for an unrouted deployment and for every fallback.
	Document        json.RawMessage
	AssessorVersion string
	Route           string
	AttemptedRoute  string
	FallbackUsed    bool
	FailureClass    string
	ModelVersion    string
	PromptVersion   string
	PolicyVersion   string
	CostUnits       int
	Warnings        []string
}

// RubricSource answers the rubric exactly as the session's bundle pinned
// it - reference, version, digest and the digest-addressed body - wired in
// cmd from the bundle and the registry. Never the currently published
// version: the pin is the whole point.
type RubricSource interface {
	PinnedRubric(ctx context.Context, ref SessionRef) (RubricPin, error)
	// PinnedPolicy answers the model policy the same bundle pinned, so
	// what a stage may spend is the session's own answer and not the
	// registry's current one (ADR-0019, EVL-07).
	PinnedPolicy(ctx context.Context, ref SessionRef) (PolicyPin, error)
}

// ExtractFailure is a typed refusal with the contract's own retry decision.
type ExtractFailure struct {
	Code      string
	Retryable bool
	Message   string
}

func (f *ExtractFailure) Error() string {
	return fmt.Sprintf("evaluation: evidence extraction failed: %s: %s", f.Code, f.Message)
}

// EvidenceInput is the workflow's argument: identifiers only.
type EvidenceInput struct {
	SessionID   string
	Mode        string
	CandidateID string
	TenantID    string
}

// Activities is the workflow's side of the world.
type Activities struct {
	store     *Store
	events    *outbox.Store
	extractor Extractor
	rubrics   RubricSource
	// assessor is optional. Without one the pipeline is exactly what it
	// was before ADR-0022: extract, aggregate, publish, with the band
	// placed by aggregate-1 and labelled as its own.
	assessor Assessor
}

// NewActivities wires the store, the outbox, the extractor and the rubric
// source.
func NewActivities(store *Store, events *outbox.Store, extractor Extractor, rubrics RubricSource) *Activities {
	return &Activities{store: store, events: events, extractor: extractor, rubrics: rubrics}
}

// WithAssessor adds the cognitive stage. Absent, the floor stands.
func (a *Activities) WithAssessor(assessor Assessor) *Activities {
	a.assessor = assessor
	return a
}

// ExtractAndStore runs the whole stage: fetch, extract, validate, replace.
//
// Safe to re-run after a worker death: the extractor is deterministic over
// the sealed input, validation is pure, and Replace converges by wholesale
// replacement per extraction version.
// ExtractOutcome carries what aggregation needs from extraction. The
// sealed input's competencies ride the workflow (identifiers and short
// names, not transcript content), so aggregation never refetches.
type ExtractOutcome struct {
	ExtractionVersion string
	Sealed            SealedInput
	// CostUnits is what the capability reported spending, recorded
	// against the stage's budget.
	CostUnits int
	// ModelVersion is which model read the transcript, empty for the
	// deterministic floor. Recorded on the result so a session says what
	// produced its evidence.
	ModelVersion string
	Route        string
	FallbackUsed bool
}

func (a *Activities) ExtractAndStore(ctx context.Context, input EvidenceInput) (ExtractOutcome, error) {
	ref := SessionRef{
		SessionID: input.SessionID, Mode: input.Mode,
		CandidateID: input.CandidateID, TenantID: input.TenantID,
	}

	extracted, err := a.extractor.Extract(ctx, ref)
	if err != nil {
		// The stage's own record, so an operator can see which stage
		// failed and whether it is worth retrying (EVL-07).
		var failure *ExtractFailure
		if errors.As(err, &failure) {
			_ = a.store.RecordStage(ctx, ref, StageOutcome{
				Stage: StageEvidence, Status: "failed", Reason: failure.Code,
				Retryable: failure.Retryable, Required: true,
			})
			if !failure.Retryable {
				return ExtractOutcome{}, temporal.NewNonRetryableApplicationError(failure.Message, failure.Code, failure)
			}
		}
		return ExtractOutcome{}, err
	}
	sealed, spans, pairs := extracted.Sealed, extracted.Spans, extracted.Contradictions

	// The honesty gate: whoever extracted, a span that does not resolve to
	// the sealed input never lands, and the whole batch is refused with it.
	if err := Validate(sealed, spans); err != nil {
		return ExtractOutcome{}, temporal.NewNonRetryableApplicationError(
			err.Error(), "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", err)
	}
	// Contradiction pairs pass the same gate: each side must be an exact
	// slice of a real candidate turn, or the whole batch refuses.
	if err := ValidateContradictions(sealed, pairs); err != nil {
		return ExtractOutcome{}, temporal.NewNonRetryableApplicationError(
			err.Error(), "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", err)
	}

	version := "evidence-unknown"
	if len(spans) > 0 {
		version = spans[0].ExtractionVersion
	}
	if len(spans) == 0 && len(pairs) > 0 {
		version = pairs[0].ExtractionVersion
	}
	if err := a.store.Replace(ctx, ref, version, spans, pairs); err != nil {
		return ExtractOutcome{}, err
	}
	if err := a.store.RecordStage(ctx, ref, StageOutcome{
		Stage: StageEvidence, Status: "completed", Required: true,
		CostUnits: extracted.CostUnits,
	}); err != nil {
		return ExtractOutcome{}, err
	}

	// Turn text stays out of the workflow history: only the competency
	// list travels, which aggregation needs and ADR-0007's payload rule
	// permits.
	return ExtractOutcome{
		ExtractionVersion: version,
		Sealed:            SealedInput{SessionID: sealed.SessionID, Competencies: sealed.Competencies},
		CostUnits:         extracted.CostUnits,
		ModelVersion:      extracted.ModelVersion,
		Route:             extracted.Route,
		FallbackUsed:      extracted.FallbackUsed,
	}, nil
}

// Assess asks the cognitive stage to recommend against the pinned
// rubric's anchors, validates the recommendation, and stores it.
//
// Optional by construction. No assessor, no route, a route that did not
// answer, or a recommendation the law refuses all leave the same state:
// no stored assessment, and aggregation places the band itself. The stage
// outcome records which of those happened, because "nobody configured a
// model" and "the model was refused" are different facts.
func (a *Activities) Assess(ctx context.Context, input EvidenceInput) (string, error) {
	if a.assessor == nil {
		return "not_configured", nil
	}
	ref := SessionRef{
		SessionID: input.SessionID, Mode: input.Mode,
		CandidateID: input.CandidateID, TenantID: input.TenantID,
	}

	// The stage's budget, from the session's own pinned policy. An
	// optional stage that cannot afford to run is omitted and recorded,
	// never a failure and never a quietly thinner evaluation.
	affords, err := a.affordsAssessment(ctx, ref)
	if err != nil {
		return "", err
	}
	if !affords {
		if err := a.store.RecordStage(ctx, ref, StageOutcome{
			Stage: StageAssessment, Status: "omitted",
			Reason: ReasonBudgetExhausted, Required: false,
		}); err != nil {
			return "", err
		}
		return "omitted", nil
	}

	spans, err := a.store.List(ctx, ref)
	if err != nil {
		return "", err
	}
	attempt, err := a.assessor.Assess(ctx, ref, spans)
	if err != nil {
		var failure *ExtractFailure
		if errors.As(err, &failure) {
			// The assessor failing is the assessor's own business: the
			// record says so and the result is produced without it.
			_ = a.store.RecordStage(ctx, ref, StageOutcome{
				Stage: StageAssessment, Status: "failed", Reason: failure.Code,
				Retryable: failure.Retryable, Required: false,
			})
			if !failure.Retryable {
				return "failed", nil
			}
		}
		return "", err
	}

	if len(attempt.Document) == 0 {
		// No recommendation, which is not a failure: the deterministic
		// band stands and says it is the deterministic band.
		reason := attempt.FailureClass
		if reason == "" {
			reason = "NO_RECOMMENDATION"
		}
		if err := a.store.RecordStage(ctx, ref, StageOutcome{
			Stage: StageAssessment, Status: "omitted", Reason: reason,
			Required: false, CostUnits: attempt.CostUnits,
		}); err != nil {
			return "", err
		}
		return "no_recommendation", nil
	}

	pin, err := a.rubrics.PinnedRubric(ctx, ref)
	if err != nil {
		return "", err
	}
	rubric, err := ParseRubric(pin.Body)
	if err != nil {
		return "", temporal.NewNonRetryableApplicationError(
			err.Error(), "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", err)
	}
	assessment, err := DecodeAssessment(attempt.Document)
	if err == nil {
		err = ValidateAssessment(rubric, competenciesOf(spans, assessment), spans, assessment)
	}
	if err != nil {
		// A judgement outside the rubric is refused and NOT stored, and
		// the evaluation continues at the floor. Refusing the whole
		// evaluation would let a bad recommendation cost a candidate
		// their result, which is the opposite of what the law is for.
		if recordErr := a.store.RecordStage(ctx, ref, StageOutcome{
			Stage: StageAssessment, Status: "failed", Reason: "ASSESSMENT_INVALID",
			Retryable: false, Required: false, CostUnits: attempt.CostUnits,
		}); recordErr != nil {
			return "", recordErr
		}
		return "refused", nil
	}

	if err := a.store.StoreAssessment(ctx, ref, StoredAssessment{
		AssessorVersion: attempt.AssessorVersion, Document: attempt.Document,
		Route: attempt.Route, AttemptedRoute: attempt.AttemptedRoute,
		FallbackUsed: attempt.FallbackUsed, FailureClass: attempt.FailureClass,
		ModelVersion: attempt.ModelVersion, PromptVersion: attempt.PromptVersion,
		PolicyVersion: attempt.PolicyVersion, EvidenceDigest: EvidenceDigestOf(spans),
	}); err != nil {
		return "", err
	}
	if err := a.store.RecordStage(ctx, ref, StageOutcome{
		Stage: StageAssessment, Status: "completed", Required: false,
		CostUnits: attempt.CostUnits,
	}); err != nil {
		return "", err
	}
	return "assessed", nil
}

// affordsAssessment reads the pinned policy and what the stage has spent.
// A policy that does not name the stage cannot run it, which is how a
// session pinned to a 1.0 policy never assesses.
func (a *Activities) affordsAssessment(ctx context.Context, ref SessionRef) (bool, error) {
	pin, err := a.rubrics.PinnedPolicy(ctx, ref)
	if err != nil {
		return false, err
	}
	policy, err := ParsePolicy(pin.Body)
	if err != nil {
		return false, temporal.NewNonRetryableApplicationError(
			err.Error(), "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", err)
	}
	if _, _, known := policy.Stage(StageAssessment); !known {
		return false, nil
	}
	outcomes, err := a.store.StageOutcomes(ctx, ref)
	if err != nil {
		return false, err
	}
	return Affords(policy, outcomes, StageAssessment)
}

// competenciesOf names the competencies an assessment is judged over: the
// ones the evidence bears on plus any the assessment itself names, so a
// recommendation about a competency with no evidence is still checked
// rather than passing unexamined.
func competenciesOf(spans []StoredSpan, assessment Assessment) []Competency {
	seen := map[string]bool{}
	competencies := make([]Competency, 0)
	add := func(id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		competencies = append(competencies, Competency{ID: id, Name: id})
	}
	for _, span := range spans {
		add(span.CompetencyID)
	}
	for _, judged := range assessment.Competencies {
		add(judged.CompetencyID)
	}
	sort.Slice(competencies, func(i, j int) bool { return competencies[i].ID < competencies[j].ID })
	return competencies
}

// Aggregate runs aggregate-1 over the stored evidence against the PINNED
// rubric and persists the result with its notification, exactly once.
//
// Safe to re-run: the aggregation is a pure function, the rubric arrives
// by digest, and StoreResult converges on the session's unique result.
func (a *Activities) Aggregate(ctx context.Context, input EvidenceInput, extraction ExtractOutcome) error {
	extractionVersion, sealed := extraction.ExtractionVersion, extraction.Sealed
	ref := SessionRef{
		SessionID: input.SessionID, Mode: input.Mode,
		CandidateID: input.CandidateID, TenantID: input.TenantID,
	}

	pin, err := a.rubrics.PinnedRubric(ctx, ref)
	if err != nil {
		var failure *ExtractFailure
		if errors.As(err, &failure) && !failure.Retryable {
			return temporal.NewNonRetryableApplicationError(failure.Message, failure.Code, failure)
		}
		return err
	}
	rubric, err := ParseRubric(pin.Body)
	if err != nil {
		// A pinned rubric that does not parse is a publication bug the
		// validating state should have refused; surface, never guess.
		return temporal.NewNonRetryableApplicationError(
			err.Error(), "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", err)
	}

	spans, err := a.store.List(ctx, ref)
	if err != nil {
		return err
	}

	// The assessor's recommendation, if one was stored. Absent is the
	// ordinary case and means the floor places the band.
	var assessment *Assessment
	stored, err := a.store.AssessmentOf(ctx, ref)
	assessorVersion := ""
	assessmentModel := ""
	switch {
	case err == nil:
		decoded, decodeErr := stored.Assessment()
		if decodeErr != nil {
			// A stored document that no longer decodes is a bug in what
			// wrote it, not something to guess around.
			return temporal.NewNonRetryableApplicationError(
				decodeErr.Error(), "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", decodeErr)
		}
		assessment = &decoded
		assessorVersion = stored.AssessorVersion
		assessmentModel = stored.ModelVersion
	case errors.Is(err, ErrNoAssessment):
	default:
		return err
	}

	aggregation := Finalize(rubric, sealed.Competencies, spans, assessment, assessorVersion)

	// EVL-05's publication gate: recompute from a FRESH read of the store
	// and refuse on any difference. Deliberately not the same slice the
	// aggregation consumed, so a dangling reference or a store mutation
	// between the two is caught. With an assessment in play the gate
	// revalidates it against that fresh read too, so a band can only be
	// published when the stored evidence and the stored recommendation
	// still produce it together.
	reread, err := a.store.List(ctx, ref)
	if err != nil {
		return err
	}
	if assessment != nil {
		err = ValidateAssessedPublication(rubric, sealed.Competencies, reread, *assessment, assessorVersion, aggregation)
	} else {
		err = ValidatePublication(rubric, sealed.Competencies, reread, aggregation)
	}
	if err != nil {
		return temporal.NewNonRetryableApplicationError(
			err.Error(), "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", err)
	}

	warnings := []string{}
	if aggregation.CoveredCompetencies == 0 && aggregation.TotalCompetencies > 0 {
		warnings = append(warnings, "NO_COMPETENCY_EVIDENCED")
	}
	if extraction.FallbackUsed {
		// A fallback result is labelled as one everywhere it is read, so
		// nobody compares it with a preferred-route result by accident.
		warnings = append(warnings, "EXTRACTION_FALLBACK_USED")
	}
	if stored.FallbackUsed {
		warnings = append(warnings, "ASSESSMENT_FALLBACK_USED")
	}
	// The provenance the result records: which model read the transcript
	// or judged it, and which policy governed the spend. The assessment's
	// model wins where there is one, because it is what placed the band.
	provenance := Provenance{
		ModelVersion:  firstNonEmpty(assessmentModel, extraction.ModelVersion, "none"),
		PolicyVersion: policyVersionOf(a, ctx, ref),
	}
	if _, err := a.store.StoreResult(ctx, a.events, ref, pin, extractionVersion, aggregation, warnings, provenance); err != nil {
		return err
	}
	// Aggregation is pure Go and spends nothing; the record still stands
	// so the stage's standing is answerable rather than inferred from the
	// result's existence.
	return a.store.RecordStage(ctx, ref, StageOutcome{
		Stage: StageAggregation, Status: "completed", Required: true,
	})
}

// PublishFailed records the stage's failure as the catalogue's event, so
// the session's owner context can move the state machine without this one
// importing it.
func (a *Activities) PublishFailed(ctx context.Context, input EvidenceInput, code string) error {
	payload := []byte(fmt.Sprintf(
		`{"evaluation_id":%q,"session_id":%q,"failure":%q,"retryable":false}`,
		id.New().String(), input.SessionID, code))

	tx, err := a.store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("evaluation: beginning failure publish: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := a.events.Publish(ctx, tx, outbox.Event{
		Type:          "evaluation.failed.v1",
		SchemaVersion: "1.0",
		TenantID:      input.TenantID,
		Producer:      "evaluation",
		Actor:         outbox.Actor{Type: "service", ID: input.CandidateID},
		Purpose:       input.Mode,
		Payload:       payload,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// EvidenceWorkflow drives one sealed session through evidence extraction.
func EvidenceWorkflow(ctx workflow.Context, input EvidenceInput) error {
	options := workflow.ActivityOptions{
		StartToCloseTimeout: 90 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    2 * time.Second,
			BackoffCoefficient: 2,
			MaximumInterval:    30 * time.Second,
			MaximumAttempts:    5,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, options)

	var activities *Activities
	var extracted ExtractOutcome
	err := workflow.ExecuteActivity(ctx, activities.ExtractAndStore, input).Get(ctx, &extracted)
	if err == nil {
		// The cognitive stage, between grounding and aggregation. Its
		// failure is never this workflow's: it answers a status, and a
		// status the aggregation reads as "no recommendation".
		var assessed string
		if assessErr := workflow.ExecuteActivity(ctx, activities.Assess, input).Get(ctx, &assessed); assessErr != nil {
			workflow.GetLogger(ctx).Warn("the assessment stage did not complete; the floor stands",
				"error", assessErr)
		}
		err = workflow.ExecuteActivity(ctx, activities.Aggregate, input, extracted).Get(ctx, nil)
	}
	if err == nil {
		return nil
	}

	code := "EVIDENCE_EXTRACTION_FAILED"
	var applicationErr *temporal.ApplicationError
	if errors.As(err, &applicationErr) && applicationErr.Type() != "" {
		code = applicationErr.Type()
	}
	if publishErr := workflow.ExecuteActivity(ctx, activities.PublishFailed, input, code).Get(ctx, nil); publishErr != nil {
		return publishErr
	}
	return err
}

// Provenance is what judged a session, recorded on its result.
type Provenance struct {
	ModelVersion  string
	PolicyVersion string
}

// firstNonEmpty answers the first value that says something.
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// policyVersionOf answers the pinned policy's version for the record, or
// the honest literal none when the bundle pins none.
func policyVersionOf(a *Activities, ctx context.Context, ref SessionRef) string {
	pin, err := a.rubrics.PinnedPolicy(ctx, ref)
	if err != nil || pin.Version == "" {
		return "none"
	}
	return pin.Version
}
