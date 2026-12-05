//go:build integration

package interview_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// DEC-37's single-session deletion against real PostgreSQL, from the
// store's side. cmd/api walks a real interview to review and deletes it;
// these pin what the store itself promises: the rows go with the event that
// has the worker remove the files, a session still being worked on is
// refused, and someone else's session answers as one that does not exist.

// erasedAnnouncements counts the outbox events naming a session as erased.
func erasedAnnouncements(t *testing.T, sessionID string) int {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer conn.Close(ctx)
	var count int
	if err := conn.QueryRow(ctx, `
		SELECT count(*) FROM integration.outbox
		WHERE event_type = 'interview.practice_session_erased.v1'
		  AND payload->'session_ids' ? $1`, sessionID).Scan(&count); err != nil {
		t.Fatalf("outbox read: %v", err)
	}
	return count
}

func TestACandidateDeletesTheirOwnPracticeSession(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := createPractice(t)

	erased, err := store.ErasePractice(ctx, candidateID, session.ID, candidate)
	if err != nil {
		t.Fatalf("erasing: %v", err)
	}
	if len(erased.SessionIDs) != 1 || erased.SessionIDs[0] != session.ID {
		t.Fatalf("erased sessions = %v", erased.SessionIDs)
	}
	if _, err := store.Get(ctx, session.ID, "practice", candidateID, ""); !errors.Is(err, interview.ErrNotFound) {
		t.Fatalf("read after deletion: err = %v, want it gone", err)
	}
	// The files are the worker's to remove, told in the same transaction.
	if n := erasedAnnouncements(t, session.ID); n != 1 {
		t.Fatalf("%d erased announcements, want 1", n)
	}
	// Deleting it again is deleting something that is not there.
	if _, err := store.ErasePractice(ctx, candidateID, session.ID, candidate); !errors.Is(err, interview.ErrNotFound) {
		t.Fatalf("second deletion: err = %v", err)
	}
}

func TestARunningSessionCannotBeDeleted(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	running := inProgressPractice(t)

	if _, err := store.ErasePractice(ctx, candidateID, running.ID, candidate); !errors.Is(err, interview.ErrEraseBusy) {
		t.Fatalf("err = %v, want the running session refused", err)
	}
	if current, err := store.Get(ctx, running.ID, "practice", candidateID, ""); err != nil || current.State != interview.StateInProgress {
		t.Fatalf("after the refusal: %+v %v", current.State, err)
	}
	if n := erasedAnnouncements(t, running.ID); n != 0 {
		t.Fatalf("a refused deletion announced %d erasures", n)
	}
}

func TestNobodyDeletesSomeoneElsesPracticeSession(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := createPractice(t)
	stranger := id.New().String()

	if _, err := store.ErasePractice(ctx, stranger, session.ID, interview.Actor{ID: stranger, Type: "user"}); !errors.Is(err, interview.ErrNotFound) {
		t.Fatalf("err = %v, want someone else's session answered as missing", err)
	}
	if _, err := store.Get(ctx, session.ID, "practice", candidateID, ""); err != nil {
		t.Fatalf("the owner's session is gone: %v", err)
	}
}
