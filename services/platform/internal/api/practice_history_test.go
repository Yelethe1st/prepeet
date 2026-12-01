package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// The stub's half for suggestions, the switch and the export. Kept beside
// the tests that use it rather than with the requirement stub, so each file
// reads as one surface.

func (s *stubPersonalRequirements) PracticeSuggestions(context.Context, string) (api.PracticeSuggestionsView, error) {
	return s.suggestions, s.err
}

func (s *stubPersonalRequirements) SetPersonalisation(_ context.Context, _ string, enabled bool) error {
	s.personalisation = &enabled
	return s.err
}

func (s *stubPersonalRequirements) PracticeHistory(context.Context, string) (api.PracticeHistoryView, error) {
	return s.history, s.err
}

const suggestedSessionID = "00000000-0000-7000-8000-0000000000d9"

var suggestionMoment = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

func TestSuggestionsCarryTheirReasonsAndKeepBreadthVisible(t *testing.T) {
	stub := &stubPersonalRequirements{suggestions: api.PracticeSuggestionsView{
		PersonalisationEnabled: true,
		Competencies: &api.CompetencySuggestionView{
			Discipline: "engineering", Role: "backend-senior", RoleTitle: "Senior Backend Engineer",
			Covers: []string{"ownership", "systems-design", "debugging"},
			Targeted: []api.CompetencyTargetView{
				{CompetencyID: "ownership", Reason: "below_band", ObservedBand: "developing",
					ObservedAt: suggestionMoment, Standing: "fresh", Because: "The last reading was developing."},
				{CompetencyID: "systems-design", Reason: "never_observed", Standing: "none",
					Because: "No session has asked about systems-design yet."},
			},
			Cautious: true, Caution: "There are only a few comparable readings so far.",
		},
		Requirements: []api.RequirementSuggestionView{{
			RequirementID: personalRequirementID, Intent: "Open with a headline", Version: 2,
			Reason: "partly_shown", Because: "The last session showed 1 of 2 criteria.",
			Drills:        []string{"Next time: Lead each answer with a headline."},
			LastSessionID: suggestedSessionID, LastObservedAt: suggestionMoment, Sessions: 1,
		}},
	}}
	handler := servePersonalRequirements(t, stub)

	response := get(t, handler, "/api/v1/me/practice/suggestions", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		PersonalisationEnabled bool `json:"personalisation_enabled"`
		Competencies           *struct {
			RoleTitle string   `json:"role_title"`
			Covers    []string `json:"covers"`
			Targeted  []struct {
				CompetencyID string  `json:"competency_id"`
				Reason       string  `json:"reason"`
				ObservedBand *string `json:"observed_band"`
				ObservedAt   *string `json:"observed_at"`
				Standing     string  `json:"standing"`
				Because      string  `json:"because"`
			} `json:"targeted"`
			Cautious bool    `json:"cautious"`
			Caution  *string `json:"caution"`
		} `json:"competencies"`
		Requirements []struct {
			Reason        string   `json:"reason"`
			Because       string   `json:"because"`
			Drills        []string `json:"drills"`
			LastSessionID *string  `json:"last_session_id"`
			Sessions      int      `json:"sessions"`
		} `json:"requirements"`
	}
	decodeInto(t, response, &body)
	if !body.PersonalisationEnabled || body.Competencies == nil {
		t.Fatalf("the suggestion is missing: %s", response.Body)
	}
	if len(body.Competencies.Covers) <= len(body.Competencies.Targeted) {
		t.Fatalf("the breadth beyond the targets must reach the screen: %+v", body.Competencies)
	}
	weak, blank := body.Competencies.Targeted[0], body.Competencies.Targeted[1]
	if weak.ObservedBand == nil || weak.ObservedAt == nil || weak.Because == "" {
		t.Fatalf("a weak reading should say what and when: %+v", weak)
	}
	// A blank must not come back with a band, or it renders as a weak result.
	if blank.ObservedBand != nil || blank.ObservedAt != nil || blank.Standing != "none" {
		t.Fatalf("a competency never asked about carried a reading: %+v", blank)
	}
	if body.Competencies.Caution == nil {
		t.Fatal("a cautious suggestion must say why")
	}
	got := body.Requirements[0]
	if got.Reason != "partly_shown" || len(got.Drills) != 1 || got.LastSessionID == nil || got.Sessions != 1 {
		t.Fatalf("requirement suggestion = %+v", got)
	}
}

func TestSuggestionsWithPersonalisationOffSayNothingFromHistory(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{})

	response := get(t, handler, "/api/v1/me/practice/suggestions", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	text := response.Body.String()
	if strings.Contains(text, `"competencies"`) {
		t.Fatalf("no competency suggestion should be sent: %s", text)
	}
	if !strings.Contains(text, `"requirements":[]`) || !strings.Contains(text, `"personalisation_enabled":false`) {
		t.Fatalf("an empty list, not null, and the switch saying why: %s", text)
	}
}

func TestAnUntriedRequirementNamesNoSession(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{suggestions: api.PracticeSuggestionsView{
		PersonalisationEnabled: true,
		Requirements: []api.RequirementSuggestionView{{
			RequirementID: personalRequirementID, Intent: "x", Version: 1,
			Reason: "untried", Because: "Not chosen yet.",
		}},
	}})
	text := get(t, handler, "/api/v1/me/practice/suggestions", sessionCookie()).Body.String()
	if strings.Contains(text, "last_session_id") || strings.Contains(text, "last_observed_at") {
		t.Fatalf("an untried requirement has no reading to name: %s", text)
	}
	if !strings.Contains(text, `"drills":[]`) {
		t.Fatalf("drills should be an empty list: %s", text)
	}
}

func TestTheSwitchReachesTheDomainAndAnswersWhereItStands(t *testing.T) {
	stub := &stubPersonalRequirements{}
	handler := servePersonalRequirements(t, stub)

	response := put(t, handler, "/api/v1/me/practice/personalisation", `{"enabled":false}`, sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if stub.personalisation == nil || *stub.personalisation {
		t.Fatalf("the switch did not reach the domain: %v", stub.personalisation)
	}
	if !strings.Contains(response.Body.String(), `"enabled":false`) {
		t.Fatalf("body = %s", response.Body)
	}
}

func TestTheHistoryExportCarriesEverythingHeld(t *testing.T) {
	reason := "no_fair_opportunity"
	stub := &stubPersonalRequirements{history: api.PracticeHistoryView{
		ExportedAt: suggestionMoment, PersonalisationEnabled: true,
		Requirements: []api.PersonalRequirementView{personalRequirementFixture()},
		CriteriaVersions: []api.RequirementCriteriaVersionView{{
			RequirementID: personalRequirementID, Version: 1,
			Criteria: personalRequirementFixture().Criteria,
		}},
		Outcomes: []api.RecordedRequirementOutcomeView{
			{RequirementID: personalRequirementID, CriterionVersion: 1, SessionID: suggestedSessionID,
				RoleID: "backend-senior", ShapeID: "behavioural", Outcome: "achieved",
				Demonstrated: []string{"answer-structure"}, Evidence: []string{"turn:4"},
				ObservedAt: suggestionMoment},
			{RequirementID: personalRequirementID, CriterionVersion: 1, SessionID: suggestedSessionID,
				RoleID: "backend-senior", ShapeID: "behavioural", Outcome: "not_assessable",
				Reason: reason, ObservedAt: suggestionMoment},
		},
		SelfReports: []api.ConfidenceSelfReportView{{
			SessionID: suggestedSessionID, Phase: "before", Rating: 3, ReportedAt: suggestionMoment,
		}},
		Observations: []api.HistoryObservationView{
			{ID: "obs-1", SessionID: suggestedSessionID, CompetencyID: "ownership", Status: "assessed",
				Band: "solid", RubricReference: "rubric/practice-default", RubricVersion: "1",
				ObservedAt: suggestionMoment},
			{ID: "obs-2", SessionID: suggestedSessionID, CompetencyID: "ownership", Status: "unassessed",
				RubricReference: "rubric/practice-default", RubricVersion: "1",
				Supersedes: "obs-1", ObservedAt: suggestionMoment},
		},
	}}
	handler := servePersonalRequirements(t, stub)

	response := get(t, handler, "/api/v1/me/practice/history", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Requirements     []struct{ ID string } `json:"requirements"`
		CriteriaVersions []struct {
			Version  int              `json:"version"`
			Criteria []json1Criterion `json:"criteria"`
		} `json:"criteria_versions"`
		Outcomes []struct {
			Outcome      string   `json:"outcome"`
			Reason       *string  `json:"reason"`
			Demonstrated []string `json:"demonstrated"`
			Missing      []string `json:"missing"`
		} `json:"outcomes"`
		SelfReports  []struct{ Rating int } `json:"self_reports"`
		Observations []struct {
			Band       *string `json:"band"`
			Supersedes *string `json:"supersedes"`
		} `json:"observations"`
	}
	decodeInto(t, response, &body)
	if len(body.Requirements) != 1 || len(body.CriteriaVersions) != 1 ||
		len(body.CriteriaVersions[0].Criteria) != 1 || len(body.SelfReports) != 1 {
		t.Fatalf("something held was left out: %s", response.Body)
	}
	if body.Outcomes[0].Reason != nil || body.Outcomes[1].Reason == nil || *body.Outcomes[1].Reason != reason {
		t.Fatalf("the reason belongs only to the unassessed outcome: %s", response.Body)
	}
	if body.Outcomes[1].Demonstrated == nil || body.Outcomes[0].Missing == nil {
		t.Fatalf("empty lists should be lists, not null: %s", response.Body)
	}
	if body.Observations[0].Band == nil || body.Observations[0].Supersedes != nil ||
		body.Observations[1].Band != nil || body.Observations[1].Supersedes == nil {
		t.Fatalf("band and supersedes should appear only where they exist: %s", response.Body)
	}
}

type json1Criterion struct {
	Statement string `json:"statement"`
}

func TestPracticeHistoryNeedsASession(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{})
	for _, path := range []string{"/api/v1/me/practice/suggestions", "/api/v1/me/practice/history"} {
		if response := get(t, handler, path); response.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status %d", path, response.Code)
		}
	}
	if response := put(t, handler, "/api/v1/me/practice/personalisation", `{"enabled":true}`); response.Code != http.StatusUnauthorized {
		t.Fatalf("switch: status %d", response.Code)
	}
}

func TestAFailedHistoryReadIsAnErrorNotAnEmptyHistory(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{err: context.DeadlineExceeded})
	for _, path := range []string{"/api/v1/me/practice/suggestions", "/api/v1/me/practice/history"} {
		if response := get(t, handler, path, sessionCookie()); response.Code < 500 {
			t.Fatalf("%s: an export that failed must not answer as an empty one: %d", path, response.Code)
		}
	}
	if response := put(t, handler, "/api/v1/me/practice/personalisation", `{"enabled":true}`, sessionCookie()); response.Code < 500 {
		t.Fatalf("switch: status %d", response.Code)
	}
}

func TestAnUnreadableIdentifierIsAServerFault(t *testing.T) {
	broken := api.PracticeHistoryView{Requirements: []api.PersonalRequirementView{{ID: "not-a-uuid"}}}
	handler := servePersonalRequirements(t, &stubPersonalRequirements{history: broken})
	if response := get(t, handler, "/api/v1/me/practice/history", sessionCookie()); response.Code < 500 {
		t.Fatalf("status %d", response.Code)
	}
	suggestions := api.PracticeSuggestionsView{Requirements: []api.RequirementSuggestionView{{RequirementID: "nope"}}}
	handler = servePersonalRequirements(t, &stubPersonalRequirements{suggestions: suggestions})
	if response := get(t, handler, "/api/v1/me/practice/suggestions", sessionCookie()); response.Code < 500 {
		t.Fatalf("status %d", response.Code)
	}
}
