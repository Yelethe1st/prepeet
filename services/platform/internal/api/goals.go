package api

// The candidate's own goals: PRC-04's second box and PRG-03's missing
// surface.
//
// A goal is a target somebody set for themselves, so every capability
// here is owner-scoped and no tenant authority satisfies one. The type
// carries no streak, no missed count and no target date, which is the
// same rule the domain enforces: there is no field a reproach could live
// in, so nothing above this can render one.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// Goals is what this package needs of the candidate's goals.
//
// Reads and two writes: setting a goal and changing its lifecycle. There
// is deliberately no update, because changing what a goal measures would
// re-date every milestone earned under the old target.
type Goals interface {
	// MyGoals answers every goal with what its evidence currently says,
	// recording any milestone that evidence newly earns.
	MyGoals(ctx context.Context, userID string) ([]GoalProgressView, error)
	// CreateGoal sets one goal and answers it with its evidence read
	// once, so a screen shows the standing rather than an empty shell.
	// Refusals arrive as *StartRefusedError with their codes.
	CreateGoal(ctx context.Context, userID string, goal NewGoalInput) (GoalProgressView, error)
	// SetGoalStatus pauses, resumes or retires. ErrGoalMissing when the
	// goal is not the caller's to change.
	SetGoalStatus(ctx context.Context, userID, goalID, status string) error
	// Cadence answers how regularly the caller has practised (PRG-03).
	Cadence(ctx context.Context, userID string) (CadenceView, error)
}

// CadenceView is how regularly somebody has practised, as the domain
// derives it. Every field counts something they did; there is no target
// and no missed count, so nothing above this can render a reproach.
type CadenceView struct {
	Run            int
	LongestRun     int
	WeeksPractised int
	ActiveThisWeek bool
	Resting        bool
	// LastPractisedAt is zero for somebody who has never practised.
	LastPractisedAt time.Time
	// LastSevenDays is each day practised in the seven ending on AsOf,
	// midnight UTC, oldest first.
	LastSevenDays []time.Time
	// AsOf is the UTC day the seven days end on.
	AsOf time.Time
}

// NewGoalInput is one goal on its way in. The scale is deliberately not
// here: a client naming its own bands could set a target on a scale
// nothing measures, so the server pins it from the subject.
type NewGoalInput struct {
	Origin          string
	OriginReference string
	Subject         string
	SubjectID       string
	TargetBand      string
}

// GoalProgressView is one goal and what its evidence says.
type GoalProgressView struct {
	Goal             GoalView
	State            string
	CurrentBand      string
	Reason           string
	ObservedAt       time.Time
	EvidenceStanding string
	Milestones       []MilestoneView
}

// GoalView is the goal itself, with the scale it was pinned to.
type GoalView struct {
	ID              string
	Origin          string
	OriginReference string
	Subject         string
	SubjectID       string
	TargetBand      string
	RubricReference string
	Bands           []string
	Status          string
	CreatedAt       time.Time
}

// MilestoneView is a band this goal reached, once, with what judged it.
type MilestoneView struct {
	Band            string
	RubricReference string
	RubricVersion   string
	ReachedAt       time.Time
}

// goalMilestoneBody is the contract's own shape for one milestone. An
// alias to the generated anonymous struct, so encoding stays assignment.
type goalMilestoneBody = struct {
	Band            string    `json:"band"`
	ReachedAt       time.Time `json:"reached_at"`
	RubricReference string    `json:"rubric_reference"`
	RubricVersion   string    `json:"rubric_version"`
}

// ErrGoalMissing says the goal is not the caller's to change. Absence and
// "not yours" share one answer here deliberately: a stranger probing goal
// identifiers learns nothing either way.
var ErrGoalMissing = errors.New("api: no such goal")

// ErrGoalRequestEmpty says the request carried nothing to act on.
var ErrGoalRequestEmpty = errors.New("api: GOAL_REQUEST_EMPTY: the request carried no goal")

// ErrGoalIncoherent says the goal could not be set as asked: a target off
// the scale, a subject nothing measures. The adapter wraps the domain's
// own refusal, so the sentence a candidate reads is the one the rule was
// written with rather than a restatement that drifts from it.
var ErrGoalIncoherent = errors.New("api: GOAL_INCOHERENT: that goal cannot be tracked")

// goalHandlers handles the /me/goals operations.
type goalHandlers = goals

// goals handles the /me/goals operations.
type goals struct {
	authentication *authentication
	goals          Goals
}

// ListMyGoals answers the caller's goals and their standing.
func (g *goals) ListMyGoals(ctx context.Context, _ prepeetapi.ListMyGoalsRequestObject) (prepeetapi.ListMyGoalsResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return g.authentication.rejectedSession(ctx), nil
	}
	principal, err := g.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return g.authentication.failed(ctx, err), nil
	}

	tracked, err := g.goals.MyGoals(ctx, principal.UserID)
	if err != nil {
		return g.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.GoalList{Goals: make([]prepeetapi.GoalProgress, 0, len(tracked))}
	for _, progress := range tracked {
		encoded, err := goalProgressBody(progress)
		if err != nil {
			return nil, err
		}
		body.Goals = append(body.Goals, encoded)
	}
	return prepeetapi.ListMyGoals200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ListMyGoals200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// CreateGoal sets a goal from a gap, a drill or a competency.
func (g *goals) CreateGoal(ctx context.Context, request prepeetapi.CreateGoalRequestObject) (prepeetapi.CreateGoalResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return g.authentication.rejectedSession(ctx), nil
	}
	principal, err := g.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return g.authentication.failed(ctx, err), nil
	}
	if request.Body == nil {
		return g.authentication.failed(ctx, ErrGoalRequestEmpty), nil
	}

	input := NewGoalInput{
		Origin:     string(request.Body.Origin),
		Subject:    string(request.Body.Subject),
		SubjectID:  request.Body.SubjectID,
		TargetBand: request.Body.TargetBand,
	}
	if request.Body.OriginReference != nil {
		input.OriginReference = *request.Body.OriginReference
	}
	progress, err := g.goals.CreateGoal(ctx, principal.UserID, input)
	if err != nil {
		return g.authentication.failed(ctx, err), nil
	}
	encoded, err := goalProgressBody(progress)
	if err != nil {
		return nil, err
	}
	return prepeetapi.CreateGoal201JSONResponse{
		Body:    encoded,
		Headers: prepeetapi.CreateGoal201ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// SetGoalStatus pauses, resumes or retires one goal.
func (g *goals) SetGoalStatus(ctx context.Context, request prepeetapi.SetGoalStatusRequestObject) (prepeetapi.SetGoalStatusResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return g.authentication.rejectedSession(ctx), nil
	}
	principal, err := g.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return g.authentication.failed(ctx, err), nil
	}
	if request.Body == nil {
		return g.authentication.failed(ctx, ErrGoalRequestEmpty), nil
	}
	if err := g.goals.SetGoalStatus(ctx, principal.UserID,
		request.GoalID.String(), string(request.Body.Status)); err != nil {
		return g.authentication.failed(ctx, err), nil
	}
	return prepeetapi.SetGoalStatus204Response{
		Headers: prepeetapi.SetGoalStatus204ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// goalProgressBody encodes one goal and its standing.
//
// The reason and the observed time are present exactly when there is
// something to say: a goal with a current reading has no reason, and one
// without has no timestamp. Empty strings for both would make a screen
// render "never observed" beside a date.
func goalProgressBody(progress GoalProgressView) (prepeetapi.GoalProgress, error) {
	id, err := uuid.Parse(progress.Goal.ID)
	if err != nil {
		return prepeetapi.GoalProgress{}, err
	}
	body := prepeetapi.GoalProgress{
		State:      prepeetapi.GoalProgressState(progress.State),
		Milestones: make([]goalMilestoneBody, 0, len(progress.Milestones)),
	}
	body.Goal.ID = id
	body.Goal.Origin = prepeetapi.GoalProgressGoalOrigin(progress.Goal.Origin)
	body.Goal.Subject = prepeetapi.GoalProgressGoalSubject(progress.Goal.Subject)
	body.Goal.SubjectID = progress.Goal.SubjectID
	body.Goal.TargetBand = progress.Goal.TargetBand
	body.Goal.RubricReference = progress.Goal.RubricReference
	body.Goal.Bands = progress.Goal.Bands
	body.Goal.Status = prepeetapi.GoalProgressGoalStatus(progress.Goal.Status)
	body.Goal.CreatedAt = progress.Goal.CreatedAt
	if progress.Goal.OriginReference != "" {
		reference := progress.Goal.OriginReference
		body.Goal.OriginReference = &reference
	}
	if progress.CurrentBand != "" {
		band := progress.CurrentBand
		body.CurrentBand = &band
	}
	if progress.Reason != "" {
		reason := progress.Reason
		body.Reason = &reason
	}
	if !progress.ObservedAt.IsZero() {
		observed := progress.ObservedAt
		body.ObservedAt = &observed
	}
	if progress.EvidenceStanding != "" {
		standing := progress.EvidenceStanding
		body.EvidenceStanding = &standing
	}
	for _, milestone := range progress.Milestones {
		body.Milestones = append(body.Milestones, goalMilestoneBody{
			Band: milestone.Band, RubricReference: milestone.RubricReference,
			RubricVersion: milestone.RubricVersion, ReachedAt: milestone.ReachedAt,
		})
	}
	return body, nil
}

// The failure type must speak these operations' responses.
var (
	_ prepeetapi.ListMyGoalsResponseObject          = failure{}
	_ prepeetapi.CreateGoalResponseObject           = failure{}
	_ prepeetapi.SetGoalStatusResponseObject        = failure{}
	_ prepeetapi.GetMyPracticeCadenceResponseObject = failure{}
)

func (f failure) VisitListMyGoalsResponse(w http.ResponseWriter) error   { return f.write(w) }
func (f failure) VisitCreateGoalResponse(w http.ResponseWriter) error    { return f.write(w) }
func (f failure) VisitSetGoalStatusResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitGetMyPracticeCadenceResponse(w http.ResponseWriter) error {
	return f.write(w)
}

// GetMyPracticeCadence answers how regularly the caller has practised.
//
// A candidate who has never practised gets an empty cadence rather than a
// not-found: having no history is a state, not an error, and the screen
// says something kind about it rather than something broken.
func (g *goals) GetMyPracticeCadence(ctx context.Context, _ prepeetapi.GetMyPracticeCadenceRequestObject) (prepeetapi.GetMyPracticeCadenceResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return g.authentication.rejectedSession(ctx), nil
	}
	principal, err := g.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return g.authentication.failed(ctx, err), nil
	}

	cadence, err := g.goals.Cadence(ctx, principal.UserID)
	if err != nil {
		return g.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.PracticeCadence{
		Run: cadence.Run, LongestRun: cadence.LongestRun,
		WeeksPractised: cadence.WeeksPractised,
		ActiveThisWeek: cadence.ActiveThisWeek, Resting: cadence.Resting,
		LastSevenDays: make([]openapi_types.Date, 0, len(cadence.LastSevenDays)),
		AsOf:          openapi_types.Date{Time: cadence.AsOf},
	}
	if !cadence.LastPractisedAt.IsZero() {
		last := cadence.LastPractisedAt
		body.LastPractisedAt = &last
	}
	for _, day := range cadence.LastSevenDays {
		body.LastSevenDays = append(body.LastSevenDays, openapi_types.Date{Time: day})
	}
	return prepeetapi.GetMyPracticeCadence200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetMyPracticeCadence200ResponseHeaders{CacheControl: NoStore},
	}, nil
}
