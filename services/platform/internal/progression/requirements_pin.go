package progression

import "errors"

// Personal requirements chosen for a practice session (PRG-06).
//
// A session pins each requirement as it stood when it was chosen: its version
// and criteria are what the session looks for and what its result is reported
// against. The pins are written into the session's config, which composition
// pins into the bundle, so an edit afterwards is a new version for the next
// session rather than a change to this one.

// ErrRequirementNotSelectable refuses a requirement that may not be chosen
// for a session. One error for every reason, so an identifier belonging to
// somebody else is refused exactly as a paused one of the candidate's own is,
// and the refusal reveals nothing about whose it was.
var ErrRequirementNotSelectable = errors.New("progression: only an active requirement of the candidate's own can be chosen")

// PinnedRequirement is one requirement as a session's config holds it.
//
// The field names are the config's, written by every session already
// composed, so they are part of a stored record and not free to change. The
// api writes them when the session is created and reads them back for the
// candidate; the worker reads them to judge the session.
type PinnedRequirement struct {
	RequirementID string      `json:"requirement_id"`
	Version       int         `json:"version"`
	Intent        string      `json:"intent"`
	Criteria      []Criterion `json:"criteria"`
}

// PinRequirements pins each chosen requirement at its current version, or
// nothing when none were chosen.
//
// Only an active requirement of the candidate's own: a draft has criteria the
// candidate has not confirmed, a paused one is one they asked not to be
// measured on, a retired one is finished with, and an identifier not among
// their own is somebody else's or nobody's.
func PinRequirements(own []PersonalRequirement, chosen []string) ([]PinnedRequirement, error) {
	if len(chosen) == 0 {
		return nil, nil
	}
	byID := make(map[string]PersonalRequirement, len(own))
	for _, requirement := range own {
		byID[requirement.ID] = requirement
	}
	pinned := make([]PinnedRequirement, 0, len(chosen))
	for _, requirementID := range chosen {
		requirement, found := byID[requirementID]
		if !found || requirement.Status != RequirementActive {
			return nil, ErrRequirementNotSelectable
		}
		pinned = append(pinned, PinnedRequirement{
			RequirementID: requirement.ID, Version: requirement.Version,
			Intent: requirement.Intent, Criteria: requirement.Criteria,
		})
	}
	return pinned, nil
}
