package progression_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// Pinning chosen requirements to a session. This rule was the api's adapter's
// until the refactor, where only that binary reached it; the field refusal it
// becomes is still the adapter's, and is tested there.

func ownForPinning() []progression.PersonalRequirement {
	return []progression.PersonalRequirement{
		{ID: "r-active", Intent: "greet", Status: progression.RequirementActive, Version: 3,
			Criteria: []progression.Criterion{{ID: "greeting", Statement: "Greet.", Observable: "The first turn greets."}}},
		{ID: "r-draft", Status: progression.RequirementDraft, Version: 1},
		{ID: "r-paused", Status: progression.RequirementPaused, Version: 1},
		{ID: "r-retired", Status: progression.RequirementRetired, Version: 4},
	}
}

func TestARequirementIsPinnedAsItStandsWhenChosen(t *testing.T) {
	pinned, err := progression.PinRequirements(ownForPinning(), []string{"r-active"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pinned) != 1 || pinned[0].RequirementID != "r-active" || pinned[0].Version != 3 ||
		pinned[0].Intent != "greet" || pinned[0].Criteria[0].Observable != "The first turn greets." {
		t.Fatalf("pinned = %+v", pinned)
	}
}

func TestOnlyAnActiveRequirementOfOnesOwnIsSelectable(t *testing.T) {
	for _, chosen := range []string{"r-draft", "r-paused", "r-retired", "somebody-elses"} {
		_, err := progression.PinRequirements(ownForPinning(), []string{"r-active", chosen})
		if !errors.Is(err, progression.ErrRequirementNotSelectable) {
			t.Errorf("choosing %s: err = %v", chosen, err)
		}
	}
}

func TestChoosingNoRequirementPinsNone(t *testing.T) {
	pinned, err := progression.PinRequirements(ownForPinning(), nil)
	if err != nil || pinned != nil {
		t.Fatalf("pinned = %+v, err = %v", pinned, err)
	}
}

func TestAPinKeepsTheFieldNamesASessionConfigWasWrittenWith(t *testing.T) {
	// Sessions already composed hold these names in their config; renaming
	// one would leave every one of them unreadable.
	raw, err := json.Marshal(progression.PinnedRequirement{RequirementID: "r", Version: 2, Intent: "i"})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"requirement_id":"r","version":2,"intent":"i","criteria":null}` {
		t.Fatalf("encoded = %s", raw)
	}
}
