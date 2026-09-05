package main

import (
	"testing"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// The domain's vocabulary against the contract's, in the one place both are
// visible.
//
// The adapter translates by string conversion, which is the only thing it can
// do across a boundary neither side may cross. That makes an unmapped value
// silent: a status the contract has never heard of passes straight through and
// renders on a reviewer's screen as an empty or unknown enum, with nothing
// failing anywhere a developer would look.
//
// A fairness report is the wrong place for that. "indeterminate" arriving as
// an unrecognised value is a report whose answer nobody can read, about a
// campaign somebody is making hiring decisions from.

func TestEveryStatusTheDomainProducesExistsInTheContract(t *testing.T) {
	statuses, _, _ := equivalenceVocabulary()
	known := map[string]bool{
		string(prepeetapi.Equivalent):    true,
		string(prepeetapi.NotEquivalent): true,
		string(prepeetapi.Indeterminate): true,
	}
	for _, status := range statuses {
		if !known[status] {
			t.Errorf("the domain answers %q and the contract has no such status", status)
		}
	}
	if len(statuses) != len(known) {
		t.Errorf("%d statuses in the domain, %d in the contract", len(statuses), len(known))
	}
}

func TestEveryCauseTheDomainProducesExistsInTheContract(t *testing.T) {
	// The cause is what decides the remedy, so a cause that does not render is
	// a finding a reviewer cannot act on.
	_, causes, _ := equivalenceVocabulary()
	known := map[string]bool{
		string(prepeetapi.ControllerOrPlan):  true,
		string(prepeetapi.TechnicalIncident): true,
		string(prepeetapi.CandidateDecision): true,
		string(prepeetapi.IncomparablePlans): true,
		string(prepeetapi.MissingData):       true,
	}
	for _, cause := range causes {
		if !known[cause] {
			t.Errorf("the domain answers cause %q and the contract has no such cause", cause)
		}
	}
	if len(causes) != len(known) {
		t.Errorf("%d causes in the domain, %d in the contract", len(causes), len(known))
	}
}

func TestEveryDivergenceKindTheDomainProducesExistsInTheContract(t *testing.T) {
	_, _, kinds := equivalenceVocabulary()
	known := map[string]bool{
		string(prepeetapi.PlanDiffers):        true,
		string(prepeetapi.RequiredItemMissed): true,
		string(prepeetapi.ExplainedShortfall): true,
		string(prepeetapi.FollowUpsUnbounded): true,
		string(prepeetapi.SessionUnreadable):  true,
	}
	for _, kind := range kinds {
		if !known[kind] {
			t.Errorf("the domain answers kind %q and the contract has no such kind", kind)
		}
	}
	if len(kinds) != len(known) {
		t.Errorf("%d kinds in the domain, %d in the contract", len(kinds), len(known))
	}
}
