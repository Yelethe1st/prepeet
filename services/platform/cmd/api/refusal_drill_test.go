package main

import (
	"sync"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The local refusal drill (ADR-0030's live validation). It lets a person
// watch the agent's recovery on the real stack on the first try: after a set
// number of the model's questions in a session, the next two are refused, so
// the reconsideration is refused too and the plan's question follows.

func accepted() interview.ProposalOutcome {
	return interview.ProposalOutcome{Result: interview.ProposalAccepted}
}

func modelQuestion() interview.ActionProposal {
	return interview.ActionProposal{
		Action:     interview.ActionAskQuestion,
		Provenance: interview.ModelProvenance{Route: "interviewer-primary"},
	}
}

func TestTheDrillRefusesTheTwoQuestionsAfterTheOnesItAdmits(t *testing.T) {
	t.Parallel()

	drill := newRefusalDrill(2)
	var results []interview.ProposalResult
	for range 6 {
		results = append(results, drill.apply("ses-1", modelQuestion(), accepted()).Result)
	}

	want := []interview.ProposalResult{
		interview.ProposalAccepted, interview.ProposalAccepted,
		interview.ProposalTerminal, interview.ProposalTerminal,
		// Once per session: after the drill the interview carries on.
		interview.ProposalAccepted, interview.ProposalAccepted,
	}
	for i := range want {
		if results[i] != want[i] {
			t.Fatalf("results = %v, want %v", results, want)
		}
	}
}

func TestADrilledRefusalSaysWhatItIs(t *testing.T) {
	t.Parallel()

	drill := newRefusalDrill(1)
	drill.apply("ses-1", modelQuestion(), accepted())
	refused := drill.apply("ses-1", modelQuestion(), accepted())

	// Not one of the validator's own codes, so nobody reading the record
	// mistakes a drill for a real judgement. No admissible actions are
	// named, so the agent treats the moment as one that may take a question.
	if refused.ReasonCode != reasonRefusalDrill || refused.Detail == "" || refused.Admissible != nil {
		t.Fatalf("refused = %+v", refused)
	}
}

func TestTheDrillNeverTouchesTheRecoveryItExistsToShow(t *testing.T) {
	t.Parallel()

	drill := newRefusalDrill(1)
	drill.apply("ses-1", modelQuestion(), accepted())
	recovery := modelQuestion()
	recovery.Provenance.Route = interview.RouteRecovery
	if got := drill.apply("ses-1", recovery, accepted()); got.Result != interview.ProposalAccepted {
		t.Fatalf("recovery = %+v, want it judged as the validator judged it", got)
	}
}

func TestTheDrillLeavesWordsNoModelChoseAlone(t *testing.T) {
	t.Parallel()

	// Disclosures are pinned words owed to the candidate, and waiting and
	// ending are not questions. Refusing them would test something else.
	drill := newRefusalDrill(1)
	for _, action := range []interview.ActionKind{
		interview.ActionGiveObligedDisclosure, interview.ActionWait, interview.ActionEndSession,
	} {
		proposal := modelQuestion()
		proposal.Action = action
		if got := drill.apply("ses-1", proposal, accepted()); got.Result != interview.ProposalAccepted {
			t.Fatalf("%s = %+v", action, got)
		}
	}
	// None of them counted towards the drill.
	if got := drill.apply("ses-1", modelQuestion(), accepted()); got.Result != interview.ProposalAccepted {
		t.Fatalf("first question = %+v, want admitted", got)
	}
}

func TestTheDrillDoesNotOverruleARealRefusal(t *testing.T) {
	t.Parallel()

	drill := newRefusalDrill(1)
	real := interview.ProposalOutcome{Result: interview.ProposalStaleRecompute, ReasonCode: interview.RefusalStaleCursor}
	if got := drill.apply("ses-1", modelQuestion(), real); got.Result != real.Result || got.ReasonCode != real.ReasonCode {
		t.Fatalf("got %+v, want the validator's own outcome", got)
	}
	// And a refused proposal does not count as one admitted.
	if got := drill.apply("ses-1", modelQuestion(), accepted()); got.Result != interview.ProposalAccepted {
		t.Fatalf("first admitted = %+v", got)
	}
}

func TestEachSessionHasItsOwnDrill(t *testing.T) {
	t.Parallel()

	drill := newRefusalDrill(1)
	drill.apply("ses-1", modelQuestion(), accepted())
	if got := drill.apply("ses-2", modelQuestion(), accepted()); got.Result != interview.ProposalAccepted {
		t.Fatalf("another session's first question = %+v", got)
	}
}

func TestAnUnsetDrillChangesNothing(t *testing.T) {
	t.Parallel()

	drill := newRefusalDrill(0)
	for range 5 {
		if got := drill.apply("ses-1", modelQuestion(), accepted()); got.Result != interview.ProposalAccepted {
			t.Fatalf("got %+v from a drill that is off", got)
		}
	}
	if drill.Enabled() {
		t.Fatal("a drill of zero reports itself on")
	}
}

func TestTheDrillIsSafeAcrossRequests(t *testing.T) {
	t.Parallel()

	// Proposals arrive on concurrent requests; the count must not race.
	drill := newRefusalDrill(10)
	var wait sync.WaitGroup
	for range 10 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			drill.apply("ses-1", modelQuestion(), accepted())
		}()
	}
	wait.Wait()
	if got := drill.apply("ses-1", modelQuestion(), accepted()); got.Result != interview.ProposalTerminal {
		t.Fatalf("the eleventh = %+v, want the drill's refusal", got)
	}
}

func TestANilDrillIsOff(t *testing.T) {
	t.Parallel()

	var drill *refusalDrill
	if got := drill.apply("ses-1", modelQuestion(), accepted()); got.Result != interview.ProposalAccepted {
		t.Fatalf("got %+v from no drill", got)
	}
}
