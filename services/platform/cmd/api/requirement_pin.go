package main

import (
	"context"
	"encoding/json"
	"fmt"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// Personal requirements chosen for a practice session (PRG-06).
//
// The session pins each requirement as it stood when it was chosen: its
// version and criteria are what the session looks for and what its result
// is reported against. They live in the session's config, which composition
// pins into the bundle, so an edit afterwards is a new version for the next
// session rather than a change to this one.

// pinnedRequirement is one requirement as a session's config holds it.
type pinnedRequirement struct {
	RequirementID string                  `json:"requirement_id"`
	Version       int                     `json:"version"`
	Intent        string                  `json:"intent"`
	Criteria      []progression.Criterion `json:"criteria"`
}

// chosenRequirements reads the candidate's requirements and pins the chosen
// ones, or answers nothing when none were chosen.
func (a interviewAdapter) chosenRequirements(ctx context.Context, userID string, chosen []string) ([]pinnedRequirement, error) {
	if len(chosen) == 0 {
		return nil, nil
	}
	if a.history == nil {
		return nil, fmt.Errorf("choosing personal requirements: no requirement store is wired")
	}
	own, err := a.history.Requirements(ctx, progression.Owner{Mode: "practice", CandidateID: userID})
	if err != nil {
		return nil, err
	}
	return pinRequirements(own, chosen)
}

// pinRequirements pins each chosen requirement at its current version.
//
// Only an active requirement of the candidate's own: a draft has criteria
// the candidate has not confirmed, a paused one is one they asked not to be
// measured on, and an identifier not among their own is somebody else's or
// nobody's, which is refused identically so it reveals nothing.
func pinRequirements(own []progression.PersonalRequirement, chosen []string) ([]pinnedRequirement, error) {
	if len(chosen) == 0 {
		return nil, nil
	}
	byID := make(map[string]progression.PersonalRequirement, len(own))
	for _, requirement := range own {
		byID[requirement.ID] = requirement
	}
	pinned := make([]pinnedRequirement, 0, len(chosen))
	for _, requirementID := range chosen {
		requirement, found := byID[requirementID]
		if !found || requirement.Status != progression.RequirementActive {
			return nil, api.Invalid("requirement_ids", "REQUIREMENT_NOT_SELECTABLE",
				"Only an active requirement of your own can be chosen for a session. "+
					"Activate it on your requirements page first.")
		}
		pinned = append(pinned, pinnedRequirement{
			RequirementID: requirement.ID, Version: requirement.Version,
			Intent: requirement.Intent, Criteria: requirement.Criteria,
		})
	}
	return pinned, nil
}

// pinnedRequirementsOf reads a session's pinned requirements back out of its
// config, or nothing for a session that pinned none.
func pinnedRequirementsOf(config json.RawMessage) []api.PinnedRequirementView {
	var holder struct {
		Requirements []pinnedRequirement `json:"requirements"`
	}
	if err := json.Unmarshal(config, &holder); err != nil || len(holder.Requirements) == 0 {
		return nil
	}
	views := make([]api.PinnedRequirementView, 0, len(holder.Requirements))
	for _, requirement := range holder.Requirements {
		view := api.PinnedRequirementView{
			RequirementID: requirement.RequirementID, Version: requirement.Version,
			Intent:   requirement.Intent,
			Criteria: make([]api.RequirementCriterionView, 0, len(requirement.Criteria)),
		}
		for _, criterion := range requirement.Criteria {
			view.Criteria = append(view.Criteria, api.RequirementCriterionView{
				ID: criterion.ID, Statement: criterion.Statement, Observable: criterion.Observable,
			})
		}
		views = append(views, view)
	}
	return views
}
