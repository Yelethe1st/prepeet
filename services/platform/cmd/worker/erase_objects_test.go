package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// The files half of a practice session deletion (DEC-37): everything under
// each deleted session's prefix is removed, unfinished uploads included,
// and the prefix is listed again to prove it is empty before the event is
// acknowledged. Anything left makes the delivery fail, so the outbox tries
// again rather than the files outliving the session.

type fakeObjects struct {
	objects    map[string]bool
	incomplete map[string]string // key -> upload id
	stuck      map[string]bool   // keys whose delete reports success and keeps them
	listErr    error
}

func (f *fakeObjects) List(_ context.Context, prefix string) ([]string, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	keys := []string{}
	for key := range f.objects {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func (f *fakeObjects) Delete(_ context.Context, key objectstore.Key) error {
	if !f.stuck[key.String()] {
		delete(f.objects, key.String())
	}
	return nil
}

func (f *fakeObjects) ListIncompleteUploads(_ context.Context, prefix string) ([]objectstore.IncompleteUpload, error) {
	uploads := []objectstore.IncompleteUpload{}
	for key, upload := range f.incomplete {
		if strings.HasPrefix(key, prefix) {
			uploads = append(uploads, objectstore.IncompleteUpload{Key: key, UploadID: upload})
		}
	}
	return uploads, nil
}

func (f *fakeObjects) AbortUpload(_ context.Context, key objectstore.Key, _ string) error {
	delete(f.incomplete, key.String())
	return nil
}

const erasedCandidate = "01a2387b-42fd-7000-98ef-5508e3739fa5"

func erasedEvent(sessions ...string) outbox.Pending {
	quoted := make([]string, 0, len(sessions))
	for _, session := range sessions {
		quoted = append(quoted, `"`+session+`"`)
	}
	return outbox.Pending{
		Type: "interview.practice_session_erased.v1", SchemaVersion: "1.0", Purpose: "practice",
		Payload: []byte(`{"candidate_id":"` + erasedCandidate + `","session_ids":[` + strings.Join(quoted, ",") + `]}`),
	}
}

func key(session, name string) string {
	return "candidate/" + erasedCandidate + "/session/" + session + "/media/" + name
}

func TestEveryFileOfTheDeletedSessionsGoesAndNothingElse(t *testing.T) {
	store := &fakeObjects{
		objects: map[string]bool{
			key("ses-1", "audio.webm"): true, key("ses-2", "audio.webm"): true,
			key("ses-10", "audio.webm"):                         true,
			"candidate/" + erasedCandidate + "/document/cv.pdf": true,
		},
		incomplete: map[string]string{key("ses-1", "video.webm"): "upload-1"},
	}
	if err := eraseSessionObjects(store)(context.Background(), erasedEvent("ses-1", "ses-2")); err != nil {
		t.Fatal(err)
	}
	if store.objects[key("ses-1", "audio.webm")] || store.objects[key("ses-2", "audio.webm")] {
		t.Fatalf("a deleted session's file remains: %v", store.objects)
	}
	if len(store.incomplete) != 0 {
		t.Fatalf("an unfinished upload remains: %v", store.incomplete)
	}
	// Another session with a longer id, and the candidate's documents, are
	// not part of a session deletion.
	if !store.objects[key("ses-10", "audio.webm")] || !store.objects["candidate/"+erasedCandidate+"/document/cv.pdf"] {
		t.Fatalf("something outside the deleted sessions went: %v", store.objects)
	}
}

func TestAFileThatOutlivesItsDeletionFailsTheDelivery(t *testing.T) {
	// The reconciliation: a delete that reported success and left the
	// object is caught by listing again, and the outbox retries.
	store := &fakeObjects{
		objects: map[string]bool{key("ses-1", "audio.webm"): true},
		stuck:   map[string]bool{key("ses-1", "audio.webm"): true},
	}
	err := eraseSessionObjects(store)(context.Background(), erasedEvent("ses-1"))
	if err == nil || !strings.Contains(err.Error(), "still holds") {
		t.Fatalf("err = %v, want the leftover reported", err)
	}
}

func TestAStoreThatCannotBeReadIsRetried(t *testing.T) {
	store := &fakeObjects{listErr: errors.New("connection refused")}
	if err := eraseSessionObjects(store)(context.Background(), erasedEvent("ses-1")); err == nil {
		t.Fatal("an unreadable store was reported as cleaned")
	}
}

func TestAnEventThatNamesNothingIsRefused(t *testing.T) {
	store := &fakeObjects{objects: map[string]bool{}}
	bad := outbox.Pending{Type: "interview.practice_session_erased.v1", Payload: []byte(`{"session_ids":[]}`)}
	if err := eraseSessionObjects(store)(context.Background(), bad); err == nil {
		t.Fatal("an event naming no candidate was acknowledged")
	}
	if err := eraseSessionObjects(store)(context.Background(), outbox.Pending{Payload: []byte(`{`)}); err == nil {
		t.Fatal("a payload that does not decode was acknowledged")
	}
}
