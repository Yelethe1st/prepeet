package interview

import "sort"

// InterviewerUtterance is one thing the interviewer said, as it was heard.
//
// Heard rather than authorized: the transcript's final segment carries the
// words the candidate actually received, which after an interruption are
// fewer than the directive allowed. A resumed model told it said the whole
// question would reason about an answer to words nobody spoke.
type InterviewerUtterance struct {
	SegmentID string
	Text      string
	// Action is what the utterance was, so a disclosure is not mistaken for
	// a question the candidate was expected to answer.
	Action  string
	StartMS int64
}

// ConversationEntry is one turn of the exchange, in the order it happened.
//
// The projection's other fields describe where the interview stands. This is
// what was said to get there, and it exists for one reader: a worker that
// joins a session already under way. Without it the replacement had the
// questions asked and the latest answer, with nothing to put them in order,
// and either opened the interview again or answered an answer it had no
// context for.
type ConversationEntry struct {
	// Speaker is "interviewer" or "candidate".
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
	// Action is set for the interviewer only.
	Action string `json:"action,omitempty"`
	// SegmentIDs are the transcript rows the entry was built from, so a
	// resumed model can cite what it reasons about.
	SegmentIDs []string `json:"segment_ids,omitempty"`
	StartMS    int64    `json:"start_ms"`
	// Open marks the candidate's answer still being given. Only the last
	// entry can be open, only while the interview is assembling, and only
	// when nothing ended the answer: assembling the projection closes a turn
	// still in progress as end_of_stream, which is the mark of an answer the
	// worker that died was still listening to. Its replacement continues it
	// rather than answering half a thought. A release or a done ends the
	// answer before the fold leaves assembling, so the phase alone would
	// call a finished answer open.
	Open bool `json:"open,omitempty"`
}

// conversationOf merges what the interviewer said with the candidate's
// assembled answers, oldest first.
//
// Ordered by when each began. On a tie the interviewer comes first, because
// an answer cannot begin before the question it answers.
func conversationOf(said []InterviewerUtterance, turns []CandidateTurn, phase Phase) []ConversationEntry {
	entries := make([]ConversationEntry, 0, len(said)+len(turns))
	for _, utterance := range said {
		if utterance.Text == "" {
			continue
		}
		entries = append(entries, ConversationEntry{
			Speaker: "interviewer", Text: utterance.Text, Action: utterance.Action,
			SegmentIDs: []string{utterance.SegmentID}, StartMS: utterance.StartMS,
		})
	}
	unfinished := ""
	for i, turn := range turns {
		if turn.Text == "" {
			continue
		}
		entries = append(entries, ConversationEntry{
			Speaker: "candidate", Text: turn.Text,
			SegmentIDs: turn.SegmentIDs, StartMS: turn.StartMS,
		})
		if i == len(turns)-1 && turn.CompletionKind == CompletedByEndOfStream && len(turn.SegmentIDs) > 0 {
			unfinished = turn.SegmentIDs[0]
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].StartMS != entries[j].StartMS {
			return entries[i].StartMS < entries[j].StartMS
		}
		return entries[i].Speaker == "interviewer" && entries[j].Speaker != "interviewer"
	})

	if phase == PhaseAssembling && unfinished != "" && len(entries) > 0 {
		last := &entries[len(entries)-1]
		if last.Speaker == "candidate" && len(last.SegmentIDs) > 0 && last.SegmentIDs[0] == unfinished {
			last.Open = true
		}
	}
	if len(entries) == 0 {
		return nil
	}
	return entries
}
