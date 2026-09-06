package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
)

// Where the library's refusals become the surface's.
//
// The translation looks mechanical and one part of it is not: a refusal an
// author cannot act on is a dead end, and the only refusal they cannot work
// out for themselves is "this plan treats candidates unequally", which is
// useless without saying between which roles.
//
// The other thing this file protects is a distinction that is easy to lose.
// The platform's plans are readable from every workspace and are nobody's to
// change, so a workspace trying to change one is told it does not exist rather
// than that it may not: telling somebody they may not invites them to look for
// the way.

type stubLibraryRegistry struct {
	artifact tenantadmin.ArtifactVersion
	getErr   error
}

func (s *stubLibraryRegistry) CreateDraft(context.Context, tenantadmin.ArtifactDraft) (tenantadmin.ArtifactVersion, error) {
	return s.artifact, nil
}

func (s *stubLibraryRegistry) Get(context.Context, string, string) (tenantadmin.ArtifactVersion, error) {
	if s.getErr != nil {
		return tenantadmin.ArtifactVersion{}, s.getErr
	}
	return s.artifact, nil
}

func (s *stubLibraryRegistry) Transition(_ context.Context, artifact tenantadmin.ArtifactVersion, to string) (tenantadmin.ArtifactVersion, error) {
	artifact.Status = to
	return artifact, nil
}

func (s *stubLibraryRegistry) Publish(_ context.Context, artifact tenantadmin.ArtifactVersion, _ string) (tenantadmin.ArtifactVersion, error) {
	artifact.Status = "published"
	return artifact, nil
}

func (s *stubLibraryRegistry) Versions(context.Context, string, string) ([]tenantadmin.ArtifactVersion, error) {
	return []tenantadmin.ArtifactVersion{s.artifact}, nil
}

func (s *stubLibraryRegistry) ListByType(context.Context, string, string) ([]tenantadmin.ArtifactVersion, error) {
	return []tenantadmin.ArtifactVersion{s.artifact}, nil
}

func (s *stubLibraryRegistry) DeleteDraft(context.Context, string, string) error { return nil }

type stubLibraryReviewer struct {
	review tenantadmin.PlanReview
	err    error
}

func (s stubLibraryReviewer) Review(context.Context, json.RawMessage) (tenantadmin.PlanReview, error) {
	return s.review, s.err
}

type stubLibraryUsage struct{ campaigns []string }

func (s stubLibraryUsage) InUse(context.Context, string, string) ([]string, error) {
	return s.campaigns, nil
}

func ownedArtifact() tenantadmin.ArtifactVersion {
	return tenantadmin.ArtifactVersion{
		ID: "art-1", Reference: "plan/acme", Version: "1.0.0",
		Status: "draft", TenantID: "tenant-a", CreatedBy: "author-1",
	}
}

func adapterWith(
	artifact tenantadmin.ArtifactVersion,
	review tenantadmin.PlanReview,
	campaigns []string,
) planLibraryAdapter {
	return newPlanLibraryAdapter(tenantadmin.NewPlanLibrary(
		&stubLibraryRegistry{artifact: artifact},
		stubLibraryReviewer{review: review},
		stubLibraryUsage{campaigns: campaigns},
	))
}

func unequalReview() tenantadmin.PlanReview {
	return tenantadmin.PlanReview{
		Version: "plan-review-1", RolesBound: []string{"rl_a", "rl_b"},
		Findings: []tenantadmin.PlanFinding{{
			Code: "UNEQUAL_ACROSS_ROLES", Severity: "violation",
			Detail: "rl_a reaches 4 competencies and rl_b reaches 3",
		}},
	}
}

func TestAHarmfulRefusalCarriesItsFindingsToTheSurface(t *testing.T) {
	// The one refusal an author cannot work out for themselves. An invalid
	// plan says what does not parse and an in-use refusal names the campaigns,
	// but "this plan treats candidates unequally" says nothing actionable
	// without the roles.
	adapter := adapterWith(ownedArtifact(), unequalReview(), nil)

	_, err := adapter.DraftPlan(context.Background(), "tenant-a", "author-1", api.PlanDraft{
		Reference: "plan/acme", Version: "1.0.0", SchemaVersion: "2.0",
		Body: json.RawMessage(`{}`),
	})

	var refused *api.ErrPlanRefused
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v", err)
	}
	if len(refused.Review.Findings) != 1 {
		t.Fatalf("the findings did not cross: %+v", refused.Review)
	}
	if refused.Review.Findings[0].Code != "UNEQUAL_ACROSS_ROLES" {
		t.Fatalf("code = %q", refused.Review.Findings[0].Code)
	}
	if !refused.Review.Blocked {
		t.Fatal("the review crossed without saying it blocks")
	}
	// The roles it was computed against travel too, so the author can check
	// the claim rather than take it.
	if len(refused.Review.RolesBound) != 2 {
		t.Fatalf("roles = %v", refused.Review.RolesBound)
	}
}

func TestAPlatformTemplateIsAbsentRatherThanForbidden(t *testing.T) {
	// Telling somebody they may not change something invites them to look for
	// the way. Every workspace reads the platform's plans, and none owns one.
	template := ownedArtifact()
	template.TenantID = ""
	adapter := adapterWith(template, tenantadmin.PlanReview{}, nil)

	_, err := adapter.AdvancePlan(context.Background(), "tenant-a", "actor-1", "art-1", "publish")

	if !errors.Is(err, api.ErrPlanAbsent) {
		t.Fatalf("err = %v", err)
	}
}

func TestAnotherWorkspacesPlanIsAlsoAbsent(t *testing.T) {
	theirs := ownedArtifact()
	theirs.TenantID = "tenant-b"
	adapter := adapterWith(theirs, tenantadmin.PlanReview{}, nil)

	_, err := adapter.AdvancePlan(context.Background(), "tenant-a", "actor-1", "art-1", "publish")

	if !errors.Is(err, api.ErrPlanAbsent) {
		t.Fatalf("err = %v", err)
	}
}

func TestAnUnknownLifecycleStepIsRefusedRatherThanIgnored(t *testing.T) {
	// A request nobody understands must not answer with the plan unchanged and
	// a success, which is exactly what a default case that fell through would
	// do, and exactly what a caller would read as "it worked".
	adapter := adapterWith(ownedArtifact(), tenantadmin.PlanReview{}, nil)

	_, err := adapter.AdvancePlan(context.Background(), "tenant-a", "actor-1", "art-1", "unpublish")

	var refused *api.ErrPlanRefused
	if !errors.As(err, &refused) {
		t.Fatalf("an unknown step answered %v", err)
	}
}

func TestRetiringAPlanACampaignNeedsNamesTheCampaigns(t *testing.T) {
	// A refusal an administrator can act on has to say what to go and look at.
	adapter := adapterWith(ownedArtifact(), tenantadmin.PlanReview{},
		[]string{"Autumn graduates", "Winter interns"})

	_, err := adapter.AdvancePlan(context.Background(), "tenant-a", "actor-1", "art-1", "retire")

	var refused *api.ErrPlanRefused
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v", err)
	}
	for _, name := range []string{"Autumn graduates", "Winter interns"} {
		if !contains(refused.Reason, name) {
			t.Fatalf("the refusal does not name %q: %s", name, refused.Reason)
		}
	}
}

func TestAPublishedPlanRefusesAnEditWithSomethingToDoInstead(t *testing.T) {
	// The author's next move is the point. "Immutable" alone leaves somebody
	// stuck; "draft a new version" is the whole workflow.
	published := ownedArtifact()
	published.Status = "published"
	adapter := adapterWith(published, tenantadmin.PlanReview{}, nil)

	err := adapter.library.DiscardDraft(context.Background(), "tenant-a", "actor-1", "art-1")
	translated := adapter.refusal(err)

	var refused *api.ErrPlanRefused
	if !errors.As(translated, &refused) {
		t.Fatalf("err = %v", translated)
	}
	if !contains(refused.Reason, "new version") {
		t.Fatalf("the refusal offers no way forward: %s", refused.Reason)
	}
}

func TestAReviewedBodyCrossesWithoutBeingWritten(t *testing.T) {
	adapter := adapterWith(ownedArtifact(), unequalReview(), nil)

	review, err := adapter.ReviewPlanBody(context.Background(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("reviewing: %v", err)
	}
	if !review.Blocked {
		t.Fatal("a review of a harmful body did not say it blocks")
	}
	if len(review.Findings) != 1 {
		t.Fatalf("findings = %+v", review.Findings)
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) &&
		(haystack == needle ||
			len(needle) == 0 ||
			indexOf(haystack, needle) >= 0)
}

func indexOf(haystack, needle string) int {
	for index := 0; index+len(needle) <= len(haystack); index++ {
		if haystack[index:index+len(needle)] == needle {
			return index
		}
	}
	return -1
}
