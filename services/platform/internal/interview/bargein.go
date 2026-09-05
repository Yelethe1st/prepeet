package interview

import (
	"fmt"
	"strings"
)

// Barge-in: letting a candidate interrupt, and recording what they heard
// (ICT-11).
//
// Speech runs to completion today, so interruption is impossible. That is an
// accessibility failure before it is a naturalness one: somebody who needs to
// stop a question and ask for it again cannot, and somebody whose screen
// reader is speaking over the interviewer has no way to intervene.
//
// It also creates a provenance question that has to be answered before the
// feature can ship. Once speech can be cut short, what the interviewer was
// authorized to say and what the candidate actually heard are two different
// strings, and the transcript has to carry the second. A record showing the
// authorized text would show a candidate answering a question nobody finished
// asking, and every reader afterwards would take the answer as a response to
// the whole thing.

// BargeInPolicyVersion names the rules a decision was made under.
//
// Recorded on every decision, because two interviews run under different
// interruption behaviour are not comparable, and a reviewer looking at one
// months later needs to know which rules produced it.
const BargeInPolicyVersion = "barge-in-1"

// BargeInMode is what happens when a candidate speaks over the interviewer.
type BargeInMode string

const (
	// BargeInStop cuts the interviewer off.
	BargeInStop BargeInMode = "stop"
	// BargeInDuck lowers the interviewer's voice without stopping, which
	// some personas prefer to a dead stop.
	BargeInDuck BargeInMode = "duck"
	// BargeInDisabled never interrupts automatically. Some people are
	// interrupted by their own environment constantly, and for them
	// automatic barge-in makes the interview unusable.
	BargeInDisabled BargeInMode = "disabled"
)

// BargeInPolicy is when and how a candidate may interrupt.
//
// Policy rather than constants, because a persona may deliberately allow more
// or less interruption and an accommodation may need it off entirely. None of
// it is derived from anything about how the candidate speaks.
type BargeInPolicy struct {
	Version string      `json:"version"`
	Mode    BargeInMode `json:"mode"`
	// MinimumSpeechMS and MinimumEnergy are what separates speech from a
	// cough, a door or a keyboard. An interviewer cut off by every noise in
	// the room is one nobody can have a conversation with, which is worse
	// than an interviewer that cannot be interrupted at all.
	MinimumSpeechMS int64   `json:"minimum_speech_ms"`
	MinimumEnergy   float64 `json:"minimum_energy"`
	// ProtectedOpeningMS is how long the start of a question is safe from
	// interruption. A candidate finishing their previous sentence should not
	// cut off words they have not heard yet and will not know they lost.
	ProtectedOpeningMS int64 `json:"protected_opening_ms"`
	// FromAccommodation marks a policy that exists because somebody needs
	// it, which is what makes it un-overridable below.
	FromAccommodation bool `json:"from_accommodation"`
}

// DefaultBargeInPolicy is what an unaccommodated session runs under.
//
// Here rather than in the adapter that serves it, because three components
// need the same numbers: the adapter resolving a session's policy, the table
// the agent's mirror is proven against, and anything comparing one interview's
// interruption behaviour to another's. Three copies of a threshold is three
// chances for one of them to move alone.
//
// The numbers are initial. They were chosen to sit well clear of a cough or a
// keyboard, with a protected opening long enough that a candidate finishing
// their previous sentence does not cut off words they will never know they
// lost. Nothing has measured them against a room yet, which is what the
// version stamp is for: an interview run under different rules is not
// comparable to one run under these, and a reviewer needs to know which.
func DefaultBargeInPolicy() BargeInPolicy {
	return BargeInPolicy{
		Version:            BargeInPolicyVersion,
		Mode:               BargeInStop,
		MinimumSpeechMS:    400,
		MinimumEnergy:      0.15,
		ProtectedOpeningMS: 700,
	}
}

// SpeechObservation is what the agent measured about the candidate's audio.
type SpeechObservation struct {
	SpokenForMS int64
	Energy      float64
	// InterviewerSpeakingForMS is how far into its own utterance the
	// interviewer is, which decides whether the opening is still protected.
	InterviewerSpeakingForMS int64
	// PushToTalk is the candidate saying so deliberately, which is better
	// information than any threshold over their audio.
	PushToTalk bool
}

// BargeInDecision is what to do, and why.
type BargeInDecision struct {
	Interrupt bool        `json:"interrupt"`
	Action    BargeInMode `json:"action,omitempty"`
	// Reason is for the record and for a person asking why an interview
	// behaved as it did. It never reaches the candidate.
	Reason        string `json:"reason"`
	PolicyVersion string `json:"policy_version"`
}

// DecideBargeIn answers whether the candidate has interrupted.
//
// Deterministic and pure, so the same observation under the same policy always
// decides the same way: an interruption that depended on timing inside the
// agent would be impossible to explain afterwards and impossible to test.
func DecideBargeIn(policy BargeInPolicy, observed SpeechObservation) BargeInDecision {
	decision := BargeInDecision{PolicyVersion: policy.Version}

	// A deliberate press outranks everything, including a policy that has
	// switched automatic interruption off. Disabling the automatic kind must
	// not take away the deliberate one: that would leave somebody with no
	// way to stop the interviewer at all, which is the opposite of what an
	// accommodation is for.
	if observed.PushToTalk {
		decision.Interrupt = true
		decision.Action = BargeInStop
		decision.Reason = "the candidate pressed push-to-talk, which is deliberate and not a threshold"
		return decision
	}

	if policy.Mode == BargeInDisabled {
		decision.Reason = "automatic interruption is switched off for this interview"
		return decision
	}
	if observed.InterviewerSpeakingForMS < policy.ProtectedOpeningMS {
		decision.Reason = fmt.Sprintf(
			"the question's opening is protected for %dms and it is %dms in",
			policy.ProtectedOpeningMS, observed.InterviewerSpeakingForMS)
		return decision
	}
	if observed.SpokenForMS < policy.MinimumSpeechMS {
		decision.Reason = fmt.Sprintf("%dms of sound is below the %dms that counts as speaking",
			observed.SpokenForMS, policy.MinimumSpeechMS)
		return decision
	}
	if observed.Energy < policy.MinimumEnergy {
		decision.Reason = "the sound is too quiet to be the candidate speaking over the interviewer"
		return decision
	}

	decision.Interrupt = true
	decision.Action = policy.Mode
	decision.Reason = fmt.Sprintf("%dms of speech above the threshold", observed.SpokenForMS)
	return decision
}

// ResolveBargeIn combines an accommodation's policy with a persona's.
//
// The accommodation wins whenever it exists. A persona is a style; an
// accommodation is something a person needs, and a style that could switch it
// off would make the accommodation optional, which is the same as not having
// one.
func ResolveBargeIn(accommodation, persona BargeInPolicy) BargeInPolicy {
	if accommodation.FromAccommodation {
		return accommodation
	}
	return persona
}

// HeardText is what the candidate actually heard of an authorized utterance.
//
// Estimated from how long the audio played against how long the whole
// utterance takes, cut at a word boundary. It is an estimate and is honest
// about being one: the alternative is recording the authorized text, which
// would show a candidate answering a question nobody finished asking.
//
// Cutting at a word matters more than it looks. Half a word in a transcript
// reads as a recognition error rather than an interruption, and a reader would
// take it as evidence the audio was bad rather than that the candidate spoke.
func HeardText(authorized string, playedMS, wholeMS int64) string {
	if playedMS <= 0 || wholeMS <= 0 {
		// Nothing heard is empty, not one word. A question interrupted
		// before its first word is one the candidate never heard, and
		// recording part of it would put a question in the transcript that
		// was never asked.
		return ""
	}
	if playedMS >= wholeMS {
		return authorized
	}

	words := strings.Fields(authorized)
	if len(words) == 0 {
		return ""
	}
	spoken := int(float64(len(words)) * float64(playedMS) / float64(wholeMS))
	if spoken <= 0 {
		return ""
	}
	if spoken > len(words) {
		spoken = len(words)
	}
	return strings.Join(words[:spoken], " ")
}
