//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The read the screening prepare screen polls, against real PostgreSQL. A
// candidate who consented reads their own session as it composes; nobody
// else reads it, however they came by its id.

func startedScreening(t *testing.T) (consentCampaign, string) {
	t.Helper()
	setup := acceptedCampaign(t, true)
	started, err := setup.start(api.ScreeningConsent{Purpose: "interview", Granted: true})
	if err != nil {
		t.Fatalf("starting: %v", err)
	}
	return setup, started.SessionID
}

func TestTheCandidateReadsTheirScreeningSessionAsItComposes(t *testing.T) {
	setup, sessionID := startedScreening(t)
	view, err := consentAdapter().ScreeningSession(context.Background(), setup.candidate, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if view.SessionID != sessionID || view.CampaignID != setup.campaign.ID ||
		view.State != string(interview.StateComposing) {
		t.Fatalf("view = %+v", view)
	}
	if view.Employer == "" || view.Role == "" {
		t.Fatalf("employer %q, role %q: the screen cannot say who the interview is for", view.Employer, view.Role)
	}
	if view.FailureCode != "" {
		t.Fatalf("a composing session carries failure %q", view.FailureCode)
	}
}

func TestAnotherCandidateCannotReadTheSessionByItsID(t *testing.T) {
	_, sessionID := startedScreening(t)
	_, err := consentAdapter().ScreeningSession(context.Background(), id.New().String(), sessionID)
	if !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("err = %v, want the session answered as missing", err)
	}
}

func TestASessionThatDoesNotExistIsMissing(t *testing.T) {
	setup := acceptedCampaign(t, true)
	_, err := consentAdapter().ScreeningSession(context.Background(), setup.candidate, id.New().String())
	if !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("err = %v, want missing", err)
	}
}
