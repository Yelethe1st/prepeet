package interview

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// The hard deadline, enforced by something that is not the model.
//
// Criterion 12 says time is enforced outside the model, and the refusals
// alone did not do that. Past the ceiling the validator refused every action
// but ending, and then waited for the model to propose the ending; a model
// that had stopped proposing, or an agent that had died, left the session
// running indefinitely with the clock still counting against the candidate.
// A refusal is a way of saying no. This is the way of saying stop.
//
// The same shape as the grace timer, for the same reasons: durable where a
// process timer is not, identified by the session so a redelivered start
// joins the running timer, and re-checked before acting because the world
// moves while it sleeps. It differs in one respect. Grace is measured on the
// wall clock from the moment of the drop; the deadline is measured on the
// candidate's active time, which excludes reconnection, so the timer sleeps
// until the earliest the ceiling could be reached and then looks again. A
// paused interview pushes the deadline out, and a timer that fired on wall
// time would end a candidate's interview during the platform's own outage.

// DeadlineInput names the session one timer watches: identifiers only.
type DeadlineInput struct {
	SessionID   string
	Mode        string
	CandidateID string
	TenantID    string
	// ActorID is whose authority the ending acts under, recorded with Type
	// "service" because the automation acts for the candidate, not as them.
	ActorID string
}

// DeadlineCheck is what the timer learns before sleeping.
type DeadlineCheck struct {
	// Running reports whether there is an interview to time. A session that
	// completed, expired, or never started has none.
	Running bool
	// RemainingSeconds is the least active time that could still elapse
	// before the ceiling; zero when the ceiling is reached. Wall time may be
	// longer, never shorter, so sleeping this long can never overshoot.
	RemainingSeconds int
}

// PlanSource resolves the plan a session is pinned to.
//
// Consumer-defined, because the plan lives in the content registry and this
// package does not import that one (ADR-0005). The composition root supplies
// it from the same registry read the API uses, so the deadline binds to the
// plan the interview actually runs under rather than to a copy of its
// numbers taken at start.
type PlanSource interface {
	PlanFor(ctx context.Context, session Session) (Plan, error)
}

// DeadlineActivities is the timer's side of the world, one per worker.
type DeadlineActivities struct {
	store     *Store
	events    *Events
	completer *Completer
	plans     PlanSource
}

// NewDeadlineActivities wires the store, the fold's inputs and the completion
// path for a worker.
func NewDeadlineActivities(store *Store, events *Events, completer *Completer, plans PlanSource) *DeadlineActivities {
	return &DeadlineActivities{store: store, events: events, completer: completer, plans: plans}
}

// standing answers where the session stands against its clock, from the same
// fold and the same arithmetic the validator uses. Two computations of the
// deadline would be two deadlines.
func (a *DeadlineActivities) standing(ctx context.Context, session Session) (TimeStanding, int64, error) {
	plan, err := a.plans.PlanFor(ctx, session)
	if err != nil {
		return TimeStanding{}, 0, fmt.Errorf("interview: resolving the plan for the deadline: %w", err)
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		return TimeStanding{}, 0, err
	}
	state, err := Fold(RuntimeInputs{SessionID: session.ID, BundleDigest: session.BundleDigest, Plan: plan}, events)
	if err != nil {
		return TimeStanding{}, 0, err
	}
	timing, err := a.store.TimingPolicyByVersion(ctx, session.TimingPolicyVersion)
	if err != nil {
		// The plan's own ceiling then, which is stricter than nothing and is
		// what the validator falls back to as well.
		timing = TimingPolicy{}
	}
	return StandingOf(plan, state, timing), ceilingMS(plan, timing), nil
}

// ceilingMS is the active time at which the interview must end: the target
// plus whichever overrun ceiling is stricter, exactly as StandingOf reads it.
func ceilingMS(plan Plan, policy TimingPolicy) int64 {
	targetMS := int64(plan.Time.TargetMinutes) * 60_000
	ceiling := int64(plan.Time.MaxOverrunSeconds) * 1000
	if stamped := int64(policy.MaxOverrunSeconds) * 1000; policy.MaxOverrunSeconds > 0 && stamped < ceiling {
		ceiling = stamped
	}
	return targetMS + ceiling
}

// RemainingUntilDeadline answers whether the session is still running and the
// least time before its ceiling.
func (a *DeadlineActivities) RemainingUntilDeadline(ctx context.Context, input DeadlineInput) (DeadlineCheck, error) {
	session, err := a.store.Get(ctx, input.SessionID, input.Mode, input.CandidateID, input.TenantID)
	if err != nil {
		return DeadlineCheck{}, err
	}
	if session.State != StateInProgress && session.State != StateReconnecting {
		return DeadlineCheck{}, nil
	}
	standing, ceiling, err := a.standing(ctx, session)
	if err != nil {
		return DeadlineCheck{}, err
	}
	remaining := (ceiling - standing.ActiveMS) / 1000
	if standing.PastHardDeadline || remaining <= 0 {
		return DeadlineCheck{Running: true}, nil
	}
	return DeadlineCheck{Running: true, RemainingSeconds: int(remaining)}, nil
}

// EnforceDeadline ends the interview if it is past its ceiling, and answers
// whether it did.
//
// Re-checked here rather than trusted from the sleep, because active time is
// not wall time: a candidate who was disconnected while the timer slept has
// not spent that time, and ending their interview for it would be ending it
// for the platform's failure. A false answer means sleep again.
func (a *DeadlineActivities) EnforceDeadline(ctx context.Context, input DeadlineInput) (bool, error) {
	session, err := a.store.Get(ctx, input.SessionID, input.Mode, input.CandidateID, input.TenantID)
	if err != nil {
		return false, err
	}
	if session.State != StateInProgress && session.State != StateReconnecting {
		return true, nil
	}
	standing, _, err := a.standing(ctx, session)
	if err != nil {
		return false, err
	}
	if !standing.PastHardDeadline {
		return false, nil
	}

	// The one sealing path every ending converges on (ICT-10), with the
	// origin that names what happened. The seal is at whatever is accepted
	// now, so the candidate's last words are under it rather than after it.
	_, err = a.completer.Seal(ctx, SealRequest{
		SessionID: input.SessionID, Mode: input.Mode,
		CandidateID: input.CandidateID, TenantID: input.TenantID,
		Origin: SealByDeadline,
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

// DeadlineWorkflow ends an interview that reaches its ceiling.
//
// Sleeps for the least time the ceiling could take to arrive, then looks
// again, because the candidate's active clock runs no faster than the wall
// clock and sometimes slower. Each pass is bounded below by a second so a
// ceiling reached to the millisecond cannot spin.
func DeadlineWorkflow(ctx workflow.Context, input DeadlineInput) error {
	options := workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    2 * time.Second,
			BackoffCoefficient: 2,
			MaximumInterval:    30 * time.Second,
			MaximumAttempts:    5,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, options)

	var activities *DeadlineActivities
	for {
		var check DeadlineCheck
		if err := workflow.ExecuteActivity(ctx, activities.RemainingUntilDeadline, input).Get(ctx, &check); err != nil {
			return err
		}
		if !check.Running {
			return nil
		}
		if check.RemainingSeconds > 0 {
			if err := workflow.Sleep(ctx, time.Duration(check.RemainingSeconds)*time.Second); err != nil {
				return err
			}
			continue
		}
		var ended bool
		if err := workflow.ExecuteActivity(ctx, activities.EnforceDeadline, input).Get(ctx, &ended); err != nil {
			return err
		}
		if ended {
			return nil
		}
		if err := workflow.Sleep(ctx, time.Second); err != nil {
			return err
		}
	}
}
