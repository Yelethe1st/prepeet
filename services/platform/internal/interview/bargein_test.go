package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-11: a candidate can interrupt, and the record says what they heard.
//
// Speech runs to completion today, so interruption is impossible. That is an
// accessibility failure before it is a naturalness one: somebody who needs to
// stop a question and ask for it again cannot, and somebody whose screen
// reader is talking over the interviewer has no way to intervene.
//
// It also creates a provenance question that has to be answered before the
// feature ships. Once speech can be cut short, what the interviewer was
// authorized to say and what the candidate actually heard are different
// strings, and the transcript has to carry the second. A record that showed
// the authorized text would show a candidate answering a question nobody
// finished asking.

func barge() interview.BargeInPolicy {
	return interview.BargeInPolicy{
		Version:            interview.BargeInPolicyVersion,
		Mode:               interview.BargeInStop,
		MinimumSpeechMS:    300,
		MinimumEnergy:      0.35,
		ProtectedOpeningMS: 700,
	}
}

func TestSustainedSpeechInterruptsTheInterviewer(t *testing.T) {
	decision := interview.DecideBargeIn(barge(), interview.SpeechObservation{
		SpokenForMS: 400, Energy: 0.6, InterviewerSpeakingForMS: 2_000,
	})

	if !decision.Interrupt {
		t.Fatalf("sustained speech did not interrupt: %+v", decision)
	}
	if decision.Action != interview.BargeInStop {
		t.Fatalf("action = %s", decision.Action)
	}
	if decision.PolicyVersion != interview.BargeInPolicyVersion {
		t.Fatalf("the decision does not say which policy made it: %+v", decision)
	}
}

func TestAFalseTriggerDoesNotCutTheInterviewerOff(t *testing.T) {
	// The failure that makes barge-in worse than no barge-in. A cough, a
	// door, a keyboard: an interviewer cut off by every noise in the room is
	// one the candidate cannot have a conversation with.
	for name, observed := range map[string]interview.SpeechObservation{
		"a short noise": {SpokenForMS: 120, Energy: 0.9, InterviewerSpeakingForMS: 2_000},
		"a quiet room":  {SpokenForMS: 900, Energy: 0.1, InterviewerSpeakingForMS: 2_000},
		"silence":       {SpokenForMS: 0, Energy: 0, InterviewerSpeakingForMS: 2_000},
	} {
		t.Run(name, func(t *testing.T) {
			if decision := interview.DecideBargeIn(barge(), observed); decision.Interrupt {
				t.Fatalf("%s interrupted the interviewer: %+v", name, decision)
			}
		})
	}
}

func TestTheOpeningOfAQuestionIsProtected(t *testing.T) {
	// A candidate still finishing their previous sentence should not cut off
	// the first words of the next question, because they have not heard it
	// yet and will not know what they interrupted.
	early := interview.DecideBargeIn(barge(), interview.SpeechObservation{
		SpokenForMS: 500, Energy: 0.8, InterviewerSpeakingForMS: 300,
	})
	if early.Interrupt {
		t.Fatalf("the first 300ms of a question was interrupted: %+v", early)
	}
	if !strings.Contains(strings.ToLower(early.Reason), "opening") {
		t.Fatalf("the reason does not say why: %q", early.Reason)
	}

	// Past the protected opening, the same speech interrupts.
	later := interview.DecideBargeIn(barge(), interview.SpeechObservation{
		SpokenForMS: 500, Energy: 0.8, InterviewerSpeakingForMS: 1_200,
	})
	if !later.Interrupt {
		t.Fatalf("past the opening it still did not interrupt: %+v", later)
	}
}

func TestPushToTalkInterruptsImmediatelyAndUnconditionally(t *testing.T) {
	// A candidate pressing a key is saying so deliberately, which is better
	// information than any threshold over their audio. Making them meet an
	// energy bar as well would be measuring their voice when they have
	// already told us in the one way that cannot be misread.
	decision := interview.DecideBargeIn(barge(), interview.SpeechObservation{
		PushToTalk: true, InterviewerSpeakingForMS: 100,
	})
	if !decision.Interrupt {
		t.Fatalf("a deliberate press did not interrupt: %+v", decision)
	}
	if !strings.Contains(strings.ToLower(decision.Reason), "push") {
		t.Fatalf("reason = %q", decision.Reason)
	}
}

func TestAnAccommodationCanTurnInterruptionOffEntirely(t *testing.T) {
	// Some people are interrupted by their own environment constantly, and
	// for them automatic barge-in makes the interview unusable. Turning it
	// off is an interaction policy, and it never becomes evidence about
	// them.
	policy := barge()
	policy.Mode = interview.BargeInDisabled

	decision := interview.DecideBargeIn(policy, interview.SpeechObservation{
		SpokenForMS: 5_000, Energy: 1.0, InterviewerSpeakingForMS: 4_000,
	})
	if decision.Interrupt {
		t.Fatalf("interruption was disabled and happened anyway: %+v", decision)
	}
	// Push-to-talk still works, because disabling automatic interruption
	// must not take away the deliberate one: that would leave somebody with
	// no way to stop the interviewer at all.
	pressed := interview.DecideBargeIn(policy, interview.SpeechObservation{
		PushToTalk: true, InterviewerSpeakingForMS: 4_000,
	})
	if !pressed.Interrupt {
		t.Fatal("disabling automatic interruption also removed the deliberate one")
	}
}

func TestDuckingIsAvailableWhereStoppingWouldBeAbrupt(t *testing.T) {
	// A persona may lower its voice rather than stop dead. The decision says
	// which, so the agent does not choose for itself and two interviews
	// under one persona behave the same way.
	policy := barge()
	policy.Mode = interview.BargeInDuck

	decision := interview.DecideBargeIn(policy, interview.SpeechObservation{
		SpokenForMS: 400, Energy: 0.6, InterviewerSpeakingForMS: 2_000,
	})
	if !decision.Interrupt || decision.Action != interview.BargeInDuck {
		t.Fatalf("decision = %+v", decision)
	}
}

func TestAPersonaCannotOverrideAnAccommodation(t *testing.T) {
	// The rule that keeps personas from being a way around accessibility. A
	// persona is a style; an accommodation is something a person needs, and
	// a style that could switch it off would make it optional.
	accommodated := interview.BargeInPolicy{
		Version: interview.BargeInPolicyVersion, Mode: interview.BargeInDisabled,
		MinimumSpeechMS: 300, MinimumEnergy: 0.35, FromAccommodation: true,
	}

	resolved := interview.ResolveBargeIn(accommodated, interview.BargeInPolicy{
		Version: interview.BargeInPolicyVersion, Mode: interview.BargeInStop,
		MinimumSpeechMS: 100, MinimumEnergy: 0.2,
	})
	if resolved.Mode != interview.BargeInDisabled {
		t.Fatalf("a persona overrode an accommodation: %+v", resolved)
	}

	// Without an accommodation the persona's own setting stands.
	persona := interview.ResolveBargeIn(
		interview.BargeInPolicy{Version: interview.BargeInPolicyVersion, Mode: interview.BargeInStop},
		interview.BargeInPolicy{Version: interview.BargeInPolicyVersion, Mode: interview.BargeInDuck,
			MinimumSpeechMS: 500, MinimumEnergy: 0.5})
	if persona.Mode != interview.BargeInDuck || persona.MinimumSpeechMS != 500 {
		t.Fatalf("the persona's own setting did not apply: %+v", persona)
	}
}

func TestWhatWasHeardIsWhatTheTranscriptCarries(t *testing.T) {
	// The provenance question barge-in creates. Once speech can be cut
	// short, the authorized text and the heard text are different strings,
	// and a transcript showing the first would show a candidate answering a
	// question nobody finished asking.
	authorized := "What alternatives did you consider, and what did you trade off?"

	heard := interview.HeardText(authorized, 1_800, 4_000)
	if heard == authorized {
		t.Fatal("an interrupted question was recorded as though it finished")
	}
	if !strings.HasPrefix(authorized, heard) {
		t.Fatalf("the heard text %q is not a prefix of what was authorized", heard)
	}
	if heard == "" {
		t.Fatal("nothing at all was recorded as heard from 1.8 seconds of speech")
	}

	// Speech that ran to completion is the whole thing, with no truncation
	// artefact from the estimate.
	if whole := interview.HeardText(authorized, 4_000, 4_000); whole != authorized {
		t.Fatalf("completed speech was truncated: %q", whole)
	}
	// And past its own duration, which a clock skew can produce.
	if over := interview.HeardText(authorized, 9_000, 4_000); over != authorized {
		t.Fatalf("over-long playback invented text: %q", over)
	}
}

func TestHeardTextCutsAtAWordRatherThanMidWord(t *testing.T) {
	// A transcript with half a word in it looks like a recognition error
	// rather than an interruption, and a reader would take it as evidence
	// that the audio was bad.
	heard := interview.HeardText("What alternatives did you consider", 1_000, 4_000)

	if strings.HasSuffix(heard, " ") {
		t.Fatalf("trailing space: %q", heard)
	}
	for _, word := range strings.Fields(heard) {
		if !strings.Contains("What alternatives did you consider", word) {
			t.Fatalf("%q is not a whole word from the authorized text", word)
		}
	}
}

func TestNothingHeardIsEmptyRatherThanAWord(t *testing.T) {
	// An interruption before the first word is a question the candidate
	// never heard, and recording one word of it would put a question in the
	// transcript that was never asked.
	if heard := interview.HeardText("What did you trade off?", 0, 4_000); heard != "" {
		t.Fatalf("heard = %q from no playback at all", heard)
	}
}
