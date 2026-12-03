package api_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
)

// DELETE /interviews/{id}: a candidate deleting one of their own practice
// sessions (DEC-37). The candidate is the session cookie, the capability
// asks for a recent sign-in, and each refusal keeps its own code.

const erasePath = "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1"

func serveErasure(t *testing.T, interviews *fakeInterviews, identityErr error) http.Handler {
	t.Helper()
	return serveInterviews(t, interviews, func(config *api.ServerConfig) {
		config.Identity = &fakeIdentity{
			principal: api.Principal{UserID: liveCandidate},
			allowed:   []authz.Capability{authz.CandidatePracticeDeleteOwn},
			lookupErr: identityErr,
		}
	})
}

func TestDeletingASessionNamesTheCallerAndReportsWhatWent(t *testing.T) {
	interviews := &fakeInterviews{erased: api.PracticeErasedView{
		SessionIDs: []string{"00000000-0000-7000-8000-0000000000e1", "00000000-0000-7000-8000-0000000000e2"},
		Removed:    map[string]int64{"sessions": 2, "competency observations": 5},
	}}
	response := doJSON(t, serveErasure(t, interviews, nil), http.MethodDelete, erasePath, "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if len(interviews.users) != 1 || interviews.users[0] != "erase:"+liveCandidate+":00000000-0000-7000-8000-0000000000e1" {
		t.Fatalf("the port saw %v", interviews.users)
	}
	var body struct {
		SessionIDs []string `json:"session_ids"`
		Removed    []struct {
			Area  string `json:"area"`
			Count int    `json:"count"`
		} `json:"removed"`
	}
	decodeInto(t, response, &body)
	if len(body.SessionIDs) != 2 || len(body.Removed) != 2 {
		t.Fatalf("body = %+v", body)
	}
	// Ordered by area, so the same deletion always reads the same way.
	if body.Removed[0].Area != "competency observations" || body.Removed[0].Count != 5 {
		t.Fatalf("removed = %+v", body.Removed)
	}
}

func TestEachDeletionRefusalKeepsItsCode(t *testing.T) {
	cases := []struct {
		name        string
		portErr     error
		identityErr error
		status      int
		code        string
	}{
		{"still being worked on", api.ErrPracticeSessionBusy, nil, http.StatusConflict, "SESSION_BUSY"},
		{"not theirs, or not practice", api.ErrSessionMissing, nil, http.StatusNotFound, "NOT_FOUND"},
		// Irreversible, so an old sign-in is asked to sign in again rather
		// than deleting on a session opened days ago.
		{"an old sign-in", nil, api.ErrStepUpRequired, http.StatusForbidden, "STEP_UP_REQUIRED"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			interviews := &fakeInterviews{err: c.portErr}
			response := doJSON(t, serveErasure(t, interviews, c.identityErr), http.MethodDelete, erasePath, "", sessionCookie())
			if response.Code != c.status {
				t.Fatalf("status %d, want %d: %s", response.Code, c.status, response.Body)
			}
			var body struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			decodeInto(t, response, &body)
			if body.Error.Code != c.code {
				t.Fatalf("code = %q, want %q", body.Error.Code, c.code)
			}
			if c.identityErr != nil && len(interviews.users) != 0 {
				t.Fatalf("a refused caller reached the port: %v", interviews.users)
			}
		})
	}
}

func TestDeletingNeedsTheDeleteCapabilityNotJustASession(t *testing.T) {
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews, func(config *api.ServerConfig) {
		config.Identity = &fakeIdentity{
			principal: api.Principal{UserID: liveCandidate},
			allowed:   []authz.Capability{authz.SessionReadOwnPractice},
		}
	})
	if response := doJSON(t, handler, http.MethodDelete, erasePath, "", sessionCookie()); response.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", response.Code)
	}
	if len(interviews.users) != 0 {
		t.Fatalf("the port was reached: %v", interviews.users)
	}
}

var _ = context.Background
