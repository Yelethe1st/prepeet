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
type sessionObjects interface {
	List(ctx context.Context, prefix string) ([]string, error)
	Delete(ctx context.Context, key objectstore.Key) error
	ListIncompleteUploads(ctx context.Context, prefix string) ([]objectstore.IncompleteUpload, error)
	AbortUpload(ctx context.Context, key objectstore.Key, uploadID string) error
}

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
			if err := emptyPrefix(ctx, store, prefix); err != nil {
				return err
			}
		}
		return nil
	}
}

// emptyPrefix deletes every object and abandons every unfinished upload
// under prefix, then lists it again to prove nothing is left.
func emptyPrefix(ctx context.Context, store sessionObjects, prefix string) error {
	keys, err := store.List(ctx, prefix)
	if err != nil {
		return err
	}
	for _, stored := range keys {
		key, err := objectstore.ParseKey(stored)
		if err != nil {
			return err
		}
		if err := store.Delete(ctx, key); err != nil {
			return fmt.Errorf("deleting %s: %w", stored, err)
		}
	}
	// An upload that never completed is invisible to a listing and still
	// holds bytes, so it is looked for on its own.
	uploads, err := store.ListIncompleteUploads(ctx, prefix)
	if err != nil {
		return err
	}
	for _, upload := range uploads {
		key, err := objectstore.ParseKey(upload.Key)
		if err != nil {
			return err
		}
		if err := store.AbortUpload(ctx, key, upload.UploadID); err != nil {
			return fmt.Errorf("abandoning the upload of %s: %w", upload.Key, err)
		}
	}
	left, err := store.List(ctx, prefix)
	if err != nil {
		return err
	}
	if len(left) > 0 {
		return fmt.Errorf("%s still holds %d objects after deleting them; retrying", prefix, len(left))
	}
	return nil
}
