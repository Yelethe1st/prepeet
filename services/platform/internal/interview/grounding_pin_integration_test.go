//go:build integration

package interview_test

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The grounding pin against real PostgreSQL. What the interviewer was told
// about the candidate is frozen at the first pin, so a profile edited
// mid-interview cannot change the brief between one question and the next,
// and a racing worker gets the same brief rather than writing its own.

func TestAnUnpinnedSessionSaysSo(t *testing.T) {
	session := createPractice(t)
	facts, found, err := interview.NewStore(pool).GroundingPin(context.Background(), session)
	if err != nil || found || facts != nil {
		t.Fatalf("got %v found=%v err=%v, want nothing pinned", facts, found, err)
	}
}

func TestTheFirstPinIsTheBriefForTheWholeInterview(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := createPractice(t)
	first := []interview.GroundingFact{
		{Kind: "role", Value: "Backend engineer", Confidence: 0.9},
		{Kind: "employer", Value: "Acme", Corrected: "Acme Health", Confidence: 0.6},
	}

	pinned, err := store.PinGrounding(ctx, session, first)
	if err != nil {
		t.Fatalf("pinning: %v", err)
	}
	if !reflect.DeepEqual(pinned, first) {
		t.Fatalf("pinned %+v, want %+v", pinned, first)
	}

	// The profile changes mid-interview; the brief does not.
	edited := []interview.GroundingFact{{Kind: "role", Value: "Staff engineer", Confidence: 1}}
	again, err := store.PinGrounding(ctx, session, edited)
	if err != nil {
		t.Fatalf("pinning again: %v", err)
	}
	if !reflect.DeepEqual(again, first) {
		t.Fatalf("a later pin changed the brief to %+v", again)
	}
	read, found, err := store.GroundingPin(ctx, session)
	if err != nil || !found || !reflect.DeepEqual(read, first) {
		t.Fatalf("read %+v found=%v err=%v", read, found, err)
	}
}

func TestAProfileWithNothingInItPinsAnEmptyBrief(t *testing.T) {
	// Pinned and empty is not the same as never pinned: the interview runs
	// on no facts, and a later profile edit must not supply some halfway.
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := createPractice(t)

	pinned, err := store.PinGrounding(ctx, session, nil)
	if err != nil || len(pinned) != 0 {
		t.Fatalf("pinned %+v err=%v", pinned, err)
	}
	if _, found, err := store.GroundingPin(ctx, session); err != nil || !found {
		t.Fatalf("found=%v err=%v, want an empty pin that is still a pin", found, err)
	}
	later, err := store.PinGrounding(ctx, session, []interview.GroundingFact{{Kind: "role", Value: "Late"}})
	if err != nil || len(later) != 0 {
		t.Fatalf("a later pin filled an empty brief: %+v err=%v", later, err)
	}
}

func TestRacingWorkersPinOneBrief(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := createPractice(t)

	answers := make([][]interview.GroundingFact, 4)
	var waiting sync.WaitGroup
	for n := range answers {
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			pinned, err := store.PinGrounding(ctx, session, []interview.GroundingFact{
				{Kind: "role", Value: id.New().String()},
			})
			if err != nil {
				t.Errorf("worker %d: %v", n, err)
				return
			}
			answers[n] = pinned
		}()
	}
	waiting.Wait()
	for n := 1; n < len(answers); n++ {
		if !reflect.DeepEqual(answers[n], answers[0]) {
			t.Fatalf("workers were told different briefs: %+v and %+v", answers[0], answers[n])
		}
	}
}

func TestNobodyElseReadsACandidatesBrief(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	session := createPractice(t)
	if _, err := store.PinGrounding(ctx, session, []interview.GroundingFact{{Kind: "role", Value: "Private"}}); err != nil {
		t.Fatal(err)
	}
	stranger := session
	stranger.CandidateID = id.New().String()
	if facts, found, err := store.GroundingPin(ctx, stranger); found || len(facts) != 0 {
		t.Fatalf("another candidate read %+v (err %v)", facts, err)
	}
}
