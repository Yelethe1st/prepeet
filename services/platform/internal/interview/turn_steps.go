package interview

import (
	"math"
	"sort"
	"strings"
)

// Where each reply's time went, summarised per session (ICT-16, ADR-0023).
//
// The agent records, on every interviewer boundary that replies to an answer,
// how long each step took since that answer closed. One decision latency
// could say the budget was missed; these say which step spent it: the silence
// the answer waited, the calls to Go, the model, or the voice. They are the
// numbers ADR-0023's changes are judged against, and durations only.

// StepTiming summarises one step across a session's replies.
//
// Median and 95th percentile rather than a mean, for the reason the decision
// latency already gives: a mean hides the reply the candidate noticed.
type StepTiming struct {
	Measured int   `json:"measured"`
	MedianMS int64 `json:"median_ms"`
	P95MS    int64 `json:"p95_ms"`
}

// replySteps are the steps the agent reports, named without their unit. A
// timing under any other name is ignored rather than stored, so the stored
// document says only what this code understands.
var replySteps = map[string]bool{
	"silence_wait":              true,
	"answer_closed_to_boundary": true,
	"context":                   true,
	"model":                     true,
	"propose":                   true,
	"claim":                     true,
	"first_audio":               true,
	"end_to_first_audio":        true,
}

// splitByClosing is the step also reported per closing rule. A reply after a
// silence window carries the window and one after an explicit end does not,
// so the two only mean something apart.
const splitByClosing = "end_to_first_audio"

// observeSteps reads one reply's timings into the fold.
func (f *loopFold) observeSteps(reply boundary) {
	for name, ms := range reply.Timings {
		step := strings.TrimSuffix(name, "_ms")
		if !replySteps[step] || ms < 0 || step == name {
			continue
		}
		f.steps[step] = append(f.steps[step], ms)
		if step == splitByClosing && reply.ClosedBy != "" {
			split := step + "_after_" + reply.ClosedBy
			f.steps[split] = append(f.steps[split], ms)
		}
	}
}

// summariseSteps answers each measured step's summary, or nil when no reply
// carried timings, so a session measured before ICT-16 reads as unmeasured.
func summariseSteps(steps map[string][]int64) map[string]StepTiming {
	if len(steps) == 0 {
		return nil
	}
	summary := make(map[string]StepTiming, len(steps))
	for step, values := range steps {
		sorted := append([]int64(nil), values...)
		sort.Slice(sorted, func(a, b int) bool { return sorted[a] < sorted[b] })
		// Nearest rank: the smallest value at or above which 95% fall.
		rank := int(math.Ceil(0.95*float64(len(sorted)))) - 1
		summary[step] = StepTiming{
			Measured: len(sorted),
			MedianMS: sorted[(len(sorted)-1)/2],
			P95MS:    sorted[rank],
		}
	}
	return summary
}
