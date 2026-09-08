package interview

import "strings"

// Candidate turns, assembled from speech rather than from transcript chunks
// (ICT-04).
//
// A speech-to-text provider finalizes a segment when its own model is
// confident about the words so far. That is a recognition event and it has
// nothing to do with whether a person has finished answering: people pause
// mid-answer, restart sentences, think in silence, and speak across several
// chunks.
//
// Equating one final with a completed turn is what lets the interviewer answer
// somebody mid-sentence, and the damage does not stop there. The model sees
// half an answer and follows up on it, the coverage ledger records a dimension
// as addressed by a fragment, and the candidate spends a question of their
// budget being asked about something they had not finished saying.
//
// So assembly is deterministic and its central property is that the chunking
// does not matter: however a provider happens to cut one spoken answer, the
// turn is the same turn. Otherwise the number of questions a candidate is
// asked would depend on their network.

// PacingPolicyVersion names the pacing rules a turn was assembled under.
//
// Recorded on every turn, because two interviews assembled under different
// tolerances are not comparable and a reviewer looking at an interview months
// later needs to know which rules produced it.
const PacingPolicyVersion = "turn-pacing-1"

// lowConfidence is where a recognized segment is doubtful enough to flag.
//
// Flagged, never dropped: evaluation reads the original segments, so a turn
// that quietly discarded a doubtful one would disagree with the transcript it
// was built from, and the disagreement would surface as an unexplained gap.
const lowConfidence = 0.6

// PacingPolicy is how long the interview waits, and how long it listens.
//
// Every number here is policy rather than a constant, because the same silence
// has to be able to mean different things for different people: a candidate
// with an accommodation is given more room, and a patient persona more still.
// None of it is derived from anything about the candidate's speech.
type PacingPolicy struct {
	Version string `json:"version"`
	// SilenceToleranceMS is the base quiet that ends an answer, before the
	// scales below are applied.
	SilenceToleranceMS int64 `json:"silence_tolerance_ms"`
	// MaximumAnswerMS bounds one answer, so a single one cannot consume the
	// interview.
	MaximumAnswerMS int64 `json:"maximum_answer_ms"`
	// FlushAfterDoneMS is how long an explicit ending waits for recognition
	// still in flight, so the last thing said reaches the record.
	FlushAfterDoneMS int64 `json:"flush_after_done_ms"`

	// AccommodationFactor and PersonaPatienceScale widen the tolerance. Both
	// default to one when unset rather than to zero: a missing factor must
	// never mean the turn closes the instant somebody draws breath.
	AccommodationFactor  float64 `json:"accommodation_factor"`
	PersonaPatienceScale float64 `json:"persona_patience_scale"`

	// TurnMode is what ends an answer. Empty or "automatic" means silence
	// does, under the tolerance above; "explicit" means only the candidate
	// does, by releasing push-to-talk or saying they are done, and silence
	// never closes a turn however long it runs. The accommodation for
	// somebody who pauses to think, or uses a speech device, is that a pause
	// is not an answer ending, and that is a mode rather than a longer
	// tolerance because no tolerance is long enough for every pause.
	TurnMode TurnMode `json:"turn_mode,omitempty"`
}

// TurnMode is what ends a candidate's answer.
type TurnMode string

const (
	// TurnModeAutomatic closes an answer on silence, push-to-talk or an
	// explicit done, whichever comes first.
	TurnModeAutomatic TurnMode = "automatic"
	// TurnModeExplicit closes an answer only on push-to-talk or an explicit
	// done. Silence is a pause.
	TurnModeExplicit TurnMode = "explicit"
)

// closesOnSilence answers whether silence may end an answer under this policy.
func (p PacingPolicy) closesOnSilence() bool {
	return p.TurnMode != TurnModeExplicit
}

// EffectiveSilenceMS is how long this candidate's silence may run.
//
// Computed from the plan, the persona and the accommodation, and from no trait
// of the candidate. An assembler that gave a hesitant speaker less room would
// be measuring their speech rather than their answer, which is the same
// mistake as scoring an accent.
func (p PacingPolicy) EffectiveSilenceMS() int64 {
	tolerance := float64(p.SilenceToleranceMS)
	tolerance *= orOne(p.AccommodationFactor)
	tolerance *= orOne(p.PersonaPatienceScale)
	return int64(tolerance)
}

func orOne(scale float64) float64 {
	if scale <= 0 {
		return 1
	}
	return scale
}

// SignalKind is one thing the assembler was told.
type SignalKind string

const (
	// SignalFinalSegment is a provider's finalized recognition.
	SignalFinalSegment SignalKind = "final_segment"
	// SignalSilence is a moment at which nothing was being said.
	SignalSilence SignalKind = "silence"
	// SignalPushToTalkReleased is the candidate letting go of the key.
	SignalPushToTalkReleased SignalKind = "push_to_talk_released"
	// SignalDoneAnswering is the accessible explicit ending.
	SignalDoneAnswering SignalKind = "done_answering"
	// SignalConnectionLost suspends the turn: silence during a drop is not
	// the candidate having finished.
	SignalConnectionLost SignalKind = "connection_lost"
	// SignalConnectionResumed continues the same answer.
	SignalConnectionResumed SignalKind = "connection_resumed"
)

// SpeechSignal is one input to assembly.
type SpeechSignal struct {
	Kind      SignalKind
	SegmentID string
	Text      string
	StartMS   int64
	EndMS     int64
	// AtMS is when a moment-shaped signal happened. Segments use Start and
	// End instead.
	AtMS       int64
	Confidence float64
}

// CompletionKind says why a turn ended, which is a fact a reviewer needs and
// not an implementation detail.
type CompletionKind string

const (
	// CompletedBySilence ended because the candidate stopped speaking for
	// longer than their effective tolerance.
	CompletedBySilence CompletionKind = "silence_timeout"
	// CompletedByPushToTalk ended because they released the key.
	CompletedByPushToTalk CompletionKind = "push_to_talk_release"
	// CompletedByExplicitDone ended because they said they were finished.
	CompletedByExplicitDone CompletionKind = "explicit_done"
	// CompletedByMaximumLength was closed by policy, and says so.
	CompletedByMaximumLength CompletionKind = "maximum_length"
	// CompletedByEndOfStream ended because the signals did.
	CompletedByEndOfStream CompletionKind = "end_of_stream"
)

// InputQuality is what was doubtful about a turn, carried with it rather than
// discovered later.
type InputQuality struct {
	// LowConfidenceSegments are flagged, never dropped.
	LowConfidenceSegments []string `json:"low_confidence_segments,omitempty"`
	// Interrupted means the connection dropped mid-answer, which is
	// something that happened to the interview rather than something the
	// candidate did.
	Interrupted bool `json:"interrupted,omitempty"`
	// Truncated means policy closed the answer before the candidate did.
	Truncated bool `json:"truncated,omitempty"`
}

// CandidateTurn is one assembled answer.
//
// Text is joined from accepted finals and nothing else: assembly never
// manufactures words. Evaluation reads the original segments at their exact
// offsets, and SegmentIDs is what connects the two.
type CandidateTurn struct {
	SegmentIDs     []string       `json:"segment_ids"`
	Text           string         `json:"text"`
	StartMS        int64          `json:"start_ms"`
	EndMS          int64          `json:"end_ms"`
	CompletionKind CompletionKind `json:"completion_kind"`
	InputQuality   InputQuality   `json:"input_quality"`

	// PacingVersion and EffectiveSilenceMS record the rules this turn was
	// assembled under, so two interviews under different pacing are
	// distinguishable rather than silently incomparable.
	PacingVersion      string `json:"pacing_version"`
	EffectiveSilenceMS int64  `json:"effective_silence_ms"`
}

// AssembleTurns folds speech signals into candidate turns.
//
// Deterministic and pure: the same signals under the same policy always give
// the same turns, which is what lets a resumed session assemble the same
// answer a replay would.
func AssembleTurns(signals []SpeechSignal, policy PacingPolicy) []CandidateTurn {
	assembler := &turnAssembler{policy: policy, tolerance: policy.EffectiveSilenceMS()}
	for _, signal := range signals {
		assembler.consume(signal)
	}
	assembler.closeOpen(CompletedByEndOfStream)
	return assembler.turns
}

// turnAssembler holds the one open turn while the signals arrive.
type turnAssembler struct {
	policy    PacingPolicy
	tolerance int64

	turns []CandidateTurn
	open  bool
	turn  CandidateTurn
	// lastSpeechMS is when the candidate was last heard, which silence is
	// measured from.
	lastSpeechMS int64
	// suspended is true between a connection loss and its resume. Silence
	// while suspended is the network, not the candidate, and measuring it
	// against the tolerance would close their answer for them.
	suspended bool
}

func (a *turnAssembler) consume(signal SpeechSignal) {
	switch signal.Kind {
	case SignalFinalSegment:
		a.appendSegment(signal)

	case SignalSilence:
		if !a.open || a.suspended || !a.policy.closesOnSilence() {
			return
		}
		if signal.AtMS-a.lastSpeechMS >= a.tolerance {
			a.closeOpen(CompletedBySilence)
		}

	case SignalPushToTalkReleased:
		if a.open {
			a.turn.EndMS = maxOf(a.turn.EndMS, signal.AtMS)
			a.closeOpen(CompletedByPushToTalk)
		}

	case SignalDoneAnswering:
		if a.open {
			a.turn.EndMS = maxOf(a.turn.EndMS, signal.AtMS)
			a.closeOpen(CompletedByExplicitDone)
		}

	case SignalConnectionLost:
		a.suspended = true
		if a.open {
			// Recorded on the turn, because an answer given across a
			// reconnection is a different thing to explain than one given
			// straight through, and a reviewer should not have to infer it
			// from a gap in the offsets.
			a.turn.InputQuality.Interrupted = true
		}

	case SignalConnectionResumed:
		a.suspended = false
		// The clock restarts here. The minute spent disconnected is not a
		// minute of the candidate saying nothing.
		a.lastSpeechMS = maxOf(a.lastSpeechMS, signal.AtMS)
	}
}

// appendSegment adds one recognized final to the open turn, opening one if
// the candidate has just started speaking.
func (a *turnAssembler) appendSegment(signal SpeechSignal) {
	if strings.TrimSpace(signal.Text) == "" {
		return
	}
	if !a.open {
		a.open = true
		a.turn = CandidateTurn{
			StartMS:            signal.StartMS,
			PacingVersion:      a.policy.Version,
			EffectiveSilenceMS: a.tolerance,
		}
	}
	a.turn.SegmentIDs = append(a.turn.SegmentIDs, signal.SegmentID)
	if a.turn.Text == "" {
		a.turn.Text = strings.TrimSpace(signal.Text)
	} else {
		a.turn.Text += " " + strings.TrimSpace(signal.Text)
	}
	a.turn.EndMS = maxOf(a.turn.EndMS, signal.EndMS)
	a.lastSpeechMS = maxOf(a.lastSpeechMS, signal.EndMS)

	// Confidence of zero means the provider did not report one, which is not
	// the same as reporting no confidence at all.
	if signal.Confidence > 0 && signal.Confidence < lowConfidence {
		a.turn.InputQuality.LowConfidenceSegments =
			append(a.turn.InputQuality.LowConfidenceSegments, signal.SegmentID)
	}

	// The length bound is checked here rather than on silence, because an
	// answer that runs long does so while somebody is still speaking.
	if a.policy.MaximumAnswerMS > 0 && a.turn.EndMS-a.turn.StartMS >= a.policy.MaximumAnswerMS {
		a.turn.InputQuality.Truncated = true
		a.closeOpen(CompletedByMaximumLength)
	}
}

// closeOpen finishes the turn in progress, if there is one.
//
// A turn with no words is not closed into existence: a candidate who said
// nothing has not given an answer, and an empty turn would hand the model
// something to follow up on.
func (a *turnAssembler) closeOpen(kind CompletionKind) {
	if !a.open || a.turn.Text == "" {
		a.open = false
		a.turn = CandidateTurn{}
		return
	}
	a.turn.CompletionKind = kind
	a.turns = append(a.turns, a.turn)
	a.open = false
	a.turn = CandidateTurn{}
}

func maxOf(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
