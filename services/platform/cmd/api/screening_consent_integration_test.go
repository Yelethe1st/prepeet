//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/token"
)

// The screening consent gate against real PostgreSQL (SCR-02).
//
// Before this, a candidate who refused the interview itself still got a
// session: their answers were stored with every purpose marked optional, and
// the disclosure version and digest they sent were recorded without being
// compared with anything. Each test here starts from an accepted invitation
// to an open campaign whose pinned disclosure requires the interview and
// offers model improvement.

type consentCampaign struct {
	campaign   recruiting.Campaign
	candidate  string
	disclosure content.Artifact
}

// publishDisclosure publishes one disclosure through the registry's real
// lifecycle, under a reference of its own.
func publishDisclosure(t *testing.T) content.Artifact {
	t.Helper()
	ctx := context.Background()
	registry := content.NewStore(usagePool)
	seedBriefAuthors(t)

	sections := map[string]string{}
	for _, area := range recruiting.RequiredDisclosureAreas() {
		sections[area] = "What a candidate is told about " + area + "."
	}
	body, err := json.Marshal(map[string]any{
		"sections": sections,
		"purposes": []map[string]any{
			{"name": "interview", "required": true, "statement": "I agree to this interview being recorded."},
			{"name": "model_improvement", "required": false, "statement": "My answers may improve the models."},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := registry.CreateDraft(ctx, content.Draft{
		Type: recruiting.DisclosureArtifactType, Reference: "disclosure/" + id.New().String(),
		Version: "1.0.0", SchemaVersion: "1.0", Body: body, CreatedBy: briefAuthor,
	})
	if err != nil {
		t.Fatalf("drafting the disclosure: %v", err)
	}
	step := draft
	for _, to := range []content.Status{content.StatusValidating, content.StatusApproved} {
		if step, err = registry.Transition(ctx, step, to); err != nil {
			t.Fatalf("walking the disclosure to %s: %v", to, err)
		}
	}
	published, err := registry.Publish(ctx, step, briefReviewer)
	if err != nil {
		t.Fatalf("publishing the disclosure: %v", err)
	}
	return published
}

// acceptedCampaign opens a campaign pinning the disclosure (or none), and
// has a fresh candidate accept an invitation to it.
func acceptedCampaign(t *testing.T, withDisclosure bool) consentCampaign {
	t.Helper()
	ctx := context.Background()
	store := recruiting.NewStore(usagePool)
	setup := consentCampaign{}

	pins := []recruiting.Pin{
		{Type: "rubric", Reference: "rubric/x", Version: "1.0.0", Digest: digestOf("a")},
		{Type: "calibration", Reference: "calibration/x", Version: "1.0.0", Digest: digestOf("b")},
		{Type: "persona", Reference: "persona/x", Version: "1.0.0", Digest: digestOf("c")},
		{Type: "plan", Reference: "plan/x", Version: "1.0.0", Digest: digestOf("d")},
	}
	if withDisclosure {
		setup.disclosure = publishDisclosure(t)
		pins = append(pins, recruiting.Pin{
			Type: recruiting.DisclosureArtifactType, Reference: setup.disclosure.Reference,
			Version: setup.disclosure.Version, Digest: setup.disclosure.Digest,
		})
	}
	// Sessions reference the tenant by foreign key. Seeded here, idempotently,
	// so a start succeeds without depending on another test having run first.
	admin, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, `
		INSERT INTO tenancy.tenants (id, name, slug, region)
		VALUES ($1, 'Northwind', 'northwind-consent', 'eu-west-2')
		ON CONFLICT DO NOTHING`, usageTenant); err != nil {
		t.Fatalf("seeding the tenant: %v", err)
	}
	determination := seedUsageDetermination(t)
	draft, err := store.CreateDraft(ctx, recruiting.Campaign{
		TenantID: usageTenant, Name: "Consent gate", RoleReference: "role/backend",
		Jurisdiction: "GB", CreatedBy: id.New().String(),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	setup.campaign, err = store.Open(ctx, draft, recruiting.Opening{
		Determination: recruiting.Determination{ID: determination, Jurisdiction: "GB"},
		Pins:          pins,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	setup.candidate = id.New().String()
	if _, err := usagePool.Exec(ctx, `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		setup.candidate, "consent-"+setup.candidate+"@example.com"); err != nil {
		t.Fatalf("seeding the candidate: %v", err)
	}
	minted, err := token.New(token.PurposeInvitation)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.IssueInvitation(ctx, recruiting.IssueInvitationInput{
		Campaign: setup.campaign, Recipient: "consent-" + setup.candidate + "@example.com",
		IssuedBy: id.New().String(), ExpiresAt: time.Now().Add(recruiting.InvitationExpiry),
		TokenHash: minted.Hash,
	}, func(pgx.Tx) (string, error) { return id.New().String(), nil }); err != nil {
		t.Fatalf("issuing: %v", err)
	}
	if _, err := store.AcceptInvitationByToken(ctx, minted.Hash, setup.candidate); err != nil {
		t.Fatalf("accepting: %v", err)
	}
	return setup
}

func consentAdapter() screeningAdapter {
	registry := content.NewStore(usagePool)
	return newScreeningAdapter(recruiting.NewStore(usagePool), nil,
		tenantadmin.NewSettingsStore(usagePool), catalog.NewService(wiring.NewRegistry(registry)),
		interview.NewStore(usagePool), nil, registry)
}

func (c consentCampaign) start(answers ...api.ScreeningConsent) (api.StartedScreeningSession, error) {
	return consentAdapter().StartScreeningSession(context.Background(), c.candidate, api.ScreeningStart{
		CampaignID: c.campaign.ID, DisclosureVersion: c.disclosure.Version,
		DisclosureDigest: c.disclosure.Digest, Consents: answers,
	})
}

// nothingHappened asserts a refused start left no session and no record.
func (c consentCampaign) nothingHappened(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, has, err := interview.NewStore(usagePool).ScreeningPhaseForCandidate(ctx, c.campaign.ID, c.candidate); err != nil || has {
		t.Fatalf("a refused start created a session (err %v)", err)
	}
	acceptances, err := recruiting.NewStore(usagePool).AcceptancesFor(ctx, usageTenant, c.campaign.ID, c.candidate)
	if err != nil || len(acceptances) != 0 {
		t.Fatalf("a refused start recorded %d acceptances (err %v)", len(acceptances), err)
	}
}

func refusedOn(t *testing.T, err error, field, code string) {
	t.Helper()
	var invalid *api.ValidationError
	if !errors.As(err, &invalid) || len(invalid.Fields) != 1 ||
		invalid.Fields[0].Field != field || invalid.Fields[0].Code != code {
		t.Fatalf("err = %v, want %s refused as %s", err, field, code)
	}
}

func TestACandidateWhoRefusesTheInterviewGetsNoSession(t *testing.T) {
	setup := acceptedCampaign(t, true)
	_, err := setup.start(
		api.ScreeningConsent{Purpose: "interview", Granted: false},
		api.ScreeningConsent{Purpose: "model_improvement", Granted: true})
	refusedOn(t, err, "consents", "CONSENT_REFUSED")
	setup.nothingHappened(t)
}

func TestACandidateWhoAnswersNothingGetsNoSession(t *testing.T) {
	setup := acceptedCampaign(t, true)
	_, err := setup.start()
	refusedOn(t, err, "consents", "CONSENT_MISSING")
	setup.nothingHappened(t)
}

func TestAnAnswerToAQuestionNobodyAskedIsRefused(t *testing.T) {
	setup := acceptedCampaign(t, true)
	_, err := setup.start(
		api.ScreeningConsent{Purpose: "interview", Granted: true},
		api.ScreeningConsent{Purpose: "marketing", Granted: true})
	refusedOn(t, err, "consents", "CONSENT_PURPOSE_UNKNOWN")
	setup.nothingHappened(t)
}

func TestADisclosureTheCampaignDidNotPinIsRefused(t *testing.T) {
	// The browser says what it showed; the campaign says what must be shown.
	// Recording the browser's word was recording consent to text the
	// employer may never have published.
	setup := acceptedCampaign(t, true)
	setup.disclosure.Digest = digestOf("f")
	_, err := setup.start(api.ScreeningConsent{Purpose: "interview", Granted: true})
	refusedOn(t, err, "disclosure_digest", "DISCLOSURE_NOT_CURRENT")
	setup.nothingHappened(t)
}

func TestACampaignOpenedWithoutADisclosureAdmitsNobody(t *testing.T) {
	// Campaigns opened before a disclosure was required have nothing to show
	// and nothing to gate on, so they admit no new session.
	setup := acceptedCampaign(t, false)
	setup.disclosure = content.Artifact{Version: "1.0.0", Digest: digestOf("e")}
	_, err := setup.start(api.ScreeningConsent{Purpose: "interview", Granted: true})
	if !errors.Is(err, api.ErrCampaignNotOpen) {
		t.Fatalf("err = %v, want the campaign refused as not admitting sessions", err)
	}
	setup.nothingHappened(t)
}

func TestConsentToTheInterviewStartsItWhateverTheOptionalAnswer(t *testing.T) {
	setup := acceptedCampaign(t, true)
	started, err := setup.start(
		api.ScreeningConsent{Purpose: "interview", Granted: true},
		api.ScreeningConsent{Purpose: "model_improvement", Granted: false})
	if err != nil {
		t.Fatalf("a candidate who consented was refused: %v", err)
	}
	if started.SessionID == "" || started.State != string(interview.StateComposing) {
		t.Fatalf("started = %+v", started)
	}

	// Recorded as the disclosure asked, not as the request said.
	standing, err := recruiting.NewStore(usagePool).StandingConsent(context.Background(),
		usageTenant, setup.campaign.ID, setup.candidate)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]recruiting.ConsentDecision{}
	for _, decision := range standing {
		got[decision.Purpose] = decision
	}
	if !got["interview"].Required || !got["interview"].Granted ||
		got["model_improvement"].Required || got["model_improvement"].Granted {
		t.Fatalf("standing consent = %+v", standing)
	}
}

// The read the consent screen is built from, against the same pinned
// artifact the gate decides from: what a candidate is shown and what they
// are checked against cannot drift apart, because they are one document.

func TestTheCandidateReadsThePinnedDisclosureInOrder(t *testing.T) {
	setup := acceptedCampaign(t, true)
	read, err := consentAdapter().Disclosure(context.Background(), setup.candidate, setup.campaign.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.Version != setup.disclosure.Version || read.Digest != setup.disclosure.Digest {
		t.Fatalf("read %s %s, want the pin %s %s", read.Version, read.Digest,
			setup.disclosure.Version, setup.disclosure.Digest)
	}
	areas := recruiting.RequiredDisclosureAreas()
	if len(read.Sections) != len(areas) || read.Sections[0].Area != areas[0] ||
		read.Sections[len(areas)-1].Area != areas[len(areas)-1] {
		t.Fatalf("sections = %+v", read.Sections)
	}
	if len(read.Purposes) != 2 || !read.Purposes[0].Required || read.Purposes[1].Required ||
		read.Purposes[0].Statement != "I agree to this interview being recorded." {
		t.Fatalf("purposes = %+v", read.Purposes)
	}
	if read.Employer == "" || read.Role == "" {
		t.Fatalf("employer %q, role %q: the candidate is not told who is asking", read.Employer, read.Role)
	}

	// What was read is what the gate admits against.
	answers := make([]api.ScreeningConsent, 0, len(read.Purposes))
	for _, purpose := range read.Purposes {
		answers = append(answers, api.ScreeningConsent{Purpose: purpose.Name, Granted: purpose.Required})
	}
	if _, err := consentAdapter().StartScreeningSession(context.Background(), setup.candidate, api.ScreeningStart{
		CampaignID: setup.campaign.ID, DisclosureVersion: read.Version,
		DisclosureDigest: read.Digest, Consents: answers,
	}); err != nil {
		t.Fatalf("answering what was read was refused: %v", err)
	}
}

func TestTheDisclosureIsNotReadBySomeoneNotInvited(t *testing.T) {
	setup := acceptedCampaign(t, true)
	_, err := consentAdapter().Disclosure(context.Background(), id.New().String(), setup.campaign.ID)
	if !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("err = %v, want the campaign answered as missing", err)
	}
}

func TestACampaignWithoutADisclosureHasNothingToRead(t *testing.T) {
	setup := acceptedCampaign(t, false)
	_, err := consentAdapter().Disclosure(context.Background(), setup.candidate, setup.campaign.ID)
	if !errors.Is(err, api.ErrCampaignNotOpen) {
		t.Fatalf("err = %v, want not open", err)
	}
}
