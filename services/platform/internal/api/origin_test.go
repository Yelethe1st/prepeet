package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

/*
Cross-site requests, refused by where they came from.

SameSite=Lax was the only thing standing between a page on another origin and a
state-changing request carrying somebody's session. It is a good control and it
is one control: it depends on the browser implementing it, on the cookie
reaching the request at all, and on the method being one the browser treats as
unsafe. A campaign decision, a member change or a candidate invitation is worth
more than a single defence that lives entirely in somebody else's software.

Lax also permits a top-level navigation to carry the cookie, so a form posting
from another site into a route that accepts a form body is exactly the shape it
does not cover.

The rule here is deliberately narrow: unsafe methods only, and the origin must
be the one this deployment serves. Safe methods are untouched, because a GET
that changes nothing is not worth a compatibility problem.
*/

func serveWithOrigin(t *testing.T, origin string) http.Handler {
	t.Helper()
	handler, err := api.NewServer(api.ServerConfig{
		Identity: &fakeIdentity{}, Candidates: &fakeCandidates{},
		Documents: &fakeDocuments{}, Catalog: &fakeCatalog{},
		Interviews: &fakeInterviews{}, Members: &fakeMembers{},
		Billing: &fakeBilling{}, Settings: &stubSettings{}, DataRequests: &stubDataRequests{},
		Invitations: defaultStubInvitations(), ScreeningInvitations: defaultStubScreening(),
		CandidateAccommodations: defaultStubScreening(), ReInvitations: defaultStubInvitations(),
		Requirements: defaultStubRequirements(), RecruiterAccommodations: defaultStubInvitations(),
		Recruiting: &stubRecruiting{}, SensitiveReads: &recordingAuditor{},
		Progression: &stubProgression{}, Goals: &stubGoals{}, PersonalRequirements: &stubPersonalRequirements{}, EvidenceBank: &stubEvidenceBank{}, ImprovementConsents: &stubImprovementConsents{},
		Environment: config.EnvironmentProduction,
		WebOrigin:   origin,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return handler
}

func send(t *testing.T, handler http.Handler, method, path, origin string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestAnUnsafeRequestFromAnotherOriginIsRefused(t *testing.T) {
	handler := serveWithOrigin(t, "https://app.prepeet.com")

	response := send(t, handler, http.MethodPost, "/api/v1/auth/login", "https://evil.example")

	if response.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403: a page on another origin posted with this "+
			"browser's cookies", response.Code)
	}
	if !strings.Contains(response.Body.String(), "CROSS_ORIGIN_REFUSED") {
		t.Errorf("body = %s, want the refusal named", response.Body)
	}
	// With an identifier somebody can quote. The check ran outside the
	// correlation wrapper first and answered with an empty one, which is the
	// support call nobody can resolve.
	if strings.Contains(response.Body.String(), `"request_id":""`) {
		t.Errorf("the refusal carries no request id: %s", response.Body)
	}
}

func TestEveryUnsafeMethodIsCovered(t *testing.T) {
	// By method rather than by a list of routes, because a list is a thing to
	// forget to add to when a route is written.
	handler := serveWithOrigin(t, "https://app.prepeet.com")

	for _, method := range []string{
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	} {
		t.Run(method, func(t *testing.T) {
			response := send(t, handler, method, "/api/v1/me/profile", "https://evil.example")
			if response.Code != http.StatusForbidden {
				t.Errorf("%s from another origin answered %d, want 403", method, response.Code)
			}
		})
	}
}

func TestTheApplicationsOwnOriginIsAllowed(t *testing.T) {
	handler := serveWithOrigin(t, "https://app.prepeet.com")

	response := send(t, handler, http.MethodPost, "/api/v1/auth/login", "https://app.prepeet.com")

	if response.Code == http.StatusForbidden {
		t.Fatalf("the application's own origin was refused: %s", response.Body)
	}
}

func TestASafeMethodIsNotRefusedByOrigin(t *testing.T) {
	// A GET changes nothing, so refusing one buys no safety and costs every
	// link somebody follows from another site.
	handler := serveWithOrigin(t, "https://app.prepeet.com")

	response := send(t, handler, http.MethodGet, "/api/v1/catalog/disciplines",
		"https://evil.example")

	if response.Code == http.StatusForbidden {
		t.Fatal("a read was refused for its origin")
	}
}

func TestARequestWithNoOriginIsAllowedAndTheChoiceIsStated(t *testing.T) {
	// The compatibility policy, decided rather than defaulted. A browser omits
	// Origin on same-origin requests in some versions, and every non-browser
	// caller omits it: curl, a server-to-server call, the agent's own token
	// path. Refusing a missing header would break all of those to close a hole
	// that needs a browser to exploit, and the browser cases that matter send
	// it.
	handler := serveWithOrigin(t, "https://app.prepeet.com")

	response := send(t, handler, http.MethodPost, "/api/v1/auth/login", "")

	if response.Code == http.StatusForbidden {
		t.Fatal("a request with no Origin header was refused")
	}
}

func TestNothingIsRefusedWhenNoOriginIsConfigured(t *testing.T) {
	// A deployment that has not said what it serves cannot decide this, and
	// guessing would refuse the deployment's own traffic. It is a gap and it
	// is visible: the configuration is what closes it.
	handler := serveWithOrigin(t, "")

	response := send(t, handler, http.MethodPost, "/api/v1/auth/login", "https://evil.example")

	if response.Code == http.StatusForbidden {
		t.Fatal("an unconfigured deployment refused traffic on a rule it has no value for")
	}
}
