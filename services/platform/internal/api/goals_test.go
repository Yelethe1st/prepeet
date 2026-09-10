package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// The candidate's goals on the wire.
//
// Two properties this suite exists to hold. A goal nobody has measured is
// its own state rather than a zero, because a subject never observed must
// never render like one measured badly. And nothing anywhere counts a
// missed week: a streak or a target date on this response would be the
// reproach the domain deliberately has no field for, arriving through the
// API instead.

type stubGoals struct {
	goals   []api.GoalProgressView
	created api.NewGoalInput
	status  string
	err     error
}

func (s *stubGoals) MyGoals(context.Context, string) ([]api.GoalProgressView, error) {
	return s.goals, s.err
}

func (s *stubGoals) CreateGoal(_ context.Context, _ string, goal api.NewGoalInput) (api.GoalProgressView, error) {
	s.created = goal
	if s.err != nil {
		return api.GoalProgressView{}, s.err
	}
	return s.goals[0], nil
}

func (s *stubGoals) SetGoalStatus(_ context.Context, _, _, status string) error {
	s.status = status
	return s.err
}

func goalFixture() api.GoalProgressView {
	return api.GoalProgressView{
		Goal: api.GoalView{
			ID: "00000000-0000-7000-8000-0000000000c1", Origin: "drill",
			OriginReference: "headline_first", Subject: "delivery_dimension",
			SubjectID: "structure", TargetBand: "strong",
			RubricReference: "articulation-profile-v1",
			Bands:           []string{"developing", "solid", "strong"},
			Status:          "active",
			CreatedAt:       time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC),
		},
		State:            "in_progress",
		CurrentBand:      "solid",
		ObservedAt:       time.Date(2026, 9, 8, 9, 0, 0, 0, time.UTC),
		EvidenceStanding: "fresh",
		Milestones: []api.MilestoneView{{
			Band: "solid", RubricReference: "articulation-profile-v1",
			RubricVersion: "articulation-features-v2",
			ReachedAt:     time.Date(2026, 9, 8, 9, 0, 0, 0, time.UTC),
		}},
	}
}

func serveGoals(t *testing.T, goals *stubGoals) http.Handler {
	t.Helper()
	return serveInterviews(t, &fakeInterviews{}, func(cfg *api.ServerConfig) {
		cfg.Goals = goals
	})
}

func TestGoalsCarryTheirScaleAndWhatTheirEvidenceSays(t *testing.T) {
	handler := serveGoals(t, &stubGoals{goals: []api.GoalProgressView{goalFixture()}})

	response := get(t, handler, "/api/v1/me/goals", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Goals []struct {
			Goal struct {
				Origin          string   `json:"origin"`
				OriginReference *string  `json:"origin_reference"`
				Subject         string   `json:"subject"`
				SubjectID       string   `json:"subject_id"`
				TargetBand      string   `json:"target_band"`
				RubricReference string   `json:"rubric_reference"`
				Bands           []string `json:"bands"`
				Status          string   `json:"status"`
			} `json:"goal"`
			State       string  `json:"state"`
			CurrentBand *string `json:"current_band"`
			Reason      *string `json:"reason"`
			Milestones  []struct {
				Band string `json:"band"`
			} `json:"milestones"`
		} `json:"goals"`
	}
	decodeInto(t, response, &body)

	if len(body.Goals) != 1 {
		t.Fatalf("goals = %+v", body.Goals)
	}
	goal := body.Goals[0]
	if goal.Goal.Subject != "delivery_dimension" || goal.Goal.SubjectID != "structure" {
		t.Fatalf("a drill's goal does not measure the dimension it exercises: %+v", goal.Goal)
	}
	if goal.Goal.OriginReference == nil || *goal.Goal.OriginReference != "headline_first" {
		t.Fatalf("the goal cannot say which drill raised it: %+v", goal.Goal)
	}
	// The scale is pinned on the goal, so a later profile version is a
	// visible change rather than a number that quietly means something else.
	if goal.Goal.RubricReference != "articulation-profile-v1" || len(goal.Goal.Bands) != 3 {
		t.Fatalf("the scale is not pinned: %+v", goal.Goal)
	}
	if goal.State != "in_progress" || goal.CurrentBand == nil || *goal.CurrentBand != "solid" {
		t.Fatalf("progress = %+v", goal)
	}
	if goal.Reason != nil {
		t.Fatal("a goal with a current reading answered a reason for having none")
	}
	if len(goal.Milestones) != 1 {
		t.Fatalf("milestones = %+v", goal.Milestones)
	}
}

func TestAGoalNobodyHasMeasuredIsItsOwnStateWithAReason(t *testing.T) {
	unmeasured := goalFixture()
	unmeasured.State = "not_started"
	unmeasured.CurrentBand = ""
	unmeasured.Reason = "never_observed"
	unmeasured.ObservedAt = time.Time{}
	unmeasured.Milestones = nil
	handler := serveGoals(t, &stubGoals{goals: []api.GoalProgressView{unmeasured}})

	response := get(t, handler, "/api/v1/me/goals", sessionCookie())
	var body struct {
		Goals []struct {
			State       string     `json:"state"`
			CurrentBand *string    `json:"current_band"`
			Reason      *string    `json:"reason"`
			ObservedAt  *string    `json:"observed_at"`
			Milestones  []struct{} `json:"milestones"`
		} `json:"goals"`
	}
	decodeInto(t, response, &body)

	goal := body.Goals[0]
	if goal.State != "not_started" || goal.CurrentBand != nil {
		t.Fatalf("never measured came back as a band: %+v", goal)
	}
	if goal.Reason == nil || *goal.Reason != "never_observed" {
		t.Fatalf("reason = %v", goal.Reason)
	}
	// No reading, no date. A timestamp beside "never observed" would be a
	// screen rendering a moment that did not happen.
	if goal.ObservedAt != nil {
		t.Fatalf("observed_at = %v", *goal.ObservedAt)
	}
	if goal.Milestones == nil {
		t.Fatal("milestones came back null; a screen mapping over them would break")
	}
}

func TestNothingInAGoalCountsAMissedWeek(t *testing.T) {
	// The domain has no field a reproach could live in, and this proves
	// the API did not add one on the way out.
	handler := serveGoals(t, &stubGoals{goals: []api.GoalProgressView{goalFixture()}})

	response := get(t, handler, "/api/v1/me/goals", sessionCookie())
	body := response.Body.String()
	for _, forbidden := range []string{
		"streak", "missed", "overdue", "deadline", "due_", "failed", "behind",
	} {
		if strings.Contains(strings.ToLower(body), forbidden) {
			t.Fatalf("a goal carries %q, which is a reproach with a field", forbidden)
		}
	}
}

func TestSettingAGoalFromADrillNamesTheDrillAndTheDimension(t *testing.T) {
	goals := &stubGoals{goals: []api.GoalProgressView{goalFixture()}}
	handler := serveGoals(t, goals)

	response := post(t, handler, "/api/v1/me/goals", `{
		"origin":"drill","origin_reference":"headline_first",
		"subject":"delivery_dimension","subject_id":"structure","target_band":"strong"}`,
		sessionCookie())
	if response.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if goals.created.Origin != "drill" || goals.created.OriginReference != "headline_first" {
		t.Fatalf("created = %+v", goals.created)
	}
	if goals.created.Subject != "delivery_dimension" || goals.created.SubjectID != "structure" {
		t.Fatalf("created = %+v", goals.created)
	}
	// The scale is never taken from the request: a client naming its own
	// bands could set a target on a scale nothing measures.
	if strings.Contains(response.Body.String(), `"bands":[]`) {
		t.Fatal("the goal came back with no scale")
	}
}

func TestAGoalThatCannotBeTrackedIsRefusedWithTheRulesOwnWords(t *testing.T) {
	handler := serveGoals(t, &stubGoals{err: api.ErrGoalIncoherent})

	response := post(t, handler, "/api/v1/me/goals",
		`{"origin":"drill","subject":"delivery_dimension","subject_id":"structure","target_band":"perfect"}`,
		sessionCookie())
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Code  string `json:"code"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	decodeInto(t, response, &body)
	code := body.Code
	if code == "" {
		code = body.Error.Code
	}
	if code != "GOAL_INCOHERENT" {
		t.Fatalf("code = %q in %s", code, response.Body)
	}
}

func TestAGoalStatusChangeIsTheOnlyEditAndAnswersNothing(t *testing.T) {
	goals := &stubGoals{goals: []api.GoalProgressView{goalFixture()}}
	handler := serveGoals(t, goals)

	response := patch(t, handler,
		"/api/v1/me/goals/00000000-0000-7000-8000-0000000000c1",
		`{"status":"paused"}`, sessionCookie())
	if response.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if goals.status != "paused" {
		t.Fatalf("status = %q", goals.status)
	}
	if response.Body.Len() != 0 {
		t.Fatalf("body = %q; nothing changed that a caller has to re-read", response.Body)
	}
}

func TestSomebodyElsesGoalIsNotFound(t *testing.T) {
	handler := serveGoals(t, &stubGoals{err: api.ErrGoalMissing})

	response := patch(t, handler,
		"/api/v1/me/goals/00000000-0000-7000-8000-0000000000c9",
		`{"status":"retired"}`, sessionCookie())
	if response.Code != http.StatusNotFound {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
}

func TestGoalsNeedASession(t *testing.T) {
	handler := serveGoals(t, &stubGoals{goals: []api.GoalProgressView{goalFixture()}})

	if response := get(t, handler, "/api/v1/me/goals"); response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", response.Code)
	}
}
