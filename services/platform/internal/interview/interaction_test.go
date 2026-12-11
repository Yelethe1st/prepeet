package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// How a session listens and speaks once its accommodations and its persona
// are known. These rules lived in the api's adapter, where only that binary
// could reach them and the coverage floor never saw them.

func policiesFor(granted interview.Accommodations, persona interview.BargeInMode) (
	interview.PacingPolicy, interview.BargeInPolicy, interview.SpeechPolicy,
) {
	return interview.InteractionPolicies(granted, persona)
}

func TestAnUnaccommodatedSessionRunsTheDefaults(t *testing.T) {
	pacing, bargeIn, speech := policiesFor(interview.Accommodations{}, "")

	want := interview.PacingPolicy{
		Version: interview.PacingPolicyVersion, SilenceToleranceMS: 2_000, MaximumAnswerMS: 180_000,
		FlushAfterDoneMS: 1_500, AccommodationFactor: 1, PersonaPatienceScale: 1,
	}
	if pacing != want {
		t.Fatalf("pacing = %+v, want %+v", pacing, want)
	}
	if bargeIn != interview.DefaultBargeInPolicy() || speech != interview.DefaultSpeechPolicy() {
		t.Fatalf("barge-in %+v and speech %+v, want the defaults", bargeIn, speech)
	}
}

func TestExtraTimeDoublesThePatienceAndChangesNothingElse(t *testing.T) {
	pacing, bargeIn, speech := policiesFor(interview.Accommodations{ExtraTime: true}, "")
	if pacing.AccommodationFactor != interview.ExtraTimeFactor || interview.ExtraTimeFactor != 2 {
		t.Fatalf("factor = %v, want double", pacing.AccommodationFactor)
	}
	if pacing.TurnMode != "" || bargeIn != interview.DefaultBargeInPolicy() || speech != interview.DefaultSpeechPolicy() {
		t.Fatal("extra time changed something besides the clock")
	}
}

func TestCaptionsSlowTheVoiceAndWidenThePatience(t *testing.T) {
	pacing, _, speech := policiesFor(interview.Accommodations{Captions: true}, "")
	if speech.Rate != interview.CaptionsRate || !speech.FromAccommodation || speech.Version != interview.SpeechPolicyVersion {
		t.Fatalf("speech = %+v", speech)
	}
	if pacing.AccommodationFactor != interview.CaptionsFactor {
		t.Fatalf("factor = %v, want the captions factor", pacing.AccommodationFactor)
	}
	// With extra time as well, the wider of the two holds.
	both, _, _ := policiesFor(interview.Accommodations{Captions: true, ExtraTime: true}, "")
	if both.AccommodationFactor != interview.ExtraTimeFactor {
		t.Fatalf("captions and extra time: factor = %v, want extra time's", both.AccommodationFactor)
	}
}

func TestTheAlternativePathLetsOnlyTheCandidateEndAnAnswer(t *testing.T) {
	pacing, bargeIn, _ := policiesFor(interview.Accommodations{AlternativePath: true}, "")
	if pacing.TurnMode != interview.TurnModeExplicit {
		t.Fatalf("turn mode = %q, want explicit", pacing.TurnMode)
	}
	if bargeIn.Mode != interview.BargeInDisabled || !bargeIn.FromAccommodation {
		t.Fatalf("barge-in = %+v, want automatic interruption off by accommodation", bargeIn)
	}
}

func TestPushToTalkSwitchesAutomaticInterruptionOffAndKeepsTheTurnMode(t *testing.T) {
	pacing, bargeIn, _ := policiesFor(interview.Accommodations{PushToTalk: true}, "")
	if bargeIn.Mode != interview.BargeInDisabled || !bargeIn.FromAccommodation {
		t.Fatalf("barge-in = %+v", bargeIn)
	}
	if pacing.TurnMode != "" {
		t.Fatalf("turn mode = %q, want the default", pacing.TurnMode)
	}
}

func TestAPersonaSetsTheInterruptionStyleAndAnAccommodationOverridesIt(t *testing.T) {
	_, styled, _ := policiesFor(interview.Accommodations{}, interview.BargeInStop)
	if styled.Mode != interview.BargeInStop || styled.FromAccommodation {
		t.Fatalf("persona alone: %+v", styled)
	}
	// A persona is a style; an accommodation is somebody's access to the
	// interview, and style never wins that argument.
	_, accommodated, _ := policiesFor(interview.Accommodations{PushToTalk: true}, interview.BargeInStop)
	if accommodated.Mode != interview.BargeInDisabled {
		t.Fatalf("persona over push-to-talk: %+v", accommodated)
	}
}

func TestAPersonaMayChooseHowItInterruptsButNotWhetherItDoes(t *testing.T) {
	for declared, want := range map[string]interview.BargeInMode{
		"stop": interview.BargeInStop,
		"duck": interview.BargeInDuck,
		// Switching interruption off is an accessibility decision about one
		// candidate, not a style a persona may adopt for everybody.
		"disabled": "",
		// A typo leaves the default rather than switching anything off.
		"stpo": "",
		"":     "",
	} {
		if got := interview.PersonaBargeIn(declared); got != want {
			t.Errorf("PersonaBargeIn(%q) = %q, want %q", declared, got, want)
		}
	}
}
