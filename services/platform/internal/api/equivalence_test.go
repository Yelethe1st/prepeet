package api_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

// Criterion 17 from the wire's side.
//
// Three things this surface must never do, each of which would be worse than
// having no report at all: render an indeterminate campaign as a pass, carry
// anything about how a candidate answered, and let somebody read a campaign
// they have no claim on. A fairness report about another company's hiring is
// among the last documents that should be reachable by guessing an identifier.

type stubEquivalence struct {
	report      api.EquivalenceReport
	err         error
	sawTenant   string
	sawCampaign string
}

func (s *stubEquivalence) CampaignEquivalence(
	_ context.Context, tenantID, campaignID string,
) (api.EquivalenceReport, error) {
	s.sawTenant, s.sawCampaign = tenantID, campaignID
	if s.err != nil {
		return api.EquivalenceReport{}, s.err
	}
	return s.report, nil
}

func serveEquivalence(
	t *testing.T, recruiting *stubRecruiting, equivalence *stubEquivalence,
) http.Handler {
	t.Helper()
	identity := &fakeIdentity{
		principal: api.Principal{UserID: progressionUser, ActiveTenantID: campaignTenant},
		allowed:   []authz.Capability{authz.CampaignRead},
	}
	handler, err := api.NewServer(api.ServerConfig{
		Identity: identity, Candidates: &fakeCandidates{}, Documents: &fakeDocuments{},
		Catalog: &fakeCatalog{}, Interviews: &fakeInterviews{}, Members: &fakeMembers{},
		Billing: &fakeBilling{}, Progression: &stubProgression{}, Goals: &stubGoals{}, PersonalRequirements: &stubPersonalRequirements{}, EvidenceBank: &stubEvidenceBank{}, ImprovementConsents: &stubImprovementConsents{},
		SensitiveReads: &recordingAuditor{}, Settings: &stubSettings{}, DataRequests: &stubDataRequests{},
		ScreeningInvitations: defaultStubScreening(), CandidateAccommodations: defaultStubScreening(),
		ReInvitations: defaultStubInvitations(), Requirements: defaultStubRequirements(),
		RecruiterAccommodations: defaultStubInvitations(), Recruiting: recruiting,
		Invitations: defaultStubInvitations(), Roster: &stubRoster{},
		Equivalence: equivalence,
		Environment: config.EnvironmentLocal,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return handler
}

const equivalencePath = "/api/v1/campaigns/00000000-0000-7000-8000-00000000c123/equivalence"

func TestAnIndeterminateCampaignIsNeverServedAsAPass(t *testing.T) {
	// The failure this endpoint exists to avoid. A campaign nobody has sat,
	// or one whose records could not be read, must not reach a recruiter as
	// anything a reasonable person would read as "fair".
	rec := &stubRecruiting{detail: openCampaignDetail()}
	equivalence := &stubEquivalence{report: api.EquivalenceReport{
		Version: "campaign-equivalence-1", Status: "indeterminate", SessionsCompared: 1,
	}}
	handler := serveEquivalence(t, rec, equivalence)

	status, body := campaignRequest(t, handler, http.MethodGet, equivalencePath, "")
	if status != http.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	if body["status"] != "indeterminate" {
		t.Fatalf("status = %v", body["status"])
	}
	// No boolean anywhere that a surface might read instead. The three-valued
	// answer is the answer, and a bool beside it is an invitation to render
	// the wrong one.
	for _, forbidden := range []string{"equivalent", "comparable", "passed", "fair"} {
		if _, present := body[forbidden]; present {
			t.Fatalf("the response carries %q beside the status", forbidden)
		}
	}
}

func TestTheReportCarriesNothingAboutHowAnybodyAnswered(t *testing.T) {
	// The report is read by the same person deciding whether to advance a
	// candidate. A number about opportunity beside a number about quality is
	// read as one number.
	rec := &stubRecruiting{detail: openCampaignDetail()}
	equivalence := &stubEquivalence{report: api.EquivalenceReport{
		Version: "campaign-equivalence-1", Status: "not_equivalent", SessionsCompared: 3,
		Divergences: []api.EquivalenceDivergence{{
			Kind: "required_item_missed", Cause: "controller_or_plan",
			ReasonCode: "REQUIRED_ITEM_NOT_OFFERED", ItemID: "collaboration",
			SessionIDs:  []string{"00000000-0000-7000-8000-00000000a001"},
			Explanation: "offered to other candidates and not to these",
		}},
	}}
	handler := serveEquivalence(t, rec, equivalence)

	status, body := campaignRequest(t, handler, http.MethodGet, equivalencePath, "")
	if status != http.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	for _, forbidden := range []string{"band", "score", "rank", "rating", "confidence", "transcript"} {
		if _, present := body[forbidden]; present {
			t.Fatalf("the report carried %q", forbidden)
		}
	}
	divergences, _ := body["divergences"].([]any)
	if len(divergences) != 1 {
		t.Fatalf("divergences = %v", body["divergences"])
	}
	row, _ := divergences[0].(map[string]any)
	for _, forbidden := range []string{"band", "score", "rank", "rating", "transcript", "text", "answer"} {
		if _, present := row[forbidden]; present {
			t.Fatalf("a finding carried %q", forbidden)
		}
	}
	// The cause and the code are what make a finding actionable and
	// dashboardable, so both have to survive to the wire.
	if row["cause"] != "controller_or_plan" {
		t.Fatalf("cause = %v", row["cause"])
	}
	if row["reason_code"] != "REQUIRED_ITEM_NOT_OFFERED" {
		t.Fatalf("reason_code = %v", row["reason_code"])
	}
	if row["item_id"] != "collaboration" {
		t.Fatalf("item_id = %v", row["item_id"])
	}
}

func TestTheFindingsOrderSurvivesToTheWire(t *testing.T) {
	// Worst first is the domain's decision and the surface must not reorder.
	// A reviewer reads the top of a list, and a real defect sorted below three
	// explainable shortfalls is one that gets skimmed past.
	rec := &stubRecruiting{detail: openCampaignDetail()}
	equivalence := &stubEquivalence{report: api.EquivalenceReport{
		Version: "campaign-equivalence-1", Status: "not_equivalent", SessionsCompared: 4,
		Divergences: []api.EquivalenceDivergence{
			{Kind: "required_item_missed", Cause: "controller_or_plan", ReasonCode: "A"},
			{Kind: "follow_ups_unbounded", Cause: "controller_or_plan", ReasonCode: "B"},
			{Kind: "explained_shortfall", Cause: "technical_incident", ReasonCode: "C"},
		},
	}}
	handler := serveEquivalence(t, rec, equivalence)

	_, body := campaignRequest(t, handler, http.MethodGet, equivalencePath, "")
	divergences, _ := body["divergences"].([]any)
	if len(divergences) != 3 {
		t.Fatalf("divergences = %v", body["divergences"])
	}
	for index, want := range []string{"A", "B", "C"} {
		row, _ := divergences[index].(map[string]any)
		if row["reason_code"] != want {
			t.Fatalf("finding %d is %v, want %s", index, row["reason_code"], want)
		}
	}
}

func TestACampaignTheCallerHasNoClaimOnIsIndistinguishableFromAbsence(t *testing.T) {
	// A fairness report about another company's hiring is exactly the document
	// somebody would most want, so the refusal must not confirm the campaign
	// exists. Not found, not forbidden.
	rec := &stubRecruiting{detailErr: api.ErrCampaignNoAccess}
	equivalence := &stubEquivalence{}
	handler := serveEquivalence(t, rec, equivalence)

	status, body := campaignRequest(t, handler, http.MethodGet, equivalencePath, "")
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %v", status, body)
	}
	// And the report was never computed, so no work was done on a campaign
	// the caller cannot see.
	if equivalence.sawCampaign != "" {
		t.Fatalf("the report was computed for %q before access was decided", equivalence.sawCampaign)
	}
}

func TestTheReportIsScopedToTheCallersOwnTenant(t *testing.T) {
	// The tenant comes from the authenticated principal, never from the
	// request, so a caller cannot ask for another tenant's campaign by naming
	// it.
	rec := &stubRecruiting{detail: openCampaignDetail()}
	equivalence := &stubEquivalence{report: api.EquivalenceReport{
		Version: "campaign-equivalence-1", Status: "equivalent", SessionsCompared: 2,
	}}
	handler := serveEquivalence(t, rec, equivalence)

	if status, body := campaignRequest(t, handler, http.MethodGet, equivalencePath, ""); status != http.StatusOK {
		t.Fatalf("status = %d: %v", status, body)
	}
	if equivalence.sawTenant != campaignTenant {
		t.Fatalf("computed for tenant %q, want the caller's own %q",
			equivalence.sawTenant, campaignTenant)
	}
}

func TestAFailedReportIsAnErrorRatherThanAnEmptyPass(t *testing.T) {
	// The worst available failure mode: the computation fails, the surface
	// serves a zero-valued report, and a campaign nobody measured renders as
	// one with no findings.
	rec := &stubRecruiting{detail: openCampaignDetail()}
	equivalence := &stubEquivalence{err: errors.New("the registry is unreachable")}
	handler := serveEquivalence(t, rec, equivalence)

	status, body := campaignRequest(t, handler, http.MethodGet, equivalencePath, "")
	if status == http.StatusOK {
		t.Fatalf("a failed report was served as a report: %v", body)
	}
}
