//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The plan library against the real registry.
//
// The library and its adapters were built against fakes, which is how TEN-04's
// rubric library still stands: it says in its own ticket that nothing
// implements its ports, so its third guarantee cannot be claimed. This is the
// first production wiring of either, and a wiring nothing exercises is a
// wiring nobody can claim works.
//
// What only PostgreSQL can show: that row-level security narrows the library
// to one workspace and the platform's templates, that the registry's
// immutability and separation of duties hold against this caller like any
// other, and that a plan a workspace authors can actually be pinned by one of
// its campaigns. That last one is what makes the library reachable rather than
// a place plans go to sit.

func tenantPlanBody(maxItems int) json.RawMessage {
	return planBodyWithFallbacks(maxItems, "What led you to that decision?")
}

// harmfulPlanBody parses and should not be sat.
//
// A duplicated fallback rather than an unequal bound, because every role in
// the real catalogue holds four competencies: a bound below four is equal for
// everybody and only an observation, and a bound of zero is refused by
// ParsePlan as invalid, which is a different answer with a different fix.
func harmfulPlanBody() json.RawMessage {
	return planBodyWithFallbacks(4, "Could you ground that in one example?")
}

func planBodyWithFallbacks(maxItems int, reasoning string) json.RawMessage {
	body := fmt.Sprintf(`{
	  "schema_version": "2.0",
	  "shape": "shape_tenant",
	  "time": {"target_minutes": 25, "close_reserve_seconds": 120, "max_overrun_seconds": 300},
	  "stages": [
	    {"id": "intro", "kind": "opening", "min_questions": 1, "max_questions": 1},
	    {"id": "depth", "kind": "coverage", "min_questions": 2, "max_questions": 8,
	     "max_follow_ups_per_topic": 3,
	     "coverage_from_role": {"required": true, "minimum_opportunities_each": 1,
	       "max_items": %d,
	       "exploration_dimensions": ["specific_example", "reasoning"]}},
	    {"id": "close", "kind": "closing", "min_questions": 0, "max_questions": 0}
	  ],
	  "fallback_templates": {
	    "opening": "Tell me about a piece of work you led.",
	    "specific_example": "Could you ground that in one example?",
	    "reasoning": %q,
	    "close": "Thank you, your interview is complete."
	  }
	}`, maxItems, reasoning)
	return json.RawMessage(body)
}

func planLibrary() planLibraryAdapter {
	registry := content.NewStore(usagePool)
	return newPlanLibraryAdapter(tenantadmin.NewPlanLibrary(
		newArtifactRegistry(registry),
		newPlanReviewer(catalog.NewService(wiring.NewRegistry(registry))),
		newPlanUsage(recruiting.NewStore(usagePool)),
	))
}

func TestAWorkspacePlanWalksItsWholeLifecycleAgainstTheRegistry(t *testing.T) {
	// Draft, submit, approve, publish, against real PostgreSQL with row-level
	// security in force. Every step is the registry's own; what this proves is
	// that the library asks it correctly.
	publishCatalogue(t, "9.20.0", "Senior Backend Engineer")
	seedAgentCandidate(t)
	seedBriefAuthors(t)
	ctx := context.Background()
	library := planLibrary()
	reference := uniqueReference()

	drafted, err := library.DraftPlan(ctx, usageTenant, briefAuthor, api.PlanDraft{
		Reference: reference, Version: "1.0.0", SchemaVersion: "2.0",
		Body: tenantPlanBody(4),
	})
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	if drafted.Status != "draft" || drafted.Digest == "" {
		t.Fatalf("drafted = %+v", drafted)
	}
	// The review travels with the draft, computed against the real catalogue.
	if drafted.Review == nil || len(drafted.Review.RolesBound) == 0 {
		t.Fatalf("the draft arrived without a review of the real roles: %+v", drafted.Review)
	}

	if _, err := library.AdvancePlan(ctx, usageTenant, briefAuthor, drafted.PlanID, "submit"); err != nil {
		t.Fatalf("submitting: %v", err)
	}
	if _, err := library.AdvancePlan(ctx, usageTenant, briefReviewer, drafted.PlanID, "approve"); err != nil {
		t.Fatalf("approving: %v", err)
	}

	published, err := library.AdvancePlan(ctx, usageTenant, briefReviewer, drafted.PlanID, "publish")
	if err != nil {
		t.Fatalf("publishing: %v", err)
	}
	if published.Status != "published" {
		t.Fatalf("status = %q", published.Status)
	}
}

func TestTheRegistryRefusesAPublisherWhoDraftedTheVersion(t *testing.T) {
	// Separation of duties is structural rather than a rule this library could
	// soften. The screen declines to offer the button; this is what happens if
	// somebody reaches the endpoint anyway.
	publishCatalogue(t, "9.21.0", "Senior Backend Engineer")
	seedAgentCandidate(t)
	seedBriefAuthors(t)
	ctx := context.Background()
	library := planLibrary()
	reference := uniqueReference()

	drafted, err := library.DraftPlan(ctx, usageTenant, briefAuthor, api.PlanDraft{
		Reference: reference, Version: "1.0.0", SchemaVersion: "2.0",
		Body: tenantPlanBody(4),
	})
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	if _, err := library.AdvancePlan(ctx, usageTenant, briefAuthor, drafted.PlanID, "submit"); err != nil {
		t.Fatalf("submitting: %v", err)
	}
	if _, err := library.AdvancePlan(ctx, usageTenant, briefReviewer, drafted.PlanID, "approve"); err != nil {
		t.Fatalf("approving: %v", err)
	}

	_, err = library.AdvancePlan(ctx, usageTenant, briefAuthor, drafted.PlanID, "publish")

	if err == nil {
		t.Fatal("the author published their own version")
	}
}

func TestAHarmfulPlanNeverReachesTheRegistry(t *testing.T) {
	// The registry removes nothing past a draft, so a plan refused after
	// writing would be a permanent row describing an interview nobody should
	// run.
	//
	// Two obligations sharing one fallback: the candidate hears the same
	// question twice and the coverage ledger records two dimensions as
	// explored. It parses, which is the point, because an invalid plan is
	// refused by a different check with a different fix.
	publishCatalogue(t, "9.22.0", "Senior Backend Engineer")
	seedAgentCandidate(t)
	seedBriefAuthors(t)
	ctx := context.Background()
	library := planLibrary()
	reference := uniqueReference()

	_, err := library.DraftPlan(ctx, usageTenant, briefAuthor, api.PlanDraft{
		Reference: reference, Version: "1.0.0", SchemaVersion: "2.0",
		Body: harmfulPlanBody(),
	})

	var refused *api.ErrPlanRefused
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v", err)
	}
	if len(refused.Review.Findings) == 0 {
		t.Fatalf("the refusal carries no findings: %+v", refused.Review)
	}

	// And nothing was written: the reference resolves to nothing at all.
	if _, err := content.NewStore(usagePool).Resolve(ctx, reference, usageTenant); err == nil {
		t.Fatal("a refused plan reached the registry")
	}
}

func TestOneWorkspaceCannotSeeAnothersPlans(t *testing.T) {
	// Row-level security, through the library's own read. A plan library is
	// where a workspace's interview design lives, and another tenant's design
	// is exactly what a competitor would want.
	publishCatalogue(t, "9.23.0", "Senior Backend Engineer")
	seedAgentCandidate(t)
	seedBriefAuthors(t)
	ctx := context.Background()
	library := planLibrary()
	reference := uniqueReference()

	if _, err := library.DraftPlan(ctx, usageTenant, briefAuthor, api.PlanDraft{
		Reference: reference, Version: "1.0.0", SchemaVersion: "2.0",
		Body: tenantPlanBody(4),
	}); err != nil {
		t.Fatalf("drafting: %v", err)
	}

	other := seedOtherTenant(t)
	listed, err := library.ListPlans(ctx, other)
	if err != nil {
		t.Fatalf("listing as another workspace: %v", err)
	}
	for _, plan := range listed {
		if plan.Reference == reference {
			t.Fatalf("another workspace read %q", reference)
		}
		if !plan.Template {
			t.Fatalf("another workspace read a plan it does not own: %+v", plan)
		}
	}
}

func TestThePlatformsPlansAreReadableFromAWorkspaceAndMarked(t *testing.T) {
	// The templates a new workspace starts from. Hiding them would leave the
	// library empty for exactly the people who most need something to copy.
	publishPlan(t, "2.20.0")
	ctx := context.Background()

	listed, err := planLibrary().ListPlans(ctx, usageTenant)
	if err != nil {
		t.Fatalf("listing: %v", err)
	}

	templates := 0
	for _, plan := range listed {
		if plan.Template {
			templates++
		}
	}
	if templates == 0 {
		t.Fatal("no platform template is visible from a workspace")
	}
}

func TestAWorkspacePlanCanBePinnedByItsOwnCampaign(t *testing.T) {
	// The point of the library. A plan a workspace authors and nothing can
	// pin is a plan that goes nowhere, which is the pattern this whole epic
	// has repeated.
	publishCatalogue(t, "9.24.0", "Senior Backend Engineer")
	seedAgentCandidate(t)
	seedBriefAuthors(t)
	ctx := context.Background()
	library := planLibrary()
	reference := uniqueReference()

	drafted, err := library.DraftPlan(ctx, usageTenant, briefAuthor, api.PlanDraft{
		Reference: reference, Version: "1.0.0", SchemaVersion: "2.0",
		Body: tenantPlanBody(4),
	})
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	if _, err := library.AdvancePlan(ctx, usageTenant, briefAuthor, drafted.PlanID, "submit"); err != nil {
		t.Fatalf("submitting: %v", err)
	}
	if _, err := library.AdvancePlan(ctx, usageTenant, briefReviewer, drafted.PlanID, "approve"); err != nil {
		t.Fatalf("approving: %v", err)
	}
	if _, err := library.AdvancePlan(ctx, usageTenant, briefReviewer, drafted.PlanID, "publish"); err != nil {
		t.Fatalf("publishing: %v", err)
	}

	// A campaign resolves it by reference, exactly as it resolves a platform
	// plan: the registry's read is already scoped, so a workspace's own plan
	// and the platform's are the same kind of answer to a campaign.
	resolved, err := content.NewStore(usagePool).Resolve(ctx, reference, usageTenant)
	if err != nil {
		t.Fatalf("a campaign could not resolve the workspace's own plan: %v", err)
	}
	if resolved.Digest == "" || resolved.Status != content.StatusPublished {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestAPlanACampaignIsRunningOnIsNotRetired(t *testing.T) {
	// A campaign losing its plan mid-round would leave candidates part-way
	// through an interview the workspace has said it no longer stands behind.
	publishCatalogue(t, "9.25.0", "Senior Backend Engineer")
	seedAgentCandidate(t)
	seedBriefAuthors(t)
	ctx := context.Background()
	library := planLibrary()
	reference := uniqueReference()

	drafted, err := library.DraftPlan(ctx, usageTenant, briefAuthor, api.PlanDraft{
		Reference: reference, Version: "1.0.0", SchemaVersion: "2.0",
		Body: tenantPlanBody(4),
	})
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	// Published, because retiring is what happens to a plan in use. A draft is
	// discarded instead, which is a different operation with its own refusal.
	for _, step := range []struct{ actor, name string }{
		{briefAuthor, "submit"}, {briefReviewer, "approve"}, {briefReviewer, "publish"},
	} {
		if _, err := library.AdvancePlan(ctx, usageTenant, step.actor, drafted.PlanID, step.name); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
	}

	// A campaign opened through recruiting's own path, pinning this plan. Not
	// written by hand: an open campaign carries a determination and an
	// opened_at that the schema insists on, and a fixture that reached around
	// that would be testing a state the product cannot produce.
	openCampaignPinningPlan(t, reference, drafted.Digest, "Autumn graduates")

	_, err = library.AdvancePlan(ctx, usageTenant, briefReviewer, drafted.PlanID, "retire")
	if err == nil {
		t.Fatal("a plan a running campaign needs was retired")
	}
	var refused *api.ErrPlanRefused
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v", err)
	}
	// The campaign is named, because a refusal an administrator can act on has
	// to say what to go and look at.
	if !strings.Contains(refused.Reason, "Autumn graduates") {
		t.Fatalf("the refusal does not name the campaign: %s", refused.Reason)
	}
}

// seedOtherTenant creates a second workspace to read across.
func seedOtherTenant(t *testing.T) string {
	t.Helper()
	tenantID := id.New().String()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx,
		`INSERT INTO tenancy.tenants (id, name, slug, region)
		 VALUES ($1, 'Other workspace', $2, 'eu-west-2')`,
		tenantID, "other-"+tenantID[len(tenantID)-12:]); err != nil {
		t.Fatalf("seeding the other workspace: %v", err)
	}
	return tenantID
}

// openCampaignPinningPlan opens a campaign that pins one plan by reference.
//
// Through recruiting's own Open, because an open campaign carries a
// determination and an opened_at the schema insists on: opening is a decision
// somebody made, and a fixture that set the status directly would be creating
// a state the product cannot.
func openCampaignPinningPlan(t *testing.T, reference, digest, name string) {
	t.Helper()
	ctx := context.Background()
	campaigns := recruiting.NewStore(usagePool)

	draft, err := campaigns.CreateDraft(ctx, recruiting.Campaign{
		TenantID: usageTenant, Name: name, RoleReference: "role/backend",
		Jurisdiction: "GB", CreatedBy: id.New().String(),
	})
	if err != nil {
		t.Fatalf("creating the campaign: %v", err)
	}
	if _, err := campaigns.Open(ctx, draft, recruiting.Opening{
		Determination: recruiting.Determination{
			ID: seedUsageDetermination(t), Jurisdiction: "GB",
		},
		Pins: []recruiting.Pin{
			{Type: "rubric", Reference: "rubric/x", Version: "1.0.0", Digest: digestOf("a")},
			{Type: "calibration", Reference: "calibration/x", Version: "1.0.0", Digest: digestOf("b")},
			{Type: "persona", Reference: "persona/x", Version: "1.0.0", Digest: digestOf("c")},
			{Type: "plan", Reference: reference, Version: "1.0.0", Digest: digest},
			{Type: "catalogue", Reference: "catalog", Version: "1.0.0", Digest: digestOf("e")},
		},
	}); err != nil {
		t.Fatalf("opening the campaign: %v", err)
	}
}

// uniqueReference names a plan nothing else in this package will name.
//
// The tail of the identifier rather than the head: these are UUIDv7, whose
// leading characters are a timestamp, so two tests running in the same
// millisecond would collide on the registry's unique constraint over tenant,
// reference and version.
func uniqueReference() string {
	value := id.New().String()
	return "plan/acme-" + value[len(value)-12:]
}

func TestWhatACampaignMayPinComesFromTheRealRegistry(t *testing.T) {
	// The adapter joins two things neither of which is its own: recruiting
	// owns which kinds a campaign must pin and why each is on the list, and
	// the registry owns what exists. Getting either wrong is invisible until a
	// recruiter cannot open a campaign.
	publishPlan(t, "2.30.0")
	seedAgentCandidate(t)
	ctx := context.Background()
	adapter := newRecruitingAdapter(recruiting.NewStore(usagePool), content.NewStore(usagePool))

	kinds, err := adapter.PinnableArtifacts(ctx, usageTenant)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}

	// Every kind a campaign must pin, in the domain's own order. A surface
	// carrying its own copy of this list would eventually offer four of five
	// and produce a refusal at the last step of the flow.
	want := recruiting.RequiredArtifactKinds()
	if len(kinds) != len(want) {
		t.Fatalf("%d kinds, want %d", len(kinds), len(want))
	}
	for index, kind := range kinds {
		if kind.Type != want[index] {
			t.Fatalf("kind %d = %q, want %q", index, kind.Type, want[index])
		}
	}

	// The plan just published is offered, with the digest a campaign freezes.
	var plans []api.PinnableOption
	for _, kind := range kinds {
		if kind.Type == "plan" {
			plans = kind.Options
		}
	}
	if len(plans) == 0 {
		t.Fatal("no plan is pinnable after publishing one")
	}
	for _, option := range plans {
		if option.Digest == "" || option.Reference == "" {
			t.Fatalf("option = %+v", option)
		}
	}
}

func TestAKindWithNothingPublishedIsStillAnswered(t *testing.T) {
	// A campaign that cannot open needs to say which artifact is missing. A
	// kind omitted from the answer leaves a recruiter looking for a control
	// that was never there, or worse, concluding they had chosen everything.
	seedAgentCandidate(t)
	ctx := context.Background()
	adapter := newRecruitingAdapter(recruiting.NewStore(usagePool), content.NewStore(usagePool))

	kinds, err := adapter.PinnableArtifacts(ctx, usageTenant)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}

	named := map[string]bool{}
	for _, kind := range kinds {
		named[kind.Type] = true
	}
	for _, kind := range recruiting.RequiredArtifactKinds() {
		if !named[kind] {
			t.Fatalf("%q is required and was not answered at all", kind)
		}
	}
}

func TestAnUnpublishedArtifactIsNeverOffered(t *testing.T) {
	// Opening resolves every reference and refuses anything not published.
	// Offering a draft would produce a refusal at the last step of a flow
	// somebody had already finished, naming an artifact they had been shown
	// and invited to choose.
	seedAgentCandidate(t)
	seedBriefAuthors(t)
	publishCatalogue(t, "9.30.0", "Senior Backend Engineer")
	ctx := context.Background()

	// A plan drafted and left unpublished.
	drafted, err := planLibrary().DraftPlan(ctx, usageTenant, briefAuthor, api.PlanDraft{
		Reference: uniqueReference(), Version: "1.0.0", SchemaVersion: "2.0",
		Body: tenantPlanBody(4),
	})
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}

	adapter := newRecruitingAdapter(recruiting.NewStore(usagePool), content.NewStore(usagePool))
	kinds, err := adapter.PinnableArtifacts(ctx, usageTenant)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}

	for _, kind := range kinds {
		for _, option := range kind.Options {
			if option.Reference == drafted.Reference {
				t.Fatalf("an unpublished plan was offered for pinning: %+v", option)
			}
		}
	}
}
