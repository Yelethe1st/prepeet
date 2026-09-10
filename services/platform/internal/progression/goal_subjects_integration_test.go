//go:build integration

package progression_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// A goal adopted from a drill measures the delivery dimension the drill
// exercises (PRC-04's second box).
//
// The failure this replaces is a goal that borrows a competency it does
// not measure: a row that looks like a target and tracks nothing, which
// is the label the ticket refuses wearing a database.

func deliveryGoal(subjectID, target string) progression.Goal {
	return progression.Goal{
		ID:              id.New().String(),
		Origin:          progression.GoalFromDrill,
		OriginReference: "headline_first",
		Subject:         progression.SubjectDimension,
		CompetencyID:    subjectID,
		TargetBand:      target,
		RubricReference: "articulation-profile-v1",
		Bands:           []string{"developing", "solid", "strong"},
		Status:          progression.GoalActive,
	}
}

// deliveryReading is one dimension level from one measured session, in the
// shape cmd hands to the tracking.
func deliveryReading(dimension, level string, at time.Time) progression.Observation {
	return progression.Observation{
		ID:              id.New().String(),
		SessionID:       id.New().String(),
		CompetencyID:    dimension,
		Status:          "assessed",
		Band:            level,
		RubricReference: "articulation-profile-v1",
		RubricVersion:   "articulation-features-v2",
		ObservedAt:      at,
	}
}

func TestADrillsGoalTracksTheDimensionItExercises(t *testing.T) {
	ctx := context.Background()
	store := progression.NewStore(pool)
	owner := goalOwner(goalCandidateID)
	goal := deliveryGoal("structure", "strong")

	if err := store.CreateGoal(ctx, owner, goal); err != nil {
		t.Fatalf("create: %v", err)
	}

	now := time.Now()
	readings := []progression.Observation{
		deliveryReading("structure", "developing", now.Add(-48*time.Hour)),
		deliveryReading("structure", "solid", now.Add(-24*time.Hour)),
		// Another dimension's reading must not move this goal.
		deliveryReading("fluency", "strong", now.Add(-time.Hour)),
	}
	tracked, err := store.TrackGoals(ctx, owner, now, readings...)
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	progress := findGoal(t, tracked, goal.ID)
	if progress.State != progression.GoalInProgress || progress.CurrentBand != "solid" {
		t.Fatalf("progress = %+v", progress)
	}
	// Both bands the readings reached are milestones, each dated to the
	// reading that reached it rather than to the moment somebody looked.
	if len(progress.Milestones) != 2 {
		t.Fatalf("milestones = %+v", progress.Milestones)
	}
	if progress.Milestones[0].Band != "developing" || progress.Milestones[1].Band != "solid" {
		t.Fatalf("milestones = %+v", progress.Milestones)
	}

	// Tracking again earns nothing new: a band is a milestone once.
	again, err := store.TrackGoals(ctx, owner, now, readings...)
	if err != nil {
		t.Fatalf("track again: %v", err)
	}
	repeat := findGoal(t, again, goal.ID)
	if len(repeat.Fresh) != 0 || len(repeat.Milestones) != 2 {
		t.Fatalf("a second look earned %d fresh milestones", len(repeat.Fresh))
	}
}

func TestACompetencyGoalIgnoresDeliveryReadingsEntirely(t *testing.T) {
	// The two subjects read different histories. A delivery reading whose
	// dimension happens to share a competency's name must not resolve a
	// competency goal, or a candidate's speaking pace would answer a
	// question about their systems design.
	ctx := context.Background()
	store := progression.NewStore(pool)
	owner := goalOwner(goalCandidateID)
	goal := progression.Goal{
		ID: id.New().String(), Origin: progression.GoalFromCompetency,
		Subject: progression.SubjectCompetency, CompetencyID: "structure",
		TargetBand: "strong", RubricReference: "articulation-profile-v1",
		Bands:  []string{"developing", "solid", "strong"},
		Status: progression.GoalActive,
	}
	if err := store.CreateGoal(ctx, owner, goal); err != nil {
		t.Fatalf("create: %v", err)
	}

	tracked, err := store.TrackGoals(ctx, owner, time.Now(),
		deliveryReading("structure", "strong", time.Now().Add(-time.Hour)))
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	progress := findGoal(t, tracked, goal.ID)
	if progress.State != progression.GoalNotStarted || progress.CurrentBand != "" {
		t.Fatalf("a delivery reading resolved a competency goal: %+v", progress)
	}
}

func TestADimensionGoalWithNoDeliveryHistoryReadsAsNeverObserved(t *testing.T) {
	ctx := context.Background()
	store := progression.NewStore(pool)
	owner := goalOwner(goalCandidateID)
	goal := deliveryGoal("precision", "solid")
	if err := store.CreateGoal(ctx, owner, goal); err != nil {
		t.Fatalf("create: %v", err)
	}

	tracked, err := store.TrackGoals(ctx, owner, time.Now())
	if err != nil {
		t.Fatalf("track: %v", err)
	}
	progress := findGoal(t, tracked, goal.ID)
	if progress.State != progression.GoalNotStarted {
		t.Fatalf("progress = %+v", progress)
	}
	if progress.Reason != progression.ReasonNeverObserved {
		t.Fatalf("reason = %q", progress.Reason)
	}
}

func TestAGoalsSubjectKindIsFixedForItsLife(t *testing.T) {
	// Changing what a goal measures would keep every milestone earned
	// under the old meaning. The trigger refuses it, and the subject kind
	// is part of what it refuses.
	ctx := context.Background()
	store := progression.NewStore(pool)
	candidate := goalCandidateID
	owner := goalOwner(candidate)
	goal := deliveryGoal("pacing", "solid")
	if err := store.CreateGoal(ctx, owner, goal); err != nil {
		t.Fatalf("create: %v", err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, candidate); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx,
		`UPDATE progression.goals SET subject = 'competency' WHERE id = $1`, goal.ID)
	if err == nil {
		t.Fatal("a goal changed what it measures while keeping its milestones")
	}
	if !strings.Contains(err.Error(), "subject is fixed") {
		t.Fatalf("refusal = %v", err)
	}
}

func TestAGoalWrittenBeforeDimensionsExistedStillReadsAsACompetencyGoal(t *testing.T) {
	// The column defaults, and the domain treats the empty string as a
	// competency, so nothing about an existing goal changed meaning.
	goal := progression.Goal{
		ID: id.New().String(), Origin: progression.GoalFromGap,
		CompetencyID: "systems-design", TargetBand: "solid",
		RubricReference: "rubric/practice-default",
		Bands:           []string{"developing", "solid"},
		Status:          progression.GoalActive,
	}
	if err := goal.Validate(); err != nil {
		t.Fatalf("a goal with no subject refused: %v", err)
	}
	if goal.SubjectKind() != progression.SubjectCompetency {
		t.Fatalf("subject = %q", goal.SubjectKind())
	}
}

func findGoal(t *testing.T, tracked []progression.GoalProgress, id string) progression.GoalProgress {
	t.Helper()
	for _, progress := range tracked {
		if progress.Goal.ID == id {
			return progress
		}
	}
	t.Fatalf("goal %s is not in the tracked set", id)
	return progression.GoalProgress{}
}
