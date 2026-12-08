package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-19: how speculation fared, per session. Each reply's boundary says how
// many questions were started during the answer it follows, how many of those
// were thrown away, and whether the one proposed was admitted or refused.
// Every speculation ends exactly one of those three ways, so the rates are
// shares of what was started and sum to one.

func TestSpeculationIsCountedAndItsRatesAreSharesOfWhatStarted(t *testing.T) {
	t.Parallel()

	metrics := interview.MeasureLoop(interview.LoopInputs{SessionID: "ses-1", Mode: "practice"},
		[]interview.ControlEvent{
			// Started twice, the first thrown away when they spoke again,
			// the second admitted.
			replyCached(1, `{"speaker":"interviewer","speculation":{"started":2,"discarded":1,"hit":true}}`),
			// Started once and refused at the controller.
			replyCached(2, `{"speaker":"interviewer","speculation":{"started":1,"refused":true}}`),
			// Started once, and the answer closed with other words.
			replyCached(3, `{"speaker":"interviewer","speculation":{"started":1,"discarded":1}}`),
			// No speculation for this reply.
			replyCached(4, `{"speaker":"interviewer"}`),
		})

	got := metrics.Speculation
	if got == nil {
		t.Fatal("no speculation line")
	}
	if got.Replies != 3 || got.Started != 4 || got.Hits != 1 || got.Discards != 2 || got.Refusals != 1 {
		t.Fatalf("speculation = %+v", got)
	}
	if got.HitRate != 0.25 || got.DiscardRate != 0.5 || got.RefusalRate != 0.25 {
		t.Fatalf("rates = %v hit, %v discard, %v refusal", got.HitRate, got.DiscardRate, got.RefusalRate)
	}
}

func TestASessionThatNeverSpeculatedHasNoSpeculationLine(t *testing.T) {
	t.Parallel()

	metrics := interview.MeasureLoop(interview.LoopInputs{SessionID: "ses-1", Mode: "practice"},
		[]interview.ControlEvent{
			replyCached(1, `{"speaker":"interviewer"}`),
			replyCached(2, `{"speaker":"interviewer","speculation":{"started":0}}`),
		})
	if metrics.Speculation != nil {
		t.Fatalf("speculation = %+v, want nil: off, not measured and zero", metrics.Speculation)
	}
}
