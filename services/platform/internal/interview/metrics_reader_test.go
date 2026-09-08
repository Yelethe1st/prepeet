package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The reader's recommendation, held to the objectives.

func count(n int) *int { return &n }

func TestABreachOfAnObjectiveThatMustBeZeroIsARollback(t *testing.T) {
	summary := interview.Summarize([]interview.MeasuredSession{
		{SessionID: "a", DecisionsMeasured: 3, MedianDecisionMS: 400, SlowestDecisionMS: 900,
			Breaches: []interview.ObjectiveBreach{}},
		{SessionID: "b", DecisionsMeasured: 3, MedianDecisionMS: 500, SlowestDecisionMS: 1_000,
			DuplicateQuestions: count(1),
			Breaches: []interview.ObjectiveBreach{{
				Objective: interview.Objective{ID: "duplicate_spoken_directives", Kind: interview.ObjectiveNever},
				Observed:  1,
			}}},
	})

	recommendation := interview.Recommend(summary)

	if !recommendation.Rollback {
		t.Fatalf("a repeated question did not recommend a rollback: %+v", recommendation)
	}
	if !strings.Contains(strings.Join(recommendation.Reasons, " "), "duplicate_spoken_directives") {
		t.Fatalf("the reason does not name the objective: %v", recommendation.Reasons)
	}
	if !strings.Contains(recommendation.Lever, "current-only") {
		t.Fatalf("the lever does not say what to set: %q", recommendation.Lever)
	}
}

func TestASlowTailIsARollbackAndACleanWindowIsNot(t *testing.T) {
	clean := interview.Summarize([]interview.MeasuredSession{
		{SessionID: "a", DecisionsMeasured: 3, MedianDecisionMS: 400, SlowestDecisionMS: 900, Breaches: []interview.ObjectiveBreach{}},
	})
	if interview.Recommend(clean).Rollback {
		t.Fatal("a clean window recommended a rollback")
	}

	slow := interview.Summarize([]interview.MeasuredSession{
		{SessionID: "a", DecisionsMeasured: 3, MedianDecisionMS: 400, SlowestDecisionMS: 7_000, Breaches: []interview.ObjectiveBreach{}},
	})
	if !interview.Recommend(slow).Rollback {
		t.Fatal("a seven-second tail did not recommend a rollback")
	}
}

func TestNothingMeasuredRecommendsNothing(t *testing.T) {
	// An empty window is not evidence that all is well.
	recommendation := interview.Recommend(interview.Summarize(nil))

	if recommendation.Rollback {
		t.Fatal("an empty window recommended a rollback")
	}
	if !strings.Contains(strings.Join(recommendation.Reasons, " "), "nothing is known") {
		t.Fatalf("reasons = %v", recommendation.Reasons)
	}
}

func TestSessionsThatPredateTheCheckerAreCountedApart(t *testing.T) {
	// Reading a missing measure as zero would make every old interview a
	// perfect one. The summary says how many sessions said nothing.
	summary := interview.Summarize([]interview.MeasuredSession{
		{SessionID: "old"},
		{SessionID: "new", Breaches: []interview.ObjectiveBreach{}, SkippedDisclosures: count(0)},
	})

	if summary.Checked != 1 || summary.Sessions != 2 {
		t.Fatalf("checked=%d sessions=%d", summary.Checked, summary.Sessions)
	}
	reasons := strings.Join(interview.Recommend(summary).Reasons, " ")
	if !strings.Contains(reasons, "predate") {
		t.Fatalf("the recommendation hides the unmeasured sessions: %s", reasons)
	}
}

func TestTheTailIsThe95thPercentileOfTheSlowestDecisions(t *testing.T) {
	var sessions []interview.MeasuredSession
	for i := 1; i <= 20; i++ {
		sessions = append(sessions, interview.MeasuredSession{
			SessionID: string(rune('a' + i)), DecisionsMeasured: 1, SlowestDecisionMS: int64(i * 100),
		})
	}
	summary := interview.Summarize(sessions)

	if summary.TailDecisionMS != 1_900 {
		t.Fatalf("p95 of 100..2000 = %d, want 1900", summary.TailDecisionMS)
	}
}

func TestOpportunityFairnessCountsSessionsThatReceivedEveryRequiredOpportunity(t *testing.T) {
	// DEC-19's provisional measure: the system's conduct compared across
	// candidates. A session with no required items says nothing, a session
	// that reached all of them counts fully, and one that reached some does
	// not.
	summary := interview.Summarize([]interview.MeasuredSession{
		{SessionID: "full", RequiredItems: count(3), RequiredReached: count(3)},
		{SessionID: "partial", RequiredItems: count(3), RequiredReached: count(2)},
		{SessionID: "unmeasured"},
	})

	if summary.OpportunityMeasured != 2 || summary.OpportunityFull != 1 {
		t.Fatalf("measured=%d full=%d", summary.OpportunityMeasured, summary.OpportunityFull)
	}
}
