package interview

// How the semantic close behaved over a session (ICT-18, ADR-0023).
//
// The agent closes an answer early when its classifier reads the words as
// finished and silence passes a short floor. Closing early is only worth it if
// the candidate had in fact finished, so the session counts the answers it
// closed this way and the ones where the candidate was speaking again before
// the reply ended. In shadow the agent closes nothing and reports what it
// would have done; those counts are kept apart, because they are how the
// threshold is chosen before anybody is cut off by it.

// SemanticCloseCounts is the semantic close's line in a session's measurement.
// Counts only.
type SemanticCloseCounts struct {
	// Closed is answers the semantic rule ended; Resumed is those the
	// candidate went on with before the reply had finished.
	Closed  int `json:"closed"`
	Resumed int `json:"resumed"`
	// ShadowWouldClose is answers the rule would have ended had it been
	// allowed to; ShadowResumed is those where the candidate kept talking
	// after that moment, each one an early close that would have cut in.
	ShadowWouldClose int `json:"shadow_would_close"`
	ShadowResumed    int `json:"shadow_resumed"`
}

// observeAnswerClose reads what a candidate boundary says about the semantic
// close. The line exists only once something is counted, so a session the
// classifier never touched reads as unmeasured rather than as zero.
func (f *loopFold) observeAnswerClose(answer boundary) {
	counts := SemanticCloseCounts{}
	if answer.CompletionKind == string(CompletedBySemantic) {
		counts.Closed = 1
	}
	if answer.ResumedAfterSemanticClose {
		counts.Resumed = 1
	}
	if answer.ShadowWouldClose {
		counts.ShadowWouldClose = 1
	}
	if answer.ShadowResumed {
		counts.ShadowResumed = 1
	}
	if counts == (SemanticCloseCounts{}) {
		return
	}
	if f.metrics.SemanticClose == nil {
		f.metrics.SemanticClose = &SemanticCloseCounts{}
	}
	line := f.metrics.SemanticClose
	line.Closed += counts.Closed
	line.Resumed += counts.Resumed
	line.ShadowWouldClose += counts.ShadowWouldClose
	line.ShadowResumed += counts.ShadowResumed
}

// semanticClosed is how many answers the semantic rule ended.
func (m LoopMetrics) semanticClosed() int {
	if m.SemanticClose == nil {
		return 0
	}
	return m.SemanticClose.Closed
}
