package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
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

// RequirementOutcomes answers what a practice session showed about each
// personal requirement it pinned.
func (a interviewAdapter) RequirementOutcomes(ctx context.Context, userID, sessionID string) ([]api.SessionRequirementOutcomeView, error) {
	// IAM-06: proven practice before the owner-scoped read below, which
	// would also return the candidate's screening sessions.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return nil, err
	}
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return nil, api.ErrSessionMissing
	}
	if err != nil {
		return nil, err
	}
	pinned := pinnedRequirementsOf(session.Config)
	if len(pinned) == 0 || a.history == nil {
		return []api.SessionRequirementOutcomeView{}, nil
	}
	owner := progression.Owner{Mode: "practice", CandidateID: userID}
	own, err := a.history.Requirements(ctx, owner)
	if err != nil {
		return nil, err
	}
	kept := make(map[string]bool, len(own))
	for _, requirement := range own {
		kept[requirement.ID] = true
	}
	recorded, err := a.history.Outcomes(ctx, owner)
	if err != nil {
		return nil, err
	}
	return sessionOutcomes(session.ID, pinned, kept, recorded), nil
}

// sessionOutcomes pairs each pinned requirement with this session's outcome
// for it. A requirement the candidate has erased is left out, because
// erasure removed it and everything recorded with it; one not yet judged is
// answered as unjudged rather than borrowing another session's outcome.
func sessionOutcomes(sessionID string, pinned []api.PinnedRequirementView, kept map[string]bool,
	recorded []progression.RequirementOutcome,
) []api.SessionRequirementOutcomeView {
	thisSession := make(map[string]progression.RequirementOutcome, len(recorded))
	for _, outcome := range recorded {
		if outcome.SessionID == sessionID {
			thisSession[outcome.RequirementID] = outcome
		}
	}
	views := make([]api.SessionRequirementOutcomeView, 0, len(pinned))
	for _, requirement := range pinned {
		if !kept[requirement.RequirementID] {
			continue
		}
		view := api.SessionRequirementOutcomeView{
			RequirementID: requirement.RequirementID, Version: requirement.Version,
			Intent: requirement.Intent, Criteria: requirement.Criteria,
		}
		if outcome, judged := thisSession[requirement.RequirementID]; judged {
			view.Judged = true
			view.Outcome = outcome.Outcome
			view.Reason = outcome.Reason
			view.Demonstrated = outcome.Demonstrated
			view.Missing = outcome.Missing
			view.Evidence = outcome.Evidence
			view.NextActions = outcome.NextActions
		}
		views = append(views, view)
	}
	return views
}
