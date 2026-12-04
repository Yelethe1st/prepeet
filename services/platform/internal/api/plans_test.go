package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

// The plan library from the wire's side.
//
// The surface with the largest gap between how ordinary it looks and what it
// does: editing a number here changes what every future candidate on that plan
// is asked, and the change is invisible in the document, because a stage taking
// three competencies looks identical whether the roles it serves hold three or
// four.
//
// So the tests are mostly about the review travelling with everything, and
// about a refusal saying enough that the author can act on it.

type stubPlans struct {
	plans     []api.PlanVersion
	drafted   api.PlanVersion
	review    api.PlanReview
	err       error
	sawTenant string
	sawStep   string
	sawBody   json.RawMessage
}

func (s *stubPlans) ListPlans(_ context.Context, tenantID string) ([]api.PlanVersion, error) {
	s.sawTenant = tenantID
	if s.err != nil {
		return nil, s.err
	}
	return s.plans, nil
}

func (s *stubPlans) DraftPlan(_ context.Context, tenantID, _ string, draft api.PlanDraft) (api.PlanVersion, error) {
	s.sawTenant, s.sawBody = tenantID, draft.Body
	if s.err != nil {
		return api.PlanVersion{}, s.err
	}
	return s.drafted, nil
}

func (s *stubPlans) ReviewPlanBody(_ context.Context, body json.RawMessage) (api.PlanReview, error) {
	s.sawBody = body
	if s.err != nil {
		return api.PlanReview{}, s.err
	}
	return s.review, nil
}

func (s *stubPlans) AdvancePlan(_ context.Context, tenantID, _, _, step string) (api.PlanVersion, error) {
	s.sawTenant, s.sawStep = tenantID, step
	if s.err != nil {
		return api.PlanVersion{}, s.err
	}
	return s.drafted, nil
}

func servePlans(t *testing.T, plans *stubPlans, capabilities ...authz.Capability) http.Handler {
	t.Helper()
	if len(capabilities) == 0 {
		capabilities = []authz.Capability{authz.PlanRead, authz.PlanDraft, authz.PlanPublish}
	}
	identity := &fakeIdentity{
		principal: api.Principal{UserID: progressionUser, ActiveTenantID: campaignTenant},
		allowed:   capabilities,
	}
	handler, err := api.NewServer(api.ServerConfig{
		Identity: identity, Candidates: &fakeCandidates{}, Documents: &fakeDocuments{},
		Catalog: &fakeCatalog{}, Interviews: &fakeInterviews{}, Members: &fakeMembers{},
		Billing: &fakeBilling{}, Progression: &stubProgression{}, Goals: &stubGoals{}, PersonalRequirements: &stubPersonalRequirements{}, EvidenceBank: &stubEvidenceBank{}, ImprovementConsents: &stubImprovementConsents{},
		SensitiveReads: &recordingAuditor{}, Settings: &stubSettings{}, DataRequests: &stubDataRequests{},
		ScreeningInvitations: defaultStubScreening(), CandidateAccommodations: defaultStubScreening(),
		ReInvitations: defaultStubInvitations(), Requirements: defaultStubRequirements(),
		RecruiterAccommodations: defaultStubInvitations(),
		Recruiting:              &stubRecruiting{detail: openCampaignDetail()},
		Invitations:             defaultStubInvitations(), Roster: &stubRoster{},
		Plans:       plans,
		Environment: config.EnvironmentLocal,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return handler
}

const plansPath = "/api/v1/tenant/plans"

func aPlanVersion() api.PlanVersion {
	return api.PlanVersion{
		PlanID: "00000000-0000-7000-8000-0000000000f1", Reference: "plan/acme-screen",
		Version: "1.0.0", Digest: "sha256:aaa", Status: "draft",
		DraftedBy: progressionUser, DraftedAt: time.Now(),
	}
}

func TestTheLibraryMarksWhichPlansAreNobodysToChange(t *testing.T) {
	// The templates are what a new workspace starts from, so hiding them would
	// leave the library empty for exactly the people who most need something
	// to copy. Showing them without marking them would invite somebody to try
	// to edit one and be refused for reasons they cannot see.
	template := aPlanVersion()
	template.PlanID = "00000000-0000-7000-8000-0000000000f2"
	template.Reference = "plan/shape_screen"
	template.Template = true
	template.Status = "published"

	plans := &stubPlans{plans: []api.PlanVersion{aPlanVersion(), template}}
	handler := servePlans(t, plans)

	status, body := campaignRequest(t, handler, http.MethodGet, plansPath, "")
	if status != http.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	listed, _ := body["plans"].([]any)
	if len(listed) != 2 {
		t.Fatalf("plans = %v", body["plans"])
	}
	marked := 0
	for _, entry := range listed {
		row, _ := entry.(map[string]any)
		if row["template"] == true {
			marked++
		}
	}
	if marked != 1 {
		t.Fatalf("%d plans marked as templates", marked)
	}
}

func TestAReviewIsServedWithoutWritingAnything(t *testing.T) {
	// The authoring screen's own call. An author changing a number wants the
	// consequence before committing to it.
	plans := &stubPlans{review: api.PlanReview{
		Version: "plan-review-1", Blocked: false,
		RolesBound:       []string{"rl_a", "rl_b"},
		ReachablePerRole: map[string]int{"rl_a": 4, "rl_b": 4},
		BudgetFraction:   0.31,
	}}
	handler := servePlans(t, plans)

	status, body := campaignRequest(t, handler, http.MethodPost,
		plansPath+"/review", `{"body":{"schema_version":"2.0"}}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	if body["blocked"] != false {
		t.Fatalf("blocked = %v", body["blocked"])
	}
	// The roles it was computed against, because the same plan reviewed
	// against a different catalogue is a different answer.
	roles, _ := body["roles_bound"].([]any)
	if len(roles) != 2 {
		t.Fatalf("roles_bound = %v", body["roles_bound"])
	}
	if plans.sawBody == nil {
		t.Fatal("the body never reached the reviewer")
	}
}

func TestAPreviewOfAHarmfulPlanReportsRatherThanRefuses(t *testing.T) {
	// Typing towards a valid plan passes through invalid states, and a preview
	// that errored on each of them would be a preview nobody could use.
	plans := &stubPlans{review: api.PlanReview{
		Version: "plan-review-1", Blocked: true,
		Findings: []api.PlanFinding{{
			Code: "UNEQUAL_ACROSS_ROLES", Severity: "violation",
			Detail: "this plan reaches a different number of competencies for rl_a and rl_b",
		}},
	}}
	handler := servePlans(t, plans)

	status, body := campaignRequest(t, handler, http.MethodPost,
		plansPath+"/review", `{"body":{}}`)

	if status != http.StatusOK {
		t.Fatalf("a preview refused: %d %v", status, body)
	}
	if body["blocked"] != true {
		t.Fatalf("the preview did not say drafting would be refused: %v", body)
	}
	findings, _ := body["findings"].([]any)
	if len(findings) != 1 {
		t.Fatalf("findings = %v", body["findings"])
	}
	finding, _ := findings[0].(map[string]any)
	if finding["severity"] != "violation" || finding["code"] != "UNEQUAL_ACROSS_ROLES" {
		t.Fatalf("finding = %v", finding)
	}
}

func TestARefusedDraftCarriesTheFindingsThatCausedIt(t *testing.T) {
	// An author told only that their plan was refused has to guess, and the
	// thing they would guess wrong about is which of several roles they
	// shortchanged.
	plans := &stubPlans{err: &api.ErrPlanRefused{
		Reason: "This plan would not offer every candidate the same interview.",
		Review: api.PlanReview{
			Version: "plan-review-1", Blocked: true,
			Findings: []api.PlanFinding{{
				Code: "UNEQUAL_ACROSS_ROLES", Severity: "violation",
				Detail: "rl_a reaches 4 and rl_b reaches 3",
			}},
		},
	}}
	handler := servePlans(t, plans)

	status, body := campaignRequest(t, handler, http.MethodPost, plansPath,
		`{"reference":"plan/acme","version":"1.0.0","schema_version":"2.0","body":{}}`)

	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d: %v", status, body)
	}
	// The envelope nests the code, and the detail matters: an author reads
	// the message and a screen groups by the code.
	envelope, _ := body["error"].(map[string]any)
	if envelope["code"] != "PLAN_REFUSED" {
		t.Fatalf("code = %v", envelope["code"])
	}
	if envelope["message"] == "" {
		t.Fatalf("the refusal carries no message: %v", envelope)
	}
}

func TestADraftCarriesWhatSittingItWouldBeLike(t *testing.T) {
	// The observations are what the author is choosing to keep, and this is
	// the only moment they are choosing.
	drafted := aPlanVersion()
	drafted.Review = &api.PlanReview{
		Version: "plan-review-1",
		Findings: []api.PlanFinding{{
			Code: "COMPETENCY_UNREACHABLE", Severity: "observation",
			Detail: "role rl_a has 4 competencies and this plan reaches 3",
		}},
	}
	handler := servePlans(t, &stubPlans{drafted: drafted})

	status, body := campaignRequest(t, handler, http.MethodPost, plansPath,
		`{"reference":"plan/acme","version":"1.0.0","schema_version":"2.0","body":{}}`)

	if status != http.StatusCreated {
		t.Fatalf("status = %d: %v", status, body)
	}
	review, ok := body["review"].(map[string]any)
	if !ok {
		t.Fatalf("the draft arrived without its review: %v", body)
	}
	findings, _ := review["findings"].([]any)
	if len(findings) != 1 {
		t.Fatalf("findings = %v", review["findings"])
	}
	finding, _ := findings[0].(map[string]any)
	if finding["severity"] != "observation" {
		t.Fatalf("an observation arrived as %v", finding["severity"])
	}
}

func TestTheLifecycleStepReachesTheLibraryVerbatim(t *testing.T) {
	// One endpoint for four steps, so the server knows the order rather than
	// the caller. The step has to arrive unchanged or the wrong transition
	// runs.
	for _, step := range []string{"submit", "approve", "publish", "retire"} {
		plans := &stubPlans{drafted: aPlanVersion()}
		handler := servePlans(t, plans)

		status, body := campaignRequest(t, handler, http.MethodPost,
			plansPath+"/00000000-0000-7000-8000-0000000000f1/lifecycle",
			`{"step":"`+step+`"}`)

		if status != http.StatusOK {
			t.Fatalf("%s: status = %d %v", step, status, body)
		}
		if plans.sawStep != step {
			t.Fatalf("step %q arrived as %q", step, plans.sawStep)
		}
	}
}

func TestReadingTheLibraryDoesNotRequireAuthorityToChangeIt(t *testing.T) {
	// Every membership role reads plans. "What will this campaign ask" is a
	// question somebody whose whole role is oversight has to be able to answer
	// without being able to change the answer.
	handler := servePlans(t, &stubPlans{plans: []api.PlanVersion{aPlanVersion()}},
		authz.PlanRead)

	status, body := campaignRequest(t, handler, http.MethodGet, plansPath, "")

	if status != http.StatusOK {
		t.Fatalf("a reader could not read the library: %d %v", status, body)
	}
}

func TestDraftingRequiresMoreThanReading(t *testing.T) {
	handler := servePlans(t, &stubPlans{drafted: aPlanVersion()}, authz.PlanRead)

	status, _ := campaignRequest(t, handler, http.MethodPost, plansPath,
		`{"reference":"plan/acme","version":"1.0.0","schema_version":"2.0","body":{}}`)

	if status == http.StatusCreated {
		t.Fatal("a reader drafted a plan")
	}
}

func TestTheLibraryIsScopedToTheCallersOwnWorkspace(t *testing.T) {
	// The tenant comes from the authenticated principal, never the request.
	plans := &stubPlans{plans: []api.PlanVersion{aPlanVersion()}}
	handler := servePlans(t, plans)

	if status, body := campaignRequest(t, handler, http.MethodGet, plansPath, ""); status != http.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	if plans.sawTenant != campaignTenant {
		t.Fatalf("read for tenant %q, want the caller's own %q", plans.sawTenant, campaignTenant)
	}
}
