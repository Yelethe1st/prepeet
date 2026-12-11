package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The assembled boundary's own completion kind maps to the signal the agent
// actually saw. It used to fold to "done answering" whatever the kind, which
// counted every silence timeout as an explicit ending and left the server's
// assembler with nothing to assemble.
func TestABoundaryFoldsToTheSignalTheAgentSaw(t *testing.T) {
	pacing := interview.PacingPolicy{SilenceToleranceMS: 2_000, AccommodationFactor: 1, PersonaPatienceScale: 1}
	cases := map[string]struct {
		kind string
		want interview.SignalKind
		at   int64
	}{
		"silence":       {"silence_timeout", interview.SignalSilence, 12_000},
		"push to talk":  {"push_to_talk_release", interview.SignalPushToTalkReleased, 10_000},
		"explicit done": {"explicit_done", interview.SignalDoneAnswering, 10_000},
		"maximum":       {"maximum_length", interview.SignalSilence, 12_000},
		"legacy agent":  {"", interview.SignalDoneAnswering, 10_000},
	}
	for name, c := range cases {
		folded := interview.BoundarySignals(c.kind, nil, 10_000, pacing)
		got := folded[len(folded)-1]
		if len(folded) != 1 || got.Kind != c.want || got.AtMS != c.at {
			t.Fatalf("%s: %+v, want one %s at %d", name, folded, c.want, c.at)
		}
	}
}

// ICT-18: an answer the agent closed early because a confident reading said
// it was finished. The server has no classifier, so it replays the agent's
// verdict as a full-confidence reading of the last words and the silence at
// the floor, and its assembler closes the same answer by the same rule.
func TestASemanticBoundaryFoldsToTheReadingAndTheFloor(t *testing.T) {
	pacing := interview.PacingPolicy{
		SilenceToleranceMS: 2_000, AccommodationFactor: 1, PersonaPatienceScale: 1,
		SemanticCloseFloorMS: 600, SemanticCloseThreshold: 0.8,
	}
	before := []interview.SpeechSignal{
		{Kind: interview.SignalFinalSegment, SegmentID: "s1", Text: "one", EndMS: 9_000},
		{Kind: interview.SignalFinalSegment, SegmentID: "s2", Text: "two", EndMS: 10_000},
	}

	folded := interview.BoundarySignals("semantic_close", before, 10_000, pacing)

	want := []interview.SpeechSignal{
		{Kind: interview.SignalEndOfTurnEstimate, SegmentID: "s2", Confidence: 1},
		{Kind: interview.SignalSilence, AtMS: 10_600},
	}
	if len(folded) != len(want) || folded[0] != want[0] || folded[1] != want[1] {
		t.Fatalf("folded = %+v, want %+v", folded, want)
	}
}

func TestAnAnswerClosedEarlyStaysTwoAnswersInTheRecord(t *testing.T) {
	pacing := interview.PacingPolicy{
		Version: "turn-pacing-1", SilenceToleranceMS: 2_000, MaximumAnswerMS: 180_000,
		AccommodationFactor: 1, PersonaPatienceScale: 1,
		SemanticCloseFloorMS: 600, SemanticCloseThreshold: 0.8,
	}
	// The candidate resumed 900ms after the early close: inside the
	// tolerance, so silence alone would have made these one answer.
	events := []interview.ControlEvent{
		candidateFinal("e1", "I would ship it behind a flag", 1_000, 3_000),
		candidateBoundary("e2", "semantic_close"),
		candidateFinal("e3", "and roll it out by region", 3_900, 5_000),
		candidateBoundary("e4", "silence_timeout"),
	}

	turns := interview.AssembleTurns(interview.SpeechSignalsFrom(events, pacing), pacing)

	if len(turns) != 2 || turns[0].CompletionKind != interview.CompletedBySemantic {
		t.Fatalf("turns = %+v, want the early close kept as its own answer", turns)
	}
}
