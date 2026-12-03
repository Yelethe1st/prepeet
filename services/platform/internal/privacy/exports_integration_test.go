//go:build integration

package privacy_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// SEC-05's delivery against real PostgreSQL: the copy is the person's alone,
// it answers the request it was made for, it is fetched only until it
// expires, and expiry empties it without forgetting that it existed.

func exportRequest(t *testing.T) (*privacy.Store, string, privacy.Request) {
	t.Helper()
	store := privacy.NewStore(pool)
	someone := person(t)
	filed, err := store.File(context.Background(), someone, privacy.KindExport, "")
	if err != nil {
		t.Fatal(err)
	}
	return store, someone, filed
}

func TestAnExportAnswersItsRequestAndIsFetchedByItsPerson(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := exportRequest(t)
	body := []byte(`{"format":"prepeet-data-export/1","profile":{"name":"Ada"}}`)

	saved, err := store.SaveExport(ctx, someone, filed.ID, body)
	if err != nil {
		t.Fatalf("saving: %v", err)
	}
	sum := sha256.Sum256(body)
	if saved.Digest != "sha256:"+hex.EncodeToString(sum[:]) || saved.ByteSize != len(body) ||
		!saved.ExpiresAt.After(saved.CreatedAt) {
		t.Fatalf("saved = %+v", saved)
	}

	mine, err := store.Mine(ctx, someone)
	if err != nil {
		t.Fatal(err)
	}
	if mine[0].State != privacy.StateCompleted || mine[0].Export == nil || mine[0].Export.Digest != saved.Digest {
		t.Fatalf("the request reads %+v", mine[0])
	}

	fetched, copyOf, err := store.FetchExport(ctx, someone, filed.ID)
	if err != nil {
		t.Fatalf("fetching: %v", err)
	}
	// Byte for byte: the digest the person keeps must be the digest of what
	// they download.
	if string(fetched) != string(body) || copyOf.Digest != saved.Digest {
		t.Fatalf("fetched %s (%+v), want %s", fetched, copyOf, body)
	}

	// Answered, so off the queue and closed to further progress.
	queue, err := store.Queue(ctx, person(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, queued := range queue {
		if queued.ID == filed.ID {
			t.Fatal("an exported request is still on the queue")
		}
	}
	err = store.Record(ctx, person(t), filed.ID, privacy.Progress{State: privacy.StateInProgress, Note: "Again."})
	if !errors.Is(err, privacy.ErrAlreadyAnswered) {
		t.Fatalf("err = %v, want the exported request closed", err)
	}
}

func TestNobodyElseFetchesSomeonesExport(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := exportRequest(t)
	if _, err := store.SaveExport(ctx, someone, filed.ID, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.FetchExport(ctx, person(t), filed.ID); !errors.Is(err, privacy.ErrNoSuchExport) {
		t.Fatalf("err = %v, want another person's copy answered as missing", err)
	}
}

func TestAnExportCannotAnswerSomebodyElsesRequest(t *testing.T) {
	ctx := context.Background()
	store, _, filed := exportRequest(t)
	if _, err := store.SaveExport(ctx, person(t), filed.ID, []byte(`{"a":1}`)); err == nil {
		t.Fatal("one person's copy answered another person's request")
	}
}

func TestOnlyAnExportRequestTakesAnExport(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(pool)
	someone := person(t)
	deletion, err := store.File(ctx, someone, privacy.KindDeletion, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveExport(ctx, someone, deletion.ID, []byte(`{"a":1}`)); err == nil {
		t.Fatal("a deletion request was answered with a copy of the data")
	}
}

func TestAnExpiredExportIsRefusedAndPurgedButRemembered(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := exportRequest(t)
	if _, err := store.SaveExport(ctx, someone, filed.ID, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	// Age it past its expiry, as the migrator: the trigger only lets a purge
	// change the row, so the clock is moved by dropping and restoring it.
	expire(t, filed.ID)

	if _, _, err := store.FetchExport(ctx, someone, filed.ID); !errors.Is(err, privacy.ErrExportExpired) {
		t.Fatalf("err = %v, want the expired copy refused", err)
	}

	purged, err := store.PurgeExpired(ctx, person(t))
	if err != nil {
		t.Fatalf("purging: %v", err)
	}
	found := false
	for _, requestID := range purged {
		found = found || requestID == filed.ID
	}
	if !found {
		t.Fatalf("purged %v, missing %s", purged, filed.ID)
	}

	mine, err := store.Mine(ctx, someone)
	if err != nil {
		t.Fatal(err)
	}
	if mine[0].Export == nil || !mine[0].Export.Purged || mine[0].State != privacy.StateCompleted {
		t.Fatalf("after purge the request reads %+v", mine[0])
	}
	if _, _, err := store.FetchExport(ctx, someone, filed.ID); !errors.Is(err, privacy.ErrExportExpired) {
		t.Fatalf("err = %v after purge", err)
	}
}

func TestAnExportCanOnlyBeEmptied(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := exportRequest(t)
	if _, err := store.SaveExport(ctx, someone, filed.ID, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE privacy.exports SET body = convert_to('{"b":2}', 'UTF8') WHERE request_id = $1`, filed.ID); err == nil {
		t.Fatal("a delivered copy was rewritten")
	}
	if _, err := conn.Exec(ctx, `DELETE FROM privacy.exports WHERE request_id = $1`, filed.ID); err == nil {
		t.Fatal("a delivered copy was deleted rather than purged")
	}
}

func TestATenantScopeReachesNoExport(t *testing.T) {
	ctx := context.Background()
	store, someone, filed := exportRequest(t)
	if _, err := store.SaveExport(ctx, someone, filed.ID, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, someone); err != nil {
		t.Fatal(err)
	}
	if err := database.SetTenant(ctx, tx, id.New().String()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM privacy.exports`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("a tenant-scoped transaction saw %d exports", count)
	}
}

// expire moves an export's expiry into the past, as the migrator, by
// switching the trigger off for the one statement.
func expire(t *testing.T, requestID string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	past := time.Now().Add(-2 * time.Hour)
	for _, statement := range []string{
		`ALTER TABLE privacy.exports DISABLE TRIGGER exports_only_purge`,
		`UPDATE privacy.exports SET created_at = $2::timestamptz - interval '1 hour', expires_at = $2 WHERE request_id = $1`,
		`ALTER TABLE privacy.exports ENABLE TRIGGER exports_only_purge`,
	} {
		args := []any{}
		if statement[0] == 'U' {
			args = []any{requestID, past}
		}
		if _, err := conn.Exec(ctx, statement, args...); err != nil {
			t.Fatalf("expiring: %v", err)
		}
	}
}

func TestAnOperatorCannotWriteACopyForAnybody(t *testing.T) {
	ctx := context.Background()
	_, someone, filed := exportRequest(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetOperator(ctx, tx, person(t)); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy.exports (request_id, user_id, body, digest, byte_size, expires_at)
		VALUES ($1, $2, convert_to('{"forged":true}', 'UTF8'), $3, 15, now() + interval '1 day')`,
		filed.ID, someone, "sha256:"+strings.Repeat("a", 64))
	if err == nil {
		t.Fatal("an operator wrote a copy into somebody's request")
	}
}
