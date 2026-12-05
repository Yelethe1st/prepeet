package interview

// What the provider's prompt cache served the interviewer, per session
// (ICT-20, ADR-0023). The agent caches the stable part of the interviewer's
// prompt and reports, on each reply's boundary, how many tokens the provider
// read from its cache and wrote to it. Summed here so the cost of a session
// can be read beside its timings. Counts only.

// PromptCacheCounts is the prompt cache's line in a session's measurement.
type PromptCacheCounts struct {
	// Replies is how many replies reported any count; the totals are over
	// those replies alone.
	Replies     int `json:"replies"`
	ReadTokens  int `json:"read_tokens"`
	WriteTokens int `json:"write_tokens"`
}

// promptCacheCounts is what one reply's boundary says about the cache.
type promptCacheCounts struct {
	ReadTokens  *int `json:"read_tokens"`
	WriteTokens *int `json:"write_tokens"`
}

// observePromptCache adds one reply's counts. The line exists only once a
// reply reported, so a route that reports nothing reads as unmeasured rather
// than as a cache that never hit.
func (f *loopFold) observePromptCache(reply boundary) {
	counts := reply.PromptCache
	if counts == nil || (counts.ReadTokens == nil && counts.WriteTokens == nil) {
		return
	}
	if f.metrics.PromptCache == nil {
		f.metrics.PromptCache = &PromptCacheCounts{}
	}
	line := f.metrics.PromptCache
	line.Replies++
	if counts.ReadTokens != nil && *counts.ReadTokens > 0 {
		line.ReadTokens += *counts.ReadTokens
	}
	if counts.WriteTokens != nil && *counts.WriteTokens > 0 {
		line.WriteTokens += *counts.WriteTokens
	}
}
