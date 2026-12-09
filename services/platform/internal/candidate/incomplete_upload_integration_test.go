//go:build integration

package candidate_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
)

// An upload that arrived shorter than the browser said. By the time the
// size is checked the store has already assembled the object, so the
// multipart upload the abort path discards no longer exists. The person must
// still be able to end it: the row has to reach failed rather than sit at
// uploading forever, and the truncated copy of their CV must not be left
// behind in the bucket where nothing lists or erases it.

func TestAnUploadThatArrivedShortCanStillBeEndedAndLeavesNothingBehind(t *testing.T) {
	ctx := context.Background()
	service := documents(t)
	owner := freshUser(t)
	body := []byte("%PDF-1.7 the connection dropped part way through")
	claimed := int64(len(body) + 512)

	started, err := service.StartUpload(ctx, owner, "application/pdf", claimed, 1)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, started.PartURLs[0], bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("uploading: %v", err)
	}
	_ = response.Body.Close()

	_, err = service.CompleteUpload(ctx, owner, started.Document.ID, started.UploadID, "deadbeef",
		[]objectstore.CompletedPart{{Number: 1, ETag: response.Header.Get("ETag")}}, claimed)
	if !errors.Is(err, candidate.ErrDocumentIncomplete) {
		t.Fatalf("completing a short upload = %v, want it refused by name", err)
	}

	if err := service.AbortUpload(ctx, owner, started.Document.ID); err != nil {
		t.Fatalf("the short upload could not be ended: %v", err)
	}
	versions, err := service.List(ctx, owner)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(versions) != 1 || versions[0].State != "failed" {
		t.Fatalf("versions = %+v, want the short upload visibly failed", versions)
	}

	key := storedKey(t, started.Document.ID)
	if _, err := startS3(t).Head(ctx, key); !errors.Is(err, objectstore.ErrNotFound) {
		t.Fatalf("head of the truncated object = %v, want it gone", err)
	}
}

// storedKey reads where a document's object lives, as the database has it.
func storedKey(t *testing.T, documentID string) objectstore.Key {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var value string
	if err := conn.QueryRow(ctx, `SELECT storage_key FROM candidate.documents WHERE id = $1`, documentID).Scan(&value); err != nil {
		t.Fatalf("reading the key: %v", err)
	}
	key, err := objectstore.ParseKey(value)
	if err != nil {
		t.Fatalf("parsing %q: %v", value, err)
	}
	return key
}
