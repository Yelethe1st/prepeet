package wiring

import (
	"context"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
)

// SealedInputs stores the evaluation-input document at the seal, under the
// one shared key derivation. The api seals on completion and the worker on a
// grace expiry, and both must write where evaluation will read.
type SealedInputs struct{ store *objectstore.S3Store }

// NewSealedInputs adapts an object store.
func NewSealedInputs(store *objectstore.S3Store) SealedInputs { return SealedInputs{store: store} }

// PutSealedInput writes the document and answers the key it was written to.
func (w SealedInputs) PutSealedInput(ctx context.Context, session interview.Session, body []byte) (string, error) {
	key, err := objectstore.SealedInputKey(session.Mode, session.TenantID, session.CandidateID, session.ID)
	if err != nil {
		return "", err
	}
	if err := w.store.Put(ctx, key, body, "application/json"); err != nil {
		return "", err
	}
	return key.String(), nil
}

var _ interview.EvaluationInputWriter = SealedInputs{}

// MediaProber reads artifacts back for reconciliation: the sealing path
// trusts what the bucket holds, never what any recorder claimed.
type MediaProber struct{ store *objectstore.S3Store }

// NewMediaProber adapts an object store.
func NewMediaProber(store *objectstore.S3Store) MediaProber { return MediaProber{store: store} }

// Stat answers the size and digest of what is actually stored at a key.
func (p MediaProber) Stat(ctx context.Context, storageKey string) (int64, string, error) {
	key, err := objectstore.ParseKey(storageKey)
	if err != nil {
		return 0, "", err
	}
	return p.store.StatDigest(ctx, key)
}

var _ interview.Prober = MediaProber{}
