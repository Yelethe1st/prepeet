package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The rollout, and the one property worth most of this file: in shadow,
// nothing the controller produces may reach a candidate.
//
// The others are about not acquiring behaviour by accident. A deployment that
// configured nothing runs the loop it already ran; a stage widened for practice
// does not reach screening; a tenant not named is not included; and a
// misconfiguration falls back to the thing that works rather than to the thing
// somebody was in the middle of enabling.

func practiceSession() interview.SessionFacts {
	return interview.SessionFacts{Mode: "practice", TenantID: ""}
}

func screeningSession() interview.SessionFacts {
	return interview.SessionFacts{
		Mode: "screening", TenantID: "tenant-a", CampaignID: "camp-1",
	}
}

func everyScreeningGate() interview.ScreeningGates {
	return interview.ScreeningGates{
		PlanApproved: true, RouteApprovedForScreening: true,
		JurisdictionDetermined: true, FairnessMeasurementApproved: true,
		EquivalenceReporting: true,
	}
}

func TestADeploymentThatConfiguredNothingRunsTheLoopItAlreadyRan(t *testing.T) {
	// The default has to be the state that already works. A default that
	// enabled anything would mean a deployment acquires the controller by
	// upgrading, and the first person to find out would be a candidate.
	decision := interview.DecideRollout(interview.DefaultRolloutPolicy(), practiceSession())

	if decision.Role != interview.ControllerOff {
		t.Fatalf("role = %q", decision.Role)
	}
	if decision.MaySpeak() {
		t.Fatal("an unconfigured deployment lets the controller speak")
	}
}

func TestShadowComputesAndHasNoPathToSpeech(t *testing.T) {
	// The property the shadow stage exists for. Anything that can turn a
	// proposal into sound asks MaySpeak, so this is the whole guarantee in one
	// assertion rather than a convention every caller has to remember.
	policy := interview.RolloutPolicy{Stage: interview.RolloutShadow}

	for _, session := range []interview.SessionFacts{practiceSession(), screeningSession()} {
		decision := interview.DecideRollout(policy, session)
		if decision.Role != interview.ControllerObserving {
			t.Fatalf("%s role = %q", session.Mode, decision.Role)
		}
		if decision.MaySpeak() {
			t.Fatalf("shadow let a %s session speak", session.Mode)
		}
	}
}

func TestAPracticeRolloutDoesNotReachScreening(t *testing.T) {
	// The widening failure. Switching the controller on for practice must not
	// switch it on for the mode where a bad question costs somebody a job.
	policy := interview.RolloutPolicy{
		Stage: interview.RolloutPractice, Screening: everyScreeningGate(),
	}

	practice := interview.DecideRollout(policy, practiceSession())
	if !practice.MaySpeak() {
		t.Fatalf("practice was not enabled: %+v", practice)
	}

	screening := interview.DecideRollout(policy, screeningSession())
	if screening.MaySpeak() {
		t.Fatal("a practice rollout reached screening")
	}
	// Observing rather than off: a screening session under a practice rollout
	// is exactly the interview worth shadowing, and it costs the candidate
	// nothing because nothing produced can be spoken.
	if screening.Role != interview.ControllerObserving {
		t.Fatalf("screening role = %q", screening.Role)
	}
}

func TestScreeningNeedsEveryGateAndTheRefusalNamesTheMissingOnes(t *testing.T) {
	// Five separate conditions rather than one boolean, so a refusal can say
	// which is missing. "Screening is not enabled" as the answer to five
	// different questions leaves somebody guessing which.
	for _, missing := range []struct {
		name   string
		breaks func(*interview.ScreeningGates)
		says   string
	}{
		{"no approved plan", func(g *interview.ScreeningGates) { g.PlanApproved = false }, "plan"},
		{"route not approved for screening", func(g *interview.ScreeningGates) {
			g.RouteApprovedForScreening = false
		}, "capability profile"},
		{"no jurisdiction determination", func(g *interview.ScreeningGates) {
			g.JurisdictionDetermined = false
		}, "jurisdiction"},
		{"fairness measurement unapproved", func(g *interview.ScreeningGates) {
			g.FairnessMeasurementApproved = false
		}, "fairness"},
		{"no equivalence reporting", func(g *interview.ScreeningGates) {
			g.EquivalenceReporting = false
		}, "equivalence"},
	} {
		t.Run(missing.name, func(t *testing.T) {
			gates := everyScreeningGate()
			missing.breaks(&gates)
			policy := interview.RolloutPolicy{
				Stage: interview.RolloutScreeningPilot, Screening: gates,
			}

			decision := interview.DecideRollout(policy, screeningSession())
			if decision.MaySpeak() {
				t.Fatal("screening ran with a gate unmet")
			}
			if !strings.Contains(decision.Reason, missing.says) {
				t.Fatalf("the refusal does not name what is missing: %q", decision.Reason)
			}
		})
	}
}

func TestFairnessGovernanceAloneBlocksScreening(t *testing.T) {
	// Called out on its own because it is the gate most likely to be argued
	// away: everything else works, the interviews look good, and the only
	// thing missing is a decision nobody has made about how fairness would be
	// measured. Running hiring decisions through a controller on that basis is
	// the decision this gate exists to stop being made by default.
	gates := everyScreeningGate()
	gates.FairnessMeasurementApproved = false
	policy := interview.RolloutPolicy{
		Stage: interview.RolloutGeneral, Screening: gates,
	}

	decision := interview.DecideRollout(policy, screeningSession())

	if decision.MaySpeak() {
		t.Fatal("screening ran at general rollout with fairness measurement unapproved")
	}
	if decision.Role != interview.ControllerObserving {
		t.Fatalf("role = %q", decision.Role)
	}
}

func TestScreeningRunsOnlyWhenEveryGateIsSatisfied(t *testing.T) {
	policy := interview.RolloutPolicy{
		Stage: interview.RolloutScreeningPilot, Screening: everyScreeningGate(),
	}

	decision := interview.DecideRollout(policy, screeningSession())

	if !decision.MaySpeak() {
		t.Fatalf("a fully gated screening pilot did not run: %+v", decision)
	}
}

func TestATenantNotInTheRolloutIsNotIncludedByWideningTheStage(t *testing.T) {
	// Scope is checked before stage on purpose. A generic flag that happened
	// to enable every tenant is how a controller nobody approved ends up
	// running somebody's hiring.
	policy := interview.RolloutPolicy{
		Stage: interview.RolloutGeneral, Tenants: []string{"tenant-b"},
		Screening: everyScreeningGate(),
	}

	decision := interview.DecideRollout(policy, screeningSession())

	if decision.Role != interview.ControllerOff {
		t.Fatalf("role = %q for a tenant outside the rollout", decision.Role)
	}
	if !strings.Contains(decision.Reason, "tenant") {
		t.Fatalf("reason = %q", decision.Reason)
	}
}

func TestACampaignNotInTheRolloutIsNotIncluded(t *testing.T) {
	policy := interview.RolloutPolicy{
		Stage: interview.RolloutGeneral, Campaigns: []string{"camp-other"},
		Screening: everyScreeningGate(),
	}

	decision := interview.DecideRollout(policy, screeningSession())

	if decision.MaySpeak() {
		t.Fatal("a campaign outside the rollout ran the controller")
	}
}

func TestAMisconfiguredStageFallsBackToTheLoopThatWorks(t *testing.T) {
	// Not to the stage somebody was in the middle of enabling. A typo in a
	// deployment variable must cost an unimproved interview rather than an
	// unapproved one.
	policy := interview.RolloutPolicy{Stage: "structured-everything"}

	decision := interview.DecideRollout(policy, screeningSession())

	if decision.Role != interview.ControllerOff {
		t.Fatalf("role = %q", decision.Role)
	}
	if decision.Stage != interview.RolloutCurrentOnly {
		t.Fatalf("stage = %q", decision.Stage)
	}
}

func TestAnUnknownModeNeverDrives(t *testing.T) {
	// A mode this file has not heard of is one whose consequences nobody has
	// reasoned about, which is not a mode to switch a controller on for.
	policy := interview.RolloutPolicy{
		Stage: interview.RolloutGeneral, Screening: everyScreeningGate(),
	}

	decision := interview.DecideRollout(policy, interview.SessionFacts{Mode: "retake"})

	if decision.MaySpeak() {
		t.Fatal("an unrecognised mode drove the controller")
	}
}

func TestEveryStageIsOrderedAndNamed(t *testing.T) {
	// The vocabulary the deployment configuration is validated against. A
	// stage added without a place in the order would compare as zero, which is
	// current-only, which is safe but silent: it would look configured and do
	// nothing.
	stages := interview.RolloutStages()
	want := []interview.RolloutStage{
		interview.RolloutCurrentOnly,
		interview.RolloutShadow,
		interview.RolloutPractice,
		interview.RolloutScreeningPilot,
		interview.RolloutGeneral,
	}
	if len(stages) != len(want) {
		t.Fatalf("stages = %v", stages)
	}
	for index := range want {
		if stages[index] != want[index] {
			t.Fatalf("stages = %v, want %v", stages, want)
		}
	}
}

func TestEveryDecisionCarriesItsRulesVersionAndAReason(t *testing.T) {
	// Two sessions run under different rollout behaviour are not comparable,
	// and an operator asking why one behaved as it did needs the reason rather
	// than the role alone.
	for _, policy := range []interview.RolloutPolicy{
		interview.DefaultRolloutPolicy(),
		{Stage: interview.RolloutShadow},
		{Stage: interview.RolloutPractice},
		{Stage: interview.RolloutScreeningPilot, Screening: everyScreeningGate()},
	} {
		for _, session := range []interview.SessionFacts{practiceSession(), screeningSession()} {
			decision := interview.DecideRollout(policy, session)
			if decision.Version != interview.RolloutStageVersion {
				t.Errorf("version = %q", decision.Version)
			}
			if decision.Reason == "" {
				t.Errorf("%q/%s decided with no reason", policy.Stage, session.Mode)
			}
		}
	}
}
