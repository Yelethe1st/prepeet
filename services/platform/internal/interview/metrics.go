package interview

import (
	"encoding/json"
	"sort"
	"strings"
)

// Measuring the loop, so replacing it can be judged (ICT-03).
//
// Without these numbers the rollout in ICT-14 has nothing to compare against
// and no way to say the controller is better than what it replaced. "It feels
// more natural" is not a rollout gate, and the alternative to measuring first
// is discovering a regression from a candidate's complaint.
//
// Everything is derived from events the session already holds. The live path
// writes nothing extra, so the measurement cannot itself be the thing that
// fails an interview, and a session recorded before this existed can still be
// measured by replaying it.
//
// It carries no transcript content. Metrics leave the tenant boundary in
// dashboards and alerts, where counts, durations and identifiers can go and
// what somebody said in an interview cannot. The way that leaks is a field
// added later by somebody who did not think of it as content, so a test reads
// the whole encoded document looking for the words.

// LoopInputs are the facts about the session that the events do not carry.
type LoopInputs struct {
	SessionID string
	Mode      string
	// The boundary this session belongs to. ICT-14 compares the controller
	// against the loop it replaces per boundary, so a number with no
	// boundary on it cannot answer the question the rollout exists to ask.
	Shape         string
	PlanReference string
	PlanDigest    string
	// SealedBy is which ending sealed it, from the seal row.
	SealedBy SealOrigin
}

// LoopMetrics is one session's measurement.
//
// Every field is a count, a duration, an identifier or a boundary. Nothing
// here is content, and nothing here is a judgement about the candidate.
type LoopMetrics struct {
	SessionID string `json:"session_id"`
	Mode      string `json:"mode"`

	Shape         string     `json:"shape,omitempty"`
	PlanReference string     `json:"plan_reference,omitempty"`
	PlanDigest    string     `json:"plan_digest,omitempty"`
	ModelVersion  string     `json:"model_version,omitempty"`
	SealedBy      SealOrigin `json:"sealed_by,omitempty"`

	QuestionsAsked int `json:"questions_asked"`
	CandidateTurns int `json:"candidate_turns"`
	// CandidateFinalSegments is how many recognition finals made up those
	// turns. The ratio between the two is the number that says whether
	// treating one final as a completed answer was costing the candidate
	// questions, which is what ICT-04 exists to fix.
	CandidateFinalSegments int `json:"candidate_final_segments"`
	// FallbackQuestions counts questions no model chose. A degraded
	// interview has to be countable as one, or a provider outage looks like
	// an ordinary day in the aggregate.
	FallbackQuestions int `json:"fallback_questions"`
	Interruptions     int `json:"interruptions"`

	ActiveSeconds int `json:"active_seconds"`

	DecisionsMeasured int   `json:"decisions_measured"`
	MedianDecisionMS  int64 `json:"median_decision_ms"`
	// SlowestDecisionMS rather than a mean. A mean hides the turn that took
	// eight seconds, which is the one the candidate noticed.
	SlowestDecisionMS int64 `json:"slowest_decision_ms"`

	// ModelEndDidNotSeal is the condition the epic asks for by name: the
	// interviewer asked to end and something else sealed the session. Before
	// ICT-10 a model returning [END] stopped the agent without sealing, and
	// the session expired later as though the candidate had walked away.
	// Recorded rather than inferred, because inferring it from "expired with
	// an interviewer nearby" is a guess.
	ModelEndDidNotSeal bool `json:"model_end_did_not_seal"`
}

// FinalsPerAnswer is how many recognition finals the average answer took.
//
// Zero when nothing was said, rather than a division by zero: a candidate who
// joined and left says nothing about the loop's quality and must not crash the
// measurement on the way to saying so.
func (m LoopMetrics) FinalsPerAnswer() float64 {
	if m.CandidateTurns == 0 {
		return 0
	}
	return float64(m.CandidateFinalSegments) / float64(m.CandidateTurns)
}

// MeasureLoop derives one session's measurement from its accepted events.
func MeasureLoop(inputs LoopInputs, events []ControlEvent) LoopMetrics {
	metrics := LoopMetrics{
		SessionID: inputs.SessionID, Mode: inputs.Mode,
		Shape: inputs.Shape, PlanReference: inputs.PlanReference,
		PlanDigest: inputs.PlanDigest, SealedBy: inputs.SealedBy,
	}

	var latencies []int64
	var endRequested bool
	var firstMS, lastMS, pausedAtMS, disconnectedMS int64

	for _, event := range events {
		milliseconds := event.OccurredAt.UnixMilli()
		if firstMS == 0 {
			firstMS = milliseconds
		}
		lastMS = milliseconds

		switch event.Type {
		case "transcript.segment.final", "transcript.segment.corrected":
			switch speaker, _ := speakerOf(event.Payload); speaker {
			case "interviewer":
				metrics.QuestionsAsked++
			case "candidate":
				metrics.CandidateFinalSegments++
			}

		case "turn.boundary":
			boundary := decodeBoundary(event.Payload)
			if boundary.Speaker == "candidate" {
				metrics.CandidateTurns++
				break
			}
			if boundary.LatencyMS > 0 {
				latencies = append(latencies, boundary.LatencyMS)
			}
			// The version the agent recorded is what actually served this
			// session, which is not always what was configured when somebody
			// later asks. A fallback question is marked in the same field,
			// because the agent had nothing else to say about it.
			if version := boundary.ModelVersion; version != "" {
				if base, isFallback := strings.CutSuffix(version, "/fallback"); isFallback {
					metrics.FallbackQuestions++
					version = base
				}
				if metrics.ModelVersion == "" {
					metrics.ModelVersion = version
				}
			}

		case "interruption":
			metrics.Interruptions++

		case "connection.lost":
			if pausedAtMS == 0 {
				pausedAtMS = milliseconds
			}

		case "connection.established", "connection.resumed":
			if pausedAtMS != 0 {
				disconnectedMS += milliseconds - pausedAtMS
				pausedAtMS = 0
			}

		case "interviewer.end_requested":
			endRequested = true
		}
	}

	// The same clock the fold keeps: elapsed less time spent disconnected,
	// because reconnecting is the platform's problem and never the
	// candidate's.
	if pausedAtMS != 0 {
		disconnectedMS += lastMS - pausedAtMS
	}
	if active := lastMS - firstMS - disconnectedMS; active > 0 {
		metrics.ActiveSeconds = int(active / 1000)
	}

	metrics.DecisionsMeasured = len(latencies)
	if len(latencies) > 0 {
		sort.Slice(latencies, func(a, b int) bool { return latencies[a] < latencies[b] })
		metrics.MedianDecisionMS = latencies[(len(latencies)-1)/2]
		metrics.SlowestDecisionMS = latencies[len(latencies)-1]
	}

	metrics.ModelEndDidNotSeal = endRequested &&
		inputs.SealedBy != "" && inputs.SealedBy != SealByInterviewer
	return metrics
}

// boundary is what a turn.boundary event carries about a decision.
type boundary struct {
	Speaker      string `json:"speaker"`
	LatencyMS    int64  `json:"latency_ms"`
	ModelVersion string `json:"model_version"`
}

// decodeBoundary reads a boundary payload, answering the zero value for one
// it cannot read.
//
// Silent rather than an error: a malformed payload costs one measurement, and
// failing the whole measurement over it would lose every other session's
// numbers to one bad row.
func decodeBoundary(payload json.RawMessage) boundary {
	var decoded boundary
	if len(payload) == 0 {
		return decoded
	}
	_ = json.Unmarshal(payload, &decoded)
	return decoded
}
