package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-04: a speech-to-text final is a chunk of recognition, not a finished
// answer.
//
// A provider finalizes when its own model is confident about the words so
// far. A person pauses mid-answer, restarts a sentence, thinks in silence,
// and speaks across several chunks. Treating one final as a completed turn is
// what lets the interviewer answer somebody mid-sentence, and it poisons every
// decision downstream: the model sees half an answer and follows up on it.
//
// The property that matters most is below first. However a provider happens to
// cut one spoken answer, the assembled turn is the same turn, so a change of
// provider or a change in network conditions does not change how many
// questions a candidate is asked.

// pacing is the fixture policy: two seconds of tolerated silence, two minutes
// of answer.
func pacing() interview.PacingPolicy {
	return interview.PacingPolicy{
		Version:              interview.PacingPolicyVersion,
		SilenceToleranceMS:   2_000,
		MaximumAnswerMS:      120_000,
		FlushAfterDoneMS:     1_500,
		AccommodationFactor:  1.0,
		PersonaPatienceScale: 1.0,
	}
}

// spoken renders one answer as final segments cut at the given boundaries.
//
// The boundaries are indexes into the words, so a test can say "cut this
// answer after word 3 and word 7" and get exactly the segments a provider
// finalizing at those points would have produced.
func spoken(text string, cuts ...int) []interview.SpeechSignal {
	words := strings.Fields(text)
	bounds := append([]int{0}, cuts...)
	bounds = append(bounds, len(words))

	var signals []interview.SpeechSignal
	perWordMS := 400
	for index := 0; index < len(bounds)-1; index++ {
		from, to := bounds[index], bounds[index+1]
		if from >= to {
			continue
		}
		signals = append(signals, interview.SpeechSignal{
			Kind:      interview.SignalFinalSegment,
			SegmentID: "seg-" + string(rune('a'+index)),
			Text:      strings.Join(words[from:to], " "),
			StartMS:   int64(from * perWordMS),
			EndMS:     int64(to * perWordMS),
		})
	}
	return signals
}

const answer = "I led the migration off the monolith and it took two quarters to finish"

func TestHoweverAnAnswerIsChunkedItIsOneTurn(t *testing.T) {
	// The property test the whole ticket rests on. Every way of cutting one
	// spoken answer into finals has to produce the same turn, or the number
	// of questions a candidate is asked depends on their network.
	words := len(strings.Fields(answer))

	var reference interview.CandidateTurn
	for first := 1; first < words; first++ {
		for second := first + 1; second < words; second++ {
			signals := spoken(answer, first, second)
			// Silence past the tolerance, which is what closes a turn when
			// nothing else does.
			signals = append(signals, interview.SpeechSignal{
				Kind: interview.SignalSilence, AtMS: signals[len(signals)-1].EndMS + 2_500,
			})

			turns := interview.AssembleTurns(signals, pacing())
			if len(turns) != 1 {
				t.Fatalf("cutting after words %d and %d gave %d turns", first, second, len(turns))
			}
			if reference.Text == "" {
				reference = turns[0]
				continue
			}
			if turns[0].Text != reference.Text {
				t.Fatalf("cutting after %d and %d assembled %q, want %q",
					first, second, turns[0].Text, reference.Text)
			}
			if turns[0].StartMS != reference.StartMS || turns[0].EndMS != reference.EndMS {
				t.Fatalf("cutting after %d and %d spans %d-%d, want %d-%d",
					first, second, turns[0].StartMS, turns[0].EndMS,
					reference.StartMS, reference.EndMS)
			}
		}
	}
	if reference.Text != answer {
		t.Fatalf("the assembled answer is %q, want the words as spoken", reference.Text)
	}
}

func TestAPauseInsideAnAnswerDoesNotEndIt(t *testing.T) {
	// The failure this closes. Somebody thinking mid-sentence used to get a
	// follow-up to the half they had said.
	signals := []interview.SpeechSignal{
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-1",
			Text: "I led the migration", StartMS: 0, EndMS: 1_600},
		// A second and a half of thinking: inside the tolerance.
		{Kind: interview.SignalSilence, AtMS: 3_100},
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-2",
			Text: "off the monolith", StartMS: 3_200, EndMS: 4_400},
		{Kind: interview.SignalSilence, AtMS: 7_000},
	}

	turns := interview.AssembleTurns(signals, pacing())
	if len(turns) != 1 {
		t.Fatalf("%d turns; a pause was read as an answer", len(turns))
	}
	if turns[0].Text != "I led the migration off the monolith" {
		t.Fatalf("text = %q", turns[0].Text)
	}
	if len(turns[0].SegmentIDs) != 2 {
		t.Fatalf("segment ids = %v; the turn must point at what it was built from",
			turns[0].SegmentIDs)
	}
	if turns[0].CompletionKind != interview.CompletedBySilence {
		t.Fatalf("completion = %s", turns[0].CompletionKind)
	}
}

func TestPushToTalkAndDoneAnsweringCloseATurnImmediately(t *testing.T) {
	// Both are the candidate saying they have finished, which is better
	// information than any silence threshold, so neither waits for one.
	for name, closing := range map[string]interview.SpeechSignal{
		"push to talk released": {Kind: interview.SignalPushToTalkReleased, AtMS: 2_100},
		"done answering":        {Kind: interview.SignalDoneAnswering, AtMS: 2_100},
	} {
		t.Run(name, func(t *testing.T) {
			signals := []interview.SpeechSignal{
				{Kind: interview.SignalFinalSegment, SegmentID: "seg-1",
					Text: "That is all", StartMS: 0, EndMS: 2_000},
				closing,
			}
			turns := interview.AssembleTurns(signals, pacing())
			if len(turns) != 1 {
				t.Fatalf("%d turns", len(turns))
			}
			// Closed at the moment they said so, not two seconds later.
			if turns[0].EndMS > 2_100 {
				t.Fatalf("the turn ran to %dms after the candidate said they were done",
					turns[0].EndMS)
			}
			if turns[0].CompletionKind == interview.CompletedBySilence {
				t.Fatal("an explicit ending was recorded as a silence timeout")
			}
		})
	}
}

func TestALostConnectionSuspendsRatherThanClosingTheAnswer(t *testing.T) {
	// The distinction that keeps an interruption from costing a candidate
	// their answer. Silence because the connection dropped is not the
	// candidate having finished, and closing the turn would hand the model
	// half an answer to follow up on.
	signals := []interview.SpeechSignal{
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-1",
			Text: "I led the migration", StartMS: 0, EndMS: 1_600},
		{Kind: interview.SignalConnectionLost, AtMS: 1_700},
		{Kind: interview.SignalConnectionResumed, AtMS: 60_000},
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-2",
			Text: "off the monolith", StartMS: 60_100, EndMS: 61_400},
		{Kind: interview.SignalSilence, AtMS: 64_000},
	}

	turns := interview.AssembleTurns(signals, pacing())
	if len(turns) != 1 {
		t.Fatalf("%d turns; the dropped connection closed the answer", len(turns))
	}
	if turns[0].Text != "I led the migration off the monolith" {
		t.Fatalf("text = %q; the answer did not survive the reconnection", turns[0].Text)
	}
	if !turns[0].InputQuality.Interrupted {
		t.Fatal("the turn does not record that it was interrupted")
	}
}

func TestSilenceAcrossADropIsNotCountedAgainstTheCandidate(t *testing.T) {
	// A minute of disconnection is not a minute of the candidate saying
	// nothing, and counting it as one would close their answer for them.
	signals := []interview.SpeechSignal{
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-1",
			Text: "I led the migration", StartMS: 0, EndMS: 1_600},
		{Kind: interview.SignalConnectionLost, AtMS: 1_700},
		{Kind: interview.SignalSilence, AtMS: 61_000},
		{Kind: interview.SignalConnectionResumed, AtMS: 61_100},
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-2",
			Text: "off the monolith", StartMS: 61_200, EndMS: 62_400},
		{Kind: interview.SignalSilence, AtMS: 65_000},
	}
	turns := interview.AssembleTurns(signals, pacing())
	if len(turns) != 1 {
		t.Fatalf("%d turns; silence during a drop closed the answer", len(turns))
	}
}

func TestAnAnswerPastItsMaximumIsClosedAndRecordedAsTruncated(t *testing.T) {
	// A bound has to exist or one answer can consume the interview. It is
	// recorded rather than silent, because a truncated answer is a fact
	// about the interview a reviewer needs.
	signals := []interview.SpeechSignal{
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-1",
			Text: "The first part", StartMS: 0, EndMS: 60_000},
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-2",
			Text: "and the rest", StartMS: 60_100, EndMS: 130_000},
		{Kind: interview.SignalSilence, AtMS: 133_000},
	}
	turns := interview.AssembleTurns(signals, pacing())
	if len(turns) != 1 {
		t.Fatalf("%d turns", len(turns))
	}
	if turns[0].CompletionKind != interview.CompletedByMaximumLength {
		t.Fatalf("completion = %s, want the length bound named", turns[0].CompletionKind)
	}
	if !turns[0].InputQuality.Truncated {
		t.Fatal("a truncated answer does not say so")
	}
}

func TestPacingIsPolicyRatherThanAConstant(t *testing.T) {
	// The same silence has to be able to mean different things for different
	// people. A candidate with an accommodation is given more room, and the
	// room comes from a versioned policy rather than from a number compiled
	// into the assembler.
	signals := []interview.SpeechSignal{
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-1",
			Text: "I led the migration", StartMS: 0, EndMS: 1_600},
		{Kind: interview.SignalSilence, AtMS: 5_000},
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-2",
			Text: "off the monolith", StartMS: 5_100, EndMS: 6_400},
		{Kind: interview.SignalSilence, AtMS: 9_000},
	}

	// Under the default two seconds, three and a half seconds of thinking is
	// two answers.
	if turns := interview.AssembleTurns(signals, pacing()); len(turns) != 2 {
		t.Fatalf("%d turns under the default tolerance", len(turns))
	}

	// With an accommodation doubling the tolerance, it is one.
	generous := pacing()
	generous.AccommodationFactor = 2.0
	if turns := interview.AssembleTurns(signals, generous); len(turns) != 1 {
		t.Fatalf("%d turns under a doubled tolerance; the accommodation did nothing", len(turns))
	}

	// And the turn records which policy produced it, so two interviews
	// assembled under different pacing are distinguishable afterwards.
	turns := interview.AssembleTurns(signals, generous)
	if turns[0].PacingVersion != interview.PacingPolicyVersion {
		t.Fatalf("pacing version = %q", turns[0].PacingVersion)
	}
	if turns[0].EffectiveSilenceMS != 4_000 {
		t.Fatalf("effective silence = %dms, want the policy's tolerance times the factor",
			turns[0].EffectiveSilenceMS)
	}
}

func TestTheEffectiveToleranceComesFromThePolicyAndNothingAboutThePerson(t *testing.T) {
	// Stated as a test because it is a fairness property, not an
	// implementation detail: the tolerance is computed from the plan, the
	// persona and the accommodation, and from no trait of the candidate. An
	// assembler that gave a hesitant speaker less room would be measuring
	// their speech rather than their answer.
	policy := interview.PacingPolicy{
		Version: interview.PacingPolicyVersion, SilenceToleranceMS: 2_000,
		MaximumAnswerMS: 120_000, FlushAfterDoneMS: 1_500,
		AccommodationFactor: 1.5, PersonaPatienceScale: 2.0,
	}
	if got := policy.EffectiveSilenceMS(); got != 6_000 {
		t.Fatalf("effective tolerance = %dms, want the two scales applied to the base", got)
	}

	// A policy with no scales set is the base, not zero: a missing factor
	// must never mean "close the turn instantly".
	bare := interview.PacingPolicy{
		Version: interview.PacingPolicyVersion, SilenceToleranceMS: 2_000,
	}
	if got := bare.EffectiveSilenceMS(); got != 2_000 {
		t.Fatalf("effective tolerance = %dms with no scales set", got)
	}
}

func TestALowConfidenceSegmentIsFlaggedRatherThanDropped(t *testing.T) {
	// Assembly must not manufacture or discard text: evaluation reads the
	// original segments, and a turn that quietly dropped a doubtful one
	// would disagree with the transcript it was built from.
	signals := []interview.SpeechSignal{
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-1",
			Text: "I led the migration", StartMS: 0, EndMS: 1_600, Confidence: 0.95},
		{Kind: interview.SignalFinalSegment, SegmentID: "seg-2",
			Text: "off the monolith", StartMS: 1_700, EndMS: 2_900, Confidence: 0.41},
		{Kind: interview.SignalSilence, AtMS: 5_500},
	}
	turns := interview.AssembleTurns(signals, pacing())
	if len(turns) != 1 || turns[0].Text != "I led the migration off the monolith" {
		t.Fatalf("turns = %+v", turns)
	}
	if len(turns[0].InputQuality.LowConfidenceSegments) != 1 ||
		turns[0].InputQuality.LowConfidenceSegments[0] != "seg-2" {
		t.Fatalf("low confidence = %v", turns[0].InputQuality.LowConfidenceSegments)
	}
}

func TestSilenceWithNothingSaidIsNotATurn(t *testing.T) {
	// A candidate who says nothing has not given an answer, and inventing an
	// empty turn would give the model something to follow up on.
	signals := []interview.SpeechSignal{
		{Kind: interview.SignalSilence, AtMS: 30_000},
		{Kind: interview.SignalDoneAnswering, AtMS: 31_000},
	}
	if turns := interview.AssembleTurns(signals, pacing()); len(turns) != 0 {
		t.Fatalf("%d turns from silence", len(turns))
	}
}
