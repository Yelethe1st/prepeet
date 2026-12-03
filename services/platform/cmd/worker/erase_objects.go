package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// sessionObjects is what removing a deleted session's files needs of the
// object store.
type sessionObjects = objectstore.PrefixStore

// eraseSessionObjects removes the files of practice sessions a candidate
// deleted (DEC-37): the recordings and the sealed evaluation input, which
// all live under the session's own prefix.
//
// The rows went in the transaction that published this event; the files
// go here, where the outbox retries until they have. Done means listed
// empty afterwards, not deleted without error: a delete that reports
// success and leaves the object is exactly what reconciliation exists to
// catch, and acknowledging it would leave a recording of an interview the
// candidate was told was gone.
func eraseSessionObjects(store sessionObjects) outbox.HandlerFunc {
	return func(ctx context.Context, event outbox.Pending) error {
		var payload struct {
			CandidateID string   `json:"candidate_id"`
			SessionIDs  []string `json:"session_ids"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf("decoding %s: %w", event.Type, err)
		}
		if payload.CandidateID == "" || len(payload.SessionIDs) == 0 {
			return fmt.Errorf("%s names no candidate or no session", event.Type)
		}
		for _, sessionID := range payload.SessionIDs {
			prefix, err := objectstore.PracticeSessionPrefix(payload.CandidateID, sessionID)
			if err != nil {
				return err
			}
			if _, err := objectstore.EmptyPrefix(ctx, store, prefix); err != nil {
				return err
			}
		}
		return nil
	}
}
