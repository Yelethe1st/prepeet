package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
)

// The plan library, joined to the surface that serves it.
//
// Two vocabularies meet here and neither side may import the other, so the
// translation is mechanical and the refusals are the interesting part: the
// library's reasons are what an author has to act on, and a refusal that
// arrived as a bare error would send them back to guess which of several roles
// they shortchanged.

// planLibraryAdapter serves the workspace's plans.
type planLibraryAdapter struct {
	library *tenantadmin.PlanLibrary
}

func newPlanLibraryAdapter(library *tenantadmin.PlanLibrary) planLibraryAdapter {
	return planLibraryAdapter{library: library}
}

func (a planLibraryAdapter) ListPlans(ctx context.Context, tenantID string) ([]api.PlanVersion, error) {
	versions, err := a.library.List(ctx, tenantID)
	if err != nil {
		return nil, a.refusal(err)
	}
	listed := make([]api.PlanVersion, 0, len(versions))
	for _, version := range versions {
		listed = append(listed, planVersionView(version))
	}
	return listed, nil
}

func (a planLibraryAdapter) DraftPlan(
	ctx context.Context, tenantID, authorID string, draft api.PlanDraft,
) (api.PlanVersion, error) {
	version, err := a.library.Draft(ctx, tenantID, authorID, tenantadmin.PlanDraft{
		Reference: draft.Reference, Version: draft.Version,
		SchemaVersion: draft.SchemaVersion, Body: draft.Body,
	})
	if err != nil {
		return api.PlanVersion{}, a.refusal(err)
	}
	return planVersionView(version), nil
}

func (a planLibraryAdapter) ReviewPlanBody(
	ctx context.Context, body json.RawMessage,
) (api.PlanReview, error) {
	review, err := a.library.ReviewBody(ctx, body)
	if err != nil {
		return api.PlanReview{}, a.refusal(err)
	}
	return planReviewView(review), nil
}

// AdvancePlan moves a plan one step along its lifecycle.
//
// One entry point rather than four, because they are one lifecycle and a
// caller with four would have to know the order. An unknown step is refused
// rather than ignored: a request nobody understands must not answer with the
// plan unchanged and a 200, which reads as success.
func (a planLibraryAdapter) AdvancePlan(
	ctx context.Context, tenantID, actorID, planID, step string,
) (api.PlanVersion, error) {
	var version tenantadmin.PlanVersion
	var err error
	switch step {
	case "submit":
		version, err = a.library.SubmitForApproval(ctx, tenantID, planID)
	case "approve":
		version, err = a.library.Approve(ctx, tenantID, planID)
	case "publish":
		// The registry refuses a publish whose actor drafted the version,
		// whatever this adapter allows: separation of duties is structural
		// rather than a rule this layer could soften.
		version, err = a.library.Publish(ctx, tenantID, actorID, planID)
	case "retire":
		if err := a.library.Retire(ctx, tenantID, actorID, planID); err != nil {
			return api.PlanVersion{}, a.refusal(err)
		}
		return api.PlanVersion{PlanID: planID, Status: "deprecated"}, nil
	default:
		return api.PlanVersion{}, &api.ErrPlanRefused{
			Reason: fmt.Sprintf("%q is not a step in a plan's lifecycle", step),
		}
	}
	if err != nil {
		return api.PlanVersion{}, a.refusal(err)
	}
	return planVersionView(version), nil
}

// refusal turns the library's errors into the surface's.
//
// The findings travel with a harmful refusal, because that is the only refusal
// an author cannot work out for themselves: an invalid plan says what does not
// parse, and an in-use refusal names the campaigns, but "this plan treats
// candidates unequally" is useless without saying between which roles.
func (a planLibraryAdapter) refusal(err error) error {
	var harmful *tenantadmin.PlanHarmfulError
	if errors.As(err, &harmful) {
		return &api.ErrPlanRefused{
			Review: planReviewView(harmful.Review),
			Reason: "This plan would not offer every candidate the same interview. " +
				"The findings say which roles and why.",
		}
	}

	var inUse *tenantadmin.PlanInUseError
	if errors.As(err, &inUse) {
		return &api.ErrPlanRefused{
			Reason: fmt.Sprintf(
				"This plan is still being used by %d campaign(s), which would lose "+
					"their interview part-way through: %v",
				len(inUse.Campaigns), inUse.Campaigns),
		}
	}

	switch {
	case errors.Is(err, tenantadmin.ErrPlanInvalid):
		return &api.ErrPlanRefused{Reason: err.Error()}
	case errors.Is(err, tenantadmin.ErrPlanImmutable):
		return &api.ErrPlanRefused{
			Reason: "A published plan is not edited. Draft a new version of the same plan instead.",
		}
	case errors.Is(err, tenantadmin.ErrPlanNotOwn):
		// Absent rather than forbidden. A workspace may read the platform's
		// plans and may not change one, and saying "you may not" would
		// invite somebody to look for the way.
		return api.ErrPlanAbsent
	case errors.Is(err, tenantadmin.ErrPlanNotFound):
		return api.ErrPlanAbsent
	}
	return err
}

func planVersionView(version tenantadmin.PlanVersion) api.PlanVersion {
	view := api.PlanVersion{
		PlanID: version.ArtifactID, Reference: version.Reference,
		Version: version.Version, Digest: version.Digest, Status: version.Status,
		Template: version.Template, Body: version.Body,
		DraftedBy: version.DraftedBy, DraftedAt: version.DraftedAt,
		PublishedBy: version.PublishedBy, PublishedAt: version.PublishedAt,
	}
	// The review rides only where one was taken. An empty review rendered
	// beside a published plan would read as "nothing wrong with it", when the
	// truth is that nobody asked at that moment.
	if version.Review.Version != "" {
		reviewed := planReviewView(version.Review)
		view.Review = &reviewed
	}
	return view
}

func planReviewView(review tenantadmin.PlanReview) api.PlanReview {
	rendered := api.PlanReview{
		Version: review.Version,
		// Computed here rather than carried, so the flag and the findings
		// cannot disagree on the way out.
		Blocked:          review.Blocked(),
		RolesBound:       review.RolesBound,
		ReachablePerRole: review.ReachablePerRole,
		BudgetFraction:   review.BudgetFraction,
		Findings:         make([]api.PlanFinding, 0, len(review.Findings)),
	}
	for _, finding := range review.Findings {
		rendered.Findings = append(rendered.Findings, api.PlanFinding{
			Code: finding.Code, Severity: finding.Severity, Detail: finding.Detail,
		})
	}
	return rendered
}
