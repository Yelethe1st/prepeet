//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// Goals through the adapter the API serves, where two contexts meet: a
// delivery goal is measured from evaluation's analyses and a competency
// goal from progression's observations. The translation between them is
// the part no package test sees, and the part that would quietly leave a
// goal at "not started" forever if a version or a scope were wrong.

func goals() goalsAdapter {
	return goalsAdapter{history: progression.NewStore(usagePool), delivery: evaluation.NewStore(usagePool)}
}

// delivered stores one practice analysis whose profile gives structure the
// level, written the way the intelligence service writes it.
func delivered(t *testing.T, candidate, level string) {
	t.Helper()
	document, err := json.Marshal(map[string]any{"profile": map[string]any{
		"profile_version": deliveryScale,
		"dimensions":      map[string]any{"structure": map[string]string{"level": level}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evaluation.NewStore(usagePool).StoreArticulation(context.Background(), evaluation.SessionRef{
		SessionID: id.New().String(), Mode: "practice", CandidateID: candidate,
	}, evaluation.Analysis{
		Status: "assessable", Warnings: []string{}, Document: document,
		CalculationVersion: "articulation-features-v1", PolicyVersion: "articulation-practice-v1",
		InputDigest: "sha256:" + id.New().String(),
	}); err != nil {
		t.Fatalf("storing delivery: %v", err)
	}
}

func TestADeliveryGoalIsMeasuredFromTheCandidatesOwnAnalyses(t *testing.T) {
	ctx := context.Background()
	candidate := freshCandidate(t)

	goal, err := goals().CreateGoal(ctx, candidate, api.NewGoalInput{
		Origin: progression.GoalFromDrill, OriginReference: "drill/structure",
		Subject: progression.SubjectDimension, SubjectID: "structure", TargetBand: "solid",
	})
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if goal.State != progression.GoalNotStarted || goal.Goal.RubricReference != deliveryScale {
		t.Fatalf("a fresh goal = %+v, want not started on the delivery scale", goal)
	}

	delivered(t, candidate, "developing")
	// Somebody else reaching the target is not this candidate's progress.
	delivered(t, freshCandidate(t), "strong")
	if got := onlyGoal(t, candidate); got.State != progression.GoalInProgress || got.CurrentBand != "developing" {
		t.Fatalf("after developing: %s at %q", got.State, got.CurrentBand)
	}

	delivered(t, candidate, "solid")
	got := onlyGoal(t, candidate)
	if got.State != progression.GoalReached || got.CurrentBand != "solid" {
		t.Fatalf("after solid: %s at %q, want reached", got.State, got.CurrentBand)
	}
	if got.ObservedAt.IsZero() {
		t.Fatal("the reading that reached the goal has no date to show")
	}
}

func TestACompetencyGoalIsPinnedToThePracticeRubricWhateverTheClientSays(t *testing.T) {
	ctx := context.Background()
	candidate := freshCandidate(t)
	session := finishedPractice(t, candidate)
	observed(t, candidate, session.ID, "systems-design", "solid")

	goal, err := goals().CreateGoal(ctx, candidate, api.NewGoalInput{
		Origin: progression.GoalFromCompetency, OriginReference: "competency/systems-design",
		// An unknown subject is read as a competency rather than trusted.
		Subject: "anything", SubjectID: "systems-design", TargetBand: "strong",
	})
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if goal.Goal.Subject != progression.SubjectCompetency || goal.Goal.RubricReference != practiceRubric {
		t.Fatalf("goal = %+v, want a competency on the practice rubric", goal.Goal)
	}
	if goal.State != progression.GoalInProgress || goal.CurrentBand != "solid" {
		t.Fatalf("standing = %s at %q, want in progress at solid straight away", goal.State, goal.CurrentBand)
	}
}

func TestAGoalTheScaleCannotReachIsRefusedInTheAPIsTerms(t *testing.T) {
	_, err := goals().CreateGoal(context.Background(), freshCandidate(t), api.NewGoalInput{
		Origin: progression.GoalFromDrill, Subject: progression.SubjectDimension,
		SubjectID: "structure", TargetBand: "legendary",
	})
	if !errors.Is(err, api.ErrGoalIncoherent) {
		t.Fatalf("err = %v, want the API's incoherent goal", err)
	}
}

func TestPausingAGoalIsTheOwnersAlone(t *testing.T) {
	ctx := context.Background()
	candidate := freshCandidate(t)
	goal, err := goals().CreateGoal(ctx, candidate, api.NewGoalInput{
		Origin: progression.GoalFromDrill, Subject: progression.SubjectDimension,
		SubjectID: "structure", TargetBand: "solid",
	})
	if err != nil {
		t.Fatalf("creating: %v", err)
	}

	if err := goals().SetGoalStatus(ctx, freshCandidate(t), goal.Goal.ID, progression.GoalPaused); !errors.Is(err, api.ErrGoalMissing) {
		t.Fatalf("a stranger pausing it: %v, want missing", err)
	}
	if err := goals().SetGoalStatus(ctx, candidate, goal.Goal.ID, "forgotten"); !errors.Is(err, api.ErrGoalIncoherent) {
		t.Fatalf("an unknown state: %v, want incoherent", err)
	}
	if err := goals().SetGoalStatus(ctx, candidate, goal.Goal.ID, progression.GoalPaused); err != nil {
		t.Fatalf("pausing: %v", err)
	}
	if got := onlyGoal(t, candidate); got.Goal.Status != progression.GoalPaused {
		t.Fatalf("status = %s, want paused", got.Goal.Status)
	}
}

func onlyGoal(t *testing.T, candidate string) api.GoalProgressView {
	t.Helper()
	tracked, err := goals().MyGoals(context.Background(), candidate)
	if err != nil {
		t.Fatalf("reading goals: %v", err)
	}
	if len(tracked) != 1 {
		t.Fatalf("goals = %+v, want exactly one", tracked)
	}
	return tracked[0]
}
