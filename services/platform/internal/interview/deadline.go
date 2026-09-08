package interview

import "fmt"

// The interview's clock, enforced outside the model (ICT-09).
//
// A prompt cannot enforce a deadline. Telling a model it has twenty-five
// minutes produces a model that believes it has twenty-five minutes, which is
// not the same thing as an interview that ends on time; the difference arrives
// as a candidate cut off mid-answer, or an interview that runs an hour because
// the conversation was going well.
//
// So the clock is arithmetic over facts Go already holds: the fold's active
// time, which excludes every second the candidate spent disconnected, against
// the pinned plan's budget and the timing policy the session stamped at start.
// The model is told the standing and never computes it.

// Threshold names where the interview stands against its own clock.
//
// They are named rather than left as a comparison at each call site because
// the controller acts on a crossing, monitoring counts them, and a candidate
// may eventually be told which one ended their interview. A bare number
// supports none of that.
type Threshold string

const (
	// ThresholdRunning has time for questions.
	ThresholdRunning Threshold = "running"
	// ThresholdCloseReserve has spent its asking time and holds what is left
	// for wrapping up.
	ThresholdCloseReserve Threshold = "close_reserve"
	// ThresholdOverrun is past target and still closing. Ordinary, and worth
	// counting.
	ThresholdOverrun Threshold = "overrun"
	// ThresholdHardDeadline is where ending stops being anyone's choice.
	ThresholdHardDeadline Threshold = "hard_deadline"
)

// ThresholdRank orders the thresholds, so a caller can assert that an
// interview never moves backwards through them.
//
// Active time only increases, so a session that left the reserve and started
// asking questions again would mean the clock had gone backwards, which is a
// bug worth being able to state as a comparison.
func ThresholdRank(threshold Threshold) int {
	switch threshold {
	case ThresholdRunning:
		return 0
	case ThresholdCloseReserve:
		return 1
	case ThresholdOverrun:
		return 2
	case ThresholdHardDeadline:
		return 3
	default:
		return -1
	}
}

// TimeStanding is where an interview stands against its clock: everything the
// controller needs to decide, and everything the model is told.
type TimeStanding struct {
	Threshold Threshold `json:"threshold"`
	// ActiveMS is time the candidate actually spent in the interview.
	// Reconnection is excluded upstream by the fold, because reconnecting is
	// the platform's problem and never the candidate's.
	ActiveMS int64 `json:"active_ms"`
	// RemainingMS is asking time: the target less the closing reserve, less
	// what has been spent. Zero inside the reserve, and never negative.
	RemainingMS int64 `json:"remaining_ms"`
	// RemainingWithReserveMS includes the reserve, so a caller can say how
	// long the interview has left in total without re-deriving it.
	RemainingWithReserveMS int64 `json:"remaining_with_reserve_ms"`

	// CanAsk is whether another question may be asked at all.
	CanAsk bool `json:"can_ask"`
	// MustWrapUp is whether the controller owes a closing.
	MustWrapUp bool `json:"must_wrap_up"`
	// PastHardDeadline is where the controller ends the interview whatever
	// the model proposes.
	PastHardDeadline bool `json:"past_hard_deadline"`
}

// StandingOf computes where an interview stands.
//
// The overrun ceiling is the stricter of the plan's and the session's stamped
// policy. A plan that could raise the policy's ceiling would make the policy
// advisory, and the policy is the platform's floor: it is what a candidate was
// told at start and what accommodation adjusts.
func StandingOf(plan Plan, state RuntimeState, policy TimingPolicy) TimeStanding {
	targetMS := int64(plan.Time.TargetMinutes) * 60_000
	reserveMS := int64(plan.Time.CloseReserveSeconds) * 1000
	askingMS := targetMS - reserveMS

	ceilingMS := int64(plan.Time.MaxOverrunSeconds) * 1000
	if stamped := int64(policy.MaxOverrunSeconds) * 1000; policy.MaxOverrunSeconds > 0 && stamped < ceilingMS {
		ceilingMS = stamped
	}

	standing := TimeStanding{
		ActiveMS:               state.ActiveTimeMS,
		RemainingMS:            max64(askingMS-state.ActiveTimeMS, 0),
		RemainingWithReserveMS: max64(targetMS-state.ActiveTimeMS, 0),
	}

	switch {
	case state.ActiveTimeMS > targetMS+ceilingMS:
		standing.Threshold = ThresholdHardDeadline
		standing.PastHardDeadline = true
		standing.MustWrapUp = true
	case state.ActiveTimeMS > targetMS:
		standing.Threshold = ThresholdOverrun
		standing.MustWrapUp = true
	case state.ActiveTimeMS >= askingMS:
		standing.Threshold = ThresholdCloseReserve
		standing.MustWrapUp = true
	default:
		standing.Threshold = ThresholdRunning
		standing.CanAsk = true
	}
	return standing
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// Timing refusals. Separate codes because they mean different things to the
// controller: one says stop asking, the other says stop.
const (
	RefusalCloseReserve     = "CLOSE_RESERVE"
	RefusalPastHardDeadline = "PAST_HARD_DEADLINE"
)

// closesTheInterview says whether an action is one of the ones the closing
// reserve exists to make room for.
//
// A reserve that blocked wrapping up would be a deadlock with a person in it,
// so the actions that close an interview are exactly the ones it does not
// refuse.
func closesTheInterview(action ActionKind) bool {
	switch action {
	case ActionWrapUp, ActionEndSession, ActionGiveObligedDisclosure, ActionAcknowledgeRecovery:
		return true
	default:
		return false
	}
}

// checkTiming refuses a proposal the clock has no room for.
//
// Terminal rather than recomputable: recomputing does not create time, and a
// caller that retried on this would spin while the candidate waited.
func (v Validation) checkTiming(proposal ActionProposal) (ProposalOutcome, bool) {
	standing := StandingOf(v.Inputs.Plan, v.State, v.Timing)

	// Past the hard deadline the controller is ending the interview whatever
	// the model proposes, so even a wrap-up is refused: the end is already
	// in flight and a second closing would talk over it.
	// A disclosure is part of ending, and the one thing besides ending
	// admitted past the ceiling: the interview may not end while the
	// closing stage's obligations are owed, so refusing the disclosure here
	// would leave nothing admissible at all.
	if standing.PastHardDeadline && proposal.Action != ActionEndSession &&
		proposal.Action != ActionGiveObligedDisclosure {
		return terminal(RefusalPastHardDeadline, fmt.Sprintf(
			"the interview is %ds past its ceiling; only ending is left",
			(standing.ActiveMS-int64(v.Inputs.Plan.Time.TargetMinutes)*60_000)/1000)), true
	}
	if !standing.CanAsk && !closesTheInterview(proposal.Action) {
		return terminal(RefusalCloseReserve, fmt.Sprintf(
			"the interview is in its closing reserve with %ds left; that time is held for wrapping up, not for %s",
			standing.RemainingWithReserveMS/1000, proposal.Action)), true
	}
	return ProposalOutcome{}, false
}
