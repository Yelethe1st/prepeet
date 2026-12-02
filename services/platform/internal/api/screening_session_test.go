package api_test

import (
	"net/http"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// The candidate's read of their own screening session, which the prepare
// screen polls while it composes. Owner-scoped: the candidate is the session
// cookie, never a parameter, and somebody else's session is not found.

const screeningSessionPath = "/api/v1/screening/sessions/00000000-0000-7000-8000-00000000dd01"

func TestTheScreeningSessionIsReadAsTheCaller(t *testing.T) {
	stub := defaultStubScreening()
	stub.screeningSession = api.ScreeningSessionView{
		SessionID: "00000000-0000-7000-8000-00000000dd01", CampaignID: "00000000-0000-7000-8000-00000000c123",
		State: "ready", Employer: "Acme", Role: "Backend Engineer",
	}
	status, body := jsonGetAuthed(t, serveScreeningAuthed(t, stub), screeningSessionPath, true)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if stub.sawSessionFor != progressionUser || stub.sawSessionID != "00000000-0000-7000-8000-00000000dd01" {
		t.Fatalf("read for %q, session %q", stub.sawSessionFor, stub.sawSessionID)
	}
	if body["state"] != "ready" || body["employer"] != "Acme" || body["role"] != "Backend Engineer" ||
		body["campaign_id"] != "00000000-0000-7000-8000-00000000c123" {
		t.Fatalf("body = %v", body)
	}
	if _, present := body["failure_code"]; present {
		t.Fatalf("a session that did not fail carries a failure code: %v", body)
	}
}

func TestAFailedCompositionCarriesItsReference(t *testing.T) {
	stub := defaultStubScreening()
	stub.screeningSession = api.ScreeningSessionView{
		SessionID: "00000000-0000-7000-8000-00000000dd01", CampaignID: "00000000-0000-7000-8000-00000000c123",
		State: "composition_failed", Employer: "Acme", FailureCode: "PLAN_UNREADABLE",
	}
	_, body := jsonGetAuthed(t, serveScreeningAuthed(t, stub), screeningSessionPath, true)
	if body["failure_code"] != "PLAN_UNREADABLE" {
		t.Fatalf("body = %v", body)
	}
	if _, present := body["role"]; present {
		t.Fatalf("an unknown role is sent as present: %v", body)
	}
}

func TestSomebodyElsesScreeningSessionIsNotFound(t *testing.T) {
	stub := defaultStubScreening()
	stub.screeningSessionErr = api.ErrSessionMissing
	status, _ := jsonGetAuthed(t, serveScreeningAuthed(t, stub), screeningSessionPath, true)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
}

func TestTheScreeningSessionRequiresASession(t *testing.T) {
	status, _ := jsonGetAuthed(t, serveScreeningAuthed(t, defaultStubScreening()), screeningSessionPath, false)
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status)
	}
}

func TestTheCursorAppearsOnceTheInterviewHasOpenedAnEpoch(t *testing.T) {
	stub := defaultStubScreening()
	stub.screeningSession = api.ScreeningSessionView{
		SessionID: "00000000-0000-7000-8000-00000000dd01", CampaignID: "00000000-0000-7000-8000-00000000c123",
		State: "in_progress", Employer: "Acme", ConnectionEpoch: 2, AcceptedSequence: 7,
	}
	_, body := jsonGetAuthed(t, serveScreeningAuthed(t, stub), screeningSessionPath, true)
	cursor, ok := body["cursor"].(map[string]any)
	if !ok || cursor["connection_epoch"] != float64(2) || cursor["accepted_sequence"] != float64(7) {
		t.Fatalf("body = %v", body)
	}

	stub.screeningSession.ConnectionEpoch = 0
	_, body = jsonGetAuthed(t, serveScreeningAuthed(t, stub), screeningSessionPath, true)
	if _, present := body["cursor"]; present {
		t.Fatalf("a session that never connected carries a cursor: %v", body)
	}
}
