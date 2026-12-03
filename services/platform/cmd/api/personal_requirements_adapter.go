package main

import (
	"context"
	"errors"
	"strings"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// Personal requirements, composed (PRG-06).
//
// Progression owns the requirement, its resolver and its lifecycle; this
// adapter carries them to the API and turns the domain's refusals into the
// API's codes, keeping the domain's own sentence so the rule is read as it
// was written. Practice only: personal requirements have no tenant column
// and no screening meaning.
type personalRequirementsAdapter struct {
	history *progression.Store

	// sessions and catalogue answer which role the candidate last
	// practised and what that role covers, for competency suggestions.
	sessions  practiceSessions
	catalogue practiceCatalogue
	// now is injectable so an export's moment can be checked.
	now func() time.Time
}

var _ api.PersonalRequirements = personalRequirementsAdapter{}

func practiceOwner(userID string) progression.Owner {
	return progression.Owner{Mode: "practice", CandidateID: userID}
}

// MyRequirements answers every requirement at its current version.
func (p personalRequirementsAdapter) MyRequirements(ctx context.Context, userID string) ([]api.PersonalRequirementView, error) {
	requirements, err := p.history.Requirements(ctx, practiceOwner(userID))
	if err != nil {
		return nil, err
	}
	views := make([]api.PersonalRequirementView, 0, len(requirements))
	for _, requirement := range requirements {
		views = append(views, personalRequirementView(requirement))
	}
	return views, nil
}

// CreateRequirement resolves the intent and writes version 1 as a draft.
func (p personalRequirementsAdapter) CreateRequirement(ctx context.Context, userID, intent string) (api.PersonalRequirementView, error) {
	requirement, err := progression.NewRequirement(id.New().String(), strings.TrimSpace(intent))
	if err != nil {
		return api.PersonalRequirementView{}, requirementRefusal(err)
	}
	if err := p.history.CreateRequirement(ctx, practiceOwner(userID), requirement); err != nil {
		return api.PersonalRequirementView{}, requirementRefusal(err)
	}
	return p.current(ctx, userID, requirement.ID)
}

// ReviseRequirement writes the next version from a new intent.
func (p personalRequirementsAdapter) ReviseRequirement(ctx context.Context, userID, requirementID, intent string) (api.PersonalRequirementView, error) {
	existing, err := p.find(ctx, userID, requirementID)
	if err != nil {
		return api.PersonalRequirementView{}, err
	}
	revised, err := existing.Revise(strings.TrimSpace(intent))
	if err != nil {
		return api.PersonalRequirementView{}, requirementRefusal(err)
	}
	if err := p.history.ReviseRequirement(ctx, practiceOwner(userID), revised); err != nil {
		return api.PersonalRequirementView{}, requirementRefusal(err)
	}
	return p.current(ctx, userID, requirementID)
}

// SetRequirementStatus moves a requirement through its lifecycle, by the
// domain's rules: the store writes whatever it is given, so the transition
// is judged here against the requirement as it stands.
func (p personalRequirementsAdapter) SetRequirementStatus(ctx context.Context, userID, requirementID, status string) error {
	existing, err := p.find(ctx, userID, requirementID)
	if err != nil {
		return err
	}
	if err := existing.MoveTo(status); err != nil {
		return requirementRefusal(err)
	}
	return requirementRefusal(p.history.SetRequirementStatus(ctx, practiceOwner(userID), requirementID, status))
}

// EraseRequirement removes a requirement and everything recorded against it.
func (p personalRequirementsAdapter) EraseRequirement(ctx context.Context, userID, requirementID string) error {
	return requirementRefusal(p.history.EraseRequirement(ctx, practiceOwner(userID), requirementID))
}

// find answers one of the caller's requirements at its current version.
func (p personalRequirementsAdapter) find(ctx context.Context, userID, requirementID string) (progression.PersonalRequirement, error) {
	requirements, err := p.history.Requirements(ctx, practiceOwner(userID))
	if err != nil {
		return progression.PersonalRequirement{}, err
	}
	for _, requirement := range requirements {
		if requirement.ID == requirementID {
			return requirement, nil
		}
	}
	return progression.PersonalRequirement{}, api.ErrPersonalRequirementMissing
}

// current reads a requirement back as it now stands.
func (p personalRequirementsAdapter) current(ctx context.Context, userID, requirementID string) (api.PersonalRequirementView, error) {
	requirement, err := p.find(ctx, userID, requirementID)
	if err != nil {
		return api.PersonalRequirementView{}, err
	}
	return personalRequirementView(requirement), nil
}

// requirementRefusal maps the domain's refusals onto the API's, carrying
// the sentence the candidate should read. Anything else passes through.
func requirementRefusal(err error) error {
	if err == nil {
		return nil
	}
	explanation := ""
	var refusal *progression.RequirementRefusal
	if errors.As(err, &refusal) {
		explanation = refusal.Explanation
	}
	switch {
	case errors.Is(err, progression.ErrRequirementNotFound):
		return api.ErrPersonalRequirementMissing
	case errors.Is(err, progression.ErrProhibitedInference):
		return api.RequirementRefused(api.ErrRequirementProhibited, explanation)
	case errors.Is(err, progression.ErrRequirementUnclear):
		return api.RequirementRefused(api.ErrRequirementUnclear, explanation)
	case errors.Is(err, progression.ErrRequirementIncoherent):
		// A lifecycle refusal: the domain's message is its sentence.
		return api.RequirementRefused(api.ErrRequirementIncoherent, lifecycleSentence(err))
	}
	return err
}

// lifecycleSentence is the part of a lifecycle refusal a candidate reads,
// without the package prefix the domain's wrapped error carries.
func lifecycleSentence(err error) string {
	message := err.Error()
	prefix := progression.ErrRequirementIncoherent.Error() + ": "
	return strings.TrimPrefix(message, prefix)
}

func personalRequirementView(requirement progression.PersonalRequirement) api.PersonalRequirementView {
	view := api.PersonalRequirementView{
		ID: requirement.ID, Intent: requirement.Intent, Status: requirement.Status,
		Version: requirement.Version, Reframing: requirement.Reframing,
		Prohibited: requirement.Prohibited, CreatedAt: requirement.CreatedAt,
		Criteria: make([]api.RequirementCriterionView, 0, len(requirement.Criteria)),
	}
	for _, criterion := range requirement.Criteria {
		view.Criteria = append(view.Criteria, api.RequirementCriterionView{
			ID: criterion.ID, Statement: criterion.Statement, Observable: criterion.Observable,
		})
	}
	return view
}

// RequirementMetrics measures the candidate's recorded outcomes into one
// series per requirement, criterion version, role and shape (PRG-06).
//
// Measured at read time rather than stored, so a series is always what its
// outcomes say now, and its evidence is aged from today.
func (p personalRequirementsAdapter) RequirementMetrics(ctx context.Context, userID string) ([]api.RequirementMetricView, error) {
	outcomes, err := p.history.Outcomes(ctx, practiceOwner(userID))
	if err != nil {
		return nil, err
	}
	metrics := progression.Measure(outcomes, p.clock())
	views := make([]api.RequirementMetricView, 0, len(metrics))
	if len(metrics) == 0 {
		return views, nil
	}
	// The basis named in the catalogue's words. A role or shape the
	// catalogue no longer offers keeps its identifier: the sessions still
	// happened, and dropping the series would hide them.
	roles, shapes := map[string]string{}, map[string]string{}
	if p.catalogue != nil {
		catalogue, err := p.catalogue.Catalogue(ctx, "")
		if err != nil {
			return nil, err
		}
		for _, role := range catalogue.Roles {
			roles[role.ID] = role.Title
		}
		for _, shape := range catalogue.Shapes {
			shapes[shape.ID] = shape.Name
		}
	}
	named := func(names map[string]string, id string) string {
		if name, known := names[id]; known && name != "" {
			return name
		}
		return id
	}
	for _, metric := range metrics {
		view := api.RequirementMetricView{
			RequirementID: metric.RequirementID, CriterionVersion: metric.CriterionVersion,
			RoleID: metric.RoleID, RoleTitle: named(roles, metric.RoleID),
			ShapeID: metric.ShapeID, ShapeTitle: named(shapes, metric.ShapeID),
			Definition: metric.Definition, ComparisonBasis: metric.ComparisonBasis,
			Assessed: metric.Assessed, NotAssessable: metric.NotAssessable,
			Achieved: metric.Achieved, PartiallyAchieved: metric.PartiallyReached,
			NotDemonstrated: metric.NotDemonstrated,
			Sufficiency:     metric.Sufficiency,
			FirstObservedAt: metric.FirstObserved, LastObservedAt: metric.LastObserved,
			EvidenceStanding: metric.Evidence.Standing,
		}
		// A rate only where something was assessed: the domain leaves it
		// zero otherwise, and a zero would read as never managing it.
		if metric.Assessed > 0 {
			rate := metric.Rate
			view.Rate = &rate
		}
		views = append(views, view)
	}
	return views, nil
}
