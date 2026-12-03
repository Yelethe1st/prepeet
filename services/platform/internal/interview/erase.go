package interview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/interview/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// A candidate deleting one of their own practice sessions (DEC-37).
//
// The rows go through interview.erase_practice_session (migration 0087),
// the one function allowed past the append-only guards, inside this
// transaction. The same transaction publishes the event that has the
// worker remove the session's recording files, so a file deletion that
// fails is retried by the outbox rather than lost after the rows are gone.

// ErrEraseBusy refuses a session something is still working on: running,
// being sealed, evaluated or composed. Deleting it now would be written
// into by whatever is working on it. It also covers a deletion that could
// not get its locks promptly, which is the same advice: try again shortly.
var ErrEraseBusy = errors.New("interview: SESSION_BUSY: the session is still being worked on; try again shortly")

// Erased is what one deletion removed.
type Erased struct {
	// SessionIDs is the session and every retake deleted with it.
	SessionIDs []string
	// Removed counts the rows that left each area, for the person and for
	// the record.
	Removed map[string]int64
}

// ErasePractice deletes one of the candidate's own practice sessions, the
// retakes made from it, and everything derived from them.
func (s *Store) ErasePractice(ctx context.Context, candidateID, sessionID string, actor Actor) (Erased, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Erased{}, fmt.Errorf("interview: beginning the deletion: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, candidateID); err != nil {
		return Erased{}, err
	}

	rows, err := db.New(tx).ErasePracticeSession(ctx, sessionID)
	if err != nil {
		return Erased{}, eraseError(err)
	}
	erased := Erased{Removed: make(map[string]int64, len(rows))}
	for _, row := range rows {
		erased.Removed[row.Area] = row.Removed
		erased.SessionIDs = row.SessionIds
	}

	payload, err := json.Marshal(map[string]any{
		"candidate_id": candidateID, "session_ids": erased.SessionIDs,
	})
	if err != nil {
		return Erased{}, fmt.Errorf("interview: encoding the erased event: %w", err)
	}
	if _, err := s.events.Publish(ctx, tx, outbox.Event{
		Type:          "interview.practice_session_erased.v1",
		SchemaVersion: "1.0",
		Producer:      "interview",
		Actor:         outbox.Actor{Type: actor.Type, ID: actor.ID},
		Purpose:       "practice",
		Payload:       payload,
	}); err != nil {
		return Erased{}, err
	}
	// Identifiers only: the record that a session existed and was deleted
	// by its candidate, never what was in it.
	for _, erasedID := range erased.SessionIDs {
		if err := s.audit(ctx, tx, Session{ID: erasedID, Mode: "practice", CandidateID: candidateID},
			actor, "interview.session_erased", "allowed"); err != nil {
			return Erased{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Erased{}, fmt.Errorf("interview: committing the deletion: %w", err)
	}
	return erased, nil
}

// eraseError names the function's refusals by their SQLSTATE.
func eraseError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "P0002": // no_data_found: not this candidate's practice session
			return ErrNotFound
		case "55006", "55P03": // object_in_use, lock_not_available
			return ErrEraseBusy
		}
	}
	return fmt.Errorf("interview: deleting the session: %w", err)
}
