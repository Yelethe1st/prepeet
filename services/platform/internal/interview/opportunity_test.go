package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// One interview's record of what it offered, and the rules that feed it.
// These lived in the api's adapter and were reached only through a campaign
// report end to end.

func TestAnInterviewHasBegunOnceItReachedTheCandidateHoweverItEnded(t *testing.T) {
	for state, want := range map[interview.State]bool{
		interview.StateDraft: false, interview.StateComposing: false,
		interview.StateCompositionFailed: false, interview.StateReady: false,
		interview.StateExpired: false,
		// The interviews that went worst are the ones a fairness count most
		// needs, so ending badly still counts as having been sat.
		interview.StateEvaluationFailed: true, interview.StateFinalizing: true,
		interview.StateReviewReady: true,
	} {
		if got := interview.HasBegun(state); got != want {
			t.Errorf("HasBegun(%s) = %v, want %v", state, got, want)
		}
	}
}

func TestAnOpportunityIsHeldUntilTheQuestionCarryingItIsHeard(t *testing.T) {
	held := interview.AwaitingDelivery([]interview.CoverageEvent{
		{ItemID: "systems-design", Kind: "offered", Cursor: 3},
		{ItemID: "systems-design", Kind: "followed_up", Cursor: 4},
		// Readings of an answer already given stand whether or not the next
		// question is spoken.
		{ItemID: "systems-design", Kind: "explored", Dimension: "tradeoffs"},
		{ItemID: "systems-design", Kind: "declined"},
	}, "d-7")

	if len(held) != 4 {
		t.Fatalf("held = %+v", held)
	}
	for i, becomes := range []string{"offered", "followed_up"} {
		want := interview.CoverageEvent{ItemID: "systems-design", Kind: interview.CoverageProposed,
			Becomes: becomes, Cursor: 3 + i, DirectiveID: "d-7"}
		if held[i] != want {
			t.Errorf("held[%d] = %+v, want %+v", i, held[i], want)
		}
	}
	if held[2].Kind != "explored" || held[3].Kind != "declined" {
		t.Fatalf("a reading of the answer was held: %+v", held[2:])
	}
}

func TestASessionsOpportunityIsReadFromItsPlanAndItsOwnTimeline(t *testing.T) {
	listed := interview.CampaignSession{ID: "s-1", CandidateID: "c-1", State: interview.StateReviewReady}
	record := interview.OpportunityOf(listed, "sha256:plan", runtimePlan(t), []interview.ControlEvent{
		ledgerFact(t, interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 2}),
		ledgerFact(t, interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 5}),
	})

	if record.SessionID != "s-1" || record.CandidateID != "c-1" || !record.Started ||
		record.PlanDigest != "sha256:plan" || record.PlanReference != runtimePlan(t).Shape {
		t.Fatalf("record = %+v", record)
	}
	if len(record.RequiredItems) != 1 || record.RequiredItems[0] != "systems-design" {
		t.Fatalf("required = %v, want what the plan owed", record.RequiredItems)
	}
	if record.Offered["systems-design"] != 1 || len(record.Unreached) != 0 {
		t.Fatalf("offered = %v, unreached = %v", record.Offered, record.Unreached)
	}
	if record.FollowUpLimit != 2 || record.FollowUpsByItem["systems-design"] != 1 {
		t.Fatalf("follow-ups = %d of %d", record.FollowUpsByItem["systems-design"], record.FollowUpLimit)
	}
}
