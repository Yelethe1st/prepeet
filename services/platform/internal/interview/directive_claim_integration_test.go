//go:build integration

package interview_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-17 (ADR-0023): accepting a directive and claiming it to speak are one
// transaction when the agent asks, so the turn costs one call to the platform
// instead of two. The guarantee ICT-08 made, that a directive is spoken once,
// must hold exactly as it did with two calls.

func TestAcceptingAndClaimingTogetherAnswersADirectiveAlreadySpeaking(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		directive, claimed, err := store.AcceptAndClaim(ctx, session, directiveFor(session, "What did you weigh?"), "sha256:heard")
		if err != nil {
			t.Fatalf("accepting and claiming: %v", err)
		}
		if !claimed || directive.Status != interview.DirectiveSpeaking || directive.SpeechStartedAt == nil {
			t.Fatalf("got %+v claimed=%v, want a claimed directive already speaking", directive, claimed)
		}
		if directive.Content != "What did you weigh?" {
			t.Fatalf("content = %q", directive.Content)
		}
	})
}

func TestRacingDeliveriesOfOneProposalClaimItOnce(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		proposal := directiveFor(session, "What did you weigh?")

		// Four workers deliver the same proposal at once: a retried request, a
		// duplicated message, a takeover. Exactly one may speak it.
		var claims int
		var mutex sync.Mutex
		var waiting sync.WaitGroup
		for range 4 {
			waiting.Add(1)
			go func() {
				defer waiting.Done()
				_, claimed, err := store.AcceptAndClaim(ctx, session, proposal, "sha256:heard")
				if err != nil && !errors.Is(err, interview.ErrDirectiveInFlight) {
					t.Errorf("delivering: %v", err)
					return
				}
				if claimed {
					mutex.Lock()
					claims++
					mutex.Unlock()
				}
			}()
		}
		waiting.Wait()
		if claims != 1 {
			t.Fatalf("%d deliveries claimed one directive; every extra one is the candidate hearing it again", claims)
		}
	})
}

func TestARedeliveryAfterTheClaimIsToldItDidNotWinIt(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		proposal := directiveFor(session, "What did you weigh?")

		first, claimed, err := store.AcceptAndClaim(ctx, session, proposal, "sha256:heard")
		if err != nil || !claimed {
			t.Fatalf("first: %v claimed=%v", err, claimed)
		}
		again, claimed, err := store.AcceptAndClaim(ctx, session, proposal, "sha256:heard")
		if err != nil {
			t.Fatalf("redelivery: %v", err)
		}
		if claimed || again.ID != first.ID {
			t.Fatalf("a redelivery claimed=%v on %s, want the same directive and no claim", claimed, again.ID)
		}
	})
}

func TestAWorkerThatDiesAfterClaimingLeavesWhatTheAbandonPathRecovers(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		// Accepted and claimed in one call, and then the worker dies before
		// any audio: the case the merged call makes more likely, because the
		// claim now happens before synthesis rather than after it.
		if _, claimed, err := store.AcceptAndClaim(ctx, session, directiveFor(session, "What did you weigh?"), "sha256:heard"); err != nil || !claimed {
			t.Fatalf("accepting and claiming: %v claimed=%v", err, claimed)
		}
		abandoned, err := store.AbandonStaleSpeech(ctx, session, 0)
		if err != nil || !abandoned {
			t.Fatalf("the stale claim was not abandoned: %v abandoned=%v", err, abandoned)
		}
		if _, found, err := store.DirectiveInFlight(ctx, session); err != nil || found {
			t.Fatalf("after abandoning, a directive is still in flight: %v found=%v", err, found)
		}
		// And the interview can move on: the next question is admissible.
		if _, claimed, err := store.AcceptAndClaim(ctx, session, directiveFor(session, "And then?"), "sha256:heard"); err != nil || !claimed {
			t.Fatalf("the next directive was refused after recovery: %v claimed=%v", err, claimed)
		}
	})
}

func TestRacingProposalsForOneSessionAdmitOneQuestion(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		// Four different proposals race for the session's one in-flight slot:
		// two interviewer processes after a takeover, say. One is spoken and
		// the rest are told a question is already in flight; none may fail
		// any other way, a deadlock least of all.
		var claims int
		var mutex sync.Mutex
		var waiting sync.WaitGroup
		for n := range 4 {
			waiting.Add(1)
			go func() {
				defer waiting.Done()
				_, claimed, err := store.AcceptAndClaim(ctx, session,
					directiveFor(session, fmt.Sprintf("Question %d?", n)), "sha256:heard")
				if err != nil && !errors.Is(err, interview.ErrDirectiveInFlight) {
					t.Errorf("delivering: %v", err)
					return
				}
				if claimed {
					mutex.Lock()
					claims++
					mutex.Unlock()
				}
			}()
		}
		waiting.Wait()
		if claims != 1 {
			t.Fatalf("%d questions claimed the one slot", claims)
		}
	})
}
