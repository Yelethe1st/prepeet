package interview_test

import (
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The conversation a restarted worker resumes from.
//
// A worker that dies mid-interview takes the model's history with it. Its
// replacement used to be given the questions already asked and the latest
// answer, and nothing that put them in order, so it either opened the
// interview again or reasoned about an answer with no idea what it answered.
// These tests hold the projection to carrying the exchange as it was heard.

func conversationProjection(t *testing.T, phase interview.Phase, turns []interview.CandidateTurn,
	said []interview.InterviewerUtterance,
) interview.ControllerContext {
	t.Helper()
	return interview.Project(interview.ProjectionInputs{
		Runtime:     interview.RuntimeInputs{SessionID: "ses-1", Plan: runtimePlan(t)},
		State:       interview.RuntimeState{SessionID: "ses-1", Phase: phase},
		Mode:        "practice",
		Timing:      interview.TimingPolicy{Version: 1},
		Turns:       turns,
		Interviewer: said,
	})
}

func TestTheConversationIsTheExchangeInTheOrderItWasHeard(t *testing.T) {
	said := []interview.InterviewerUtterance{
		{SegmentID: "s1", Text: "This session is recorded.", Action: "give_obliged_disclosure", StartMS: 0},
		{SegmentID: "s2", Text: "Tell me about a project.", Action: "ask_question", StartMS: 4_000},
		{SegmentID: "s5", Text: "Why that queue?", Action: "follow_up", StartMS: 30_000},
	}
	turns := []interview.CandidateTurn{
		{SegmentIDs: []string{"s3", "s4"}, Text: "I built a queue.", StartMS: 9_000, EndMS: 20_000},
		{SegmentIDs: []string{"s6"}, Text: "It was cheaper.", StartMS: 34_000, EndMS: 40_000},
	}

	got := conversationProjection(t, interview.PhaseDeciding, turns, said).Conversation

	want := []struct{ speaker, text, action string }{
		{"interviewer", "This session is recorded.", "give_obliged_disclosure"},
		{"interviewer", "Tell me about a project.", "ask_question"},
		{"candidate", "I built a queue.", ""},
		{"interviewer", "Why that queue?", "follow_up"},
		{"candidate", "It was cheaper.", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("conversation has %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, entry := range got {
		if entry.Speaker != want[i].speaker || entry.Text != want[i].text || entry.Action != want[i].action {
			t.Errorf("entry %d = %+v, want %+v", i, entry, want[i])
		}
		if entry.Open {
			t.Errorf("entry %d is open while the interview is deciding: %+v", i, entry)
		}
	}
	// The candidate's entries cite their segments, so a resumed model can
	// cite what it reasons about rather than quote it unanchored.
	if ids := got[2].SegmentIDs; len(ids) != 2 || ids[0] != "s3" || ids[1] != "s4" {
		t.Errorf("the answer's segments are %v, want [s3 s4]", ids)
	}
}

func TestAnAnswerStillBeingGivenIsMarkedOpen(t *testing.T) {
	// The answer a candidate was part way through when the worker died. It is
	// in the record, and the replacement must continue it rather than treat it
	// as finished and answer half a thought.
	said := []interview.InterviewerUtterance{
		{SegmentID: "s1", Text: "Tell me about a project.", Action: "ask_question", StartMS: 0},
	}
	turns := []interview.CandidateTurn{
		{SegmentIDs: []string{"s2"}, Text: "We migrated the payments", StartMS: 5_000, EndMS: 8_000,
			CompletionKind: interview.CompletedByEndOfStream},
	}

	got := conversationProjection(t, interview.PhaseAssembling, turns, said).Conversation

	if len(got) != 2 || !got[1].Open || got[1].Speaker != "candidate" {
		t.Fatalf("the unfinished answer is not marked open: %+v", got)
	}
	if got[0].Open {
		t.Fatalf("a question was marked open: %+v", got[0])
	}
}

func TestOnlyAnAnswerThatIsLastCanBeOpen(t *testing.T) {
	// Assembling with the interviewer having spoken since the last answer is
	// a state the fold should not reach, and if it does the answer behind the
	// question is closed by construction: nobody asks into an open answer.
	said := []interview.InterviewerUtterance{
		{SegmentID: "s1", Text: "Tell me about a project.", Action: "ask_question", StartMS: 0},
		{SegmentID: "s3", Text: "Go on.", Action: "follow_up", StartMS: 12_000},
	}
	turns := []interview.CandidateTurn{
		{SegmentIDs: []string{"s2"}, Text: "A queue.", StartMS: 5_000, EndMS: 8_000,
			CompletionKind: interview.CompletedByEndOfStream},
	}

	for _, entry := range conversationProjection(t, interview.PhaseAssembling, turns, said).Conversation {
		if entry.Open {
			t.Fatalf("an answer followed by a question was marked open: %+v", entry)
		}
	}
}

func TestAnAnswerTheCandidateEndedIsNotOpenWhateverThePhase(t *testing.T) {
	// Releasing push to talk ends the answer before the fold leaves
	// assembling. Read off the phase alone, that finished answer was open, and
	// a resumed worker would have sat waiting for the rest of an answer the
	// candidate had already said was over.
	said := []interview.InterviewerUtterance{
		{SegmentID: "s1", Text: "Tell me about a project.", Action: "ask_question", StartMS: 0},
	}
	turns := []interview.CandidateTurn{
		{SegmentIDs: []string{"s2"}, Text: "That is my answer.", StartMS: 5_000, EndMS: 8_000,
			CompletionKind: interview.CompletedByPushToTalk},
	}

	got := conversationProjection(t, interview.PhaseAssembling, turns, said).Conversation

	if len(got) != 2 || got[1].Open {
		t.Fatalf("an answer the candidate ended was marked open: %+v", got)
	}
}

func TestAFreshInterviewHasNoConversationAndSaysSoOnTheWire(t *testing.T) {
	context := conversationProjection(t, interview.PhaseAwaitingOpening, nil, nil)
	if len(context.Conversation) != 0 {
		t.Fatalf("a fresh interview has a conversation: %+v", context.Conversation)
	}

	// Omitted rather than null, so the agent's "is there anything to
	// restore" is one check and not two.
	encoded, err := json.Marshal(context)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if _, present := wire["conversation"]; present {
		t.Fatalf("an empty conversation reached the wire: %s", encoded)
	}
}
