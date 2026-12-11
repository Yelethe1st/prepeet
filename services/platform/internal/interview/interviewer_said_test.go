package interview_test

import (
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

func TestTheInterviewerIsReadBackAsHeardAndInOrder(t *testing.T) {
	// What a resumed worker is told it said. The heard words, because an
	// interrupted question reached the candidate shorter than it was
	// authorized; the action, because a disclosure is not a question anyone
	// was expected to answer; and nothing of the candidate's, which arrives
	// assembled by its own path.
	final := func(id, payload string) interview.ControlEvent {
		return interview.ControlEvent{EventID: id, Type: "transcript.segment.final",
			Payload: json.RawMessage(payload)}
	}
	events := []interview.ControlEvent{
		final("e1", `{"speaker":"interviewer","text":"This session is recorded.","start_ms":0,"action":"give_obliged_disclosure"}`),
		final("e2", `{"speaker":"interviewer","text":"Tell me about","start_ms":3000,"action":"ask_question"}`),
		final("e3", `{"speaker":"candidate","text":"A queue.","start_ms":6000}`),
		{EventID: "e4", Type: "turn.boundary", Payload: json.RawMessage(`{"speaker":"candidate"}`)},
		final("e5", `{"speaker":"interviewer","text":"Why?","start_ms":9000}`),
		final("e6", `{"speaker":"interviewer","text":"","start_ms":9500,"action":"wait"}`),
		final("e7", `not json`),
	}

	got := interview.InterviewerSaid(events)

	want := []interview.InterviewerUtterance{
		{SegmentID: "e1", Text: "This session is recorded.", Action: "give_obliged_disclosure", StartMS: 0},
		{SegmentID: "e2", Text: "Tell me about", Action: "ask_question", StartMS: 3000},
		// A final from before actions were recorded was a question, which is
		// what the runtime fold reads it as too.
		{SegmentID: "e5", Text: "Why?", Action: "ask_question", StartMS: 9000},
	}
	if len(got) != len(want) {
		t.Fatalf("read back %d utterances, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("utterance %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
