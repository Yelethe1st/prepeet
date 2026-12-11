package interview

// How a session listens and speaks: pacing, interruption and voice, from the
// accommodations it was granted and the persona it was composed with.
//
// These are interview's rules, and they lived in the api's adapter, which is
// where the records that feed them are read: a screening accommodation from
// recruiting, a practice choice from the session, a persona from the pinned
// catalogue. The reading stays there. What the records mean is decided here,
// where every binary can reach it and the coverage floor can see it.

// Accommodations is what a session was granted, whichever record granted it.
//
// One vocabulary for both modes, so a practice candidate who asks for extra
// time gets exactly the clock a screening candidate granted it gets, and no
// second interpretation of "extra time" can drift from the first.
type Accommodations struct {
	ExtraTime       bool
	Captions        bool
	PushToTalk      bool
	AlternativePath bool
}

// ExtraTimeFactor widens the silence tolerance for somebody granted extra
// thinking time.
//
// Doubling rather than a small increment. The point of extra time is that the
// pause which reads as "finished" for most people reads as "still thinking"
// for this person, and a ten per cent adjustment would not change which side
// of the threshold they fall on. It changes the clock and never the scoring:
// response latency is excluded from evaluation for every candidate, so there
// is nothing here for extra time to distort.
const ExtraTimeFactor = 2.0

// CaptionsRate is how much slower the interviewer speaks for somebody reading
// captions alongside. Slow enough that the caption line and the voice arrive
// together, fast enough that it is still a person talking.
const CaptionsRate = 0.85

// CaptionsFactor widens the silence tolerance for the same candidate: reading
// a caption and then answering takes longer than hearing and answering.
const CaptionsFactor = 1.5

// The unadjusted pacing every session starts from (T-16), before a persona's
// patience or an accommodation scales it. Named so the numbers are found in
// one place rather than read out of a struct literal.
const (
	// defaultSilenceToleranceMS is how long the interviewer waits through a
	// silence before taking an answer as finished. Extra time and captions
	// scale it; push-to-talk and an explicit turn mode end answers without it.
	defaultSilenceToleranceMS = 2_000
	// defaultMaximumAnswerMS is the longest one answer may run.
	defaultMaximumAnswerMS = 180_000
	// defaultFlushAfterDoneMS is how long the interviewer waits after the
	// candidate says they are done, so the last words are transcribed before
	// the turn is assembled.
	defaultFlushAfterDoneMS = 1_500
)

// PersonaBargeIn reads a persona's declared interruption style.
//
// Empty for anything that is not a style a persona may choose, because the
// platform default is a working policy: an unrecognised value leaves the
// default rather than becoming a mode, so a typo in a catalogue never
// switches interruption off. "disabled" is refused for the same reason it is
// absent from the styles: switching automatic interruption off is an
// accessibility decision about one candidate, not a style a persona may adopt
// for everybody who picks it.
func PersonaBargeIn(declared string) BargeInMode {
	switch BargeInMode(declared) {
	case BargeInStop:
		return BargeInStop
	case BargeInDuck:
		return BargeInDuck
	default:
		return ""
	}
}

// InteractionPolicies resolves everything an accommodation changes about how
// the interview listens and speaks: pacing, interruption and voice.
//
// Computed from durable records on every projection rather than held anywhere,
// which is what makes criterion 19 true by construction: a reconnecting
// browser and a restarted agent both compute the same policy from the same
// rows, and there is no in-memory copy to lose.
//
// Each accommodation changes what it is for and nothing else. Extra time
// widens the silence tolerance. Push-to-talk switches automatic interruption
// off, because every audio threshold over that microphone is now measuring
// something the candidate did not offer as speech. Captions slow the voice and
// widen the tolerance, because the candidate is reading and then answering.
// The alternative path puts the turn in explicit mode, so a pause is a pause
// and only the candidate ends an answer: the accommodation for somebody who
// thinks in silences or speaks through a device, and a mode rather than a
// longer tolerance because no tolerance is long enough for every pause.
//
// The persona's style is applied first so that an accommodation overrides it.
// A persona is an interview style; an accommodation is somebody's access to
// the interview, and style never wins that argument.
func InteractionPolicies(granted Accommodations, persona BargeInMode) (PacingPolicy, BargeInPolicy, SpeechPolicy) {
	pacing := PacingPolicy{
		Version:              PacingPolicyVersion,
		SilenceToleranceMS:   defaultSilenceToleranceMS,
		MaximumAnswerMS:      defaultMaximumAnswerMS,
		FlushAfterDoneMS:     defaultFlushAfterDoneMS,
		AccommodationFactor:  1,
		PersonaPatienceScale: 1,
	}
	bargeIn := DefaultBargeInPolicy()
	if persona != "" {
		bargeIn.Mode = persona
	}
	speech := DefaultSpeechPolicy()

	if granted.Captions {
		speech = SpeechPolicy{Version: SpeechPolicyVersion, Rate: CaptionsRate, FromAccommodation: true}
		pacing.AccommodationFactor = CaptionsFactor
	}
	if granted.ExtraTime {
		// The wider of the two when both are granted.
		pacing.AccommodationFactor = ExtraTimeFactor
	}
	if granted.AlternativePath {
		pacing.TurnMode = TurnModeExplicit
		// Nothing over the open microphone may interrupt somebody whose
		// answer is ended only by them; the deliberate press still does.
		bargeIn.Mode = BargeInDisabled
		bargeIn.FromAccommodation = true
	}
	if granted.PushToTalk {
		// The deliberate press still interrupts: DecideBargeIn ranks it above
		// a disabled mode, because switching off the automatic kind must not
		// leave this candidate with no way to stop the interviewer at all.
		bargeIn.Mode = BargeInDisabled
		bargeIn.FromAccommodation = true
	}
	return pacing, bargeIn, speech
}
