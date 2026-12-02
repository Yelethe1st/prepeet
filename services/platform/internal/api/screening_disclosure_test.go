package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// The read a candidate's consent screen is built from. Every word it shows
// must come from the pinned artifact, and it is refused to anyone the start
// would refuse, for the same reason.

const disclosurePath = "/api/v1/screening/disclosure?campaignId=00000000-0000-7000-8000-00000000c123"

func jsonGetAuthed(t *testing.T, handler http.Handler, path string, withSession bool) (int, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if withSession {
		request.AddCookie(sessionCookie())
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var decoded map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &decoded)
	return recorder.Code, decoded
}

func sampleDisclosure() api.ScreeningDisclosure {
	return api.ScreeningDisclosure{
		Employer: "Acme", Role: "Backend Engineer",
		Version: "1.0.0", Digest: "sha256:" + strings.Repeat("b", 64),
		Sections: []api.DisclosureSection{
			{Area: "employer", Text: "Acme is asking."},
			{Area: "purpose", Text: "To screen for the role."},
		},
		Purposes: []api.DisclosurePurpose{
			{Name: "interview", Statement: "I agree to be interviewed.", Required: true},
			{Name: "model_improvement", Statement: "My answers may improve the models."},
		},
	}
}

func TestTheDisclosureIsReadForTheCallerInTheEmployersWords(t *testing.T) {
	stub := defaultStubScreening()
	stub.disclosure = sampleDisclosure()
	handler := serveScreeningAuthed(t, stub)

	status, body := jsonGetAuthed(t, handler, disclosurePath, true)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	// The candidate is the session: the read is scoped to their acceptance.
	if stub.sawDisclosureFor != progressionUser || stub.sawDisclosureCampaign != "00000000-0000-7000-8000-00000000c123" {
		t.Fatalf("read for %q on %q", stub.sawDisclosureFor, stub.sawDisclosureCampaign)
	}
	if body["version"] != "1.0.0" || body["digest"] != "sha256:"+strings.Repeat("b", 64) ||
		body["employer"] != "Acme" || body["role"] != "Backend Engineer" {
		t.Fatalf("body = %v", body)
	}
	sections := body["sections"].([]any)
	if len(sections) != 2 || sections[0].(map[string]any)["area"] != "employer" {
		t.Fatalf("sections = %v, want the order given", sections)
	}
	purposes := body["purposes"].([]any)
	first, second := purposes[0].(map[string]any), purposes[1].(map[string]any)
	if first["statement"] != "I agree to be interviewed." || first["required"] != true || second["required"] != false {
		t.Fatalf("purposes = %v", purposes)
	}
}

func TestTheDisclosureRefusesWhatTheStartRefuses(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		// No accepted invitation reads as no campaign, as the start does.
		{"no accepted invitation", api.ErrSessionMissing, http.StatusNotFound, "NOT_FOUND"},
		{"a campaign not open", api.ErrCampaignNotOpen, http.StatusConflict, "CAMPAIGN_NOT_OPEN"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stub := defaultStubScreening()
			stub.disclosureErr = c.err
			status, body := jsonGetAuthed(t, serveScreeningAuthed(t, stub), disclosurePath, true)
			if status != c.status {
				t.Fatalf("status = %d, want %d", status, c.status)
			}
			if code, _ := body["error"].(map[string]any)["code"].(string); code != c.code {
				t.Fatalf("code = %q, want %q", code, c.code)
			}
		})
	}
}

func TestTheDisclosureRequiresASession(t *testing.T) {
	status, _ := jsonGetAuthed(t, serveScreeningAuthed(t, defaultStubScreening()), disclosurePath, false)
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status)
	}
}
