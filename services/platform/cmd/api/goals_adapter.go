package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The candidate's goals, composed: PRC-04's second box and PRG-03's
// missing surface.
//
// Two contexts meet here and nowhere else (ADR-0005). Progression owns
// goals and competency observations; evaluation owns the delivery
// analyses a dimension goal is tracked from. cmd reads the second, hands
// it to the first as readings, and neither package learns about the other.
type goalsAdapter struct {
	history *progression.Store
	// delivery answers the candidate's own articulation history, which is
	// what a goal adopted from a drill is measured against.
	delivery *evaluation.Store
}

var _ api.Goals = goalsAdapter{}

// deliveryBands is the scale a delivery dimension is read on.
//
// The articulation profile's own three levels, in the order the profile
// orders them. Named here because a goal pins its scale at creation and
// the profile does not publish one as data; if it ever does, this is the
// line that starts reading it instead.
var deliveryBands = []string{"developing", "solid", "strong"}

// deliveryScale is what a delivery goal is measured against, pinned on the
// goal the way a rubric reference is. The profile version, because that is
// what decides what a level means: a profile that redefines "solid" makes
// older readings incomparable rather than quietly wrong.
const deliveryScale = "articulation-profile-v1"

// The rubric a practice competency goal is measured against, and its
// scale. The same pin every practice session composes with, so a goal and
// the results that feed it are read on one scale.
const practiceRubric = "rubric/practice-default"

var practiceRubricBands = []string{"developing", "solid", "strong"}

// Cadence answers how regularly the candidate has practised (PRG-03),
// derived from their practice history and never stored.
func (g goalsAdapter) Cadence(ctx context.Context, userID string) (api.CadenceView, error) {
	now := time.Now().UTC()
	cadence, err := g.history.PracticeCadence(ctx, progression.Owner{Mode: "practice", CandidateID: userID}, now)
	if err != nil {
		return api.CadenceView{}, err
	}
	return api.CadenceView{
		Run: cadence.Run, LongestRun: cadence.LongestRun,
		WeeksPractised: cadence.WeeksPractised,
		ActiveThisWeek: cadence.ActiveThisWeek, Resting: cadence.Resting,
		LastPractisedAt: cadence.LastPractisedAt,
		LastSevenDays:   cadence.LastSevenDays,
		// The same day the domain counted back from, so the screen lays
		// out the week the server measured rather than the browser's.
		AsOf: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
	}, nil
}

// MyGoals answers every goal with what its evidence currently says.
func (g goalsAdapter) MyGoals(ctx context.Context, userID string) ([]api.GoalProgressView, error) {
	owner := progression.Owner{Mode: "practice", CandidateID: userID}
	readings, err := g.deliveryReadings(ctx, userID)
	if err != nil {
		return nil, err
	}
	tracked, err := g.history.TrackGoals(ctx, owner, time.Now(), readings...)
	if err != nil {
		return nil, err
	}
	views := make([]api.GoalProgressView, 0, len(tracked))
	for _, progress := range tracked {
		views = append(views, goalProgressView(progress))
	}
	return views, nil
}

// CreateGoal sets one goal, pinning the scale from the subject.
//
// The scale is the server's rather than the request's: a client naming
// its own bands could set a target on a scale nothing measures, and the
// goal would then be untrackable by construction while looking fine.
func (g goalsAdapter) CreateGoal(ctx context.Context, userID string, input api.NewGoalInput) (api.GoalProgressView, error) {
	goal := progression.Goal{
		ID:              id.New().String(),
		Origin:          input.Origin,
		OriginReference: input.OriginReference,
		Subject:         input.Subject,
		CompetencyID:    input.SubjectID,
		TargetBand:      input.TargetBand,
		Status:          progression.GoalActive,
	}
	switch input.Subject {
	case progression.SubjectDimension:
		goal.RubricReference = deliveryScale
		goal.Bands = deliveryBands
	default:
		goal.Subject = progression.SubjectCompetency
		goal.RubricReference = practiceRubric
		goal.Bands = practiceRubricBands
	}

	owner := progression.Owner{Mode: "practice", CandidateID: userID}
	if err := g.history.CreateGoal(ctx, owner, goal); err != nil {
		if errors.Is(err, progression.ErrGoalIncoherent) {
			// The domain's own sentence, wrapped in the API's code. A
			// restatement here would be a second copy of the rule, and
			// the copy that drifts is the one people read.
			return api.GoalProgressView{}, fmt.Errorf("%w: %s", api.ErrGoalIncoherent, err.Error())
		}
		return api.GoalProgressView{}, err
	}

	// Read once, so the screen shows the standing rather than an empty
	// shell somebody has to refresh to fill in.
	tracked, err := g.MyGoals(ctx, userID)
	if err != nil {
		return api.GoalProgressView{}, err
	}
	for _, progress := range tracked {
		if progress.Goal.ID == goal.ID {
			return progress, nil
		}
	}
	return api.GoalProgressView{}, api.ErrGoalMissing
}

// SetGoalStatus pauses, resumes or retires one of the caller's goals.
func (g goalsAdapter) SetGoalStatus(ctx context.Context, userID, goalID, status string) error {
	owner := progression.Owner{Mode: "practice", CandidateID: userID}
	err := g.history.SetGoalStatus(ctx, owner, goalID, status)
	switch {
	case errors.Is(err, progression.ErrGoalNotFound):
		return api.ErrGoalMissing
	case errors.Is(err, progression.ErrGoalIncoherent):
		return fmt.Errorf("%w: %s", api.ErrGoalIncoherent, err.Error())
	}
	return err
}

// deliveryReadings turns the candidate's delivery history into readings
// the goal tracking can place on a scale.
//
// A failure here is not a failure of the goals: competency goals do not
// need it, and a dimension goal with no readings reads as never observed,
// which is the truthful answer when no evidence was offered.
func (g goalsAdapter) deliveryReadings(ctx context.Context, userID string) ([]progression.Observation, error) {
	if g.delivery == nil {
		return nil, nil
	}
	readings, err := g.delivery.DeliveryReadings(ctx, evaluation.SessionRef{
		Mode: "practice", CandidateID: userID,
	})
	if err != nil {
		return nil, err
	}
	observations := make([]progression.Observation, 0, len(readings))
	for _, reading := range readings {
		observations = append(observations, progression.Observation{
			ID:           reading.AnalysisID,
			SessionID:    reading.SessionID,
			CompetencyID: reading.Dimension,
			Status:       "assessed",
			Band:         reading.Level,
			// The profile version is the comparability basis, exactly as a
			// rubric reference is for a competency: same question, same
			// rule, different scale.
			RubricReference: reading.ProfileVersion,
			RubricVersion:   reading.CalculationVersion,
			ObservedAt:      reading.ObservedAt,
		})
	}
	return observations, nil
}

// goalProgressView translates one tracked goal for the port.
func goalProgressView(progress progression.GoalProgress) api.GoalProgressView {
	view := api.GoalProgressView{
		Goal: api.GoalView{
			ID: progress.Goal.ID, Origin: progress.Goal.Origin,
			OriginReference: progress.Goal.OriginReference,
			Subject:         progress.Goal.SubjectKind(),
			SubjectID:       progress.Goal.CompetencyID,
			TargetBand:      progress.Goal.TargetBand,
			RubricReference: progress.Goal.RubricReference,
			Bands:           progress.Goal.Bands,
			Status:          progress.Goal.Status,
			CreatedAt:       progress.Goal.CreatedAt,
		},
		State:            progress.State,
		CurrentBand:      progress.CurrentBand,
		Reason:           progress.Reason,
		ObservedAt:       progress.ObservedAt,
		EvidenceStanding: progress.Evidence.Standing,
		Milestones:       make([]api.MilestoneView, 0, len(progress.Milestones)),
	}
	for _, milestone := range progress.Milestones {
		view.Milestones = append(view.Milestones, api.MilestoneView{
			Band: milestone.Band, RubricReference: milestone.RubricReference,
			RubricVersion: milestone.RubricVersion, ReachedAt: milestone.ReachedAt,
		})
	}
	return view
}
