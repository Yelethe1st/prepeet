package candidate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/candidate/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The engine comparison's participants and arms (ICT-21, DEC-41).
//
// The comparison runs the composed voice loop and a native speech-to-speech
// engine on the same people. Only somebody who consented in writing takes
// part, enrolled by a named operator; each of their practice sessions is put
// on one arm the first time the agent reads its brief, alternating from the
// arm they were enrolled with; and every session put on either arm is kept
// out of progression, because one arm is an interview nothing governed and
// the other is measured against it. The record is append-only and outlives
// the sessions it governed, as consent records do.

// The two arms. Composed is also what every session outside the study runs.
const (
	ArmComposed = "composed"
	ArmNative   = "native"
)

const (
	studyEnrolled  = "enrolled"
	studyWithdrawn = "withdrawn"
)

// ErrStudyArmUnknown is an enrolment naming an arm the comparison does not have.
var ErrStudyArmUnknown = errors.New("candidate: STUDY_ARM_UNKNOWN: the first arm must be composed or native")

// ErrStudyConsentMissing is an enrolment with no reference to the written
// consent behind it. DEC-41 admits nobody on an operator's word alone.
var ErrStudyConsentMissing = errors.New("candidate: STUDY_CONSENT_MISSING: an enrolment needs a reference to the written consent")

// ErrNotInEngineStudy is a withdrawal for somebody with no standing enrolment.
var ErrNotInEngineStudy = errors.New("candidate: NOT_IN_ENGINE_STUDY: there is no enrolment standing to withdraw")

// StudyEnrolment is a person's standing in the comparison.
type StudyEnrolment struct {
	// Enrolled is whether their next practice session is put on an arm.
	Enrolled bool
	// FirstArm, ConsentReference and OperatorID are those of the latest
	// enrolment; empty for somebody never enrolled.
	FirstArm         string
	ConsentReference string
	OperatorID       string
	EnrolledAt       *time.Time
	WithdrawnAt      *time.Time
}

// NextStudyArm answers the arm a participant's next study session runs on,
// given the arm they were enrolled with and how many sessions already have
// one. Alternating from a chosen first arm is what lets an operator balance
// the order across participants, so order effects fall on both arms alike.
//
// A first arm that is neither is composed for every session, not alternated:
// an unrecognised value never sends somebody's voice to a vendor.
func NextStudyArm(firstArm string, assigned int) string {
	other := map[string]string{ArmNative: ArmComposed, ArmComposed: ArmNative}
	if _, known := other[firstArm]; !known {
		return ArmComposed
	}
	if assigned%2 == 0 {
		return firstArm
	}
	return other[firstArm]
}

// EnrolInEngineStudy records a person's written consent to take part,
// recorded by the operator who took it.
func (s *Store) EnrolInEngineStudy(ctx context.Context, userID, firstArm, consentReference, operatorID string) error {
	if firstArm != ArmComposed && firstArm != ArmNative {
		return ErrStudyArmUnknown
	}
	if strings.TrimSpace(consentReference) == "" {
		return ErrStudyConsentMissing
	}
	return s.studyDecision(ctx, userID, studyEnrolled, firstArm, consentReference, operatorID)
}

// WithdrawFromEngineStudy records the person asking to stop. From that moment
// their sessions run composed and count as ordinary practice; sessions
// already in the study stay out of progression.
func (s *Store) WithdrawFromEngineStudy(ctx context.Context, userID, reason, operatorID string) error {
	standing, err := s.EngineStudyEnrolment(ctx, userID)
	if err != nil {
		return err
	}
	if !standing.Enrolled {
		return ErrNotInEngineStudy
	}
	return s.studyDecision(ctx, userID, studyWithdrawn, "", reason, operatorID)
}

// EngineStudyEnrolment folds the person's decisions, oldest first, into
// their standing.
func (s *Store) EngineStudyEnrolment(ctx context.Context, userID string) (StudyEnrolment, error) {
	var standing StudyEnrolment
	err := s.asOwner(ctx, userID, "reading the study enrolment", func(q *db.Queries) error {
		var err error
		standing, err = studyStanding(ctx, q, userID)
		return err
	})
	return standing, err
}

// AssignStudyArm answers the arm a practice session runs on, assigning it on
// the first call and answering the same arm on every later one. inStudy is
// false, and the arm composed, for somebody not enrolled when the session's
// arm was first asked for; nothing is recorded for them.
//
// Only for practice sessions that are not retakes: the caller decides that,
// because the session's mode is the interview context's, not this one's.
func (s *Store) AssignStudyArm(ctx context.Context, userID, sessionID string) (arm string, inStudy bool, err error) {
	arm = ArmComposed
	err = s.asOwner(ctx, userID, "assigning a study arm", func(q *db.Queries) error {
		if err := q.LockStudyParticipant(ctx, userID); err != nil {
			return err
		}
		existing, err := q.StudyArmOf(ctx, db.StudyArmOfParams{UserID: userID, SessionID: sessionID})
		if err == nil {
			arm, inStudy = existing, true
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		standing, err := studyStanding(ctx, q, userID)
		if err != nil || !standing.Enrolled {
			return err
		}
		assigned, err := q.CountStudyArms(ctx, userID)
		if err != nil {
			return err
		}
		next := NextStudyArm(standing.FirstArm, int(assigned))
		if err := q.InsertStudyArm(ctx, db.InsertStudyArmParams{
			SessionID: sessionID, UserID: userID, Arm: next,
		}); err != nil {
			return err
		}
		arm, inStudy = next, true
		return nil
	})
	if err != nil {
		return ArmComposed, false, err
	}
	return arm, inStudy, nil
}

// InEngineStudy answers whether a session was put on either arm, which is
// what keeps it out of progression.
func (s *Store) InEngineStudy(ctx context.Context, userID, sessionID string) (bool, error) {
	var in bool
	err := s.asOwner(ctx, userID, "reading a study arm", func(q *db.Queries) error {
		_, err := q.StudyArmOf(ctx, db.StudyArmOfParams{UserID: userID, SessionID: sessionID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		in = err == nil
		return err
	})
	return in, err
}

func (s *Store) studyDecision(ctx context.Context, userID, decision, firstArm, reference, operatorID string) error {
	return s.asOwner(ctx, userID, "recording a study decision", func(q *db.Queries) error {
		return q.InsertStudyDecision(ctx, db.InsertStudyDecisionParams{
			ID: id.New().String(), UserID: userID, Decision: decision,
			FirstArm:  pgtype.Text{String: firstArm, Valid: firstArm != ""},
			Reference: strings.TrimSpace(reference), OperatorID: operatorID,
		})
	})
}

// asOwner runs one transaction scoped to the person, as every candidate-owned
// read and write is, and commits it.
func (s *Store) asOwner(ctx context.Context, userID, doing string, work func(*db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("candidate: beginning %s: %w", doing, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return err
	}
	if err := work(db.New(tx)); err != nil {
		return fmt.Errorf("candidate: %s: %w", doing, err)
	}
	return tx.Commit(ctx)
}

func studyStanding(ctx context.Context, q *db.Queries, userID string) (StudyEnrolment, error) {
	rows, err := q.StudyDecisions(ctx, userID)
	if err != nil {
		return StudyEnrolment{}, err
	}
	var standing StudyEnrolment
	for _, row := range rows {
		at := row.RecordedAt
		if row.Decision == studyEnrolled {
			standing = StudyEnrolment{
				Enrolled: true, FirstArm: row.FirstArm, ConsentReference: row.Reference,
				OperatorID: row.OperatorID, EnrolledAt: &at,
			}
			continue
		}
		standing.Enrolled = false
		standing.WithdrawnAt = &at
	}
	return standing, nil
}
