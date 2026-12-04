package api_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// The improvement consent on the wire (SEC-04).
//
// The owner is the session's, never a parameter. A withdrawal answers the
// consent as it now stands and says in words what it stopped and what it
// kept; one with nothing to withdraw is not found.

type stubImprovementConsents struct {
	consents  []api.ImprovementConsentView
	withdrawn string
	err       error
}

func (s *stubImprovementConsents) ImprovementConsents(context.Context, string) ([]api.ImprovementConsentView, error) {
	return s.consents, s.err
}

func (s *stubImprovementConsents) WithdrawImprovementConsent(_ context.Context, _, sessionID string) (api.ImprovementConsentView, error) {
	s.withdrawn = sessionID
	if s.err != nil {
		return api.ImprovementConsentView{}, s.err
	}
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	return api.ImprovementConsentView{
		SessionID: sessionID, Permitted: false, ConsentVersion: "1.0.0",
		GivenAt: &at, WithdrawnAt: &at,
	}, nil
}

const consentSession = "00000000-0000-7000-8000-0000000000c5"

func serveConsents(t *testing.T, consents *stubImprovementConsents) http.Handler {
	t.Helper()
	return serveInterviews(t, &fakeInterviews{}, func(cfg *api.ServerConfig) {
		cfg.ImprovementConsents = consents
	})
}

func TestTheCandidatesConsentsAreListedWithTheirStanding(t *testing.T) {
	given := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	handler := serveConsents(t, &stubImprovementConsents{consents: []api.ImprovementConsentView{
		{SessionID: consentSession, Permitted: true, ConsentVersion: "1.0.0", GivenAt: &given},
	}})

	response := get(t, handler, "/api/v1/me/improvement-consents", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Consents []struct {
			SessionID   string  `json:"session_id"`
			Permitted   bool    `json:"permitted"`
			WithdrawnAt *string `json:"withdrawn_at"`
		} `json:"consents"`
	}
	decodeInto(t, response, &body)
	if len(body.Consents) != 1 || body.Consents[0].SessionID != consentSession ||
		!body.Consents[0].Permitted || body.Consents[0].WithdrawnAt != nil {
		t.Fatalf("consents = %+v", body.Consents)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestAWithdrawalSaysWhatItStoppedAndWhatItKept(t *testing.T) {
	consents := &stubImprovementConsents{}
	handler := serveConsents(t, consents)

	response := post(t, handler, "/api/v1/me/improvement-consents/"+consentSession+"/withdraw", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if consents.withdrawn != consentSession {
		t.Fatalf("withdrew %q", consents.withdrawn)
	}
	var body struct {
		Consent struct {
			Permitted bool `json:"permitted"`
		} `json:"consent"`
		Stopped  string `json:"stopped"`
		Retained string `json:"retained"`
	}
	decodeInto(t, response, &body)
	if body.Consent.Permitted {
		t.Fatal("the answer still says permitted")
	}
	if !strings.Contains(body.Stopped, "will not be used to improve Prepeet") {
		t.Fatalf("stopped = %q", body.Stopped)
	}
	if !strings.Contains(body.Retained, "record that you gave this consent") ||
		!strings.Contains(body.Retained, "kept even if you delete the session") {
		t.Fatalf("retained = %q", body.Retained)
	}
}

func TestWithdrawingWhatIsNotStandingIsNotFound(t *testing.T) {
	handler := serveConsents(t, &stubImprovementConsents{err: api.ErrImprovementConsentMissing})
	response := post(t, handler, "/api/v1/me/improvement-consents/"+consentSession+"/withdraw", "", sessionCookie())
	if response.Code != http.StatusNotFound {
		t.Fatalf("status %d", response.Code)
	}
}

func TestTheConsentsNeedASession(t *testing.T) {
	handler := serveConsents(t, &stubImprovementConsents{})
	if response := get(t, handler, "/api/v1/me/improvement-consents"); response.Code != http.StatusUnauthorized {
		t.Fatalf("list: status %d", response.Code)
	}
	if response := post(t, handler, "/api/v1/me/improvement-consents/"+consentSession+"/withdraw", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("withdraw: status %d", response.Code)
	}
}

func TestConsentsThatCannotBeReadAreAServerFailure(t *testing.T) {
	handler := serveConsents(t, &stubImprovementConsents{err: errors.New("database unavailable")})
	if response := get(t, handler, "/api/v1/me/improvement-consents", sessionCookie()); response.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", response.Code)
	}
}
