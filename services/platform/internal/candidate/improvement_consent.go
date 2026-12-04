package candidate

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/candidate/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The optional consent to use a practice session to improve Prepeet (SEC-04).
//
// Asked on the prepare screen, off unless switched on and never bundled with
// the recording consent. Each decision is a row, given or withdrawn, and the
// latest is a session's standing: use is permitted only while it is given.
// The record is append-only and is kept after the session itself is erased,
// because what somebody agreed to is evidence that outlives the data.

// ErrImprovementConsentMissing is a withdrawal with nothing standing to
// withdraw: never given, already withdrawn, or somebody else's.
var ErrImprovementConsentMissing = errors.New("candidate: IMPROVEMENT_CONSENT_MISSING: there is no consent standing for that session to withdraw")

// ImprovementConsent is one session's standing.
type ImprovementConsent struct {
	SessionID string `json:"session_id"`
	// Permitted is whether the session may be used to improve Prepeet now.
	Permitted bool `json:"permitted"`
	// ConsentVersion is the consent text version the choice was made beside.
	ConsentVersion string `json:"consent_version"`
	// GivenAt is when it was last given; WithdrawnAt when it was last
	// withdrawn, if it has been since.
	GivenAt     *time.Time `json:"given_at,omitempty"`
	WithdrawnAt *time.Time `json:"withdrawn_at,omitempty"`
}

const (
	decisionGiven     = "given"
	decisionWithdrawn = "withdrawn"
)

// GiveImprovementConsent records a yes for one of the owner's sessions.
func (s *Store) GiveImprovementConsent(ctx context.Context, userID, sessionID, consentVersion string) error {
	return s.decide(ctx, userID, sessionID, decisionGiven, consentVersion)
}

// WithdrawImprovementConsent records the owner changing their mind and
// answers the session's standing afterwards. From the moment it returns,
// ImprovementPermitted answers no for the session.
func (s *Store) WithdrawImprovementConsent(ctx context.Context, userID, sessionID string) (ImprovementConsent, error) {
	standing, err := s.improvementStanding(ctx, userID, &sessionID)
	if err != nil {
		return ImprovementConsent{}, err
	}
	current, found := standing[sessionID]
	if !found || !current.Permitted {
		return ImprovementConsent{}, ErrImprovementConsentMissing
	}
	if err := s.decide(ctx, userID, sessionID, decisionWithdrawn, current.ConsentVersion); err != nil {
		return ImprovementConsent{}, err
	}
	after, err := s.improvementStanding(ctx, userID, &sessionID)
	if err != nil {
		return ImprovementConsent{}, err
	}
	return after[sessionID], nil
}

// ImprovementPermitted is the one read any use of a session for improvement
// must make first. Nothing uses sessions for improvement yet; when something
// does, this is the gate, and a withdrawal closes it at once because it reads
// the latest decision rather than a copy taken earlier.
func (s *Store) ImprovementPermitted(ctx context.Context, userID, sessionID string) (bool, error) {
	standing, err := s.improvementStanding(ctx, userID, &sessionID)
	if err != nil {
		return false, err
	}
	return standing[sessionID].Permitted, nil
}

// ImprovementConsents answers the standing of every session the owner ever
// gave this consent for, most recently decided first.
func (s *Store) ImprovementConsents(ctx context.Context, userID string) ([]ImprovementConsent, error) {
	standing, err := s.improvementStanding(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	consents := make([]ImprovementConsent, 0, len(standing))
	for _, consent := range standing {
		consents = append(consents, consent)
	}
	latest := func(c ImprovementConsent) time.Time {
		if c.WithdrawnAt != nil && c.WithdrawnAt.After(*c.GivenAt) {
			return *c.WithdrawnAt
		}
		return *c.GivenAt
	}
	for i := 1; i < len(consents); i++ {
		for j := i; j > 0 && latest(consents[j]).After(latest(consents[j-1])); j-- {
			consents[j], consents[j-1] = consents[j-1], consents[j]
		}
	}
	return consents, nil
}

func (s *Store) decide(ctx context.Context, userID, sessionID, decision, consentVersion string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("candidate: beginning a consent decision: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return err
	}
	if err := db.New(tx).InsertImprovementDecision(ctx, db.InsertImprovementDecisionParams{
		ID: id.New().String(), UserID: userID, SessionID: sessionID,
		Decision: decision, ConsentVersion: consentVersion,
	}); err != nil {
		return fmt.Errorf("candidate: recording a consent decision: %w", err)
	}
	return tx.Commit(ctx)
}

// improvementStanding folds the owner's decisions, oldest first, into each
// session's standing. A session whose first decision is a withdrawal cannot
// exist, because only a standing consent can be withdrawn.
func (s *Store) improvementStanding(ctx context.Context, userID string, sessionID *string) (map[string]ImprovementConsent, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("candidate: beginning the consent read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).ImprovementDecisions(ctx, db.ImprovementDecisionsParams{
		UserID: userID, SessionID: sessionID,
	})
	if err != nil {
		return nil, fmt.Errorf("candidate: reading consent decisions: %w", err)
	}
	standing := map[string]ImprovementConsent{}
	for _, row := range rows {
		at := row.RecordedAt
		consent := standing[row.SessionID]
		consent.SessionID = row.SessionID
		consent.ConsentVersion = row.ConsentVersion
		if row.Decision == decisionGiven {
			consent.Permitted = true
			consent.GivenAt = &at
			consent.WithdrawnAt = nil
		} else {
			consent.Permitted = false
			consent.WithdrawnAt = &at
		}
		standing[row.SessionID] = consent
	}
	return standing, nil
}

// RecordingConsent is what one practice session was consented to keep
// (SEC-04): written when the session was created and kept after it is
// erased, as the evidence of what the person agreed to.
type RecordingConsent struct {
	SessionID           string    `json:"session_id"`
	RecordingPreference string    `json:"recording_preference"`
	ConsentVersion      string    `json:"consent_version"`
	GivenAt             time.Time `json:"given_at"`
}

// RecordingConsents answers the owner's recording consents, newest first.
func (s *Store) RecordingConsents(ctx context.Context, userID string) ([]RecordingConsent, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("candidate: beginning the recording consent read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).ListRecordingConsents(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("candidate: reading recording consents: %w", err)
	}
	consents := make([]RecordingConsent, 0, len(rows))
	for _, row := range rows {
		consents = append(consents, RecordingConsent{
			SessionID: row.SessionID, RecordingPreference: row.RecordingPreference,
			ConsentVersion: row.ConsentVersion, GivenAt: row.GivenAt,
		})
	}
	return consents, nil
}
