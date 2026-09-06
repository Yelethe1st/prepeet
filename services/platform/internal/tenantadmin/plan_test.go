package tenantadmin_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
)

// The workspace's plan library.
//
// A surface over the registry, exactly as the rubric library is, with one
// difference that is the reason it exists separately: a plan decides what a
// candidate is asked, so an author can write a technically valid plan that
// treats two roles unequally without any of it being visible in the document
// they typed.
//
// The library refuses that at drafting rather than at publication. Refusing
// later would leave the registry holding a row nobody can remove, describing
// an interview nobody should run, that somebody has to explain every time they
// read the version history.

type fakeRegistry struct {
	artifacts map[string]tenantadmin.ArtifactVersion
	created   []tenantadmin.ArtifactDraft
	deleted   []string
	nextID    int
}

func newRegistry() *fakeRegistry {
	return &fakeRegistry{artifacts: map[string]tenantadmin.ArtifactVersion{}}
}

func (r *fakeRegistry) CreateDraft(_ context.Context, draft tenantadmin.ArtifactDraft) (tenantadmin.ArtifactVersion, error) {
	r.created = append(r.created, draft)
	r.nextID++
	id := "art-" + string(rune('a'+r.nextID-1))
	version := tenantadmin.ArtifactVersion{
		ID: id, Reference: draft.Reference, Version: draft.Version,
		Digest: "sha256:" + id, Status: "draft", Body: draft.Body,
		TenantID: draft.TenantID, CreatedBy: draft.CreatedBy, CreatedAt: time.Now(),
	}
	r.artifacts[id] = version
	return version, nil
}

func (r *fakeRegistry) Get(_ context.Context, artifactID, _ string) (tenantadmin.ArtifactVersion, error) {
	version, found := r.artifacts[artifactID]
	if !found {
		return tenantadmin.ArtifactVersion{}, tenantadmin.ErrPlanNotFound
	}
	return version, nil
}

func (r *fakeRegistry) Transition(_ context.Context, artifact tenantadmin.ArtifactVersion, to string) (tenantadmin.ArtifactVersion, error) {
	artifact.Status = to
	r.artifacts[artifact.ID] = artifact
	return artifact, nil
}

func (r *fakeRegistry) Publish(_ context.Context, artifact tenantadmin.ArtifactVersion, publisherID string) (tenantadmin.ArtifactVersion, error) {
	when := time.Now()
	artifact.Status = "published"
	artifact.PublishedBy = publisherID
	artifact.PublishedAt = &when
	r.artifacts[artifact.ID] = artifact
	return artifact, nil
}

func (r *fakeRegistry) Versions(_ context.Context, reference, _ string) ([]tenantadmin.ArtifactVersion, error) {
	var out []tenantadmin.ArtifactVersion
	for _, artifact := range r.artifacts {
		if artifact.Reference == reference {
			out = append(out, artifact)
		}
	}
	return out, nil
}

func (r *fakeRegistry) ListByType(_ context.Context, _, _ string) ([]tenantadmin.ArtifactVersion, error) {
	var out []tenantadmin.ArtifactVersion
	for _, artifact := range r.artifacts {
		out = append(out, artifact)
	}
	return out, nil
}

func (r *fakeRegistry) DeleteDraft(_ context.Context, artifactID, _ string) error {
	r.deleted = append(r.deleted, artifactID)
	delete(r.artifacts, artifactID)
	return nil
}

type fakeReviewer struct {
	review tenantadmin.PlanReview
	err    error
	calls  int
}

func (f *fakeReviewer) Review(_ context.Context, _ json.RawMessage) (tenantadmin.PlanReview, error) {
	f.calls++
	return f.review, f.err
}

type fakeUsage struct{ campaigns []string }

func (f fakeUsage) InUse(_ context.Context, _, _ string) ([]string, error) {
	return f.campaigns, nil
}

func cleanReview() tenantadmin.PlanReview {
	return tenantadmin.PlanReview{
		Version: "plan-review-1", RolesBound: []string{"rl_a"},
		ReachablePerRole: map[string]int{"rl_a": 4}, BudgetFraction: 0.31,
	}
}

func harmfulReview() tenantadmin.PlanReview {
	return tenantadmin.PlanReview{
		Version: "plan-review-1", RolesBound: []string{"rl_a", "rl_b"},
		Findings: []tenantadmin.PlanFinding{{
			Code: "UNEQUAL_ACROSS_ROLES", Severity: "violation",
			Detail: "this plan reaches a different number of competencies for rl_a and rl_b",
		}},
	}
}

func observedReview() tenantadmin.PlanReview {
	return tenantadmin.PlanReview{
		Version: "plan-review-1", RolesBound: []string{"rl_a"},
		Findings: []tenantadmin.PlanFinding{{
			Code: "COMPETENCY_UNREACHABLE", Severity: "observation",
			Detail: "role rl_a has 4 competencies and this plan reaches 3",
		}},
	}
}

func aPlanDraft() tenantadmin.PlanDraft {
	return tenantadmin.PlanDraft{
		Reference: "plan/acme-screen", Version: "1.0.0", SchemaVersion: "2.0",
		Body: json.RawMessage(`{"schema_version":"2.0"}`),
	}
}

func TestAValidPlanIsDraftedAndCarriesItsReviewBack(t *testing.T) {
	registry := newRegistry()
	library := tenantadmin.NewPlanLibrary(registry, &fakeReviewer{review: cleanReview()}, fakeUsage{})

	version, err := library.Draft(context.Background(), "tenant-a", "author-1", aPlanDraft())
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	if version.Status != "draft" {
		t.Fatalf("status = %q", version.Status)
	}
	if version.Review.Version != "plan-review-1" {
		t.Fatalf("the review did not travel with the draft: %+v", version.Review)
	}
	if len(registry.created) != 1 || registry.created[0].Type != tenantadmin.PlanArtifactType {
		t.Fatalf("created = %+v", registry.created)
	}
	// The workspace owns it, so it is not a template.
	if version.Template {
		t.Fatal("a workspace's own plan was marked a platform template")
	}
}

func TestAHarmfulPlanIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	// The registry deletes nothing past a draft, and a draft nobody can
	// publish is still a row in the version history that somebody has to
	// explain. Refusing here keeps the history free of interviews nobody
	// should run.
	registry := newRegistry()
	library := tenantadmin.NewPlanLibrary(registry, &fakeReviewer{review: harmfulReview()}, fakeUsage{})

	_, err := library.Draft(context.Background(), "tenant-a", "author-1", aPlanDraft())

	if !errors.Is(err, tenantadmin.ErrPlanHarmful) {
		t.Fatalf("err = %v", err)
	}
	if len(registry.created) != 0 {
		t.Fatalf("a refused plan was written: %+v", registry.created)
	}
}

func TestARefusalCarriesTheFindingsThatCausedIt(t *testing.T) {
	// An author told only that their plan was refused has to guess, and the
	// thing they would guess wrong about is which of several roles they
	// shortchanged.
	library := tenantadmin.NewPlanLibrary(newRegistry(),
		&fakeReviewer{review: harmfulReview()}, fakeUsage{})

	_, err := library.Draft(context.Background(), "tenant-a", "author-1", aPlanDraft())

	var harmful *tenantadmin.PlanHarmfulError
	if !errors.As(err, &harmful) {
		t.Fatalf("the refusal carries no findings: %v", err)
	}
	if len(harmful.Review.Findings) != 1 {
		t.Fatalf("findings = %+v", harmful.Review.Findings)
	}
	if harmful.Review.Findings[0].Code != "UNEQUAL_ACROSS_ROLES" {
		t.Fatalf("code = %q", harmful.Review.Findings[0].Code)
	}
}

func TestAnObservationIsKeptRatherThanRefused(t *testing.T) {
	// The author's own trade-off. A plan is time-bounded and covering
	// everything may not fit; refusing it would be deciding how somebody
	// else's interview goes from a distance. What must not happen is silence,
	// so the observation rides back with the draft.
	registry := newRegistry()
	library := tenantadmin.NewPlanLibrary(registry,
		&fakeReviewer{review: observedReview()}, fakeUsage{})

	version, err := library.Draft(context.Background(), "tenant-a", "author-1", aPlanDraft())
	if err != nil {
		t.Fatalf("an observation refused a draft: %v", err)
	}
	if len(version.Review.Findings) != 1 {
		t.Fatalf("the observation did not reach the author: %+v", version.Review)
	}
	if len(registry.created) != 1 {
		t.Fatal("the draft was not written")
	}
}

func TestAnUnreadableBodyIsInvalidRatherThanHarmful(t *testing.T) {
	// Two refusals because the author's next move differs: an invalid plan is
	// fixed by correcting the document, a harmful one by changing what the
	// interview does to somebody.
	library := tenantadmin.NewPlanLibrary(newRegistry(),
		&fakeReviewer{err: errors.New("the plan does not decode")}, fakeUsage{})

	_, err := library.Draft(context.Background(), "tenant-a", "author-1", aPlanDraft())

	if !errors.Is(err, tenantadmin.ErrPlanInvalid) {
		t.Fatalf("err = %v", err)
	}
	if errors.Is(err, tenantadmin.ErrPlanHarmful) {
		t.Fatal("an unreadable body was reported as a fairness problem")
	}
}

func TestApprovalReviewsTheStoredBodyAgainRatherThanTrustingTheDraft(t *testing.T) {
	// The catalogue moves. A plan that reached every competency of every role
	// last week may not reach them against a role somebody has since added a
	// competency to, and approving on a stale review would publish that.
	registry := newRegistry()
	reviewer := &fakeReviewer{review: cleanReview()}
	library := tenantadmin.NewPlanLibrary(registry, reviewer, fakeUsage{})

	version, err := library.Draft(context.Background(), "tenant-a", "author-1", aPlanDraft())
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	if _, err := library.SubmitForApproval(context.Background(), "tenant-a", version.ArtifactID); err != nil {
		t.Fatalf("submitting: %v", err)
	}

	// The world changes underneath it.
	reviewer.review = harmfulReview()

	_, err = library.Approve(context.Background(), "tenant-a", version.ArtifactID)

	if !errors.Is(err, tenantadmin.ErrPlanHarmful) {
		t.Fatalf("approval trusted a stale review: %v", err)
	}
	if reviewer.calls < 2 {
		t.Fatalf("the body was reviewed %d times", reviewer.calls)
	}
}

func TestAPlatformTemplateIsReadableAndNotChangeable(t *testing.T) {
	// Every workspace reads the platform's plans and none owns one, so "I can
	// see it" and "it is mine to change" are two different questions.
	registry := newRegistry()
	registry.artifacts["art-platform"] = tenantadmin.ArtifactVersion{
		ID: "art-platform", Reference: "plan/shape_screen", Version: "2.0.0",
		Status: "published", TenantID: "",
	}
	library := tenantadmin.NewPlanLibrary(registry, &fakeReviewer{review: cleanReview()}, fakeUsage{})

	listed, err := library.List(context.Background(), "tenant-a")
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	var template bool
	for _, version := range listed {
		if version.ArtifactID == "art-platform" {
			template = version.Template
		}
	}
	if !template {
		t.Fatal("the platform's plan was not marked a template")
	}

	err = library.Retire(context.Background(), "tenant-a", "actor-1", "art-platform")
	if !errors.Is(err, tenantadmin.ErrPlanNotOwn) {
		t.Fatalf("a workspace changed a platform template: %v", err)
	}
}

func TestAnotherWorkspacesPlanIsAbsentRatherThanForbidden(t *testing.T) {
	registry := newRegistry()
	registry.artifacts["art-theirs"] = tenantadmin.ArtifactVersion{
		ID: "art-theirs", Reference: "plan/theirs", TenantID: "tenant-b", Status: "published",
	}
	library := tenantadmin.NewPlanLibrary(registry, &fakeReviewer{review: cleanReview()}, fakeUsage{})

	err := library.Retire(context.Background(), "tenant-a", "actor-1", "art-theirs")

	if !errors.Is(err, tenantadmin.ErrPlanNotFound) {
		t.Fatalf("another workspace's plan answered %v", err)
	}
}

func TestAPlanARunningCampaignNeedsIsNotRetired(t *testing.T) {
	// A campaign losing its plan mid-round would leave candidates part-way
	// through an interview the workspace has said it no longer stands behind.
	registry := newRegistry()
	library := tenantadmin.NewPlanLibrary(registry, &fakeReviewer{review: cleanReview()},
		fakeUsage{campaigns: []string{"Autumn graduates"}})
	version, err := library.Draft(context.Background(), "tenant-a", "author-1", aPlanDraft())
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}

	err = library.Retire(context.Background(), "tenant-a", "actor-1", version.ArtifactID)

	var inUse *tenantadmin.PlanInUseError
	if !errors.As(err, &inUse) {
		t.Fatalf("err = %v", err)
	}
	// The campaign is named, because a refusal an administrator can act on has
	// to say what to go and look at.
	if len(inUse.Campaigns) != 1 || inUse.Campaigns[0] != "Autumn graduates" {
		t.Fatalf("campaigns = %v", inUse.Campaigns)
	}
}

func TestAPublishedPlanIsNotDiscarded(t *testing.T) {
	// A change is a new version. That is ADR-0011 and not this library's to
	// soften.
	registry := newRegistry()
	library := tenantadmin.NewPlanLibrary(registry, &fakeReviewer{review: cleanReview()}, fakeUsage{})
	version, err := library.Draft(context.Background(), "tenant-a", "author-1", aPlanDraft())
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	if _, err := library.Publish(context.Background(), "tenant-a", "publisher-1", version.ArtifactID); err != nil {
		t.Fatalf("publishing: %v", err)
	}

	err = library.DiscardDraft(context.Background(), "tenant-a", "actor-1", version.ArtifactID)

	if !errors.Is(err, tenantadmin.ErrPlanImmutable) {
		t.Fatalf("err = %v", err)
	}
	if len(registry.deleted) != 0 {
		t.Fatalf("a published plan was deleted: %v", registry.deleted)
	}
}

func TestReviewingABodyWritesNothing(t *testing.T) {
	// The authoring screen's own call. An author changing a number wants the
	// consequence before committing to it, and a draft per keystroke would
	// fill the version history with versions nobody meant to keep.
	registry := newRegistry()
	library := tenantadmin.NewPlanLibrary(registry,
		&fakeReviewer{review: observedReview()}, fakeUsage{})

	review, err := library.ReviewBody(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("reviewing: %v", err)
	}

	if len(review.Findings) != 1 {
		t.Fatalf("findings = %+v", review.Findings)
	}
	if len(registry.created) != 0 {
		t.Fatalf("reviewing wrote a draft: %+v", registry.created)
	}
}

func TestReviewingAHarmfulBodyAnswersRatherThanRefusing(t *testing.T) {
	// Drafting refuses; reviewing reports. An author typing towards a valid
	// plan passes through invalid states, and a preview that errored on each
	// one would be a preview nobody could use.
	library := tenantadmin.NewPlanLibrary(newRegistry(),
		&fakeReviewer{review: harmfulReview()}, fakeUsage{})

	review, err := library.ReviewBody(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("reviewing a harmful body errored: %v", err)
	}
	if !review.Blocked() {
		t.Fatal("the review did not say it would be refused")
	}
}
