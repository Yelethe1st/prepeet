package config_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

// ADR-0025: production runs the practice profile until screening's exit
// conditions are met. Everywhere else defaults to screening so every path
// stays exercised, and a misspelt profile stops the process.

func TestTheProfileDefaultsToScreening(t *testing.T) {
	t.Parallel()

	got, err := config.Load(lookupFrom(map[string]string{}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Profile != config.ProfileScreening {
		t.Fatalf("Profile = %q, want screening", got.Profile)
	}
}

func TestThePracticeProfileIsRead(t *testing.T) {
	t.Parallel()

	got, err := config.Load(lookupFrom(map[string]string{"PREPEET_PROFILE": "practice"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Profile != config.ProfilePractice || got.Profile.OffersScreening() {
		t.Fatalf("Profile = %q, want practice, which offers no screening", got.Profile)
	}
}

func TestAnUnknownProfileStopsTheProcess(t *testing.T) {
	t.Parallel()

	if _, err := config.Load(lookupFrom(map[string]string{"PREPEET_PROFILE": "practise"})); err == nil {
		t.Fatal("Load accepted an unknown profile; a typo must not quietly mean screening")
	}
}

func TestTheZeroProfileOffersScreening(t *testing.T) {
	t.Parallel()

	// A ServerConfig built without a profile, as every existing test builds
	// one, behaves as it always did.
	var unset config.Profile
	if !unset.OffersScreening() {
		t.Fatal("the zero profile must behave as screening")
	}
}
