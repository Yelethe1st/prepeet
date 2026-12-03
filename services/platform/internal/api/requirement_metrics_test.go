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

// Personal requirement metrics on the wire (PRG-06's seventh box).
//
// A number that travels without its definition, version, sufficiency and
// comparison basis will eventually be read without them, so the suite
// holds every one of them to the response. A series with no assessed
// session carries no rate at all, rather than a zero that reads as a
// failure.

func (s *stubPersonalRequirements) RequirementMetrics(context.Context, string) ([]api.RequirementMetricView, error) {
	return s.metrics, s.err
}

const metricRequirement = "00000000-0000-7000-8000-0000000000a1"

func metricFixture() api.RequirementMetricView {
	rate := 0.75
	return api.RequirementMetricView{
		RequirementID: metricRequirement, CriterionVersion: 2,
		RoleID: "rl_swe", RoleTitle: "Senior Backend Engineer",
		ShapeID: "shape_behavioural", ShapeTitle: "Behavioural",
		Definition:      "The share of comparable sessions in which every criterion was demonstrated.",
		ComparisonBasis: "role rl_swe, shape shape_behavioural, criterion version 2",
		Assessed:        4, NotAssessable: 1,
		Achieved: 2, PartiallyAchieved: 2, NotDemonstrated: 0,
		Sufficiency: "sufficient", Rate: &rate,
		FirstObservedAt:  time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
		LastObservedAt:   time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
		EvidenceStanding: "fresh",
	}
}

func TestAMetricTravelsWithEverythingNeededToReadIt(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{
		metrics: []api.RequirementMetricView{metricFixture()},
	})

	response := get(t, handler, "/api/v1/me/practice/requirement-metrics", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Metrics []struct {
			RequirementID     string   `json:"requirement_id"`
			CriterionVersion  int      `json:"criterion_version"`
			RoleID            string   `json:"role_id"`
			RoleTitle         string   `json:"role_title"`
			ShapeID           string   `json:"shape_id"`
			ShapeTitle        string   `json:"shape_title"`
			Definition        string   `json:"definition"`
			ComparisonBasis   string   `json:"comparison_basis"`
			Assessed          int      `json:"assessed"`
			NotAssessable     int      `json:"not_assessable"`
			Achieved          int      `json:"achieved"`
			PartiallyAchieved int      `json:"partially_achieved"`
			NotDemonstrated   int      `json:"not_demonstrated"`
			Sufficiency       string   `json:"sufficiency"`
			Rate              *float64 `json:"rate"`
			EvidenceStanding  string   `json:"evidence_standing"`
			LastObservedAt    *string  `json:"last_observed_at"`
		} `json:"metrics"`
	}
	decodeInto(t, response, &body)
	if len(body.Metrics) != 1 {
		t.Fatalf("metrics = %+v", body.Metrics)
	}
	metric := body.Metrics[0]
	if metric.RequirementID != metricRequirement || metric.CriterionVersion != 2 ||
		metric.RoleID != "rl_swe" || metric.ShapeID != "shape_behavioural" ||
		metric.RoleTitle != "Senior Backend Engineer" || metric.ShapeTitle != "Behavioural" {
		t.Fatalf("the series is not identified: %+v", metric)
	}
	if metric.Definition == "" || metric.ComparisonBasis == "" || metric.Sufficiency != "sufficient" {
		t.Fatalf("the number travels without its meaning: %+v", metric)
	}
	if metric.Assessed != 4 || metric.NotAssessable != 1 || metric.Achieved != 2 || metric.PartiallyAchieved != 2 {
		t.Fatalf("counts = %+v", metric)
	}
	if metric.Rate == nil || *metric.Rate != 0.75 || metric.EvidenceStanding != "fresh" || metric.LastObservedAt == nil {
		t.Fatalf("rate and evidence = %+v", metric)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestASeriesWithNothingAssessedHasNoRate(t *testing.T) {
	// Every session so far gave no fair chance. Zero would read as "never
	// managed it"; the honest answer is that nothing has been measured.
	unmeasured := metricFixture()
	unmeasured.Assessed, unmeasured.Achieved, unmeasured.PartiallyAchieved = 0, 0, 0
	unmeasured.NotAssessable, unmeasured.Rate, unmeasured.Sufficiency = 2, nil, "insufficient"
	handler := servePersonalRequirements(t, &stubPersonalRequirements{
		metrics: []api.RequirementMetricView{unmeasured},
	})

	raw := get(t, handler, "/api/v1/me/practice/requirement-metrics", sessionCookie()).Body.String()
	if strings.Contains(raw, `"rate"`) {
		t.Fatalf("an unmeasured series carries a rate: %s", raw)
	}
}

func TestNoMetricsIsAnEmptyListNotAnError(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{})
	response := get(t, handler, "/api/v1/me/practice/requirement-metrics", sessionCookie())
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"metrics":[]`) {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
}

func TestMetricsNeedASession(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{})
	if response := get(t, handler, "/api/v1/me/practice/requirement-metrics"); response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", response.Code)
	}
}

func TestMetricsThatCannotBeReadAreAServerFailure(t *testing.T) {
	handler := servePersonalRequirements(t, &stubPersonalRequirements{err: errors.New("database unavailable")})
	if response := get(t, handler, "/api/v1/me/practice/requirement-metrics", sessionCookie()); response.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", response.Code)
	}
}
