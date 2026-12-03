package privacy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	privacydb "github.com/Yelethe1st/prepeet/services/platform/internal/privacy/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
)

// SEC-05's delivery. An export request is answered with the person's copy,
// held here for them to fetch through their own session until it expires.
// The copy is the answer: a request with one is completed, and its digest is
// the evidence the person keeps.

// ExportLifetime is how long a copy can be fetched. DEC-36's provisional
// seven days: long enough to come back for it, short enough that a complete
// copy of somebody's data does not sit waiting for whoever gets in next.
const ExportLifetime = 7 * 24 * time.Hour

var (
	ErrNoSuchExport  = errors.New("privacy: no such export")
	ErrExportExpired = errors.New("privacy: the export has expired; ask again for a fresh copy")
	ErrExportEmpty   = errors.New("privacy: an export needs a body")
)

// ExportCopy describes one copy without carrying it.
type ExportCopy struct {
	Digest    string
	ByteSize  int
	CreatedAt time.Time
	ExpiresAt time.Time
	Purged    bool
}

// Expired reports whether the copy can no longer be fetched.
func (c ExportCopy) Expired(now time.Time) bool {
	return c.Purged || !now.Before(c.ExpiresAt)
}

// digestOf is content.DigestOf's shape, sha256 over the bytes delivered.
func digestOf(body []byte) string {
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// SaveExport stores the person's copy as the answer to their export request.
// Written as the person, so the policy refuses a copy for a request that is
// not theirs or not an export.
func (s *Store) SaveExport(ctx context.Context, userID, requestID string, body []byte) (ExportCopy, error) {
	if len(body) == 0 || !json.Valid(body) {
		return ExportCopy{}, ErrExportEmpty
	}
	now := time.Now().UTC()
	saved := ExportCopy{
		Digest: digestOf(body), ByteSize: len(body),
		CreatedAt: now, ExpiresAt: now.Add(ExportLifetime),
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ExportCopy{}, fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return ExportCopy{}, err
	}
	if err := privacydb.New(tx).InsertExport(ctx, privacydb.InsertExportParams{
		RequestID: requestID, UserID: userID, Body: body,
		Digest: saved.Digest, ByteSize: int32(saved.ByteSize),
		CreatedAt: saved.CreatedAt, ExpiresAt: saved.ExpiresAt,
	}); err != nil {
		return ExportCopy{}, fmt.Errorf("privacy: storing the export: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ExportCopy{}, fmt.Errorf("privacy: committing: %w", err)
	}
	return saved, nil
}

// FetchExport hands the person their copy, until it expires. Somebody else's
// copy, or none, is ErrNoSuchExport; an expired or purged one is
// ErrExportExpired, so the person is told to ask again rather than that
// nothing was ever made.
func (s *Store) FetchExport(ctx context.Context, userID, requestID string) ([]byte, ExportCopy, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, ExportCopy{}, fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return nil, ExportCopy{}, err
	}
	row, err := privacydb.New(tx).ExportBody(ctx, privacydb.ExportBodyParams{RequestID: requestID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ExportCopy{}, ErrNoSuchExport
	}
	if err != nil {
		return nil, ExportCopy{}, fmt.Errorf("privacy: reading the export: %w", err)
	}
	copyOf := ExportCopy{Digest: row.Digest, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, Purged: row.Purged}
	if copyOf.Expired(time.Now()) {
		return nil, copyOf, ErrExportExpired
	}
	copyOf.ByteSize = len(row.Body)
	return row.Body, copyOf, nil
}

// PurgeExpired empties every copy past its expiry, as a named operator, and
// answers which requests' copies it emptied.
func (s *Store) PurgeExpired(ctx context.Context, operatorID string) ([]string, error) {
	if strings.TrimSpace(operatorID) == "" {
		return nil, ErrNoOperator
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetOperator(ctx, tx, operatorID); err != nil {
		return nil, err
	}
	purged, err := privacydb.New(tx).PurgeExpiredExports(ctx)
	if err != nil {
		return nil, fmt.Errorf("privacy: purging: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("privacy: committing: %w", err)
	}
	return purged, nil
}

// exportsOf reads the copies' metadata for a set of the person's requests,
// inside the caller's already-scoped transaction.
func exportsOf(ctx context.Context, q *privacydb.Queries, requestIDs []string) (map[string]ExportCopy, error) {
	rows, err := q.ExportsFor(ctx, requestIDs)
	if err != nil {
		return nil, fmt.Errorf("privacy: reading exports: %w", err)
	}
	out := make(map[string]ExportCopy, len(rows))
	for _, row := range rows {
		out[row.RequestID] = ExportCopy{
			Digest: row.Digest, ByteSize: int(row.ByteSize),
			CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, Purged: row.Purged,
		}
	}
	return out, nil
}
