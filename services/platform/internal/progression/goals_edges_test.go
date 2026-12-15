package progression_test

import (
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// The goal rules the journeys in goals_test.go never reached: corrections,
// readings a goal's scale cannot place, why a goal is silent when more than
// one thing is wrong, and readings with no moment attached.

func TestACorrectedReadingIsNeitherTheCurrentBandNorAMilestone(t *testing.T) {
	t.Parallel()
	// Reading b said strong and was corrected to solid by c. The record now
	// says solid; congratulating the candidate on a band a correction took
	// back would be a milestone they never earned.
	corrected := bandAt("b", "systems-design", "strong", "1.0.0", day(9))
	correction := bandAt("c", "systems-design", "solid", "1.0.0", day(9))
	correction.Supersedes = "b"

	progress := progression.TrackGoal(goalAt("systems-design", "strong"), []progression.Observation{
		bandAt("a", "systems-design", "developing", "1.0.0", day(2)), corrected, correction,
	}, nil, day(10))

	if progress.CurrentBand != "solid" || progress.ObservationID != "c" {
		t.Fatalf("current = %q from %q, want solid from the correction", progress.CurrentBand, progress.ObservationID)
	}
	if progress.State != progression.GoalInProgress {
		t.Errorf("state = %q, want in_progress: the corrected strong does not reach the target", progress.State)
	}
	for _, milestone := range progress.Fresh {
		if milestone.Band == "strong" {
			t.Fatalf("the corrected band was awarded as a milestone: %+v", progress.Fresh)
		}
	}
}

func TestABandOffTheGoalsScaleIsSkippedWhenAPlaceableOneExists(t *testing.T) {
	t.Parallel()
	offScale := bandAt("b", "systems-design", "exceptional", "1.0.0", day(9))
	progress := progression.TrackGoal(goalAt("systems-design", "strong"), []progression.Observation{
		bandAt("a", "systems-design", "developing", "1.0.0", day(2)), offScale,
	}, nil, day(10))
	if progress.CurrentBand != "developing" {
		t.Fatalf("current band = %q, want the latest reading the scale can place", progress.CurrentBand)
	}
}

func TestAGoalWhoseOnlyReadingIsOffItsScaleIsIncomparable(t *testing.T) {
	t.Parallel()
	// Not "not started": the candidate was assessed, on a band this goal
	// cannot rank, and saying they never began would be untrue.
	progress := progression.TrackGoal(goalAt("systems-design", "strong"), []progression.Observation{
		bandAt("a", "systems-design", "exceptional", "1.0.0", day(2)),
	}, nil, day(10))
	if progress.State != progression.GoalIncomparable || progress.Reason != progression.ReasonIncomparableBand {
		t.Fatalf("state %q reason %q, want incomparable for an unplaceable band", progress.State, progress.Reason)
	}
}

func TestAnUnassessedReadingIsTheReasonGivenAboveAForeignRubric(t *testing.T) {
	t.Parallel()
	// The reasons run from the most specific fact about this candidate to
	// the least: a session that asked and could not place them says more
	// than a reading under another standard does.
	unassessed := bandAt("a", "systems-design", "", "1.0.0", day(2))
	unassessed.Status = "not_assessed"
	foreign := bandAt("b", "systems-design", "solid", "1.0.0", day(3))
	foreign.RubricReference = "rubric/some-other-standard"

	progress := progression.TrackGoal(goalAt("systems-design", "strong"),
		[]progression.Observation{foreign, unassessed}, nil, day(10))
	if progress.State != progression.GoalNotStarted || progress.Reason != progression.ReasonNotAssessed {
		t.Fatalf("state %q reason %q, want not_started because not assessed", progress.State, progress.Reason)
	}
}

func TestBandsFirstReachedAtTheSameMomentAreListedWeakestFirst(t *testing.T) {
	t.Parallel()
	// Two readings of one session can land on the same instant; the order
	// of the milestones they earn must not depend on map iteration.
	progress := progression.TrackGoal(goalAt("systems-design", "strong"), []progression.Observation{
		bandAt("b", "systems-design", "solid", "1.0.0", day(5)),
		bandAt("a", "systems-design", "developing", "1.0.0", day(5)),
	}, nil, day(10))
	if len(progress.Fresh) != 2 || progress.Fresh[0].Band != "developing" || progress.Fresh[1].Band != "solid" {
		t.Fatalf("milestones = %+v, want developing then solid", progress.Fresh)
	}
}

func TestAReadingWithNoMomentIsNotAWeekPractised(t *testing.T) {
	t.Parallel()
	// The zero time is year one: counted, it would be a week practised two
	// millennia ago and a longest run nobody had.
	undated := bandAt("a", "systems-design", "solid", "1.0.0", day(5))
	undated.ObservedAt = time.Time{}

	cadence := progression.Practice([]progression.Observation{
		undated, bandAt("b", "systems-design", "solid", "1.0.0", midnight(5)),
	}, midnight(5))
	if cadence.WeeksPractised != 1 || len(cadence.LastSevenDays) != 1 {
		t.Fatalf("cadence = %+v, want one week and one day from the dated reading only", cadence)
	}

	if alone := progression.Practice([]progression.Observation{undated}, midnight(5)); alone.WeeksPractised != 0 || alone.Resting {
		t.Fatalf("an undated reading alone made a cadence: %+v", alone)
	}
}
