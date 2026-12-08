package interview

// How speculation fared, per session (ICT-19, ADR-0023 decision 4). The
// agent may start the next question during the pause in an answer; each
// reply's boundary says how many it started for that answer, how many it
// threw away (the candidate spoke again, or the answer closed with other
// words), and whether the one it proposed was admitted under the
// compatible-advance rule or refused. Thrown-away generations are paid for,
// which is why the discard rate is the number ADR-0023 asks to watch.

// SpeculationCounts is speculation's line in a session's measurement.
type SpeculationCounts struct {
	// Replies is how many replies followed an answer with any speculation.
	Replies  int `json:"replies"`
	Started  int `json:"started"`
	Hits     int `json:"hits"`
	Discards int `json:"discards"`
	Refusals int `json:"refusals"`
	// Shares of Started. Every speculation ends one of the three ways.
	HitRate     float64 `json:"hit_rate"`
	DiscardRate float64 `json:"discard_rate"`
	RefusalRate float64 `json:"refusal_rate"`
}

// speculationFacts is what one reply's boundary says.
type speculationFacts struct {
	Started   int  `json:"started"`
	Discarded int  `json:"discarded"`
	Hit       bool `json:"hit"`
	Refused   bool `json:"refused"`
}

// observeSpeculation adds one reply's facts. The line exists only once a
// speculation started, so a session with it off reads as off rather than as
// a feature that never hit.
func (f *loopFold) observeSpeculation(reply boundary) {
	facts := reply.Speculation
	if facts == nil || facts.Started <= 0 {
		return
	}
	if f.metrics.Speculation == nil {
		f.metrics.Speculation = &SpeculationCounts{}
	}
	line := f.metrics.Speculation
	line.Replies++
	line.Started += facts.Started
	line.Discards += max(facts.Discarded, 0)
	if facts.Hit {
		line.Hits++
	}
	if facts.Refused {
		line.Refusals++
	}
	started := float64(line.Started)
	line.HitRate = float64(line.Hits) / started
	line.DiscardRate = float64(line.Discards) / started
	line.RefusalRate = float64(line.Refusals) / started
}
