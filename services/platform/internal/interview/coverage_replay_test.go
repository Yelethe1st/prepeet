package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Rebuilding the coverage ledger from the timeline. The ledger is never
// stored: every read folds the recorded coverage facts back into a fresh one,
// so the fold has to arrive where the live calls arrived, a question that
// was authorized but never heard must not count as an opportunity, and a
// fact the fold cannot take must say so rather than be guessed into place.

func replay(t *testing.T, events ...interview.CoverageEvent) *interview.Coverage {
	t.Helper()
	ledger := coverageLedger(t)
	for _, event := range events {
		if err := ledger.Apply(event); err != nil {
			t.Fatalf("applying %+v: %v", event, err)
		}
	}
	return ledger
}

func TestReplayingTheTimelineArrivesWhereTheLiveCallsDid(t *testing.T) {
	live := coverageLedger(t)
	mustOffer(t, live, "systems-design", 5)
	if err := live.FollowedUp("systems-design"); err != nil {
		t.Fatal(err)
	}
	mustRespond(t, live, "systems-design", 9)

	replayed := replay(t,
		interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 5},
		interview.CoverageEvent{ItemID: "systems-design", Kind: "followed_up"},
		interview.CoverageEvent{ItemID: "systems-design", Kind: "responded", Cursor: 9},
	)
	got, want := replayed.Items()[0], live.Items()[0]
	if got.Status != want.Status || got.OfferedAtCursor != want.OfferedAtCursor ||
		got.RespondedAtCursor != want.RespondedAtCursor || got.FollowUps != want.FollowUps {
		t.Fatalf("replayed %+v, live %+v", got, want)
	}
}

func TestAQuestionAuthorizedButNeverHeardIsStillOwed(t *testing.T) {
	// The proposed fact waits on delivery: a voice that failed, or a question
	// cut off mid-sentence, must leave the scheduler still owing the item.
	ledger := replay(t, interview.CoverageEvent{
		ItemID: "systems-design", Kind: interview.CoverageProposed, Becomes: "offered", DirectiveID: "d-1",
	})
	if got := ledger.Items()[0].Status; got != interview.CoverageNotStarted {
		t.Fatalf("status = %s, want not started until the question is heard", got)
	}
	if next := ledger.NextRequired(); next != "systems-design" {
		t.Fatalf("next = %q, want the item still owed", next)
	}
}

func TestTwoDeclinesInTheTimelineCloseTheItemAsTheCandidatesChoice(t *testing.T) {
	ledger := replay(t,
		interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 3},
		interview.CoverageEvent{ItemID: "systems-design", Kind: "declined"},
	)
	if got := ledger.Items()[0].Status; got != interview.CoverageOpportunityOffered {
		t.Fatalf("after one decline: %s, want still open for one alternative", got)
	}
	if err := ledger.Apply(interview.CoverageEvent{ItemID: "systems-design", Kind: "declined"}); err != nil {
		t.Fatal(err)
	}
	item := ledger.Items()[0]
	if item.Status != interview.CoverageUnreached || item.UnreachedReason != interview.UnreachedDeclined {
		t.Fatalf("after two declines: %+v, want unreached by the candidate's choice", item)
	}
	if item.Explanation == "" {
		t.Fatal("the reason was recorded without the words a reviewer reads")
	}
}

func TestAnUnreachedFactCarriesItsReasonThroughTheFold(t *testing.T) {
	ledger := replay(t, interview.CoverageEvent{
		ItemID: "systems-design", Kind: "unreached", Reason: interview.UnreachedDeclined,
	})
	if item := ledger.Items()[0]; item.Status != interview.CoverageUnreached || item.UnreachedReason != interview.UnreachedDeclined {
		t.Fatalf("item = %+v", item)
	}
}

func TestAnExploredFactIsRecordedAsTheTimelineHasIt(t *testing.T) {
	// Already validated against the transcript when it was accepted; the
	// fold records it rather than judging it a second time.
	ledger := replay(t,
		interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 2},
		interview.CoverageEvent{ItemID: "systems-design", Kind: "explored", Dimension: "trade-offs", Status: interview.ExplorationAddressed},
	)
	if got := ledger.Items()[0].Explorations["trade-offs"]; got != interview.ExplorationAddressed {
		t.Fatalf("exploration = %q", got)
	}
}

func TestAFactTheFoldCannotTakeIsAnErrorNotAGuess(t *testing.T) {
	for name, event := range map[string]interview.CoverageEvent{
		"an unknown kind":                   {ItemID: "systems-design", Kind: "scored"},
		"exploring an item the plan omits":  {ItemID: "elsewhere", Kind: "explored", Dimension: "d"},
		"an answer before any question":     {ItemID: "systems-design", Kind: "responded", Cursor: 4},
		"following up what was never asked": {ItemID: "systems-design", Kind: "followed_up"},
	} {
		t.Run(name, func(t *testing.T) {
			ledger := coverageLedger(t)
			if err := ledger.Apply(event); err == nil {
				t.Fatalf("%+v was folded in", event)
			}
			if got := ledger.Items()[0].Status; got != interview.CoverageNotStarted {
				t.Fatalf("a refused fact changed the ledger to %s", got)
			}
		})
	}
}

func TestADeclineIsAboutTheItemStillOpenFromTheLastQuestion(t *testing.T) {
	ledger := coverageLedger(t)
	if _, offered := ledger.LastOffered(); offered {
		t.Fatal("nothing has been asked, yet an item is reported as last offered")
	}
	mustOffer(t, ledger, "systems-design", 4)
	if item, offered := ledger.LastOffered(); !offered || item != "systems-design" {
		t.Fatalf("last offered = %q %v, want the open question", item, offered)
	}
	// Once answered it is not open, so a later "let's move on" is not about it.
	mustRespond(t, ledger, "systems-design", 6)
	if item, offered := ledger.LastOffered(); offered {
		t.Fatalf("an answered item %q is still the one a decline would be about", item)
	}
}
