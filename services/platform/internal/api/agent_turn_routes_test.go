package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// The two internal routes the interviewer calls on every turn: what it needs
// to decide (ICT-13), and what the candidate actually heard. Both sit behind
// the agent's token alone, because each names any candidate's session by id;
// a wrong token and a missing one answer the same 401 and never reach the
// port. Past the token, the session, candidate and directive the agent named
// are the ones the port is asked about, and nothing else.

const (
	turnSession   = "00000000-0000-7000-8000-0000000000e1"
	turnCandidate = "00000000-0000-7000-8000-0000000000f9"
	turnDirective = "00000000-0000-7000-8000-0000000000d1"
	agentSecret   = "agent-secret-agent-secret"
)

func agentRequest(t *testing.T, handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	var request *http.Request
	if body == "" {
		request = httptest.NewRequest(method, path, nil)
	} else {
		request = httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

const contextPath = "/api/v1/internal/interviews/" + turnSession + "/context?candidate_id=" + turnCandidate

const speechPath = "/api/v1/internal/interviews/" + turnSession + "/directives/" + turnDirective + "/speech"

func TestTheControllerContextIsAnsweredForTheSessionTheAgentNamed(t *testing.T) {
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)

	response := agentRequest(t, handler, http.MethodGet, contextPath, agentSecret, "")
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body map[string]any
	decodeInto(t, response, &body)
	if body["schema_version"] != "controller-context-1" || body["stage_id"] != "competencies" {
		t.Fatalf("context = %+v", body)
	}
	if len(interviews.users) != 1 || interviews.users[0] != "context:"+turnCandidate+":"+turnSession {
		t.Fatalf("the port saw %v", interviews.users)
	}
	// Read on every turn and different on every turn: never cached.
	if response.Header().Get("Cache-Control") != api.NoStore {
		t.Fatalf("cache-control = %q", response.Header().Get("Cache-Control"))
	}
}

func TestWhatTheCandidateHeardReachesThePort(t *testing.T) {
	interviews := &fakeInterviews{directiveState: api.DirectiveStateView{
		DirectiveID: turnDirective, Status: "interrupted", Claimed: true,
	}}
	handler := serveInterviews(t, interviews)

	response := agentRequest(t, handler, http.MethodPost, speechPath, agentSecret,
		`{"candidate_id":"`+turnCandidate+`","event":"interrupted","heard_text":"What did you"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		DirectiveID string `json:"directive_id"`
		Status      string `json:"status"`
		Claimed     *bool  `json:"claimed"`
	}
	decodeInto(t, response, &body)
	if body.DirectiveID != turnDirective || body.Status != "interrupted" || body.Claimed == nil || !*body.Claimed {
		t.Fatalf("state = %+v", body)
	}
	if interviews.users[0] != "speech:"+turnCandidate+":"+turnSession+":"+turnDirective+":interrupted" {
		t.Fatalf("the port saw %v", interviews.users)
	}
	// The words that reached the candidate, cut where they cut in: the
	// transcript records what was said, not what was meant to be.
	if interviews.heard != "What did you" {
		t.Fatalf("heard = %q", interviews.heard)
	}
}

func TestASpeechStartCarriesNoHeardText(t *testing.T) {
	interviews := &fakeInterviews{directiveState: api.DirectiveStateView{
		DirectiveID: turnDirective, Status: "speaking", Claimed: false,
	}}
	handler := serveInterviews(t, interviews)

	response := agentRequest(t, handler, http.MethodPost, speechPath, agentSecret,
		`{"candidate_id":"`+turnCandidate+`","event":"started"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if interviews.heard != "" {
		t.Fatalf("heard = %q before anything was said", interviews.heard)
	}
}

func TestTheTurnRoutesAreClosedWithoutTheAgentsToken(t *testing.T) {
	routes := map[string]func(http.Handler, string) *httptest.ResponseRecorder{
		"context": func(handler http.Handler, token string) *httptest.ResponseRecorder {
			return agentRequest(t, handler, http.MethodGet, contextPath, token, "")
		},
		"speech": func(handler http.Handler, token string) *httptest.ResponseRecorder {
			return agentRequest(t, handler, http.MethodPost, speechPath, token,
				`{"candidate_id":"`+turnCandidate+`","event":"completed","heard_text":"Done."}`)
		},
	}
	for route, call := range routes {
		for name, token := range map[string]string{"no token": "", "wrong token": "not-the-agent-token-at-all"} {
			t.Run(route+"/"+name, func(t *testing.T) {
				interviews := &fakeInterviews{}
				if response := call(serveInterviews(t, interviews), token); response.Code != http.StatusUnauthorized {
					t.Fatalf("status %d", response.Code)
				}
				if len(interviews.users) != 0 {
					t.Fatalf("the port was reached anyway: %v", interviews.users)
				}
			})
		}
	}
}

func TestTheTurnRoutesAnswerAMissingSessionAsMissing(t *testing.T) {
	// A session that ended, or was deleted, mid-turn: the agent is told it
	// is gone so it stops, rather than handed a fault to retry.
	for route, call := range map[string]func(http.Handler) *httptest.ResponseRecorder{
		"context": func(handler http.Handler) *httptest.ResponseRecorder {
			return agentRequest(t, handler, http.MethodGet, contextPath, agentSecret, "")
		},
		"speech": func(handler http.Handler) *httptest.ResponseRecorder {
			return agentRequest(t, handler, http.MethodPost, speechPath, agentSecret,
				`{"candidate_id":"`+turnCandidate+`","event":"started"}`)
		},
	} {
		t.Run(route, func(t *testing.T) {
			handler := serveInterviews(t, &fakeInterviews{err: api.ErrSessionMissing})
			if response := call(handler); response.Code != http.StatusNotFound {
				t.Fatalf("status %d: %s", response.Code, response.Body)
			}
		})
	}
}

func TestAnAgentTokenIsRequiredToBeConfigured(t *testing.T) {
	// A server started without an agent token must not read an empty bearer
	// as a match: the surface stays shut rather than open to anyone.
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews, func(config *api.ServerConfig) { config.AgentToken = "" })
	if response := agentRequest(t, handler, http.MethodGet, contextPath, "", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", response.Code)
	}
	if len(interviews.users) != 0 {
		t.Fatalf("the port was reached: %v", interviews.users)
	}
}
