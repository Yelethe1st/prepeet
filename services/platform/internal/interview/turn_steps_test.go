package interview_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-16: where each reply's time went, summarised per session.
//
// The agent puts per-step durations on every interviewer boundary that
// replies to an answer. One decision latency said a budget was missed; these
// say which step spent it, which is what ADR-0023's changes are judged
// against.

// replyAt is an interviewer boundary carrying timings.
func replyAt(sequence int, closedBy string, timings map[string]int64) interview.ControlEvent {
	encoded, err := json.Marshal(timings)
	if err != nil {
		panic(err)
	}
	payload := fmt.Sprintf(`{"speaker":"interviewer","latency_ms":%d,"closed_by":%q,"timings":%s}`,
		timings["model_ms"], closedBy, encoded)
	return at(sequence, "turn.boundary", payload, time.Duration(sequence)*time.Second)
}

func stepsOf(events []interview.ControlEvent) map[string]interview.StepTiming {
	return interview.MeasureLoop(interview.LoopInputs{SessionID: "ses-1", Mode: "practice"}, events).TurnSteps
}

func TestEachStepIsSummarisedByMedianAndNinetyFifthPercentile(t *testing.T) {
	t.Parallel()

	// Twenty replies whose model step took 100, 200, ... 2000ms. The 95th is
	// the nineteenth by nearest rank, the turn a candidate in twenty noticed.
	var events []interview.ControlEvent
	for i := 1; i <= 20; i++ {
		events = append(events, replyAt(i, "explicit", map[string]int64{"model_ms": int64(i * 100)}))
	}
	model, ok := stepsOf(events)["model"]
	if !ok {
		t.Fatal("no model step was summarised")
	}
	if model.Measured != 20 || model.MedianMS != 1000 || model.P95MS != 1900 {
		t.Errorf("model = %+v, want 20 measured, median 1000, p95 1900", model)
	}
}

func TestEndToFirstAudioIsAlsoSplitByHowTheAnswerClosed(t *testing.T) {
	t.Parallel()

	// The split ADR-0023 is judged by: a reply after a silence window carries
	// the window, one after "done" does not, and mixing them hides both.
	steps := stepsOf([]interview.ControlEvent{
		replyAt(1, "silence", map[string]int64{"end_to_first_audio_ms": 3000}),
		replyAt(2, "silence", map[string]int64{"end_to_first_audio_ms": 2800}),
		replyAt(3, "explicit", map[string]int64{"end_to_first_audio_ms": 900}),
	})
	if got := steps["end_to_first_audio"]; got.Measured != 3 {
		t.Errorf("all replies: %+v, want 3 measured", got)
	}
	if got := steps["end_to_first_audio_after_silence"]; got.Measured != 2 || got.MedianMS != 2800 {
		t.Errorf("after silence: %+v, want 2 measured, median 2800", got)
	}
	if got := steps["end_to_first_audio_after_explicit"]; got.Measured != 1 || got.MedianMS != 900 {
		t.Errorf("after an explicit end: %+v, want 1 measured, median 900", got)
	}
}

func TestAStepNoReplyMeasuredIsAbsentRatherThanZero(t *testing.T) {
	t.Parallel()

	steps := stepsOf([]interview.ControlEvent{
		replyAt(1, "silence", map[string]int64{"model_ms": 500}),
	})
	if _, present := steps["first_audio"]; present {
		t.Error("first audio was never measured but is reported")
	}
}

func TestUnknownAndNegativeTimingsAreIgnored(t *testing.T) {
	t.Parallel()

	steps := stepsOf([]interview.ControlEvent{
		replyAt(1, "silence", map[string]int64{"made_up_ms": 5, "model_ms": -3}),
	})
	if len(steps) != 0 {
		t.Errorf("summarised %v from timings that should all have been ignored", steps)
	}
}

func TestAnInterviewWithNoTimingsHasNoStepSummary(t *testing.T) {
	t.Parallel()

	// Sessions measured before ICT-16 have none, and must read as unmeasured.
	if steps := stepsOf(measured()); len(steps) != 0 {
		t.Errorf("an interview with no timings summarised %v", steps)
	}
}

func TestTheStepSummaryCarriesNoText(t *testing.T) {
	t.Parallel()

	events := append(measured(), replyAt(30, "silence", map[string]int64{
		"model_ms": 400, "context_ms": 20, "end_to_first_audio_ms": 2500,
	}))
	metrics := interview.MeasureLoop(interview.LoopInputs{SessionID: "ses-1", Mode: "practice"}, events)
	body, err := json.Marshal(metrics.TurnSteps)
	if err != nil {
		t.Fatal(err)
	}
	for _, said := range []string{"booking", "read path", "system you designed"} {
		if strings.Contains(string(body), said) {
			t.Errorf("the step summary carries %q", said)
		}
	}
}
