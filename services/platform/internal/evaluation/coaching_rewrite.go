package evaluation

// A model's answer rewrites, held to the floor's gate (PRC-02).
//
// coaching-2 can only stack a candidate's unverified claims and append two
// fixed questions. rewrite-model-1, in the intelligence plane, chooses which
// of the candidate's sentences belong in a stronger answer, orders them, and
// writes the questions that stand where something is missing. It writes in the
// floor's vocabulary and nothing else, quotes and bracketed questions, which is
// what lets the same gate hold it: ValidateCoaching was written so that it
// would outlive the floor, and this is where it does.
//
// The merge is per answer. An answer whose model rewrite passes the gate takes
// it; one that does not keeps the floor's, and only that answer does. The
// statements, strengths and gaps, are always the floor's: they say what the
// evidence was read as, which the model was not asked about.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/evaluation/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// RewriteSchemaVersion is the document shape this code reads.
const RewriteSchemaVersion = "coaching-rewrite-1"

// RewrittenAnswer is one answer as the model arranged it.
type RewrittenAnswer struct {
	Sequence int           `json:"sequence"`
	Rewrite  []RewritePart `json:"rewrite"`
}

// ErrRewriteUnreadable refuses a stored document this code cannot read as a
// rewrite, so it is never half-read into something it did not say.
var ErrRewriteUnreadable = errors.New("evaluation: the stored rewrite is not a document this code reads")

// DecodeRewrite reads a stored rewrite document. Empty, or {}, is an attempt
// that produced no rewrite, which is no answers rather than an error.
func DecodeRewrite(document []byte) ([]RewrittenAnswer, error) {
	if len(document) == 0 {
		return nil, nil
	}
	var decoded struct {
		SchemaVersion string            `json:"schema_version"`
		Answers       []RewrittenAnswer `json:"answers"`
	}
	if err := json.Unmarshal(document, &decoded); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRewriteUnreadable, err)
	}
	if decoded.SchemaVersion == "" && len(decoded.Answers) == 0 {
		return nil, nil
	}
	if decoded.SchemaVersion != RewriteSchemaVersion {
		return nil, fmt.Errorf("%w: schema %q", ErrRewriteUnreadable, decoded.SchemaVersion)
	}
	return decoded.Answers, nil
}

// ApplyRewrite answers the review with every model rewrite that passes the
// gate in place of the floor's, answer by answer.
//
// Pure, and run on every read rather than once at storage, so the gate that
// decides is always the gate as it stands today: a rule tightened after a
// rewrite was stored applies to it the next time anybody looks.
func ApplyRewrite(input SealedInput, review Review, rewritten []RewrittenAnswer) Review {
	bySequence := make(map[int]RewrittenAnswer, len(rewritten))
	for _, answer := range rewritten {
		bySequence[answer.Sequence] = answer
	}
	merged := review
	merged.Answers = make([]AnswerCoaching, len(review.Answers))
	for index, answer := range review.Answers {
		merged.Answers[index] = answer
		candidate, offered := bySequence[answer.Sequence]
		if !offered {
			continue
		}
		trial := answer
		trial.Rewrite = candidate.Rewrite
		if trial.Rewrite == nil {
			trial.Rewrite = []RewritePart{}
		}
		trial.RewriteSource = RewriteByModel
		if ValidateCoaching(input, Review{Answers: []AnswerCoaching{trial}}) != nil {
			continue
		}
		merged.Answers[index] = trial
	}
	return merged
}

// Rewriter is what the coaching stage asks of the intelligence plane: a
// rewrite of the session's evidenced answers, with what produced it.
type Rewriter interface {
	Rewrite(ctx context.Context, ref SessionRef, spans []StoredSpan) (RewriteAttempt, error)
}

// RewriteAttempt is what the plane answered. An empty Document is an attempt
// that produced no rewrite, with FailureClass saying why.
type RewriteAttempt struct {
	Document        json.RawMessage
	RewriterVersion string
	Route           string
	AttemptedRoute  string
	FallbackUsed    bool
	FailureClass    string
	ModelVersion    string
	PromptVersion   string
	PolicyVersion   string
	InputDigest     string
	// CostUnits is what the capability reported spending, recorded against
	// the stage's budget.
	CostUnits int
}

// CoachingRewrite is one stored attempt.
type CoachingRewrite struct {
	ID              string
	SessionID       string
	Document        json.RawMessage
	RewriterVersion string
	Route           string
	AttemptedRoute  string
	FallbackUsed    bool
	FailureClass    string
	ModelVersion    string
	PromptVersion   string
	PolicyVersion   string
	InputDigest     string
	CreatedAt       time.Time
}

// ErrCoachingRefused says the rewrite must not run for this session. Not
// retryable: a screening session is still one on the next attempt.
var ErrCoachingRefused = errors.New("evaluation: coaching rewrite refused")

// ErrNoCoachingRewrite says no rewrite was attempted for the session.
var ErrNoCoachingRewrite = errors.New("evaluation: no coaching rewrite for this session")

// StoreCoachingRewrite persists one attempt, exactly once per session; a
// duplicate run reads the existing row back rather than asking for, and
// keeping, a second and different answer.
func (s *Store) StoreCoachingRewrite(ctx context.Context, ref SessionRef, attempt RewriteAttempt) (CoachingRewrite, error) {
	document := attempt.Document
	if len(document) == 0 {
		document = json.RawMessage(`{}`)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CoachingRewrite{}, fmt.Errorf("evaluation: beginning the rewrite: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, ref); err != nil {
		return CoachingRewrite{}, err
	}
	err = db.New(tx).InsertCoachingRewrite(ctx, db.InsertCoachingRewriteParams{
		ID: id.New().String(), SessionID: ref.SessionID, Mode: ref.Mode,
		CandidateID: ref.CandidateID, TenantID: ref.TenantID, Document: document,
		RewriterVersion: attempt.RewriterVersion, Route: attempt.Route,
		AttemptedRoute: attempt.AttemptedRoute, FallbackUsed: attempt.FallbackUsed,
		FailureClass: attempt.FailureClass, ModelVersion: attempt.ModelVersion,
		PromptVersion: attempt.PromptVersion, PolicyVersion: attempt.PolicyVersion,
		InputDigest: attempt.InputDigest,
	})
	if err != nil {
		if isUnique(err) {
			return s.CoachingRewriteOf(ctx, ref)
		}
		return CoachingRewrite{}, fmt.Errorf("evaluation: storing the rewrite: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return CoachingRewrite{}, err
	}
	return s.CoachingRewriteOf(ctx, ref)
}

// CoachingRewriteOf reads a session's stored attempt back.
func (s *Store) CoachingRewriteOf(ctx context.Context, ref SessionRef) (CoachingRewrite, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CoachingRewrite{}, fmt.Errorf("evaluation: beginning read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, ref); err != nil {
		return CoachingRewrite{}, err
	}
	row, err := db.New(tx).GetCoachingRewrite(ctx, ref.SessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CoachingRewrite{}, ErrNoCoachingRewrite
	}
	if err != nil {
		return CoachingRewrite{}, err
	}
	return CoachingRewrite{
		ID: row.ID, SessionID: row.SessionID, Document: json.RawMessage(row.Document),
		RewriterVersion: row.RewriterVersion, Route: row.Route, AttemptedRoute: row.AttemptedRoute,
		FallbackUsed: row.FallbackUsed, FailureClass: row.FailureClass,
		ModelVersion: row.ModelVersion, PromptVersion: row.PromptVersion,
		PolicyVersion: row.PolicyVersion, InputDigest: row.InputDigest, CreatedAt: row.CreatedAt,
	}, nil
}

// CoachingActivities is the coaching workflow's side of the world.
type CoachingActivities struct {
	store    *Store
	rewriter Rewriter
	// policies answers the policy this session pinned, which says whether
	// coaching is routed at all and what it may spend. Optional for the
	// harness; cmd always sets it.
	policies RubricSource
}

// NewCoachingActivities wires the store and the rewriter.
func NewCoachingActivities(store *Store, rewriter Rewriter) *CoachingActivities {
	return &CoachingActivities{store: store, rewriter: rewriter}
}

// WithPolicy adds the pinned policy the stage runs under.
func (a *CoachingActivities) WithPolicy(policies RubricSource) *CoachingActivities {
	a.policies = policies
	return a
}

// RewriteAndStore asks for a rewrite and keeps the answer.
//
// The order of the refusals is the order of what each one saves. Screening
// is refused before anything is read. A policy that routes no coaching, which
// is every policy published today, returns before anything is asked or
// recorded, so those sessions are exactly what they were. A stage the session
// cannot afford is omitted and says so. And a session with no evidence has
// nothing for a rewrite to be built from.
func (a *CoachingActivities) RewriteAndStore(ctx context.Context, input EvidenceInput) (string, error) {
	if input.Mode != "practice" {
		return "", temporal.NewNonRetryableApplicationError(
			fmt.Sprintf("coaching is practice only, not %q", input.Mode), "COACHING_REFUSED",
			fmt.Errorf("%w: %s", ErrCoachingRefused, input.Mode))
	}
	ref := SessionRef{
		SessionID: input.SessionID, Mode: input.Mode,
		CandidateID: input.CandidateID, TenantID: input.TenantID,
	}
	if a.policies != nil {
		pin, err := a.policies.PinnedPolicy(ctx, ref)
		if err != nil {
			return "", err
		}
		policy, err := ParsePolicy(pin.Body)
		if err != nil {
			return "", temporal.NewNonRetryableApplicationError(
				err.Error(), "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", err)
		}
		if _, routed := policy.Route(StageCoaching); !routed {
			return "unrouted", nil
		}
		outcomes, err := a.store.StageOutcomes(ctx, ref)
		if err != nil {
			return "", err
		}
		affords, err := Affords(policy, outcomes, StageCoaching)
		if err != nil {
			return "", err
		}
		if !affords {
			if err := a.store.RecordStage(ctx, ref, StageOutcome{
				Stage: StageCoaching, Status: "omitted",
				Reason: ReasonBudgetExhausted, Required: false,
			}); err != nil {
				return "", err
			}
			return "omitted", nil
		}
	}

	spans, err := a.store.List(ctx, ref)
	if err != nil {
		return "", err
	}
	if len(spans) == 0 {
		return "no_evidence", nil
	}

	attempt, err := a.rewriter.Rewrite(ctx, ref, spans)
	if err != nil {
		var failure *ExtractFailure
		if errors.As(err, &failure) {
			// The rewrite failing is the rewrite's own business: the record
			// says so, the floor's coaching stands, and the evaluation is
			// untouched.
			_ = a.store.RecordStage(ctx, ref, StageOutcome{
				Stage: StageCoaching, Status: "failed", Reason: failure.Code,
				Retryable: failure.Retryable, Required: false,
			})
			if !failure.Retryable {
				return "", temporal.NewNonRetryableApplicationError(failure.Message, failure.Code, failure)
			}
		}
		return "", err
	}
	stored, err := a.store.StoreCoachingRewrite(ctx, ref, attempt)
	if err != nil {
		return "", err
	}
	if err := a.store.RecordStage(ctx, ref, StageOutcome{
		Stage: StageCoaching, Status: "completed", Required: false,
		CostUnits: attempt.CostUnits,
	}); err != nil {
		return "", err
	}
	if answers, _ := DecodeRewrite(stored.Document); len(answers) > 0 {
		return "rewritten", nil
	}
	return "floor", nil
}

// CoachingWorkflow asks for one session's rewrite. Its own workflow id and its
// own failure: nothing here can block, fail or alter the evaluation, and the
// candidate's coaching is the floor's until it succeeds.
func CoachingWorkflow(ctx workflow.Context, input EvidenceInput) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 120 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    2 * time.Second,
			BackoffCoefficient: 2,
			MaximumInterval:    30 * time.Second,
			MaximumAttempts:    5,
		},
	})
	var activities *CoachingActivities
	var status string
	return workflow.ExecuteActivity(ctx, activities.RewriteAndStore, input).Get(ctx, &status)
}
