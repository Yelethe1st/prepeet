package interview_test

import (
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The server's fold of an answer the candidate ended themselves.
//
// The browser records "done" or a push-to-talk release the moment the
// candidate presses it. Recognition runs behind speech, so the final for the
// sentence they had just finished usually lands after that event. Folded at
// once, the ending closed the answer without that sentence, and the late
// final opened an answer of its own: the projection then told the agent the
// candidate had given two answers where they gave one. The agent waits out
// the same flush before closing its answer, and the server's fold has to
// agree with it.

func signalEvent(id, eventType string, payload any) interview.ControlEvent {
	raw, _ := json.Marshal(payload)
	return interview.ControlEvent{EventID: id, Type: eventType, Payload: raw}
}

func candidateFinal(id, text string, start, end int) interview.ControlEvent {
	return signalEvent(id, "transcript.segment.final", map[string]any{
		"speaker": "candidate", "text": text, "start_ms": start, "end_ms": end, "confidence": 0.9,
	})
}

func interviewerFinal(id, text string, start, end int) interview.ControlEvent {
	return signalEvent(id, "transcript.segment.final", map[string]any{
		"speaker": "interviewer", "text": text, "start_ms": start, "end_ms": end, "confidence": 1,
	})
}

func candidateBoundary(id, kind string) interview.ControlEvent {
	return signalEvent(id, "turn.boundary", map[string]any{"speaker": "candidate", "completion_kind": kind})
}

func flushedExplicitPacing() interview.PacingPolicy {
	return interview.PacingPolicy{
		Version: "turn-pacing-1", SilenceToleranceMS: 2_000, MaximumAnswerMS: 180_000,
		FlushAfterDoneMS: 1_500, TurnMode: interview.TurnModeExplicit,
	}
}

func assembled(events []interview.ControlEvent) []interview.CandidateTurn {
	pacing := flushedExplicitPacing()
	return interview.AssembleTurns(interview.SpeechSignalsFrom(events, pacing), pacing)
}

func TestAFinalLandingAfterTheCandidatesDoneFinishesThatAnswer(t *testing.T) {
	for _, ending := range []struct {
		event, boundary string
		kind            interview.CompletionKind
	}{
		{"candidate.done_answering", "explicit_done", interview.CompletedByExplicitDone},
		{"candidate.push_to_talk_released", "push_to_talk_release", interview.CompletedByPushToTalk},
	} {
		t.Run(ending.event, func(t *testing.T) {
			turns := assembled([]interview.ControlEvent{
				candidateFinal("s1", "we migrated payments", 0, 600),
				signalEvent("d1", ending.event, map[string]any{}),
				candidateFinal("s2", "over four months", 650, 980),
				candidateBoundary("b1", ending.boundary),
			})

			if len(turns) != 1 {
				t.Fatalf("one answer was given, the fold made %d: %+v", len(turns), turns)
			}
			if turns[0].Text != "we migrated payments over four months" {
				t.Fatalf("the answer lost its last sentence: %q", turns[0].Text)
			}
			if turns[0].CompletionKind != ending.kind {
				t.Fatalf("completion kind %q, want %q", turns[0].CompletionKind, ending.kind)
			}
		})
	}
}

func TestAnEndingWithNoAgentBoundaryStillClosesTheAnswer(t *testing.T) {
	t.Run("the interviewer spoke next", func(t *testing.T) {
		turns := assembled([]interview.ControlEvent{
			candidateFinal("s1", "first answer", 0, 600),
			signalEvent("d1", "candidate.done_answering", map[string]any{}),
			candidateFinal("s2", "and its end", 620, 900),
			interviewerFinal("i1", "And then?", 2_000, 2_500),
			candidateFinal("s3", "second answer", 3_000, 3_600),
		})
		if len(turns) != 2 || turns[0].Text != "first answer and its end" {
			t.Fatalf("want the first answer whole and closed by the press, got %+v", turns)
		}
		if turns[0].CompletionKind != interview.CompletedByExplicitDone {
			t.Fatalf("the first answer closed by %q", turns[0].CompletionKind)
		}
	})

	t.Run("the record ends there", func(t *testing.T) {
		// A worker that died between the press and its own boundary. The
		// candidate said they were done, and the next worker must not
		// reopen their answer as though they had not.
		turns := assembled([]interview.ControlEvent{
			candidateFinal("s1", "my answer", 0, 600),
			signalEvent("d1", "candidate.done_answering", map[string]any{}),
		})
		if len(turns) != 1 || turns[0].CompletionKind != interview.CompletedByExplicitDone {
			t.Fatalf("want one answer closed by the press, got %+v", turns)
		}
	})
}

func TestTwoRecordsOfOneEndingCloseOneAnswer(t *testing.T) {
	// The browser records the press and the agent records its boundary for
	// the same ending. Folded as two, the second would close nothing, but
	// in the order the agent's boundary can arrive first it must not close
	// the next answer either.
	turns := assembled([]interview.ControlEvent{
		candidateFinal("s1", "an answer", 0, 600),
		candidateBoundary("b1", "explicit_done"),
		signalEvent("d1", "candidate.done_answering", map[string]any{}),
		interviewerFinal("i1", "Next?", 1_000, 1_400),
		candidateFinal("s2", "the next answer", 2_000, 2_600),
	})
	if len(turns) != 2 {
		t.Fatalf("want two answers, got %+v", turns)
	}
	if turns[1].CompletionKind != interview.CompletedByEndOfStream {
		t.Fatalf("the late press closed the next answer: %+v", turns[1])
	}
}
