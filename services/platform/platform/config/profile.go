package config

import (
	"fmt"
	"slices"
)

// Profile is the operating profile a deployment runs (ADR-0025).
//
// One named state of the whole product rather than a flag per feature: under
// practice, everything that serves employers (recruiting and tenant
// administration in the contract, and screen-mode sessions) is switched off
// by construction, so production's obligations match what it actually does.
// Screening code, tests and CI keep running, which is what keeps the switch
// back a configuration change rather than a project.
type Profile string

const (
	// ProfileScreening runs everything. The default, so local, CI and
	// preview exercise every path.
	ProfileScreening Profile = "screening"
	// ProfilePractice runs the practice product alone. Production runs it
	// until ADR-0025's exit conditions for screening are met.
	ProfilePractice Profile = "practice"
)

var profiles = []Profile{ProfileScreening, ProfilePractice}

// OffersScreening answers whether employer screening is switched on. The zero
// value does, so a configuration built without a profile, as every test
// builds one, behaves exactly as it did before profiles existed.
func (p Profile) OffersScreening() bool {
	return p != ProfilePractice
}

// readNames reads the profile and checks both names a deployment is chosen
// by, so a typo in either stops the process rather than selecting different
// behaviour.
func (c *Config) readNames(lookup Lookup) error {
	c.Profile = Profile(value(lookup, "PREPEET_PROFILE", string(ProfileScreening)))
	if !slices.Contains(profiles, c.Profile) {
		return fmt.Errorf("config: PREPEET_PROFILE is %q, want one of %v", c.Profile, profiles)
	}
	if !slices.Contains(environments, c.Environment) {
		return fmt.Errorf("config: PREPEET_ENVIRONMENT is %q, want one of %v", c.Environment, environments)
	}
	return nil
}
