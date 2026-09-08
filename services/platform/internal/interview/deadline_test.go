package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-09: the clock is Go's, and the closing reserve is protected.
//
// A prompt cannot enforce a deadline. Telling a model it has twenty-five
// minutes produces a model that believes it has twenty-five minutes, which is
// a different thing from an interview that ends on time, and the difference
// shows up as a candidate cut off mid-answer.
//
// Three properties: reconnection never spends the candidate's time, no
// proposal may consume the reserve held for wrapping up, and crossing a
// threshold is something the controller acts on rather than a hint in a
// prompt.

func standing(t *testing.T, activeMS int64) interview.TimeStanding {
	t.Helper()
	plan := unobligatedPlan(t)
	state := interview.RuntimeState{ActiveTimeMS: activeMS}
	return interview.StandingOf(plan, state, interview.TimingPolicy{
		Version: 1, ReconnectGraceSeconds: 120, MaxOverrunSeconds: 300,
	})
}

func TestTheStandingSaysHowMuchOfTheInterviewIsLeft(t *testing.T) {
	// 25 minutes with a 120 second reserve: 1380 seconds of asking.
	early := standing(t, 60_000)

	if early.Threshold != interview.ThresholdRunning {
		t.Fatalf("threshold = %s, want running one minute in", early.Threshold)
	}
	if early.RemainingMS != 1_320_000 {
		t.Fatalf("remaining = %dms, want the budget less the minute spent", early.RemainingMS)
	}
	if !early.CanAsk {
		t.Fatal("an interview one minute in cannot ask a question")
	}
}

func TestTheClosingReserveIsProtectedRatherThanAdvisory(t *testing.T) {
	// 23 minutes in. The reserve begins here, and the whole point is that
	// the interview still has two minutes of clock and no more questions:
	// running out of time mid-answer is a worse experience than ending a
	// question early, so the reserve is spent on wrapping up and nothing
	// else.
	inReserve := standing(t, 1_380_000)

	if inReserve.Threshold != interview.ThresholdCloseReserve {
		t.Fatalf("threshold = %s, want the reserve", inReserve.Threshold)
	}
	if inReserve.CanAsk {
		t.Fatal("a question was allowed out of the closing reserve")
	}
	if !inReserve.MustWrapUp {
		t.Fatal("the reserve did not ask the controller to wrap up")
	}
	// Time remains: the reserve is held, not gone.
	if inReserve.RemainingMS != 0 || inReserve.RemainingWithReserveMS <= 0 {
		t.Fatalf("standing = %+v", inReserve)
	}
}

func TestOverrunAndTheHardDeadlineAreDistinct(t *testing.T) {
	// Overrun is the interview running late, which happens and is fine.
	// The hard deadline is where it stops being the controller's choice.
	over := standing(t, 1_500_000+1)
	if over.Threshold != interview.ThresholdOverrun {
		t.Fatalf("threshold = %s just past target", over.Threshold)
	}
	if over.PastHardDeadline {
		t.Fatal("a minute of overrun is already the hard deadline")
	}

	// Target plus the policy's 300 second overrun ceiling.
	hard := standing(t, 1_500_000+300_000+1)
	if hard.Threshold != interview.ThresholdHardDeadline {
		t.Fatalf("threshold = %s past the ceiling", hard.Threshold)
	}
	if !hard.PastHardDeadline || hard.CanAsk {
		t.Fatalf("standing = %+v", hard)
	}
}

func TestThePolicysCeilingBeatsThePlansWhenItIsStricter(t *testing.T) {
	// The plan proposes a ceiling and the session's stamped policy sets one.
	// The stricter binds, because the policy is the platform's floor and a
	// plan that could raise it would make the policy advisory.
	plan := unobligatedPlan(t) // max_overrun_seconds 300
	state := interview.RuntimeState{ActiveTimeMS: 1_500_000 + 100_000}

	lenient := interview.StandingOf(plan, state, interview.TimingPolicy{MaxOverrunSeconds: 300})
	if lenient.PastHardDeadline {
		t.Fatal("100 seconds of overrun passed a 300 second ceiling")
	}
	strict := interview.StandingOf(plan, state, interview.TimingPolicy{MaxOverrunSeconds: 60})
	if !strict.PastHardDeadline {
		t.Fatal("the plan's looser ceiling overrode the session's stricter policy")
	}
}

func TestAProposalIsRefusedWhenSpeakingItWouldEatTheReserve(t *testing.T) {
	// The refusal that makes the reserve real. A model reasoning about time
	// will get this wrong eventually, and the interview it gets it wrong in
	// has a person in it.
	state := decidingState(t)
	state.ActiveTimeMS = 1_380_000
	state.StateDigest = state.Digest()

	check := validation(t, state)
	check.Timing = interview.TimingPolicy{Version: 1, MaxOverrunSeconds: 300}

	outcome := check.Validate(aProposal(t, state))
	if outcome.ReasonCode != interview.RefusalCloseReserve {
		t.Fatalf("code = %q, want the reserve refusal (%s)", outcome.ReasonCode, outcome.Detail)
	}
	if outcome.Result != interview.ProposalTerminal {
		t.Fatalf("result = %s; recomputing does not create time", outcome.Result)
	}
}

func TestWrappingUpAndEndingStayAvailableInsideTheReserve(t *testing.T) {
	// The reserve exists so the interview can be closed properly, so the
	// actions that close it must be the ones it does not refuse. A reserve
	// that blocked wrapping up would be a deadlock with a person in it.
	state := decidingState(t)
	state.ActiveTimeMS = 1_380_000
	state.StateDigest = state.Digest()

	check := validation(t, state)
	check.Timing = interview.TimingPolicy{Version: 1, MaxOverrunSeconds: 300}

	// Wrapping up and ending. A disclosure closes the interview too, and its
	// admission inside the reserve and past the ceiling is asserted in
	// obligations_test against a plan that actually owes one; proposing one
	// here, against a plan that owes nothing, is refused for naming nothing.
	for _, action := range []interview.ActionKind{
		interview.ActionWrapUp, interview.ActionEndSession,
	} {
		proposal := aProposal(t, state)
		proposal.Action = action
		proposal.StageID = state.Stage.ID
		proposal.CoverageTargets = nil
		proposal.SourceSegmentIDs = nil
		if action == interview.ActionEndSession {
			proposal.Content = ""
		}

		outcome := check.Validate(proposal)
		if outcome.Result != interview.ProposalAccepted && outcome.Result != interview.ProposalNormalized {
			t.Fatalf("%s was refused inside the reserve: %s (%s)",
				action, outcome.ReasonCode, outcome.Detail)
		}
	}
}

func TestPastTheHardDeadlineOnlyEndingIsLeft(t *testing.T) {
	state := decidingState(t)
	state.ActiveTimeMS = 1_500_000 + 300_000 + 1
	state.StateDigest = state.Digest()

	check := validation(t, state)
	check.Timing = interview.TimingPolicy{Version: 1, MaxOverrunSeconds: 300}

	// A hard-deadline action overrides a conflicting model proposal: past
	// here the controller is ending the interview whatever the model wants,
	// so a wrap-up is refused along with everything else.
	for _, action := range []interview.ActionKind{
		interview.ActionAskQuestion, interview.ActionFollowUp, interview.ActionWrapUp,
	} {
		proposal := aProposal(t, state)
		proposal.Action = action
		proposal.StageID = state.Stage.ID
		if action == interview.ActionAskQuestion {
			proposal.SourceSegmentIDs = nil
		}
		if got := check.Validate(proposal); got.ReasonCode != interview.RefusalPastHardDeadline {
			t.Fatalf("%s past the deadline: %q (%s)", action, got.ReasonCode, got.Detail)
		}
	}

	ending := aProposal(t, state)
	ending.Action = interview.ActionEndSession
	ending.Content = ""
	ending.CoverageTargets = nil
	ending.SourceSegmentIDs = nil
	if got := check.Validate(ending); got.Result != interview.ProposalAccepted {
		t.Fatalf("the interview could not be ended past its own deadline: %s (%s)",
			got.ReasonCode, got.Detail)
	}
}

func TestAThresholdCrossingIsAFactWithAName(t *testing.T) {
	// The controller acts on a crossing, so a crossing has to be something
	// it can observe rather than something it infers from a number it keeps
	// re-reading. Naming them also means monitoring can count them.
	plan := unobligatedPlan(t)
	policy := interview.TimingPolicy{Version: 1, MaxOverrunSeconds: 300}

	var seen []interview.Threshold
	for _, activeMS := range []int64{0, 60_000, 1_380_000, 1_500_001, 1_800_001} {
		state := interview.RuntimeState{ActiveTimeMS: activeMS}
		seen = append(seen, interview.StandingOf(plan, state, policy).Threshold)
	}

	want := []interview.Threshold{
		interview.ThresholdRunning, interview.ThresholdRunning,
		interview.ThresholdCloseReserve, interview.ThresholdOverrun,
		interview.ThresholdHardDeadline,
	}
	for index, threshold := range want {
		if seen[index] != threshold {
			t.Fatalf("thresholds = %v, want %v", seen, want)
		}
	}

	// Monotonic: an interview never un-crosses a threshold, because active
	// time never goes backwards. If it could, a session would leave the
	// reserve and start asking questions again.
	for index := 1; index < len(seen); index++ {
		if interview.ThresholdRank(seen[index]) < interview.ThresholdRank(seen[index-1]) {
			t.Fatalf("the standing went backwards: %v", seen)
		}
	}
}
