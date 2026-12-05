package interview_test

import (
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-20: what the provider's prompt cache served, summed per session. The
// agent puts the counts on each reply's boundary beside its timings; a
// session whose route never reported any has no line at all.

func replyCached(sequence int, payload string) interview.ControlEvent {
	return at(sequence, "turn.boundary", payload, time.Duration(sequence)*time.Second)
}

func TestPromptCacheCountsAreSummedOverTheReplies(t *testing.T) {
	t.Parallel()

	metrics := interview.MeasureLoop(interview.LoopInputs{SessionID: "ses-1", Mode: "practice"},
		[]interview.ControlEvent{
			replyCached(1, `{"speaker":"interviewer","prompt_cache":{"read_tokens":0,"write_tokens":1800}}`),
			replyCached(2, `{"speaker":"interviewer","prompt_cache":{"read_tokens":1800,"write_tokens":0}}`),
			replyCached(3, `{"speaker":"interviewer","prompt_cache":{"read_tokens":1800}}`),
			replyCached(4, `{"speaker":"interviewer"}`),
		})

	got := metrics.PromptCache
	if got == nil || got.Replies != 3 || got.ReadTokens != 3600 || got.WriteTokens != 1800 {
		t.Fatalf("prompt cache = %+v, want 3 replies, 3600 read, 1800 written", got)
	}
}

func TestASessionWithNoCacheCountsHasNoCacheLine(t *testing.T) {
	t.Parallel()

	metrics := interview.MeasureLoop(interview.LoopInputs{SessionID: "ses-1", Mode: "practice"},
		[]interview.ControlEvent{replyCached(1, `{"speaker":"interviewer","latency_ms":900}`)})
	if metrics.PromptCache != nil {
		t.Fatalf("prompt cache = %+v, want nil: unmeasured, not measured and zero", metrics.PromptCache)
	}
}
