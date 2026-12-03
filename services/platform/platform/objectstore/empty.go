package objectstore

import (
	"context"
	"fmt"
)

// PrefixStore is what emptying a prefix needs of a store. S3Store is one;
// a test supplies its own.
type PrefixStore interface {
	List(ctx context.Context, prefix string) ([]string, error)
	Delete(ctx context.Context, key Key) error
	ListIncompleteUploads(ctx context.Context, prefix string) ([]IncompleteUpload, error)
	AbortUpload(ctx context.Context, key Key, uploadID string) error
}

// EmptyPrefix deletes every object and abandons every unfinished upload
// under prefix, then lists it again to prove nothing is left, and answers
// how many objects it deleted.
//
// Done means listed empty afterwards, not deleted without error: a delete
// that reports success and leaves the object is what reconciliation exists
// to catch, and a deletion acknowledged on that basis would leave a file the
// person was told was gone. Anything left is an error, so the caller retries.
func EmptyPrefix(ctx context.Context, store PrefixStore, prefix string) (int, error) {
	if prefix == "" {
		return 0, fmt.Errorf("%w: an empty prefix names the whole bucket", ErrInvalidKey)
	}
	keys, err := store.List(ctx, prefix)
	if err != nil {
		return 0, err
	}
	for _, stored := range keys {
		key, err := ParseKey(stored)
		if err != nil {
			return 0, err
		}
		if err := store.Delete(ctx, key); err != nil {
			return 0, fmt.Errorf("deleting %s: %w", stored, err)
		}
	}
	// An upload that never completed is invisible to a listing and still
	// holds bytes, so it is looked for on its own.
	uploads, err := store.ListIncompleteUploads(ctx, prefix)
	if err != nil {
		return 0, err
	}
	for _, upload := range uploads {
		key, err := ParseKey(upload.Key)
		if err != nil {
			return 0, err
		}
		if err := store.AbortUpload(ctx, key, upload.UploadID); err != nil {
			return 0, fmt.Errorf("abandoning the upload of %s: %w", upload.Key, err)
		}
	}
	left, err := store.List(ctx, prefix)
	if err != nil {
		return 0, err
	}
	if len(left) > 0 {
		return 0, fmt.Errorf("%s still holds %d objects after deleting them; retrying", prefix, len(left))
	}
	return len(keys), nil
}
