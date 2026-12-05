package evaluation

// Storing the assessor's recommendation: the middle record between the
// evidence and the result.
//
// Kept apart from both so publication can recompute the whole law from
// stored inputs rather than compare a stored number with itself, and so
// an appeal can read what was recommended before the law lowered it.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/evaluation/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ErrNoAssessment says the session has no stored recommendation, which is
// the ordinary case for a deployment with no route configured.
var ErrNoAssessment = errors.New("evaluation: no assessment for this session")

// StoredAssessment is one recommendation as it arrived, with what
// produced it.
type StoredAssessment struct {
	ID              string
	AssessorVersion string
	Document        json.RawMessage
	Route           string
	AttemptedRoute  string
	FallbackUsed    bool
	FailureClass    string
	ModelVersion    string
	PromptVersion   string
	PolicyVersion   string
	EvidenceDigest  string
	CreatedAt       time.Time
}

// Assessment decodes the stored document into the typed recommendation.
func (s StoredAssessment) Assessment() (Assessment, error) {
	return DecodeAssessment(s.Document)
}

// EvidenceDigestOf is the digest of the evidence set an assessment read,
// over the identifiers and kinds rather than the quotes: the question it
// answers is "was this recommendation made about this evidence", and the
// quotes are already immutable under those identifiers.
func EvidenceDigestOf(spans []StoredSpan) string {
	hash := sha256.New()
	for _, span := range spans {
		// Discarded on purpose: a hash.Hash never returns an error from Write
		// (documented on the hash package's Hash interface).
		_, _ = fmt.Fprintf(hash, "%s\x00%s\x00%s\x00", span.ID, span.CompetencyID, span.Kind)
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}

// StoreAssessment replaces this session's recommendation for one assessor
// version. A retried stage converges on identical rows.
func (s *Store) StoreAssessment(ctx context.Context, ref SessionRef, assessment StoredAssessment) error {
	if assessment.AssessorVersion == "" {
		return fmt.Errorf("evaluation: an assessment with no assessor version cannot be attributed")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("evaluation: beginning the assessment write: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, ref); err != nil {
		return err
	}
	q := db.New(tx)
	if err := q.DeleteAssessment(ctx, db.DeleteAssessmentParams{
		SessionID: ref.SessionID, AssessorVersion: assessment.AssessorVersion,
	}); err != nil {
		return fmt.Errorf("evaluation: clearing the assessment: %w", err)
	}
	if err := q.InsertAssessment(ctx, db.InsertAssessmentParams{
		ID: id.New().String(), SessionID: ref.SessionID, Mode: ref.Mode,
		CandidateID: ref.CandidateID, TenantID: ref.TenantID,
		AssessorVersion: assessment.AssessorVersion, Document: assessment.Document,
		Route: assessment.Route, AttemptedRoute: assessment.AttemptedRoute,
		FallbackUsed: assessment.FallbackUsed, FailureClass: assessment.FailureClass,
		ModelVersion: assessment.ModelVersion, PromptVersion: assessment.PromptVersion,
		PolicyVersion: assessment.PolicyVersion, EvidenceDigest: assessment.EvidenceDigest,
	}); err != nil {
		return fmt.Errorf("evaluation: storing the assessment: %w", err)
	}
	return tx.Commit(ctx)
}

// AssessmentOf reads a session's standing recommendation back.
func (s *Store) AssessmentOf(ctx context.Context, ref SessionRef) (StoredAssessment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return StoredAssessment{}, fmt.Errorf("evaluation: beginning the assessment read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, ref); err != nil {
		return StoredAssessment{}, err
	}
	row, err := db.New(tx).GetAssessment(ctx, ref.SessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return StoredAssessment{}, ErrNoAssessment
	}
	if err != nil {
		return StoredAssessment{}, fmt.Errorf("evaluation: reading the assessment: %w", err)
	}
	return StoredAssessment{
		ID: row.ID, AssessorVersion: row.AssessorVersion,
		Document: json.RawMessage(row.Document), Route: row.Route,
		AttemptedRoute: row.AttemptedRoute, FallbackUsed: row.FallbackUsed,
		FailureClass: row.FailureClass, ModelVersion: row.ModelVersion,
		PromptVersion: row.PromptVersion, PolicyVersion: row.PolicyVersion,
		EvidenceDigest: row.EvidenceDigest, CreatedAt: row.CreatedAt,
	}, nil
}
