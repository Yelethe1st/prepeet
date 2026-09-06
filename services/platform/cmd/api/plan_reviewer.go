package main

import (
	"context"
	"encoding/json"

	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
)

// Reviewing a tenant-authored plan against the roles it will actually serve.
//
// Three contexts meet here and nowhere else, which is why the adapter is in
// cmd: tenantadmin owns what a workspace may do with a plan, interview owns
// what a plan is and what sitting one would be like, and catalog owns the
// roles a plan is bound against. None of them may import another.
//
// The roles matter more than they look. Whether a plan is fair is not a
// property of the document: a stage taking three competencies is fine for a
// role holding three and leaves a gap in every interview for a role holding
// four. So the review is against the catalogue as it stands now, and it is
// taken again at approval rather than trusted from drafting, because a role
// somebody adds a competency to between those two moments changes the answer.

// planReviewer answers what sitting a plan would be like.
type planReviewer struct {
	catalogue *catalog.Service
}

func newPlanReviewer(catalogue *catalog.Service) planReviewer {
	return planReviewer{catalogue: catalogue}
}

// Review parses a plan and reports what it would do to the candidates who sit
// it.
//
// An error means the body is not a plan the controller could run at all. A
// review with violations means it runs and should not be sat, which is a
// different problem with a different fix, and the library keeps them apart.
func (r planReviewer) Review(
	ctx context.Context, body json.RawMessage,
) (tenantadmin.PlanReview, error) {
	plan, err := interview.ParsePlan(body)
	if err != nil {
		return tenantadmin.PlanReview{}, err
	}

	roles, err := r.roles(ctx)
	if err != nil {
		return tenantadmin.PlanReview{}, err
	}

	review := interview.ReviewPlan(plan, roles)
	return tenantadmin.PlanReview{
		Version:          review.Version,
		RolesBound:       review.RolesBound,
		Findings:         findingsFor(review),
		ReachablePerRole: review.ReachablePerRole,
		BudgetFraction:   review.BudgetFraction,
	}, nil
}

// roles reads the catalogue a plan will be bound against.
//
// The platform catalogue, untenanted, because a workspace's plan is run for
// the roles the platform offers. A workspace that could review against its own
// role list would be marking its own homework: the fairness question is
// whether candidates for the roles this plan actually serves are treated
// alike.
func (r planReviewer) roles(ctx context.Context) ([]interview.CatalogueRole, error) {
	catalogue, err := r.catalogue.Catalogue(ctx, "")
	if err != nil {
		return nil, err
	}
	roles := make([]interview.CatalogueRole, 0, len(catalogue.Roles))
	for _, role := range catalogue.Roles {
		competencies := make([]string, 0, len(role.Competencies))
		for _, name := range role.Competencies {
			competencies = append(competencies, catalog.CompetencyID(name))
		}
		roles = append(roles, interview.CatalogueRole{
			ID: role.ID, Competencies: competencies,
		})
	}
	return roles, nil
}

// findingsFor translates the review's findings into the library's words.
//
// A mechanical mapping across a boundary neither side may cross. The severity
// crosses as a string and the library reads it rather than deciding it,
// because what counts as harmful is the interview context's judgement.
func findingsFor(review interview.PlanReview) []tenantadmin.PlanFinding {
	findings := make([]tenantadmin.PlanFinding, 0, len(review.Findings))
	for _, finding := range review.Findings {
		findings = append(findings, tenantadmin.PlanFinding{
			Code:     finding.Code,
			Severity: string(finding.Severity),
			Detail:   finding.Detail,
		})
	}
	return findings
}
