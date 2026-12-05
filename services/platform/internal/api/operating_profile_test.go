package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	platformconfig "github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

// ADR-0025, through the served router: under the practice profile an
// employer operation is not found, before anything authenticates the caller,
// and the practice surface is untouched.

func practice(config *api.ServerConfig) { config.Profile = platformconfig.ProfilePractice }

func requestTo(t *testing.T, handler http.Handler, method, path string) int {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, "/api/v1"+path, nil))
	return recorder.Code
}

func TestUnderPracticeAnEmployerOperationIsNotFoundEvenToNobody(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{}, practice)

	// No session at all: under screening this is 401. Under practice it is
	// 404, so the deployment does not confirm the operation exists.
	if got := requestTo(t, handler, http.MethodGet, "/campaigns"); got != http.StatusNotFound {
		t.Fatalf("GET /campaigns answered %d under practice, want 404", got)
	}
}

func TestUnderScreeningTheSameOperationAsksForASession(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{})

	if got := requestTo(t, handler, http.MethodGet, "/campaigns"); got != http.StatusUnauthorized {
		t.Fatalf("GET /campaigns answered %d under screening, want 401", got)
	}
}

func TestUnderPracticeAPracticeOperationIsStillServed(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{}, practice)

	// Unauthenticated, so refused, but by authentication rather than the
	// profile: the operation is there.
	if got := requestTo(t, handler, http.MethodGet, "/me/sessions"); got != http.StatusUnauthorized {
		t.Fatalf("GET /me/sessions answered %d under practice, want 401", got)
	}
}
