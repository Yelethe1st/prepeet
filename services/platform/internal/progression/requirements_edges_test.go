package progression_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// The requirement rules the tests in requirements_test.go never reached:
// an empty request, the numbers partial and missed results stand for, a
// session that offered nothing to judge, and the cap on what to do next.

func TestAnEmptyRequestCreatesNoRequirementAndSaysWhatToDo(t *testing.T) {
	t.Parallel()
	_, err := progression.NewRequirement("req-empty", "   ")
	var refusal *progression.RequirementRefusal
	if !errors.As(err, &refusal) || !errors.Is(err, progression.ErrRequirementUnclear) {
		t.Fatalf("err = %v, want an unclear refusal", err)
	}
	if refusal.Explanation == "" || !strings.Contains(err.Error(), refusal.Explanation) {
		t.Fatalf("the refusal does not carry its explanation: %q", err.Error())
	}
}

func TestAProhibitedRefusalNamesWhatWasProhibited(t *testing.T) {
	t.Parallel()
	// The screen shows the message; it has to say which line was crossed,
	// not only that one was.
	_, err := progression.NewRequirement("req-accent", "make my accent sound native")
	var refusal *progression.RequirementRefusal
	if !errors.As(err, &refusal) || refusal.Prohibited == "" {
		t.Fatalf("err = %v, want a prohibited refusal", err)
	}
	if !strings.Contains(err.Error(), refusal.Prohibited) {
		t.Fatalf("message %q does not name %q", err.Error(), refusal.Prohibited)
	}
}

func TestPartialAndMissedResultsScoreHalfAndNothing(t *testing.T) {
	t.Parallel()
	for result, want := range map[string]float64{
		progression.RequirementPartiallyAchieved: 0.5,
		progression.RequirementNotDemonstrated:   0,
	} {
		score := progression.RequirementOutcome{Outcome: result}.Score()
		if score == nil || *score != want {
			t.Errorf("%s scores %v, want %v", result, score, want)
		}
	}
}

func TestAFairChanceWithNoFindingsIsNotAssessableForWantOfEvidence(t *testing.T) {
	t.Parallel()
	// The session made room, and the evaluation offered nothing either way.
	// That is an absence of evidence, not a candidate who missed every
	// criterion, and it is told apart from a session that never made room.
	outcome := progression.Judge(requirementOf(t, "give a clear greeting"), nil, true, reference)
	if outcome.Outcome != progression.RequirementNotAssessable || outcome.Reason != progression.NoEvidenceOffered {
		t.Fatalf("outcome %q reason %q, want not assessable for no evidence offered", outcome.Outcome, outcome.Reason)
	}
	if len(outcome.Missing) != 0 || outcome.Score() != nil {
		t.Fatalf("an unjudged session reported misses or a number: %+v", outcome)
	}
}

func TestNoMoreThanTwoNextActionsAreOffered(t *testing.T) {
	t.Parallel()
	requirement := requirementOf(t, "a clear greeting, a short introduction and a structured answer")
	if len(requirement.Criteria) < 3 {
		t.Fatalf("the fixture needs three criteria, got %d", len(requirement.Criteria))
	}
	findings := make([]progression.CriterionFinding, 0, len(requirement.Criteria))
	for _, criterion := range requirement.Criteria {
		findings = append(findings, progression.CriterionFinding{CriterionID: criterion.ID})
	}
	outcome := progression.Judge(requirement, findings, true, reference)
	if len(outcome.Missing) != len(requirement.Criteria) {
		t.Fatalf("missing = %v, want every criterion recorded", outcome.Missing)
	}
	if len(outcome.NextActions) != 2 {
		t.Fatalf("%d next actions, want two however many were missed", len(outcome.NextActions))
	}
}

func TestAPartialResultCountsAsHalfInTheRate(t *testing.T) {
	t.Parallel()
	metrics := progression.Measure([]progression.RequirementOutcome{
		outcomeIn("backend-engineer", "mixed", 1, progression.RequirementAchieved),
		outcomeIn("backend-engineer", "mixed", 1, progression.RequirementPartiallyAchieved),
	}, reference)
	if metrics[0].PartiallyReached != 1 || metrics[0].Rate != 0.75 {
		t.Fatalf("metric = %+v, want one partial and a rate of 0.75", metrics[0])
	}
}

func TestMetricsAreOrderedByRequirementWhateverTheirOrderOfArrival(t *testing.T) {
	t.Parallel()
	later := outcomeIn("backend-engineer", "mixed", 1, progression.RequirementAchieved)
	later.RequirementID = "req-b"
	earlier := outcomeIn("backend-engineer", "mixed", 1, progression.RequirementAchieved)
	earlier.RequirementID = "req-a"

	metrics := progression.Measure([]progression.RequirementOutcome{later, earlier}, reference)
	if len(metrics) != 2 || metrics[0].RequirementID != "req-a" || metrics[1].RequirementID != "req-b" {
		t.Fatalf("order = %v, %v", metrics[0].RequirementID, metrics[1].RequirementID)
	}
}
