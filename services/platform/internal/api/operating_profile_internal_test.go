package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

/*
The practice profile switches the employer surface off (ADR-0025).

Decided from the contract's tags, so a new recruiting or tenant operation is
covered without anybody remembering to add it, and refused as not found, before
authentication, so a practice deployment does not even confirm the operation
exists.
*/

func embeddedProfileSurface(t *testing.T) profileSurface {
	t.Helper()
	spec, err := prepeetapi.GetSpec()
	if err != nil {
		t.Fatalf("reading the embedded contract: %v", err)
	}
	surface, err := profileSurfaceIn(spec)
	if err != nil {
		t.Fatalf("reading the profile surface: %v", err)
	}
	return surface
}

func TestEveryOperationIsTaggedAndTheEmployerSurfaceIsFound(t *testing.T) {
	t.Parallel()

	// profileSurfaceIn refuses an untagged operation, so reaching here means
	// every operation carries a tag the gate can read.
	surface := embeddedProfileSurface(t)
	for _, operation := range []string{"CreateCampaign", "StartScreeningSession", "StartScreeningInterview", "InviteMember", "SaveTenantSettings"} {
		if !surface.operations[operation] {
			t.Errorf("%s serves employers and is not switched off under practice", operation)
		}
	}
	for _, operation := range []string{"StartInterview", "ListMySessions", "GetCurrentUser", "Logout"} {
		if surface.operations[operation] {
			t.Errorf("%s is part of practice and would be switched off", operation)
		}
	}
}

func TestAnUntaggedOperationIsRefusedAtStartup(t *testing.T) {
	t.Parallel()

	spec, err := prepeetapi.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range spec.Paths.Map() {
		for _, operation := range item.Operations() {
			saved := operation.Tags
			operation.Tags = nil
			_, err := profileSurfaceIn(spec)
			operation.Tags = saved
			if err == nil {
				t.Fatalf("%s had no tag and the gate accepted the contract", operation.OperationID)
			}
			return
		}
	}
}

func gated(t *testing.T, profile config.Profile, operation string) (bool, any) {
	t.Helper()
	reached := false
	handler := func(context.Context, http.ResponseWriter, *http.Request, any) (any, error) {
		reached = true
		return "handled", nil
	}
	auth := &authentication{}
	wrapped := profileGate(profile, embeddedProfileSurface(t), auth)(handler, operation)
	response, err := wrapped(context.Background(), httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/", nil), nil)
	if err != nil {
		t.Fatalf("the gate returned an error rather than a response: %v", err)
	}
	return reached, response
}

func TestUnderPracticeEveryEmployerOperationIsNotFound(t *testing.T) {
	t.Parallel()

	surface := embeddedProfileSurface(t)
	if len(surface.operations) < 30 {
		t.Fatalf("only %d employer operations found; the tags are not being read", len(surface.operations))
	}
	for operation := range surface.operations {
		reached, response := gated(t, config.ProfilePractice, operation)
		if reached {
			t.Errorf("%s reached its handler under practice", operation)
		}
		refusal, ok := response.(failure)
		if !ok || refusal.status != http.StatusNotFound || refusal.code != string(prepeetapi.NOTFOUND) {
			t.Errorf("%s answered %#v, want 404 NOT_FOUND", operation, response)
		}
	}
}

func TestUnderPracticeThePracticeSurfaceIsServed(t *testing.T) {
	t.Parallel()

	if reached, _ := gated(t, config.ProfilePractice, "StartInterview"); !reached {
		t.Fatal("StartInterview was switched off under practice")
	}
}

func TestUnderScreeningNothingIsSwitchedOff(t *testing.T) {
	t.Parallel()

	for _, profile := range []config.Profile{config.ProfileScreening, ""} {
		if reached, _ := gated(t, profile, "CreateCampaign"); !reached {
			t.Errorf("CreateCampaign was switched off under profile %q", profile)
		}
	}
}

func TestUnderPracticeTheEmployerCapabilitiesAreNotOffered(t *testing.T) {
	t.Parallel()

	// The web builds its navigation from these, so withholding them is what
	// hides recruiter and tenant links: one source, no second flag.
	surface := embeddedProfileSurface(t)
	if !surface.capabilities["campaign.create"] {
		t.Fatalf("campaign.create is not withheld; withheld = %v", surface.capabilities)
	}
	held := []string{"campaign.create", "session.create_practice", "candidate.practice.read_own"}
	got := offered(config.ProfilePractice, surface, held)
	if slices.Contains(got, "campaign.create") {
		t.Errorf("practice offers %v, which includes an employer capability", got)
	}
	if !slices.Contains(got, "session.create_practice") || !slices.Contains(got, "candidate.practice.read_own") {
		t.Errorf("practice offers %v, which drops a practice capability", got)
	}
	if all := offered(config.ProfileScreening, surface, held); len(all) != len(held) {
		t.Errorf("screening offers %v, want everything held", all)
	}
}

func TestAPracticeCapabilityUsedBySomeEmployerOperationIsKept(t *testing.T) {
	t.Parallel()

	// A capability is withheld only when nothing outside the employer
	// surface needs it, or practice would lose a control it still serves.
	surface := embeddedProfileSurface(t)
	for capability := range surface.capabilities {
		if surface.usedElsewhere[capability] {
			t.Errorf("%s is withheld but a practice operation needs it", capability)
		}
	}
}

func TestScreeningNotOfferedHasAStableCode(t *testing.T) {
	t.Parallel()

	refusal := (&authentication{}).failed(context.Background(), ErrScreeningNotOffered)
	if refusal.status != http.StatusForbidden || refusal.code != "SCREENING_NOT_OFFERED" {
		t.Fatalf("answered %d %s, want 403 SCREENING_NOT_OFFERED", refusal.status, refusal.code)
	}
}
