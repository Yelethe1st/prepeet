package tenantadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The workspace's interview plans, as a surface over the artifact registry.
//
// The same shape as the rubric library and for the same reason: the registry
// already stores versioned, digest-identified, immutable artifacts with a
// lifecycle, a separation of duties on publication and a rollback path, and a
// plan is one of its types. A second version history here would be a second
// answer to "what is version 2.1.0 of this plan", and the second answer is the
// one that drifts.
//
// So this library decides what a workspace may do with a plan and the registry
// decides what a version is. There is no edit: a change is a fresh draft of
// the same reference at a new version, which is the only shape either side
// accepts.
//
// What is different from rubrics is the validating step, and it is the reason
// this library is worth having rather than a generic one. A plan decides what
// a candidate is asked, so an author can produce a technically valid plan that
// treats two roles unequally, or that discharges two obligations with the same
// words, without any of it being visible in the document they typed. The
// review answers that, and it answers it while they are authoring rather than
// at a publication meeting.

// PlanArtifactType is the registry type this library owns.
const PlanArtifactType = "plan"

// Plan library refusals.
var (
	// ErrPlanInvalid means the body is not a plan the controller could run.
	// Nothing is written: the registry deletes nothing past a draft, so an
	// unrunnable version would be a row somebody has to explain forever.
	ErrPlanInvalid = errors.New("tenantadmin: PLAN_INVALID: that is not a runnable interview plan")
	// ErrPlanHarmful means the plan runs and should not be sat. Separate from
	// invalid because the author's next move is different: an invalid plan is
	// fixed by correcting the document, a harmful one by changing what the
	// interview does to somebody.
	ErrPlanHarmful = errors.New("tenantadmin: PLAN_HARMFUL: that plan would not treat candidates equally")
	// ErrPlanInUse refuses removing a plan a running campaign resolves.
	ErrPlanInUse = errors.New("tenantadmin: PLAN_IN_USE: a running campaign is still using this plan")
	// ErrPlanImmutable refuses changing or discarding anything past a draft.
	ErrPlanImmutable = errors.New("tenantadmin: PLAN_IMMUTABLE: a published plan is not edited, it is superseded")
	// ErrPlanNotOwn refuses acting on the platform catalogue's plans from a
	// workspace surface. Every workspace reads them; none owns one.
	ErrPlanNotOwn = errors.New("tenantadmin: PLAN_NOT_OWN: that plan belongs to the platform catalogue")
	// ErrPlanNotFound covers absence and another workspace's plan alike.
	ErrPlanNotFound = errors.New("tenantadmin: PLAN_NOT_FOUND: no such plan")
)

// PlanHarmfulError carries the findings that refused a plan.
//
// The findings travel with the refusal rather than being fetched afterwards,
// because an author told only that their plan was refused has to guess, and
// the thing they would guess wrong about is which of several roles they
// shortchanged.
type PlanHarmfulError struct {
	Review PlanReview
}

func (e *PlanHarmfulError) Error() string {
	reasons := make([]string, 0, len(e.Review.Findings))
	for _, finding := range e.Review.Findings {
		if finding.Severity == "violation" {
			reasons = append(reasons, finding.Detail)
		}
	}
	return fmt.Sprintf("tenantadmin: PLAN_HARMFUL: %s", strings.Join(reasons, "; "))
}

// Unwrap makes every harmful refusal answer errors.Is(err, ErrPlanHarmful).
func (e *PlanHarmfulError) Unwrap() error { return ErrPlanHarmful }

// PlanInUseError names the campaigns still using a plan.
type PlanInUseError struct {
	Reference string
	Campaigns []string
}

func (e *PlanInUseError) Error() string {
	return fmt.Sprintf("tenantadmin: PLAN_IN_USE: %s is still used by %s",
		e.Reference, strings.Join(e.Campaigns, ", "))
}

// Unwrap makes every in-use refusal answer errors.Is(err, ErrPlanInUse).
func (e *PlanInUseError) Unwrap() error { return ErrPlanInUse }

// PlanFinding is one thing the review has to say about a plan.
//
// Mirrored at the port rather than imported, for the reason the rubric
// library mirrors the registry's artifact: this context must not import the
// one that reads plan bodies.
type PlanFinding struct {
	Code     string
	Severity string
	Detail   string
}

// PlanReview is what the reviewing context answered about a plan.
type PlanReview struct {
	Version          string
	RolesBound       []string
	Findings         []PlanFinding
	ReachablePerRole map[string]int
	BudgetFraction   float64
}

// Blocked answers whether this review refuses publication.
func (r PlanReview) Blocked() bool {
	for _, finding := range r.Findings {
		if finding.Severity == "violation" {
			return true
		}
	}
	return false
}

// PlanReviewer decides whether a body is a plan, and what sitting it would be
// like.
//
// Two answers rather than one. The error is a refusal: the body is not a plan
// the controller can run at all. The review is advice and refusal together,
// and the library reads its severities rather than deciding them, because what
// counts as harmful is the reading context's judgement and not this one's.
//
// Injected for the same reason the rubric library injects its validator: the
// check belongs to the context that reads the type, and writing a second plan
// schema here would be the same mistake as writing a second version history.
type PlanReviewer interface {
	Review(ctx context.Context, body json.RawMessage) (PlanReview, error)
}

// PlanUsage answers whether a running campaign still needs a plan.
type PlanUsage interface {
	InUse(ctx context.Context, tenantID, reference string) ([]string, error)
}

// PlanDraft is what an author supplies.
type PlanDraft struct {
	Reference     string
	Version       string
	SchemaVersion string
	Body          json.RawMessage
}

// PlanVersion is one version of one plan, in the library's words.
type PlanVersion struct {
	ArtifactID string
	Reference  string
	Version    string
	Digest     string
	Status     string
	Body       json.RawMessage
	// Template marks the platform catalogue's plans, which every workspace
	// may read and build on and none may change.
	Template    bool
	DraftedBy   string
	DraftedAt   time.Time
	PublishedBy string
	PublishedAt *time.Time
	// Review is what sitting this plan would be like, attached to the version
	// it describes. Carried on a draft so an author sees the observations they
	// are choosing to keep.
	Review PlanReview
}

// PlanLibrary is the workspace's surface over the artifact registry.
type PlanLibrary struct {
	registry Registry
	reviewer PlanReviewer
	usage    PlanUsage
}

// NewPlanLibrary wires the library over its three ports.
func NewPlanLibrary(registry Registry, reviewer PlanReviewer, usage PlanUsage) *PlanLibrary {
	return &PlanLibrary{registry: registry, reviewer: reviewer, usage: usage}
}

// Draft writes a new plan version, after checking what sitting it would be
// like.
//
// This is also how a published plan is revised: there is no edit. A change is
// a draft of the same reference at a new version.
//
// A plan with a violation is refused here rather than at publication, and the
// findings travel with the refusal. Refusing later would mean the registry
// holds a row nobody can remove, describing an interview nobody should run,
// which somebody has to explain every time they read the version history.
func (l *PlanLibrary) Draft(ctx context.Context, tenantID, authorID string, draft PlanDraft) (PlanVersion, error) {
	review, err := l.reviewer.Review(ctx, draft.Body)
	if err != nil {
		return PlanVersion{}, fmt.Errorf("%w: %v", ErrPlanInvalid, err)
	}
	if review.Blocked() {
		return PlanVersion{}, &PlanHarmfulError{Review: review}
	}

	created, err := l.registry.CreateDraft(ctx, ArtifactDraft{
		Type: PlanArtifactType, Reference: draft.Reference, Version: draft.Version,
		SchemaVersion: draft.SchemaVersion, Body: draft.Body,
		TenantID: tenantID, CreatedBy: authorID,
	})
	if err != nil {
		return PlanVersion{}, fmt.Errorf("tenantadmin: drafting the plan: %w", err)
	}
	version := asPlanVersion(created)
	// The observations ride back with the draft, because they are what the
	// author is choosing to keep and this is the only moment they are choosing.
	version.Review = review
	return version, nil
}

// SubmitForApproval moves a draft into validation, which is the step that
// makes a plan somebody else's to look at rather than the author's to keep
// redrafting.
func (l *PlanLibrary) SubmitForApproval(ctx context.Context, tenantID, artifactID string) (PlanVersion, error) {
	return l.advance(ctx, tenantID, artifactID, "validating")
}

// Approve marks a validated plan ready to publish.
//
// The review runs again against the stored body rather than trusting the one
// taken at drafting. The catalogue can move between drafting and approval, and
// a plan that reached every role's competencies last week may not reach them
// against a role somebody has since added a competency to. Approving on a
// stale review would publish that.
func (l *PlanLibrary) Approve(ctx context.Context, tenantID, artifactID string) (PlanVersion, error) {
	artifact, err := l.own(ctx, tenantID, artifactID)
	if err != nil {
		return PlanVersion{}, err
	}
	review, err := l.reviewer.Review(ctx, artifact.Body)
	if err != nil {
		return PlanVersion{}, fmt.Errorf("%w: %v", ErrPlanInvalid, err)
	}
	if review.Blocked() {
		return PlanVersion{}, &PlanHarmfulError{Review: review}
	}

	moved, err := l.registry.Transition(ctx, artifact, "approved")
	if err != nil {
		return PlanVersion{}, fmt.Errorf("tenantadmin: approving the plan: %w", err)
	}
	version := asPlanVersion(moved)
	version.Review = review
	return version, nil
}

// Publish makes a plan the one new campaigns resolve.
//
// Nothing already running changes: campaigns pin a digest, and publication
// moves only the pointer.
func (l *PlanLibrary) Publish(ctx context.Context, tenantID, publisherID, artifactID string) (PlanVersion, error) {
	artifact, err := l.own(ctx, tenantID, artifactID)
	if err != nil {
		return PlanVersion{}, err
	}
	published, err := l.registry.Publish(ctx, artifact, publisherID)
	if err != nil {
		return PlanVersion{}, fmt.Errorf("tenantadmin: publishing the plan: %w", err)
	}
	return asPlanVersion(published), nil
}

// History returns every version of one plan, with who published each and when.
func (l *PlanLibrary) History(ctx context.Context, tenantID, reference string) ([]PlanVersion, error) {
	versions, err := l.registry.Versions(ctx, reference, tenantID)
	if err != nil {
		return nil, fmt.Errorf("tenantadmin: reading the plan's history: %w", err)
	}
	history := make([]PlanVersion, 0, len(versions))
	for _, version := range versions {
		history = append(history, asPlanVersion(version))
	}
	return history, nil
}

// List returns the workspace's plans and the platform's templates.
//
// Both, because the templates are what a new workspace starts from and hiding
// them would leave the library empty for exactly the people who most need
// something to copy. Which is which is marked rather than implied.
func (l *PlanLibrary) List(ctx context.Context, tenantID string) ([]PlanVersion, error) {
	artifacts, err := l.registry.ListByType(ctx, PlanArtifactType, tenantID)
	if err != nil {
		return nil, fmt.Errorf("tenantadmin: listing plans: %w", err)
	}
	listed := make([]PlanVersion, 0, len(artifacts))
	for _, artifact := range artifacts {
		listed = append(listed, asPlanVersion(artifact))
	}
	return listed, nil
}

// ReviewBody answers what sitting a plan would be like, without writing
// anything.
//
// The authoring screen's own call. An author changing a number wants the
// consequence before they commit to it, and a draft written for every keystroke
// would fill the registry with versions nobody meant to keep.
func (l *PlanLibrary) ReviewBody(ctx context.Context, body json.RawMessage) (PlanReview, error) {
	review, err := l.reviewer.Review(ctx, body)
	if err != nil {
		return PlanReview{}, fmt.Errorf("%w: %v", ErrPlanInvalid, err)
	}
	return review, nil
}

// DiscardDraft removes a plan that was never published.
func (l *PlanLibrary) DiscardDraft(ctx context.Context, tenantID, actorID, artifactID string) error {
	artifact, err := l.own(ctx, tenantID, artifactID)
	if err != nil {
		return err
	}
	if artifact.Status != "draft" {
		return ErrPlanImmutable
	}
	if err := l.refusePlanWhileInUse(ctx, tenantID, artifact.Reference); err != nil {
		return err
	}
	if err := l.registry.DeleteDraft(ctx, artifactID, tenantID); err != nil {
		return fmt.Errorf("tenantadmin: discarding the draft: %w", err)
	}
	return nil
}

// Retire takes a published plan out of use without removing it.
//
// Deprecated rather than deleted, because "what was this candidate asked" has
// to stay answerable after the plan stops being offered. Refused while a
// campaign is still running against it: a campaign losing its plan mid-round
// would leave candidates part-way through an interview the workspace has said
// it no longer stands behind.
func (l *PlanLibrary) Retire(ctx context.Context, tenantID, actorID, artifactID string) error {
	artifact, err := l.own(ctx, tenantID, artifactID)
	if err != nil {
		return err
	}
	if err := l.refusePlanWhileInUse(ctx, tenantID, artifact.Reference); err != nil {
		return err
	}
	if _, err := l.registry.Transition(ctx, artifact, "deprecated"); err != nil {
		return fmt.Errorf("tenantadmin: retiring the plan: %w", err)
	}
	return nil
}

func (l *PlanLibrary) advance(ctx context.Context, tenantID, artifactID, to string) (PlanVersion, error) {
	artifact, err := l.own(ctx, tenantID, artifactID)
	if err != nil {
		return PlanVersion{}, err
	}
	moved, err := l.registry.Transition(ctx, artifact, to)
	if err != nil {
		return PlanVersion{}, fmt.Errorf("tenantadmin: moving the plan to %s: %w", to, err)
	}
	return asPlanVersion(moved), nil
}

// own reads a plan the workspace may act on.
//
// The platform catalogue's plans are readable from every workspace, which
// makes "I can see it" and "it is mine to change" two different questions.
// This answers the second, and every mutating operation goes through it.
func (l *PlanLibrary) own(ctx context.Context, tenantID, artifactID string) (ArtifactVersion, error) {
	artifact, err := l.registry.Get(ctx, artifactID, tenantID)
	if errors.Is(err, ErrRubricNotFound) || errors.Is(err, ErrPlanNotFound) {
		return ArtifactVersion{}, ErrPlanNotFound
	}
	if err != nil {
		return ArtifactVersion{}, fmt.Errorf("tenantadmin: reading the plan: %w", err)
	}
	if artifact.TenantID == "" {
		return ArtifactVersion{}, ErrPlanNotOwn
	}
	if artifact.TenantID != tenantID {
		return ArtifactVersion{}, ErrPlanNotFound
	}
	return artifact, nil
}

func (l *PlanLibrary) refusePlanWhileInUse(ctx context.Context, tenantID, reference string) error {
	campaigns, err := l.usage.InUse(ctx, tenantID, reference)
	if err != nil {
		return fmt.Errorf("tenantadmin: checking whether %s is in use: %w", reference, err)
	}
	if len(campaigns) > 0 {
		return &PlanInUseError{Reference: reference, Campaigns: campaigns}
	}
	return nil
}

// asPlanVersion projects a registry artifact into the library's words.
func asPlanVersion(artifact ArtifactVersion) PlanVersion {
	return PlanVersion{
		ArtifactID: artifact.ID, Reference: artifact.Reference, Version: artifact.Version,
		Digest: artifact.Digest, Status: artifact.Status, Body: artifact.Body,
		Template:  artifact.TenantID == "",
		DraftedBy: artifact.CreatedBy, DraftedAt: artifact.CreatedAt,
		PublishedBy: artifact.PublishedBy, PublishedAt: artifact.PublishedAt,
	}
}
