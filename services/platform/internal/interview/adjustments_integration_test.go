//go:build integration

package interview_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// PRO-01's middle box against real PostgreSQL: what the candidate chose on
// the prepare screen is written onto their practice session while it is
// still ready, read back with the session, and fixed from the moment the
// interview starts. A pacing policy that could change under a running
// interview would be measuring the candidate against two clocks.

func TestPrepareChoicesAreRecordedOnTheReadySession(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := readySession(t)

	fresh, err := store.Get(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if fresh.Adjustments != (interview.Adjustments{}) {
		t.Fatalf("a session nobody chose for starts with %+v, want none", fresh.Adjustments)
	}

	if err := store.RecordAdjustments(ctx, session, interview.Adjustments{Captions: true, ExtraTime: true}); err != nil {
		t.Fatalf("record: %v", err)
	}
	// Changing their mind before pressing start is the candidate's right:
	// the second answer replaces the first.
	if err := store.RecordAdjustments(ctx, session, interview.Adjustments{ExtraTime: true, PushToTalk: true}); err != nil {
		t.Fatalf("record again: %v", err)
	}

	read, err := store.Get(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	want := interview.Adjustments{ExtraTime: true, PushToTalk: true}
	if read.Adjustments != want {
		t.Fatalf("adjustments = %+v, want %+v", read.Adjustments, want)
	}
}

func TestPrepareChoicesAreFixedOnceTheInterviewStarts(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := readySession(t)
	if err := store.RecordAdjustments(ctx, session, interview.Adjustments{ExtraTime: true}); err != nil {
		t.Fatalf("record: %v", err)
	}
	connecting, err := store.Transition(ctx, session, interview.StateConnecting, interview.Effects{}, candidate)
	if err != nil {
		t.Fatalf("to connecting: %v", err)
	}

	err = store.RecordAdjustments(ctx, connecting, interview.Adjustments{})
	if !errors.Is(err, interview.ErrAdjustmentsClosed) {
		t.Fatalf("recording after start = %v, want ErrAdjustmentsClosed", err)
	}

	// The guard, attacked directly: the trigger refuses whatever role asks.
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx,
		`UPDATE interview.sessions SET practice_extra_time = false WHERE id = $1`, session.ID); err == nil {
		t.Fatal("an adjustment was rewritten under a started interview")
	}

	read, err := store.Get(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if !read.Adjustments.ExtraTime {
		t.Fatalf("adjustments = %+v, want extra time kept", read.Adjustments)
	}
}

func TestAnotherPersonCannotRecordChoicesOnSomebodysSession(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := readySession(t)

	stranger := session
	stranger.CandidateID = recruiterID
	err := store.RecordAdjustments(ctx, stranger, interview.Adjustments{ExtraTime: true})
	if !errors.Is(err, interview.ErrNotFound) {
		t.Fatalf("a stranger's record = %v, want ErrNotFound", err)
	}

	read, err := store.Get(ctx, session.ID, "practice", candidateID, "")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if read.Adjustments != (interview.Adjustments{}) {
		t.Fatalf("adjustments = %+v after a stranger's attempt", read.Adjustments)
	}
}

func TestScreeningSessionsCarryNoPracticeChoices(t *testing.T) {
	// Screening adjustments are accommodations a recruiter decides
	// (SCR-06), with their own record. A screening row carrying a
	// practice choice would be a second, unreviewed route to the same
	// effect, so the shape refuses it.
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := readyScreening(t)

	if err := store.RecordAdjustments(ctx, session, interview.Adjustments{ExtraTime: true}); !errors.Is(err, interview.ErrAdjustmentsClosed) {
		t.Fatalf("recording on screening = %v, want ErrAdjustmentsClosed", err)
	}

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx,
		`UPDATE interview.sessions SET practice_captions = true WHERE id = $1`, session.ID); err == nil {
		t.Fatal("a screening session took a practice choice")
	}
}
