package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The semantic close (ICT-18, ADR-0023), on the record's side. The agent
// closes an answer early when a confident reading says it is finished and
// silence has passed the floor; the server folds the same signals and has to
// close the same answer, or the record and the live loop disagree about how
// many answers there were.

func semanticPacing() interview.PacingPolicy {
	policy := standardPacing()
	policy.SemanticCloseFloorMS = 600
	policy.SemanticCloseThreshold = 0.8
	return policy
}

func estimate(segment string, probability float64) interview.SpeechSignal {
	return interview.SpeechSignal{
		Kind: interview.SignalEndOfTurnEstimate, SegmentID: segment, Confidence: probability,
	}
}

func answerPart(segment, text string, start, end int64) interview.SpeechSignal {
	return interview.SpeechSignal{
		Kind: interview.SignalFinalSegment, SegmentID: segment, Text: text,
		StartMS: start, EndMS: end, Confidence: 0.9,
	}
}

func quietAt(at int64) interview.SpeechSignal {
	return interview.SpeechSignal{Kind: interview.SignalSilence, AtMS: at}
}

func TestAConfidentReadingClosesAtTheFloor(t *testing.T) {
	turns := interview.AssembleTurns([]interview.SpeechSignal{
		answerPart("s1", "I would ship it behind a flag", 1_000, 3_000),
		estimate("s1", 0.9),
		quietAt(3_600),
		answerPart("s2", "next answer", 5_000, 6_000),
	}, semanticPacing())

	if len(turns) != 2 || turns[0].CompletionKind != interview.CompletedBySemantic {
		t.Fatalf("turns = %+v, want the first closed by the semantic rule", turns)
	}
}

func TestAReadingBelowTheThresholdWaitsTheTolerance(t *testing.T) {
	turns := interview.AssembleTurns([]interview.SpeechSignal{
		answerPart("s1", "the first thing I", 1_000, 3_000),
		estimate("s1", 0.79),
		quietAt(3_600),
		answerPart("s2", "would do is measure", 4_000, 5_000),
	}, semanticPacing())

	if len(turns) != 1 || turns[0].CompletionKind != interview.CompletedByEndOfStream {
		t.Fatalf("turns = %+v, want one answer the floor did not close", turns)
	}
}

func TestAThresholdMetInExplicitModeDoesNotClose(t *testing.T) {
	policy := semanticPacing()
	policy.TurnMode = interview.TurnModeExplicit
	turns := interview.AssembleTurns([]interview.SpeechSignal{
		answerPart("s1", "and that is the whole story", 1_000, 3_000),
		estimate("s1", 1),
		quietAt(60_000),
		answerPart("s2", "actually one more thing", 61_000, 62_000),
	}, policy)

	if len(turns) != 1 {
		t.Fatalf("turns = %+v, want one answer: only the candidate ends it in explicit mode", turns)
	}
}

func TestAStaleReadingIsIgnored(t *testing.T) {
	turns := interview.AssembleTurns([]interview.SpeechSignal{
		answerPart("s1", "I led the migration", 1_000, 3_000),
		answerPart("s2", "and then we", 3_200, 4_000),
		estimate("s1", 0.99),
		quietAt(4_600),
		answerPart("s3", "moved the ledger", 5_000, 6_000),
	}, semanticPacing())

	if len(turns) != 1 {
		t.Fatalf("turns = %+v, want a reading of earlier words to close nothing", turns)
	}
}

func TestShadowClosesNothing(t *testing.T) {
	policy := semanticPacing()
	policy.SemanticCloseShadow = true
	turns := interview.AssembleTurns([]interview.SpeechSignal{
		answerPart("s1", "that is all", 1_000, 3_000),
		estimate("s1", 0.95),
		quietAt(3_600),
		answerPart("s2", "well, almost", 4_000, 5_000),
	}, policy)

	if len(turns) != 1 {
		t.Fatalf("turns = %+v, want shadow to leave the answer open", turns)
	}
}

func TestTheFloorIsScaledAndNeverPastTheTolerance(t *testing.T) {
	policy := semanticPacing()
	policy.AccommodationFactor = 2
	policy.PersonaPatienceScale = 1.5
	if got := policy.EffectiveSemanticFloorMS(); got != 1_800 {
		t.Fatalf("floor = %d, want 1800", got)
	}
	policy = semanticPacing()
	policy.SemanticCloseFloorMS = 5_000
	if got := policy.EffectiveSemanticFloorMS(); got != 2_000 {
		t.Fatalf("floor = %d, want it held to the 2000 tolerance", got)
	}
}
