package interview

import (
	"testing"
)

// The projection's list and the validator's refusals, held to each other.
//
// allowedActions says it "agrees with the validator by construction rather
// than by comment", which is the right idea and was not true: inside the
// closing reserve it offered waiting and inviting the candidate's questions,
// and checkTiming refused both terminally because neither is an action the
// reserve exists to make room for. In PhaseListening that left exactly one
// non-ending action on the list and it was guaranteed to fail.
//
// An offered action that cannot be proposed is worse than an absent one. The
// model picks it, the proposal is refused, nothing is spoken, and a candidate
// sits through a turn in silence during the part of the interview that has the
// least time to spare.
//
// This is a property rather than a case list because the interesting failures
// are combinations nobody thought to write down: a phase, a threshold and a
// question budget that individually look fine.

// timeStandings enumerates the standings the clock can actually produce.
//
// Built by hand from StandingOf's own branches rather than by calling it, so a
// branch that stops being reachable there shows up as a case here that no
// longer matches anything rather than as coverage that quietly disappeared.
func timeStandings() map[string]TimeStanding {
	return map[string]TimeStanding{
		"running":       {Threshold: ThresholdRunning, CanAsk: true},
		"close reserve": {Threshold: ThresholdCloseReserve, MustWrapUp: true},
		"overrun":       {Threshold: ThresholdOverrun, MustWrapUp: true},
		"past the ceiling": {
			Threshold: ThresholdHardDeadline, MustWrapUp: true, PastHardDeadline: true,
		},
	}
}

func everyPhase() []Phase {
	return []Phase{
		PhaseAwaitingOpening, PhaseListening, PhaseAssembling,
		PhaseDeciding, PhasePaused, PhaseEnding,
	}
}

func TestEveryOfferedActionSurvivesTheValidatorsClock(t *testing.T) {
	for name, standing := range timeStandings() {
		for _, phase := range everyPhase() {
			for _, questionsLeft := range []int{0, 3} {
				for _, action := range allowedActions(phase, standing, questionsLeft) {
					// The validator's own timing rule, applied to the action
					// the projection just offered.
					refusedByReserve := !standing.CanAsk && !closesTheInterview(action)
					// A disclosure is admitted past the ceiling, because ending
					// is refused while one is owed and refusing both would leave
					// nothing admissible.
					refusedByDeadline := standing.PastHardDeadline &&
						action != ActionEndSession && action != ActionGiveObligedDisclosure

					if refusedByReserve || refusedByDeadline {
						t.Fatalf(
							"%s in %s with %d questions left offers %s, "+
								"which checkTiming refuses terminally",
							name, phase, questionsLeft, action)
					}
				}
			}
		}
	}
}

func TestALivePhaseAlwaysOffersSomething(t *testing.T) {
	// The other direction, and the reason the fix above is not just "offer
	// less". An empty list is a model with nothing it may propose and a
	// candidate waiting for a question that cannot be asked; ending has to
	// remain reachable from every phase somebody can be sitting in.
	for name, standing := range timeStandings() {
		for _, phase := range everyPhase() {
			if phase == PhasePaused || phase == PhaseEnding {
				continue
			}
			offered := allowedActions(phase, standing, 3)
			if len(offered) == 0 {
				t.Fatalf("%s in %s offers nothing at all", name, phase)
			}
			ending := false
			for _, action := range offered {
				if action == ActionEndSession {
					ending = true
				}
			}
			if !ending {
				t.Fatalf("%s in %s cannot be ended: %v", name, phase, offered)
			}
		}
	}
}

func TestNoActionIsOfferedTwice(t *testing.T) {
	// Ending is admissible from the phase table and appended again for every
	// live phase, so a phase that admits it explicitly would list it twice.
	// A duplicate in a list a model reads is a thumb on the scale nobody put
	// there on purpose.
	for name, standing := range timeStandings() {
		for _, phase := range everyPhase() {
			seen := map[ActionKind]bool{}
			for _, action := range allowedActions(phase, standing, 3) {
				if seen[action] {
					t.Fatalf("%s in %s offers %s twice", name, phase, action)
				}
				seen[action] = true
			}
		}
	}
}

func TestTheReserveStillLetsTheInterviewBeClosed(t *testing.T) {
	// The deadlock this whole area exists to avoid. A reserve that refused
	// wrapping up would hold time for a closing that could never happen.
	reserve := TimeStanding{Threshold: ThresholdCloseReserve, MustWrapUp: true}

	offered := allowedActions(PhaseDeciding, reserve, 3)

	closing := map[ActionKind]bool{}
	for _, action := range offered {
		closing[action] = true
	}
	if !closing[ActionWrapUp] && !closing[ActionEndSession] {
		t.Fatalf("the closing reserve offers no way to close: %v", offered)
	}
	// And nothing that asks a new question, which is what the time is held
	// back from.
	for _, action := range offered {
		if action.asksAQuestion() {
			t.Fatalf("the closing reserve offers %s, which spends the time it holds", action)
		}
	}
}
