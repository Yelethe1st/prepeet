package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

var suggestionsAt = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func sessionFor(role string, minutesAgo int) interview.Session {
	config, _ := json.Marshal(map[string]any{"role": role, "discipline": "engineering"})
	return interview.Session{
		Mode: "practice", Config: config,
		CreatedAt: suggestionsAt.Add(-time.Duration(minutesAgo) * time.Minute),
	}
}

func suggestionCatalogue() catalog.Catalogue {
	return catalog.Catalogue{Roles: []catalog.Role{
		{ID: "backend-senior", Discipline: "engineering", Title: "Senior Backend Engineer",
			Competencies: []string{"Systems design", "Ownership", "Debugging"}},
		{ID: "nurse", Discipline: "nursing", Title: "Staff Nurse",
			Competencies: []string{"Patient safety"}},
	}}
}

// The newest session decides the role, because the dashboard is answering
// "what next", and what somebody practised last is the best evidence of
// what they are preparing for.
func TestTheCompetencySuggestionIsForTheRoleLastPractised(t *testing.T) {
	sessions := []interview.Session{sessionFor("backend-senior", 5), sessionFor("nurse", 60)}
	suggestion, err := competencySuggestionFor(context.Background(), sessions,
		suggestionCatalogue(), nil, suggestionsAt)
	if err != nil {
		t.Fatal(err)
	}
	if suggestion == nil || suggestion.Role != "backend-senior" || suggestion.RoleTitle != "Senior Backend Engineer" {
		t.Fatalf("want the newest session's role, got %+v", suggestion)
	}
	// Identifiers rather than names, so a suggestion can be matched to the
	// observations evaluation writes.
	if suggestion.Covers[0] != catalog.CompetencyID("Systems design") {
		t.Fatalf("covers should be identifiers, got %v", suggestion.Covers)
	}
	if len(suggestion.Covers) != 3 || len(suggestion.Targeted) != 2 {
		t.Fatalf("every competency covered, one never claimed by targeting: %+v", suggestion)
	}
	if !suggestion.Cautious || suggestion.Caution == "" {
		t.Fatalf("no history at all should be cautious and say so: %+v", suggestion)
	}
	for _, target := range suggestion.Targeted {
		if target.ObservedBand != "" || !target.ObservedAt.IsZero() || target.Standing != progression.EvidenceNone {
			t.Fatalf("a blank must not carry a reading: %+v", target)
		}
	}
}

// Order is newest first from the store, but the function should not rely on
// it: a list in the other order must reach the same answer.
func TestTheNewestSessionWinsWhateverTheListOrder(t *testing.T) {
	sessions := []interview.Session{sessionFor("nurse", 60), sessionFor("backend-senior", 5)}
	suggestion, _ := competencySuggestionFor(context.Background(), sessions, suggestionCatalogue(), nil, suggestionsAt)
	if suggestion == nil || suggestion.Role != "backend-senior" {
		t.Fatalf("got %+v", suggestion)
	}
}

func TestAWeakReadingIsTargetedWithItsBandAndAge(t *testing.T) {
	// Every competency read, so nothing never-asked outranks the weak one;
	// PRG-05 targets blanks first on purpose.
	var observations []progression.Observation
	for _, reading := range []struct{ name, band string }{
		{"Systems design", "strong"}, {"Ownership", "developing"}, {"Debugging", "strong"},
	} {
		observations = append(observations, progression.Observation{
			ID: reading.name, CompetencyID: catalog.CompetencyID(reading.name), Status: "assessed",
			Band: reading.band, RubricReference: practiceRubric, ObservedAt: suggestionsAt.AddDate(0, 0, -3),
		})
	}
	suggestion, err := competencySuggestionFor(context.Background(),
		[]interview.Session{sessionFor("backend-senior", 5)}, suggestionCatalogue(), observations, suggestionsAt)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, target := range suggestion.Targeted {
		if target.CompetencyID == catalog.CompetencyID("Ownership") {
			found = true
			if target.Reason != progression.TargetBelowBand || target.ObservedBand != "developing" ||
				target.ObservedAt.IsZero() || target.Standing == progression.EvidenceNone {
				t.Fatalf("a weak reading should name its band and age: %+v", target)
			}
		}
	}
	if !found {
		t.Fatalf("the weak competency was not targeted: %+v", suggestion.Targeted)
	}
}

func TestNoSessionOrAnUncataloguedRoleSuggestsNoCompetencies(t *testing.T) {
	cases := map[string][]interview.Session{
		"no sessions":       nil,
		"no role in config": {{Mode: "practice", Config: json.RawMessage(`{}`), CreatedAt: suggestionsAt}},
		"unreadable config": {{Mode: "practice", Config: json.RawMessage(`not json`), CreatedAt: suggestionsAt}},
		"retired role":      {sessionFor("role-the-catalogue-dropped", 5)},
	}
	for name, sessions := range cases {
		suggestion, err := competencySuggestionFor(context.Background(), sessions, suggestionCatalogue(), nil, suggestionsAt)
		if err != nil || suggestion != nil {
			t.Fatalf("%s: want nothing and no error, got %+v %v", name, suggestion, err)
		}
	}
}

func TestARoleWithNoCompetenciesSuggestsNothingRatherThanFailing(t *testing.T) {
	empty := catalog.Catalogue{Roles: []catalog.Role{{ID: "backend-senior", Title: "x"}}}
	suggestion, err := competencySuggestionFor(context.Background(),
		[]interview.Session{sessionFor("backend-senior", 1)}, empty, nil, suggestionsAt)
	if err != nil || suggestion != nil {
		t.Fatalf("want nothing, got %+v %v", suggestion, err)
	}
}

func TestRequirementSuggestionsCarryOverToTheView(t *testing.T) {
	views := requirementSuggestionViews([]progression.RequirementSuggestion{{
		RequirementID: "r1", Intent: "headline", Version: 2, Reason: progression.SuggestPartlyShown,
		Because: "showed 1 of 2", Drills: []string{"Next time: lead with the point."},
		LastSessionID: "s1", LastObservedAt: suggestionsAt, Sessions: 3,
	}})
	got := views[0]
	if got.RequirementID != "r1" || got.Version != 2 || got.Reason != "partly_shown" ||
		len(got.Drills) != 1 || got.LastSessionID != "s1" || got.Sessions != 3 ||
		!strings.Contains(got.Because, "1 of 2") {
		t.Fatalf("view = %+v", got)
	}
}

func TestTheExportOrdersCriteriaVersionsSoTwoExportsMatch(t *testing.T) {
	history := progression.PrivateHistory{
		Criteria: map[string]map[int][]progression.Criterion{
			"b": {2: {{ID: "x"}}, 1: {{ID: "y"}}},
			"a": {1: {{ID: "z", Statement: "s", Observable: "o"}}},
		},
		Outcomes: []progression.RequirementOutcome{{
			RequirementID: "a", CriterionVersion: 1, SessionID: "s", Outcome: progression.RequirementNotAssessable,
			Reason: progression.NoFairOpportunity, ObservedAt: suggestionsAt,
		}},
		SelfReports: []progression.SelfReport{{SessionID: "s", Phase: "before", Rating: 2, ReportedAt: suggestionsAt}},
		Observations: []progression.Observation{{
			ID: "o", SessionID: "s", CompetencyID: "c", Status: "assessed", Band: "solid",
			RubricReference: practiceRubric, RubricVersion: "1", Supersedes: "p", ObservedAt: suggestionsAt,
		}},
		PersonalisationEnabled: true,
	}
	view := practiceHistoryView(history, suggestionsAt)
	var order []string
	for _, version := range view.CriteriaVersions {
		order = append(order, version.RequirementID+string(rune('0'+version.Version)))
	}
	if strings.Join(order, ",") != "a1,b1,b2" {
		t.Fatalf("criteria versions should be in a stable order, got %v", order)
	}
	if view.CriteriaVersions[0].Criteria[0].Observable != "o" {
		t.Fatalf("criteria lost a field: %+v", view.CriteriaVersions[0])
	}
	if view.Outcomes[0].Reason != progression.NoFairOpportunity || view.SelfReports[0].Rating != 2 ||
		view.Observations[0].Supersedes != "p" || !view.PersonalisationEnabled || !view.ExportedAt.Equal(suggestionsAt) {
		t.Fatalf("view = %+v", view)
	}
}
