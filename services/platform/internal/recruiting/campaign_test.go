package recruiting_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
)

// The three things SCR-01 is for, and the fourth ADR-0020 adds.
//
// These run against fakes rather than Postgres because what is being tested is
// the opening decision, not the storage. The storage half of the same rules
// lives in the migration as CHECK constraints and triggers, and is exercised by
// campaign_integration_test.go: both halves exist deliberately, because a rule
// enforced only in Go is a rule a future query can walk around, and a rule
// enforced only in the database produces an error nobody can act on.

// stubArtifacts answers what recruiting is allowed to know about an artifact.
//
// recruiting owns the recruiting schema and nothing else, so it cannot read
// content.artifacts and must be told. That is ADR-0005's consumer-defined port,
// and this is the test's implementation of it.
type stubArtifacts struct {
	published map[string]recruiting.Artifact
	err       error
}

func (s stubArtifacts) PublishedArtifact(_ context.Context, tenantID, reference string) (recruiting.Artifact, error) {
	if s.err != nil {
		return recruiting.Artifact{}, s.err
	}
	artifact, found := s.published[reference]
	if !found {
		return recruiting.Artifact{}, recruiting.ErrNotPublished
	}
	return artifact, nil
}

// stubDeterminations answers which jurisdictions have a recorded determination.
type stubDeterminations struct {
	byJurisdiction map[string]recruiting.Determination
}

func (s stubDeterminations) LatestDetermination(_ context.Context, jurisdiction string) (recruiting.Determination, error) {
	determination, found := s.byJurisdiction[jurisdiction]
	if !found {
		return recruiting.Determination{}, recruiting.ErrNoDetermination
	}
	return determination, nil
}

func publishedSet() map[string]recruiting.Artifact {
	return map[string]recruiting.Artifact{
		"rubric/backend-v3":   {Reference: "rubric/backend-v3", Type: "rubric", Digest: digest('a'), Version: "3.0.0"},
		"calibration/backend": {Reference: "calibration/backend", Type: "calibration", Digest: digest('b'), Version: "1.2.0"},
		"persona/neutral":     {Reference: "persona/neutral", Type: "persona", Digest: digest('c'), Version: "1.0.0"},
		"plan/standard-45":    {Reference: "plan/standard-45", Type: "plan", Digest: digest('d'), Version: "2.0.0"},
		"catalog":             {Reference: "catalog", Type: "catalogue", Digest: digest('e'), Version: "1.0.0"},
		"disclosure/acme-gb": {
			Reference: "disclosure/acme-gb", Type: "screening_disclosure", Digest: digest('f'),
			Version: "1.0.0", Body: completeDisclosure(),
		},
	}
}

// completeDisclosure is a disclosure an opening accepts.
func completeDisclosure() []byte {
	sections := map[string]string{}
	for _, area := range recruiting.RequiredDisclosureAreas() {
		sections[area] = "About " + area + "."
	}
	body, _ := json.Marshal(map[string]any{
		"sections": sections,
		"purposes": []map[string]any{{"name": "interview", "required": true, "statement": "I agree."}},
	})
	return body
}

// digest builds a digest in the shape content.DigestOf produces, which is
// "sha256:" followed by 64 hex characters. The shape matters: the campaign_pin
// constraint refuses anything else, so a test using a shorter placeholder would
// pass here and fail against the database.
func digest(fill byte) string {
	out := make([]byte, 64)
	for i := range out {
		out[i] = fill
	}
	return "sha256:" + string(out)
}

func gbDetermination() recruiting.Determination {
	return recruiting.Determination{
		ID: "det-gb-1", Jurisdiction: "GB", Version: 1,
		ResultDisclosure: "evidence_without_band", AppealStatus: "right",
		Approver: "A. Counsel", ApprovedAt: time.Now(),
	}
}

func newService(artifacts recruiting.Artifacts, determinations recruiting.Determinations) *recruiting.Service {
	return recruiting.NewService(artifacts, determinations)
}

func draft() recruiting.Campaign {
	return recruiting.Campaign{
		ID: "campaign-1", TenantID: "tenant-1", Name: "Backend hire",
		RoleReference: "role/backend", Jurisdiction: "GB", Status: recruiting.StatusDraft,
	}
}

func fullPins() []recruiting.PinRequest {
	return []recruiting.PinRequest{
		{Type: "rubric", Reference: "rubric/backend-v3"},
		{Type: "calibration", Reference: "calibration/backend"},
		{Type: "persona", Reference: "persona/neutral"},
		{Type: "plan", Reference: "plan/standard-45"},
		{Type: "catalogue", Reference: "catalog"},
		{Type: "screening_disclosure", Reference: "disclosure/acme-gb"},
	}
}

// pinsWithDisclosure is fullPins with the disclosure replaced.
func pinsWithDisclosure(reference string) []recruiting.PinRequest {
	pins := fullPins()
	pins[len(pins)-1] = recruiting.PinRequest{Type: "screening_disclosure", Reference: reference}
	return pins
}

// SCR-02: a campaign cannot open without telling its candidates what they
// must be told, and without saying which consents its interview needs.
func TestOpeningRefusesACampaignThatDisclosesNothing(t *testing.T) {
	t.Parallel()
	service := newService(
		stubArtifacts{published: publishedSet()},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)
	_, err := service.ResolveOpening(context.Background(), draft(), fullPins()[:5])
	if !errors.Is(err, recruiting.ErrIncompleteConfiguration) || !strings.Contains(err.Error(), "screening_disclosure") {
		t.Fatalf("a campaign with no disclosure opened: %v", err)
	}
}

func TestOpeningRefusesADisclosureThatCannotBeShown(t *testing.T) {
	t.Parallel()
	available := publishedSet()
	incomplete := available["disclosure/acme-gb"]
	incomplete.Reference = "disclosure/half"
	incomplete.Body = []byte(`{"sections":{"employer":"Acme"},"purposes":[{"name":"interview","required":true}]}`)
	available["disclosure/half"] = incomplete
	service := newService(
		stubArtifacts{published: available},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)
	_, err := service.ResolveOpening(context.Background(), draft(), pinsWithDisclosure("disclosure/half"))
	if !errors.Is(err, recruiting.ErrDisclosureIncomplete) {
		t.Fatalf("an incomplete disclosure was pinned: %v", err)
	}
}

func TestOpeningRefusesSomethingElsePinnedAsTheDisclosure(t *testing.T) {
	// The reference resolves and is published; it is a rubric. Pinned as the
	// disclosure, every candidate would be shown a rubric and asked nothing.
	t.Parallel()
	service := newService(
		stubArtifacts{published: publishedSet()},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)
	_, err := service.ResolveOpening(context.Background(), draft(), pinsWithDisclosure("rubric/backend-v3"))
	if !errors.Is(err, recruiting.ErrWrongArtifactType) {
		t.Fatalf("a rubric was pinned as the disclosure: %v", err)
	}
}

// Criterion one: a campaign cannot be opened against a draft or unpublished
// configuration.
func TestOpeningRefusesAnUnpublishedArtifact(t *testing.T) {
	t.Parallel()

	// The rubric this campaign names is not in the published set, which is what
	// an artifact still in draft or in validating looks like from here.
	available := publishedSet()
	delete(available, "rubric/backend-v3")
	service := newService(
		stubArtifacts{published: available},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)

	_, err := service.ResolveOpening(context.Background(), draft(), fullPins())

	if !errors.Is(err, recruiting.ErrNotPublished) {
		t.Fatalf("an unpublished rubric was accepted: %v", err)
	}
}

func TestOpeningRefusesAMissingArtifactKind(t *testing.T) {
	t.Parallel()

	service := newService(
		stubArtifacts{published: publishedSet()},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)

	// No persona. A campaign with no persona has no interviewer, and finding
	// that out at the candidate's first invitation is too late.
	incomplete := []recruiting.PinRequest{
		{Type: "rubric", Reference: "rubric/backend-v3"},
		{Type: "calibration", Reference: "calibration/backend"},
		{Type: "plan", Reference: "plan/standard-45"},
		{Type: "catalogue", Reference: "catalog"},
	}

	_, err := service.ResolveOpening(context.Background(), draft(), incomplete)

	if !errors.Is(err, recruiting.ErrIncompleteConfiguration) {
		t.Fatalf("a campaign with no persona was opened: %v", err)
	}
}

// ICT-02: a campaign that froze no catalogue cannot open.
//
// Its sessions are briefed with a role title and a persona read out of the
// catalogue. Leaving it unpinned means editing a role mid-campaign brief
// later candidates differently, while every session's bundle goes on
// asserting identical configuration, so the record cannot even say it
// happened. Equivalent opportunity within a campaign is checkable only if
// what was offered is frozen with everything else.
func TestOpeningRefusesACampaignThatFrozeNoCatalogue(t *testing.T) {
	t.Parallel()

	service := newService(
		stubArtifacts{published: publishedSet()},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)

	_, err := service.ResolveOpening(context.Background(), draft(), []recruiting.PinRequest{
		{Type: "rubric", Reference: "rubric/backend-v3"},
		{Type: "calibration", Reference: "calibration/backend"},
		{Type: "persona", Reference: "persona/neutral"},
		{Type: "plan", Reference: "plan/standard-45"},
	})

	if !errors.Is(err, recruiting.ErrIncompleteConfiguration) {
		t.Fatalf("a campaign with no catalogue was opened: %v", err)
	}
}

// ADR-0020: no determination, no campaign.
func TestOpeningRefusesAJurisdictionWithNoDetermination(t *testing.T) {
	t.Parallel()

	service := newService(
		stubArtifacts{published: publishedSet()},
		// Determined for GB, and this campaign is not in GB.
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)
	elsewhere := draft()
	elsewhere.Jurisdiction = "DE"

	_, err := service.ResolveOpening(context.Background(), elsewhere, fullPins())

	if !errors.Is(err, recruiting.ErrNoDetermination) {
		t.Fatalf("a campaign opened where no legal determination exists: %v", err)
	}
}

func TestOpeningPinsTheDeterminationItWasCheckedAgainst(t *testing.T) {
	t.Parallel()

	service := newService(
		stubArtifacts{published: publishedSet()},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)

	opening, err := service.ResolveOpening(context.Background(), draft(), fullPins())
	if err != nil {
		t.Fatalf("ResolveOpening: %v", err)
	}

	if opening.Determination.ID != "det-gb-1" {
		t.Fatalf("the campaign pinned %q, not the determination it was checked against",
			opening.Determination.ID)
	}
}

// Criterion two: publishing a new rubric version does not alter a running
// campaign. The structural half is that what gets pinned is the digest, because
// a reference resolves to whatever is current and a digest to what was chosen.
func TestOpeningPinsDigestsRatherThanReferences(t *testing.T) {
	t.Parallel()

	service := newService(
		stubArtifacts{published: publishedSet()},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)

	opening, err := service.ResolveOpening(context.Background(), draft(), fullPins())
	if err != nil {
		t.Fatalf("ResolveOpening: %v", err)
	}

	if len(opening.Pins) != len(fullPins()) {
		t.Fatalf("pinned %d artifacts, want %d", len(opening.Pins), len(fullPins()))
	}
	for _, pin := range opening.Pins {
		if len(pin.Digest) != len("sha256:")+64 {
			t.Errorf("the %s pin carries no digest, so it names whatever is current: %+v",
				pin.Type, pin)
		}
	}
}

func TestARepublishedArtifactDoesNotMoveAnAlreadyOpenedCampaign(t *testing.T) {
	t.Parallel()

	available := publishedSet()
	determinations := stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}}
	artifacts := &mutableArtifacts{published: available}
	service := newService(artifacts, determinations)

	opened, err := service.ResolveOpening(context.Background(), draft(), fullPins())
	if err != nil {
		t.Fatalf("ResolveOpening: %v", err)
	}
	before := digestOf(t, opened.Pins, "rubric")

	// The rubric is republished at a new version, which is the ordinary thing
	// that happens to a rubric while a campaign is running.
	artifacts.published["rubric/backend-v3"] = recruiting.Artifact{
		Reference: "rubric/backend-v3", Type: "rubric", Digest: digest('z'), Version: "4.0.0",
	}

	after := digestOf(t, opened.Pins, "rubric")
	if before != after {
		t.Fatal("republishing a rubric changed what an already opened campaign points at")
	}
}

// mutableArtifacts is the published set as something a test can change
// underneath a campaign that has already opened.
type mutableArtifacts struct {
	published map[string]recruiting.Artifact
}

func (m *mutableArtifacts) PublishedArtifact(_ context.Context, tenantID, reference string) (recruiting.Artifact, error) {
	artifact, found := m.published[reference]
	if !found {
		return recruiting.Artifact{}, recruiting.ErrNotPublished
	}
	return artifact, nil
}

func digestOf(t *testing.T, pins []recruiting.Pin, kind string) string {
	t.Helper()
	for _, pin := range pins {
		if pin.Type == kind {
			return pin.Digest
		}
	}
	t.Fatalf("no %s pin", kind)
	return ""
}

func TestOpeningRefusesACampaignThatIsNotADraft(t *testing.T) {
	t.Parallel()

	service := newService(
		stubArtifacts{published: publishedSet()},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)
	already := draft()
	already.Status = recruiting.StatusOpen

	// Reopening would re-resolve every pin against whatever is current now,
	// which is precisely the drift the digest pinning exists to prevent.
	if _, err := service.ResolveOpening(context.Background(), already, fullPins()); err == nil {
		t.Fatal("an already open campaign was opened again")
	}
}

func TestADuplicateArtifactKindIsRefused(t *testing.T) {
	t.Parallel()

	service := newService(
		stubArtifacts{published: publishedSet()},
		stubDeterminations{byJurisdiction: map[string]recruiting.Determination{"GB": gbDetermination()}},
	)
	twoRubrics := append(fullPins(), recruiting.PinRequest{
		Type: "rubric", Reference: "rubric/backend-v3",
	})

	// "One rubric" is the schema's primary key, and it is also a rule the
	// service should not need the database to discover for it.
	if _, err := service.ResolveOpening(context.Background(), draft(), twoRubrics); err == nil {
		t.Fatal("a campaign pinned two rubrics")
	}
}
