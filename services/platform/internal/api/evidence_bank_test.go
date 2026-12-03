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

// The private evidence bank on the wire (PRO-05).
//
// The owner is the session's, never a parameter, so there is no way to
// name somebody else's bank. Somebody else's example is not found rather
// than forbidden, a draft says it is one, and a deletion answers nothing
// because nothing else changes.

type stubEvidenceBank struct {
	examples []api.EvidenceExampleView
	written  *api.EvidenceExampleInput
	updated  string
	deleted  string
	err      error
}

func (s *stubEvidenceBank) Examples(context.Context, string) ([]api.EvidenceExampleView, error) {
	return s.examples, s.err
}

func (s *stubEvidenceBank) CreateExample(_ context.Context, _ string, input api.EvidenceExampleInput) (api.EvidenceExampleView, error) {
	s.written = &input
	if s.err != nil {
		return api.EvidenceExampleView{}, s.err
	}
	return s.examples[0], nil
}

func (s *stubEvidenceBank) UpdateExample(_ context.Context, _, exampleID string, input api.EvidenceExampleInput) (api.EvidenceExampleView, error) {
	s.updated, s.written = exampleID, &input
	if s.err != nil {
		return api.EvidenceExampleView{}, s.err
	}
	return s.examples[0], nil
}

func (s *stubEvidenceBank) DeleteExample(_ context.Context, _, exampleID string) error {
	s.deleted = exampleID
	return s.err
}

const exampleID = "00000000-0000-7000-8000-0000000000f1"

func exampleFixture() api.EvidenceExampleView {
	return api.EvidenceExampleView{
		ID: exampleID,
		EvidenceExampleInput: api.EvidenceExampleInput{
			Title: "Duplicate orders", Competency: "Debugging & incident response",
			Situation: "It broke.", Task: "Fix it.",
		},
		Draft:     true,
		CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
	}
}

func serveEvidenceBank(t *testing.T, bank *stubEvidenceBank) http.Handler {
	t.Helper()
	return serveInterviews(t, &fakeInterviews{}, func(cfg *api.ServerConfig) {
		cfg.EvidenceBank = bank
	})
}

func TestTheEvidenceBankListsTheOwnersExamplesWithTheirDraftState(t *testing.T) {
	handler := serveEvidenceBank(t, &stubEvidenceBank{examples: []api.EvidenceExampleView{exampleFixture()}})

	response := get(t, handler, "/api/v1/me/evidence-bank", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Examples []struct {
			ID         string  `json:"id"`
			Title      string  `json:"title"`
			Competency *string `json:"competency"`
			Situation  string  `json:"situation"`
			Action     string  `json:"action"`
			Draft      bool    `json:"draft"`
		} `json:"examples"`
	}
	decodeInto(t, response, &body)
	if len(body.Examples) != 1 {
		t.Fatalf("examples = %+v", body.Examples)
	}
	example := body.Examples[0]
	if example.ID != exampleID || example.Title != "Duplicate orders" || example.Situation != "It broke." ||
		example.Action != "" || !example.Draft || example.Competency == nil {
		t.Fatalf("example = %+v", example)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestAnExampleWithNoCompetencyOmitsIt(t *testing.T) {
	plain := exampleFixture()
	plain.Competency = ""
	handler := serveEvidenceBank(t, &stubEvidenceBank{examples: []api.EvidenceExampleView{plain}})
	if raw := get(t, handler, "/api/v1/me/evidence-bank", sessionCookie()).Body.String(); strings.Contains(raw, "competency") {
		t.Fatalf("an unfiled example carries a competency: %s", raw)
	}
}

func TestAnExampleIsWrittenAsTheCandidateWroteIt(t *testing.T) {
	bank := &stubEvidenceBank{examples: []api.EvidenceExampleView{exampleFixture()}}
	handler := serveEvidenceBank(t, bank)

	response := post(t, handler, "/api/v1/me/evidence-bank",
		`{"title": "Duplicate orders", "competency": "Debugging & incident response", "situation": "It broke."}`,
		sessionCookie())
	if response.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if bank.written == nil || bank.written.Title != "Duplicate orders" ||
		bank.written.Competency != "Debugging & incident response" || bank.written.Situation != "It broke." {
		t.Fatalf("written = %+v", bank.written)
	}
}

func TestAnExampleIsRewrittenByItsIdentifier(t *testing.T) {
	bank := &stubEvidenceBank{examples: []api.EvidenceExampleView{exampleFixture()}}
	handler := serveEvidenceBank(t, bank)

	response := put(t, handler, "/api/v1/me/evidence-bank/"+exampleID,
		`{"title": "Duplicate orders", "action": "I stopped the scheduler."}`, sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if bank.updated != exampleID || bank.written.Action != "I stopped the scheduler." {
		t.Fatalf("updated %q with %+v", bank.updated, bank.written)
	}
}

func TestDeletingAnExampleAnswersNothing(t *testing.T) {
	bank := &stubEvidenceBank{}
	handler := serveEvidenceBank(t, bank)

	response := deleteAt(t, handler, "/api/v1/me/evidence-bank/"+exampleID)
	if response.Code != http.StatusNoContent || bank.deleted != exampleID {
		t.Fatalf("status %d, deleted %q", response.Code, bank.deleted)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestSomebodyElsesExampleIsNotFound(t *testing.T) {
	bank := &stubEvidenceBank{err: api.ErrEvidenceExampleMissing}
	handler := serveEvidenceBank(t, bank)
	if response := put(t, handler, "/api/v1/me/evidence-bank/"+exampleID, `{"title": "x"}`, sessionCookie()); response.Code != http.StatusNotFound {
		t.Fatalf("edit: status %d", response.Code)
	}
	if response := deleteAt(t, handler, "/api/v1/me/evidence-bank/"+exampleID); response.Code != http.StatusNotFound {
		t.Fatalf("delete: status %d", response.Code)
	}
}

func TestAnExampleThatCannotBeStoredIsRefusedWithTheReason(t *testing.T) {
	bank := &stubEvidenceBank{err: api.EvidenceExampleRefused("an example needs a short title")}
	handler := serveEvidenceBank(t, bank)

	response := post(t, handler, "/api/v1/me/evidence-bank", `{"title": " "}`, sessionCookie())
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "an example needs a short title") {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
}

func TestAnEmptyRequestIsRefused(t *testing.T) {
	bank := &stubEvidenceBank{}
	handler := serveEvidenceBank(t, bank)
	if response := doJSON(t, handler, http.MethodPost, "/api/v1/me/evidence-bank", "", sessionCookie()); response.Code != http.StatusBadRequest {
		t.Fatalf("status %d", response.Code)
	}
	if bank.written != nil {
		t.Fatal("an empty request reached the store")
	}
}

func TestTheEvidenceBankNeedsASession(t *testing.T) {
	handler := serveEvidenceBank(t, &stubEvidenceBank{})
	if response := get(t, handler, "/api/v1/me/evidence-bank"); response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", response.Code)
	}
}

func TestAnEvidenceBankThatCannotBeReadIsAServerFailure(t *testing.T) {
	handler := serveEvidenceBank(t, &stubEvidenceBank{err: errors.New("database unavailable")})
	if response := get(t, handler, "/api/v1/me/evidence-bank", sessionCookie()); response.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", response.Code)
	}
}
