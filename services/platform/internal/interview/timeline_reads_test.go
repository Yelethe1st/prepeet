package interview_test

import (
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The reads of the timeline that moved here from the api's adapter and had
// only ever been exercised end to end through it.

func spokenSegment(id, speaker, text string) interview.ControlEvent {
	return interview.ControlEvent{EventID: id, Type: "transcript.segment.final",
		Payload: json.RawMessage(`{"speaker":"` + speaker + `","text":"` + text + `"}`)}
}

func ledgerFact(t *testing.T, fact interview.CoverageEvent) interview.ControlEvent {
	t.Helper()
	raw, err := json.Marshal(fact)
	if err != nil {
		t.Fatal(err)
	}
	return interview.ControlEvent{Type: "runtime.coverage.updated", Payload: raw}
}

func TestOnlyWhatTheCandidateSaidCanBeCitedAsTheirAnswer(t *testing.T) {
	corrected := spokenSegment("c2", "candidate", "a queue, not a log")
	corrected.Type = "transcript.segment.corrected"
	authored := interview.CandidateSegmentIDs([]interview.ControlEvent{
		spokenSegment("i1", "interviewer", "Tell me about a system."),
		spokenSegment("c1", "candidate", "A queue."),
		corrected,
		{EventID: "x", Type: "transcript.segment.final", Payload: json.RawMessage(`not json`)},
		{EventID: "b", Type: "turn.boundary", Payload: json.RawMessage(`{"speaker":"candidate"}`)},
	})
	if len(authored) != 2 || !authored["c1"] || !authored["c2"] {
		t.Fatalf("authored = %v, want the candidate's two segments alone", authored)
	}
}

func TestTheQuestionsAskedAreTheInterviewersOwnWordsInOrder(t *testing.T) {
	asked := interview.QuestionsAsked([]interview.ControlEvent{
		spokenSegment("i1", "interviewer", "Tell me about a system."),
		spokenSegment("c1", "candidate", "A queue."),
		spokenSegment("i2", "interviewer", ""),
		spokenSegment("i3", "interviewer", "Why a queue?"),
	})
	if len(asked) != 2 || asked[0] != "Tell me about a system." || asked[1] != "Why a queue?" {
		t.Fatalf("asked = %q", asked)
	}
}

func TestTheFirstQuestionOnAnItemIsOwedAndOnlyTheRestAreProbes(t *testing.T) {
	events := []interview.ControlEvent{
		ledgerFact(t, interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 2}),
		ledgerFact(t, interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 5}),
		ledgerFact(t, interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 8}),
		ledgerFact(t, interview.CoverageEvent{ItemID: "elsewhere", Kind: "offered", Cursor: 9}),
		ledgerFact(t, interview.CoverageEvent{ItemID: "systems-design", Kind: "explored", Dimension: "tradeoffs"}),
	}
	limit, probes := interview.FollowUpsFrom(runtimePlan(t), events)
	if limit != 2 {
		t.Fatalf("limit = %d, want the plan's tightest bound", limit)
	}
	if len(probes) != 1 || probes["systems-design"] != 2 {
		t.Fatalf("probes = %v, want two beyond the owed question, and none for an item asked once", probes)
	}
}

func TestTheLedgerIsFoldedFromTheTimelineAndAFactItCannotTakeIsPassed(t *testing.T) {
	ledger := interview.CoverageFrom(runtimePlan(t), []interview.ControlEvent{
		ledgerFact(t, interview.CoverageEvent{ItemID: "systems-design", Kind: "offered", Cursor: 2}),
		// A response before an offer would be refused; here it follows one.
		ledgerFact(t, interview.CoverageEvent{ItemID: "systems-design", Kind: "responded", Cursor: 4}),
		// Validated when accepted, so a refusal here is the fold's bug and
		// not a reason to fail an interview somebody is sitting in.
		ledgerFact(t, interview.CoverageEvent{ItemID: "elsewhere", Kind: "explored", Dimension: "d"}),
		{Type: "runtime.coverage.updated", Payload: json.RawMessage(`not json`)},
	})
	item := ledger.Items()[0]
	if item.Status != interview.CoverageResponseReceived || item.OfferedAtCursor != 2 || item.RespondedAtCursor != 4 {
		t.Fatalf("item = %+v", item)
	}
}

func TestAnAcceptedProposalRecordsAskingAsAnOpportunityAndNotAsCoverage(t *testing.T) {
	ledger := coverageLedger(t)
	facts := interview.CoverageFacts(interview.ActionProposal{
		Action: interview.ActionAskQuestion, BasedOnCursor: 3,
		CoverageTargets: []interview.CoverageTarget{{ItemID: "systems-design"}},
	}, ledger, nil)

	if len(facts) != 1 || facts[0].Kind != "offered" || facts[0].Cursor != 3 {
		t.Fatalf("facts = %+v, want one offered opportunity", facts)
	}
	if got := ledger.Items()[0].Status; got != interview.CoverageOpportunityOffered {
		t.Fatalf("status = %s", got)
	}
}

func TestAFollowUpOnAnOfferedItemSpendsAProbe(t *testing.T) {
	ledger := coverageLedger(t)
	mustOffer(t, ledger, "systems-design", 3)
	target := []interview.CoverageTarget{{ItemID: "systems-design"}}

	followUp := interview.CoverageFacts(interview.ActionProposal{
		Action: interview.ActionFollowUp, BasedOnCursor: 6, CoverageTargets: target,
	}, ledger, nil)
	if len(followUp) != 1 || followUp[0].Kind != "followed_up" {
		t.Fatalf("follow-up facts = %+v", followUp)
	}
	// A second ordinary question on the same item records nothing: it was
	// already offered, and only a follow-up is counted against the bound.
	again := interview.CoverageFacts(interview.ActionProposal{
		Action: interview.ActionAskQuestion, BasedOnCursor: 7, CoverageTargets: target,
	}, ledger, nil)
	if len(again) != 0 {
		t.Fatalf("re-asking recorded %+v", again)
	}
}

func TestAnExplorationMustCiteTheCandidatesOwnWords(t *testing.T) {
	ledger := coverageLedger(t)
	mustOffer(t, ledger, "systems-design", 3)
	mustRespond(t, ledger, "systems-design", 5)
	update := func(evidence string) interview.ActionProposal {
		return interview.ActionProposal{CoverageUpdates: []interview.CoverageUpdate{{
			ItemID: "systems-design", Dimension: "tradeoffs", Status: interview.ExplorationAddressed,
			EvidenceSegmentIDs: []string{evidence},
		}}}
	}
	authored := map[string]bool{"c1": true}

	if facts := interview.CoverageFacts(update("i1"), ledger, authored); len(facts) != 0 {
		t.Fatalf("the interviewer's own question was taken as evidence: %+v", facts)
	}
	facts := interview.CoverageFacts(update("c1"), ledger, authored)
	if len(facts) != 1 || facts[0].Kind != "explored" || facts[0].Dimension != "tradeoffs" {
		t.Fatalf("facts = %+v, want the exploration recorded", facts)
	}
}

func TestADeclineIsRecordedAgainstTheItemStillOpen(t *testing.T) {
	ledger := coverageLedger(t)
	mustOffer(t, ledger, "systems-design", 3)
	facts := interview.CoverageFacts(interview.ActionProposal{
		Action:         interview.ActionAskQuestion,
		Interpretation: &interview.AnswerInterpretation{Intent: interview.IntentDecline},
	}, ledger, nil)
	if len(facts) != 1 || facts[0].Kind != "declined" || facts[0].ItemID != "systems-design" {
		t.Fatalf("facts = %+v, want the open item declined", facts)
	}
}
