package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// The workspace's interview plan library.
//
// A plan decides what a candidate is asked, which makes this the surface with
// the largest gap between how ordinary it looks and what it does. Editing a
// number here changes what every future candidate on that plan is asked, and
// the change is invisible in the document: a stage taking three competencies
// looks the same whether the roles it serves hold three or four.
//
// So the review travels with everything. A draft carries what sitting it would
// be like, a refusal carries the findings that caused it, and the preview
// endpoint exists so an author sees the consequence before they commit to it
// rather than after.

// PlanLibraryReads is what this surface needs of the composition in cmd.
//
// The library, the registry and the context that judges plan bodies meet
// there and nowhere else, which is why the port is declared here and
// implemented there.
type PlanLibraryReads interface {
	ListPlans(ctx context.Context, tenantID string) ([]PlanVersion, error)
	DraftPlan(ctx context.Context, tenantID, authorID string, draft PlanDraft) (PlanVersion, error)
	ReviewPlanBody(ctx context.Context, body json.RawMessage) (PlanReview, error)
	AdvancePlan(ctx context.Context, tenantID, actorID, planID, step string) (PlanVersion, error)
}

// PlanDraft is what an author supplies.
type PlanDraft struct {
	Reference     string
	Version       string
	SchemaVersion string
	Body          json.RawMessage
}

// PlanVersion is one version of one plan as this surface serves it.
type PlanVersion struct {
	PlanID      string
	Reference   string
	Version     string
	Digest      string
	Status      string
	Template    bool
	Body        json.RawMessage
	DraftedBy   string
	DraftedAt   time.Time
	PublishedBy string
	PublishedAt *time.Time
	Review      *PlanReview
}

// PlanReview is what sitting a plan would be like.
type PlanReview struct {
	Version          string
	Blocked          bool
	RolesBound       []string
	ReachablePerRole map[string]int
	BudgetFraction   float64
	Findings         []PlanFinding
}

// PlanFinding is one thing worth saying about a plan.
type PlanFinding struct {
	Code     string
	Severity string
	Detail   string
}

// ErrPlanRefused is a plan the library would not write.
//
// Carried with its review, because a refusal an author cannot act on is a dead
// end, and the thing they would guess wrong about is which of several roles
// they shortchanged.
type ErrPlanRefused struct {
	Review PlanReview
	Reason string
}

func (e *ErrPlanRefused) Error() string { return e.Reason }

// ErrPlanAbsent covers absence, another workspace's plan and a platform
// template alike where the caller may not act on it.
var ErrPlanAbsent = errors.New("api: no such plan")

type planHandlers struct {
	authentication *authentication
	plans          PlanLibraryReads
}

func (h *planHandlers) caller(ctx context.Context) (Principal, *failure) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := h.authentication.rejectedSession(ctx)
		return Principal{}, &refusal
	}
	principal, err := h.authentication.identity.Authorize(ctx, presented, requiredCapabilityFrom(ctx))
	if err != nil {
		refusal := h.authentication.failed(ctx, err)
		return Principal{}, &refusal
	}
	return principal, nil
}

// ListWorkspacePlans answers the library.
func (h *planHandlers) ListWorkspacePlans(
	ctx context.Context, _ prepeetapi.ListWorkspacePlansRequestObject,
) (prepeetapi.ListWorkspacePlansResponseObject, error) {
	principal, refused := h.caller(ctx)
	if refused != nil {
		return *refused, nil
	}
	plans, err := h.plans.ListPlans(ctx, principal.ActiveTenantID)
	if err != nil {
		return h.planFailure(ctx, err), nil
	}

	body := prepeetapi.PlanLibrary{Plans: make([]prepeetapi.PlanVersion, 0, len(plans))}
	for _, plan := range plans {
		body.Plans = append(body.Plans, planView(plan))
	}
	return prepeetapi.ListWorkspacePlans200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ListWorkspacePlans200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// DraftWorkspacePlan writes a new version, after checking what it would do.
func (h *planHandlers) DraftWorkspacePlan(
	ctx context.Context, request prepeetapi.DraftWorkspacePlanRequestObject,
) (prepeetapi.DraftWorkspacePlanResponseObject, error) {
	principal, refused := h.caller(ctx)
	if refused != nil {
		return *refused, nil
	}
	encoded, err := json.Marshal(request.Body.Body)
	if err != nil {
		return h.planFailure(ctx, err), nil
	}

	drafted, err := h.plans.DraftPlan(ctx, principal.ActiveTenantID, principal.UserID, PlanDraft{
		Reference: request.Body.Reference, Version: request.Body.Version,
		SchemaVersion: request.Body.SchemaVersion, Body: encoded,
	})
	if err != nil {
		return h.planFailure(ctx, err), nil
	}
	return prepeetapi.DraftWorkspacePlan201JSONResponse{
		Body:    planView(drafted),
		Headers: prepeetapi.DraftWorkspacePlan201ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ReviewWorkspacePlan answers what a plan would do, writing nothing.
func (h *planHandlers) ReviewWorkspacePlan(
	ctx context.Context, request prepeetapi.ReviewWorkspacePlanRequestObject,
) (prepeetapi.ReviewWorkspacePlanResponseObject, error) {
	if _, refused := h.caller(ctx); refused != nil {
		return *refused, nil
	}
	encoded, err := json.Marshal(request.Body.Body)
	if err != nil {
		return h.planFailure(ctx, err), nil
	}

	review, err := h.plans.ReviewPlanBody(ctx, encoded)
	if err != nil {
		return h.planFailure(ctx, err), nil
	}
	return prepeetapi.ReviewWorkspacePlan200JSONResponse{
		Body:    reviewView(review),
		Headers: prepeetapi.ReviewWorkspacePlan200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// AdvanceWorkspacePlan moves a plan along its lifecycle.
func (h *planHandlers) AdvanceWorkspacePlan(
	ctx context.Context, request prepeetapi.AdvanceWorkspacePlanRequestObject,
) (prepeetapi.AdvanceWorkspacePlanResponseObject, error) {
	principal, refused := h.caller(ctx)
	if refused != nil {
		return *refused, nil
	}
	moved, err := h.plans.AdvancePlan(ctx, principal.ActiveTenantID, principal.UserID,
		request.PlanID.String(), string(request.Body.Step))
	if err != nil {
		return h.planFailure(ctx, err), nil
	}
	return prepeetapi.AdvanceWorkspacePlan200JSONResponse{
		Body:    planView(moved),
		Headers: prepeetapi.AdvanceWorkspacePlan200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// planFailure translates the library's refusals.
//
// A refused plan is a validation failure carrying its findings rather than a
// bare 422: the author has to be told which roles they shortchanged, and a
// message with nothing attached would send them back to guess.
func (h *planHandlers) planFailure(ctx context.Context, err error) failure {
	base := h.authentication.failed(ctx, err)

	var refusal *ErrPlanRefused
	if errors.As(err, &refusal) {
		base.status = http.StatusUnprocessableEntity
		base.code = "PLAN_REFUSED"
		base.message = refusal.Reason
		return base
	}
	if errors.Is(err, ErrPlanAbsent) {
		base.status = http.StatusNotFound
		base.code = string(prepeetapi.NOTFOUND)
		base.message = "There is no plan at that identifier."
	}
	return base
}

func planView(plan PlanVersion) prepeetapi.PlanVersion {
	view := prepeetapi.PlanVersion{
		PlanID:    campaignUUID(plan.PlanID),
		Reference: plan.Reference,
		Version:   plan.Version,
		Digest:    plan.Digest,
		Status:    prepeetapi.PlanVersionStatus(plan.Status),
		Template:  plan.Template,
		DraftedBy: campaignUUID(plan.DraftedBy),
	}
	view.DraftedAt = plan.DraftedAt
	if plan.PublishedBy != "" {
		published := campaignUUID(plan.PublishedBy)
		view.PublishedBy = &published
	}
	if plan.PublishedAt != nil {
		at := *plan.PublishedAt
		view.PublishedAt = &at
	}
	if len(plan.Body) > 0 {
		var body map[string]any
		if err := json.Unmarshal(plan.Body, &body); err == nil {
			view.Body = &body
		}
	}
	if plan.Review != nil {
		rendered := reviewView(*plan.Review)
		view.Review = &rendered
	}
	return view
}

func reviewView(review PlanReview) prepeetapi.PlanReview {
	rendered := prepeetapi.PlanReview{
		Version: review.Version,
		// Computed rather than carried from the domain, so a surface cannot
		// serve findings that block beside a flag that says otherwise.
		Blocked:    review.Blocked,
		RolesBound: review.RolesBound,
		Findings:   make([]prepeetapi.PlanFinding, 0, len(review.Findings)),
	}
	for _, finding := range review.Findings {
		rendered.Findings = append(rendered.Findings, prepeetapi.PlanFinding{
			Code:     finding.Code,
			Severity: prepeetapi.PlanFindingSeverity(finding.Severity),
			Detail:   finding.Detail,
		})
	}
	if len(review.ReachablePerRole) > 0 {
		reachable := map[string]int{}
		for role, count := range review.ReachablePerRole {
			reachable[role] = count
		}
		rendered.ReachablePerRole = &reachable
	}
	if review.BudgetFraction > 0 {
		fraction := float32(review.BudgetFraction)
		rendered.BudgetFraction = &fraction
	}
	return rendered
}

func (f failure) VisitListWorkspacePlansResponse(w http.ResponseWriter) error {
	return f.write(w)
}

func (f failure) VisitDraftWorkspacePlanResponse(w http.ResponseWriter) error {
	return f.write(w)
}

func (f failure) VisitReviewWorkspacePlanResponse(w http.ResponseWriter) error {
	return f.write(w)
}

func (f failure) VisitAdvanceWorkspacePlanResponse(w http.ResponseWriter) error {
	return f.write(w)
}
