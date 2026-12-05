package interview_test

import (
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-18: how often the semantic close ended an answer, and how often the
// candidate carried on after it. The second over the first is the rate the
// policy is enabled by (ADR-0023), measured live and, before that, in shadow.

func answerClosed(sequence int, payload string) interview.ControlEvent {
	return at(sequence, "turn.boundary", payload, time.Duration(sequence)*time.Second)
}

func semanticOf(events []interview.ControlEvent) interview.LoopMetrics {
	return interview.MeasureLoop(interview.LoopInputs{SessionID: "ses-1", Mode: "practice"}, events)
}

func TestSemanticClosesAndResumptionsAreCounted(t *testing.T) {
	t.Parallel()

	metrics := semanticOf([]interview.ControlEvent{
		answerClosed(1, `{"speaker":"candidate","completion_kind":"semantic_close"}`),
		answerClosed(2, `{"speaker":"candidate","completion_kind":"semantic_close","resumed_after_semantic_close":true}`),
		answerClosed(3, `{"speaker":"candidate","completion_kind":"silence_timeout"}`),
	})

	got := metrics.SemanticClose
	if got == nil || got.Closed != 2 || got.Resumed != 1 {
		t.Fatalf("semantic close = %+v, want 2 closed and 1 resumed", got)
	}
	// A semantic close is not a silence timeout, and the split must still sum
	// to the turns taken.
	if metrics.TurnsClosedBySilence != 1 {
		t.Fatalf("turns closed by silence = %d, want 1", metrics.TurnsClosedBySilence)
	}
}

func TestShadowReadingsAreCountedApart(t *testing.T) {
	t.Parallel()

	metrics := semanticOf([]interview.ControlEvent{
		answerClosed(1, `{"speaker":"candidate","completion_kind":"silence_timeout","shadow_would_close":true}`),
		answerClosed(2, `{"speaker":"candidate","completion_kind":"silence_timeout","shadow_would_close":true,"shadow_resumed":true}`),
	})

	got := metrics.SemanticClose
	if got == nil || got.Closed != 0 || got.ShadowWouldClose != 2 || got.ShadowResumed != 1 {
		t.Fatalf("semantic close = %+v, want 2 shadow closes and 1 shadow resumption", got)
	}
}

func TestASessionTheClassifierNeverTouchedHasNoSemanticLine(t *testing.T) {
	t.Parallel()

	metrics := semanticOf([]interview.ControlEvent{
		answerClosed(1, `{"speaker":"candidate","completion_kind":"silence_timeout"}`),
	})
	if metrics.SemanticClose != nil {
		t.Fatalf("semantic close = %+v, want nil: unmeasured, not measured and zero", metrics.SemanticClose)
	}
}
