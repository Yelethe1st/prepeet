package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// The candidate's personal requirements on the wire (PRG-06).
//
// What a session will look for has to be readable by the person it is
// about before any session uses it. So a write answers the criteria the
// request resolved to, a reframing travels with the requirement rather than
// being shown once, and a refusal says why in the domain's own words with a
// code a screen can act on.

type stubPersonalRequirements struct {
	listed  []api.PersonalRequirementView
	intent  string
	revised string
	status  string
	erased  string
	err     error

	suggestions     api.PracticeSuggestionsView
	personalisation *bool
	history         api.PracticeHistoryView
	metrics         []api.RequirementMetricView
}

func (s *stubPersonalRequirements) MyRequirements(context.Context, string) ([]api.PersonalRequirementView, error) {
	return s.listed, s.err
}

func (s *stubPersonalRequirements) CreateRequirement(_ context.Context, _ string, intent string) (api.PersonalRequirementView, error) {
	s.intent = intent
	if s.err != nil {
		return api.PersonalRequirementView{}, s.err
	}
	return s.listed[0], nil
}

func (s *stubPersonalRequirements) ReviseRequirement(_ context.Context, _, _, intent string) (api.PersonalRequirementView, error) {
	s.revised = intent
	if s.err != nil {
		return api.PersonalRequirementView{}, s.err
	}
	return s.listed[0], nil
}

func (s *stubPersonalRequirements) SetRequirementStatus(_ context.Context, _, _, status string) error {
	s.status = status
	return s.err
}

func (s *stubPersonalRequirements) EraseRequirement(_ context.Context, _, personalRequirementID string) error {
	s.erased = personalRequirementID
	return s.err
}

const personalRequirementID = "00000000-0000-7000-8000-0000000000d1"

func personalRequirementFixture() api.PersonalRequirementView {
	return api.PersonalRequirementView{
		ID: personalRequirementID, Intent: "I want to sound less nervous", Status: "draft", Version: 1,
		Criteria: []api.RequirementCriterionView{{
			ID: "answer-structure", Statement: "Lead each answer with the point, then the supporting detail.",
			Observable: "Answers state a conclusion before the detail that supports it.",
		}},
		Reframing:  "Emotional state is not inferred from voice or delivery.",
		Prohibited: "emotional state",
		CreatedAt:  time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC),
	}
}

func servePersonalRequirements(t *testing.T, requirements *stubPersonalRequirements) http.Handler {
	t.Helper()
	return serveInterviews(t, &fakeInterviews{}, func(cfg *api.ServerConfig) {
		cfg.PersonalRequirements = requirements
	})
}

func deleteAt(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodDelete, path, nil)
	request.AddCookie(sessionCookie())
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestARequirementCarriesItsCriteriaAndAnyReframing(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{listed: []api.PersonalRequirementView{personalRequirementFixture()}})

	response := get(t, handler, "/api/v1/me/requirements", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Requirements []struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Version  int    `json:"version"`
			Criteria []struct {
				ID         string `json:"id"`
				Statement  string `json:"statement"`
				Observable string `json:"observable"`
			} `json:"criteria"`
			Reframing  *string `json:"reframing"`
			Prohibited *string `json:"prohibited"`
		} `json:"requirements"`
	}
	decodeInto(t, response, &body)
	if len(body.Requirements) != 1 {
		t.Fatalf("requirements = %+v", body.Requirements)
	}
	got := body.Requirements[0]
	if got.Version != 1 || len(got.Criteria) != 1 || got.Criteria[0].Statement == "" || got.Criteria[0].Observable == "" {
		t.Fatalf("the criteria a session will look for are not readable: %+v", got)
	}
	if got.Reframing == nil || got.Prohibited == nil {
		t.Fatalf("a reframing shown only once is a substitution the candidate cannot check: %+v", got)
	}
}

func TestAnUnreframedRequirementCarriesNoReframing(t *testing.T) {
	plain := personalRequirementFixture()
	plain.Reframing, plain.Prohibited = "", ""
	handler := servePersonalRequirements(t, &stubPersonalRequirements{listed: []api.PersonalRequirementView{plain}})

	response := get(t, handler, "/api/v1/me/requirements", sessionCookie())
	if strings.Contains(response.Body.String(), "reframing") || strings.Contains(response.Body.String(), "prohibited") {
		t.Fatalf("an empty reframing would render as one: %s", response.Body)
	}
}

func TestWritingARequirementAnswersWhatItResolvedTo(t *testing.T) {
	stub := &stubPersonalRequirements{listed: []api.PersonalRequirementView{personalRequirementFixture()}}
	handler := servePersonalRequirements(t, stub)

	response := post(t, handler, "/api/v1/me/requirements", `{"intent":"I want to sound less nervous"}`, sessionCookie())
	if response.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if stub.intent != "I want to sound less nervous" {
		t.Fatalf("the intent did not reach the resolver: %q", stub.intent)
	}
	if !strings.Contains(response.Body.String(), `"answer-structure"`) {
		t.Fatalf("the response does not say what it resolved to: %s", response.Body)
	}
}

func TestARefusedRequirementSaysWhyWithACode(t *testing.T) {
	for code, sentence := range map[string]string{
		"REQUIREMENT_PROHIBITED": "How somebody speaks is not something this system judges.",
		"REQUIREMENT_UNCLEAR":    "We could not turn that into something a session can observe.",
	} {
		kind := map[string]error{
			"REQUIREMENT_PROHIBITED": api.ErrRequirementProhibited,
			"REQUIREMENT_UNCLEAR":    api.ErrRequirementUnclear,
		}[code]
		t.Run(code, func(t *testing.T) {
			handler := servePersonalRequirements(t, &stubPersonalRequirements{err: api.RequirementRefused(kind, sentence)})
			response := post(t, handler, "/api/v1/me/requirements", `{"intent":"anything"}`, sessionCookie())
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status %d: %s", response.Code, response.Body)
			}
			if !strings.Contains(response.Body.String(), code) {
				t.Fatalf("the refusal carries no code a screen can act on: %s", response.Body)
			}
			if !strings.Contains(response.Body.String(), sentence) {
				t.Fatalf("the refusal does not carry the domain's own sentence: %s", response.Body)
			}
		})
	}
}

func TestRevisingAndChangingStatusReachTheDomain(t *testing.T) {
	stub := &stubPersonalRequirements{listed: []api.PersonalRequirementView{personalRequirementFixture()}}
	handler := servePersonalRequirements(t, stub)

	if response := put(t, handler, "/api/v1/me/requirements/"+personalRequirementID,
		`{"intent":"Lead with the point"}`, sessionCookie()); response.Code != http.StatusOK {
		t.Fatalf("revise status %d: %s", response.Code, response.Body)
	}
	if stub.revised != "Lead with the point" {
		t.Fatalf("revised = %q", stub.revised)
	}
	if response := patch(t, handler, "/api/v1/me/requirements/"+personalRequirementID,
		`{"status":"active"}`, sessionCookie()); response.Code != http.StatusNoContent {
		t.Fatalf("status change %d: %s", response.Code, response.Body)
	}
	if stub.status != "active" {
		t.Fatalf("status = %q", stub.status)
	}
}

func TestErasingARequirementRemovesIt(t *testing.T) {
	stub := &stubPersonalRequirements{}
	handler := servePersonalRequirements(t, stub)

	if response := deleteAt(t, handler, "/api/v1/me/requirements/"+personalRequirementID); response.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if stub.erased != personalRequirementID {
		t.Fatalf("erased = %q", stub.erased)
	}
}

func TestSomebodyElsesRequirementIsNotFound(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{err: api.ErrPersonalRequirementMissing})

	if response := patch(t, handler, "/api/v1/me/requirements/"+personalRequirementID,
		`{"status":"paused"}`, sessionCookie()); response.Code != http.StatusNotFound {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if response := deleteAt(t, handler, "/api/v1/me/requirements/"+personalRequirementID); response.Code != http.StatusNotFound {
		t.Fatalf("erase status %d: %s", response.Code, response.Body)
	}
}

func TestRequirementsNeedASession(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{})
	if response := get(t, handler, "/api/v1/me/requirements"); response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", response.Code)
	}
}

func TestChosenRequirementsReachTheCreateFlowAndComeBackPinned(t *testing.T) {
	// The wizard sends the requirements the candidate chose; the session
	// answers them as pinned, at the version it will look for, so the
	// prepare screen can say what this session is looking for.
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "composing",
		RecordingPreference: "transcript_only", ConsentVersion: "1.0.0",
		Requirements: []api.PinnedRequirementView{{
			RequirementID: personalRequirementID, Version: 2, Intent: "greet the interviewer",
			Criteria: []api.RequirementCriterionView{{ID: "greeting", Statement: "Open with a greeting.", Observable: "The first turn greets."}},
		}},
		CreatedAt: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
	}}
	handler := serveInterviews(t, interviews)

	body := strings.TrimSuffix(validCreate, "}") + `,"requirement_ids":["` + personalRequirementID + `"]}`
	response := post(t, handler, "/api/v1/interviews", body, sessionCookie())
	if response.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if interviews.selection == nil || len(interviews.selection.RequirementIDs) != 1 ||
		interviews.selection.RequirementIDs[0] != personalRequirementID {
		t.Fatalf("the chosen requirements arrived as %+v", interviews.selection)
	}
	var session struct {
		Requirements []struct {
			RequirementID string `json:"requirement_id"`
			Version       int    `json:"version"`
			Criteria      []struct {
				Statement string `json:"statement"`
			} `json:"criteria"`
		} `json:"requirements"`
	}
	decodeInto(t, response, &session)
	if len(session.Requirements) != 1 || session.Requirements[0].Version != 2 ||
		session.Requirements[0].Criteria[0].Statement == "" {
		t.Fatalf("the pinned requirements did not come back: %+v", session.Requirements)
	}
}

func TestASessionWithoutRequirementsSaysNothingAboutThem(t *testing.T) {
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "composing",
		RecordingPreference: "transcript_only", ConsentVersion: "1.0.0",
		CreatedAt: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
	}}
	response := post(t, serveInterviews(t, interviews), "/api/v1/interviews", validCreate, sessionCookie())
	if strings.Contains(response.Body.String(), `"requirements"`) {
		t.Fatalf("an empty list would render as a session looking for nothing: %s", response.Body)
	}
	if interviews.selection.RequirementIDs != nil {
		t.Fatalf("requirement ids from nowhere: %+v", interviews.selection.RequirementIDs)
	}
}

func TestASessionsRequirementOutcomesSayWhatWasShownAndWhy(t *testing.T) {
	interviews := &fakeInterviews{outcomes: []api.SessionRequirementOutcomeView{
		{
			RequirementID: personalRequirementID, Version: 2, Intent: "Greet properly", Judged: true,
			Criteria:     []api.RequirementCriterionView{{ID: "greeting", Statement: "Open with a greeting.", Observable: "x"}},
			Outcome:      "achieved",
			Demonstrated: []string{"greeting"}, Evidence: []string{"turn:6"},
		},
		{
			RequirementID: "00000000-0000-7000-8000-0000000000d2", Version: 1, Intent: "Ask questions", Judged: true,
			Criteria: []api.RequirementCriterionView{{ID: "questions", Statement: "Ask a question.", Observable: "x"}},
			Outcome:  "not_assessable", Reason: "no_fair_opportunity",
			NextActions: []string{"Try a shape that makes room for it."},
		},
		{
			RequirementID: "00000000-0000-7000-8000-0000000000d3", Version: 1, Intent: "Close well",
			Criteria: []api.RequirementCriterionView{{ID: "closing", Statement: "Close clearly.", Observable: "x"}},
		},
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler, "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/requirement-outcomes", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Outcomes []struct {
			Judged       bool     `json:"judged"`
			Outcome      *string  `json:"outcome"`
			Reason       *string  `json:"reason"`
			Demonstrated []string `json:"demonstrated"`
			Missing      []string `json:"missing"`
			Evidence     []string `json:"evidence"`
			NextActions  []string `json:"next_actions"`
		} `json:"outcomes"`
	}
	decodeInto(t, response, &body)
	if len(body.Outcomes) != 3 {
		t.Fatalf("outcomes = %+v", body.Outcomes)
	}
	achieved, unassessed, waiting := body.Outcomes[0], body.Outcomes[1], body.Outcomes[2]
	if !achieved.Judged || *achieved.Outcome != "achieved" || achieved.Evidence[0] != "turn:6" || achieved.Reason != nil {
		t.Fatalf("achieved = %+v", achieved)
	}
	if *unassessed.Outcome != "not_assessable" || unassessed.Reason == nil || *unassessed.Reason != "no_fair_opportunity" {
		t.Fatalf("a not-assessable outcome must say why: %+v", unassessed)
	}
	if waiting.Judged || waiting.Outcome != nil {
		t.Fatalf("an unjudged requirement claimed an outcome: %+v", waiting)
	}
	// Lists are present and empty rather than absent, so a screen never has
	// to guess whether "nothing missing" meant nothing or not yet known.
	if waiting.Missing == nil || waiting.Evidence == nil || waiting.NextActions == nil || waiting.Demonstrated == nil {
		t.Fatalf("lists must be empty arrays, not absent: %+v", waiting)
	}
}

func TestRequirementOutcomesNeedTheOwnersSession(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{err: api.ErrSessionMissing})
	response := get(t, handler, "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/requirement-outcomes", sessionCookie())
	if response.Code != http.StatusNotFound {
		t.Fatalf("status %d", response.Code)
	}
}
