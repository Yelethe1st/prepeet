package interview_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-03: measure the loop before replacing it.
//
// Without these numbers ICT-14's rollout has nothing to compare against and
// no way to say the controller is better than what it replaced. "It feels
// more natural" is not a rollout gate, and the alternative to measuring first
// is discovering the regression from a candidate complaint.
//
// Everything here is derived from events the session already holds, so the
// measurement adds no new writes to the live path and cannot itself be the
// thing that fails an interview. And it carries no transcript content: a test
// below reads the whole derived document looking for the words the candidate
// said.

// measured is one full interview's events, with two answers, a fallback
// question, an interruption and the latencies the agent recorded.
func measured() []interview.ControlEvent {
	return []interview.ControlEvent{
		at(1, "connection.established", `{}`, 0),
		at(2, "transcript.segment.final",
			`{"speaker":"interviewer","text":"Tell me about a system you designed."}`, 2*time.Second),
		at(3, "turn.boundary",
			`{"speaker":"interviewer","latency_ms":900,"model_version":"anthropic:claude"}`, 4*time.Second),
		// One answer, recognized as three finals, which is what a provider
		// does to somebody who pauses to think.
		at(4, "transcript.segment.final",
			`{"speaker":"candidate","text":"I led the booking rebuild."}`, 20*time.Second),
		at(5, "transcript.segment.final",
			`{"speaker":"candidate","text":"We split the read path"}`, 24*time.Second),
		at(6, "transcript.segment.final",
			`{"speaker":"candidate","text":"from the write path."}`, 27*time.Second),
		at(7, "turn.boundary", `{"speaker":"candidate"}`, 28*time.Second),

		at(8, "transcript.segment.final",
			`{"speaker":"interviewer","text":"What did you trade off?"}`, 30*time.Second),
		at(9, "turn.boundary",
			`{"speaker":"interviewer","latency_ms":2400,"model_version":"anthropic:claude/fallback"}`, 32*time.Second),
		at(10, "transcript.segment.final",
			`{"speaker":"candidate","text":"Consistency, for read latency."}`, 50*time.Second),
		at(11, "turn.boundary", `{"speaker":"candidate"}`, 52*time.Second),

		at(12, "connection.lost", `{}`, 60*time.Second),
		at(13, "connection.resumed", `{}`, 130*time.Second),
		at(14, "interruption", `{"cause":"connection_lost","duration_ms":70000}`, 130*time.Second),
		at(15, "session.leave", `{}`, 200*time.Second),
	}
}

func TestTheLoopIsMeasuredFromWhatTheSessionAlreadyHolds(t *testing.T) {
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", Shape: "shape_technical",
		PlanReference: "plan/shape_technical", PlanDigest: "sha256:plan",
		SealedBy: interview.SealByCandidate,
	}, measured())

	if metrics.QuestionsAsked != 2 {
		t.Fatalf("questions = %d", metrics.QuestionsAsked)
	}
	if metrics.CandidateTurns != 2 {
		t.Fatalf("turns = %d", metrics.CandidateTurns)
	}
	// Four candidate finals across two answers: the number that says whether
	// treating one final as a completed turn was costing questions.
	if metrics.CandidateFinalSegments != 4 {
		t.Fatalf("finals = %d", metrics.CandidateFinalSegments)
	}
	if metrics.FinalsPerAnswer() != 2.0 {
		t.Fatalf("finals per answer = %v", metrics.FinalsPerAnswer())
	}
	// One of the two questions came from the fallback list, which is a
	// degraded interview and has to be countable as one.
	if metrics.FallbackQuestions != 1 {
		t.Fatalf("fallbacks = %d", metrics.FallbackQuestions)
	}
	if metrics.Interruptions != 1 {
		t.Fatalf("interruptions = %d", metrics.Interruptions)
	}
	// Active time excludes the seventy seconds spent disconnected, as the
	// fold computes it: the candidate is not charged for the network.
	if metrics.ActiveSeconds != 130 {
		t.Fatalf("active seconds = %d", metrics.ActiveSeconds)
	}
}

func TestDecisionLatencyIsSummarisedRatherThanAveraged(t *testing.T) {
	// A mean hides the turn that took eight seconds, which is the one the
	// candidate noticed. The slowest decision is the one worth alerting on.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
	}, measured())

	if metrics.DecisionsMeasured != 2 {
		t.Fatalf("decisions = %d", metrics.DecisionsMeasured)
	}
	if metrics.SlowestDecisionMS != 2400 {
		t.Fatalf("slowest = %dms", metrics.SlowestDecisionMS)
	}
	if metrics.MedianDecisionMS != 900 {
		t.Fatalf("median = %dms", metrics.MedianDecisionMS)
	}
}

func TestAModelDrivenEndThatDidNotSealIsItsOwnCondition(t *testing.T) {
	// The condition the epic asks for by name. Before ICT-10 a model
	// returning [END] stopped Python without sealing anything, and the
	// session then expired later as though the candidate had walked away.
	// Inferring it from "expired with an interviewer nearby" would be a
	// guess; recording it is not.
	events := append(measured(), at(16, "interviewer.end_requested",
		`{"reason":"interviewer"}`, 205*time.Second))

	unsealed := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByGraceExpiry,
	}, events)
	if !unsealed.ModelEndDidNotSeal {
		t.Fatal("an interviewer that asked to end and a session that expired anyway looks fine")
	}

	// And the ordinary case, where the request and the seal agree.
	sealed := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByInterviewer,
	}, events)
	if sealed.ModelEndDidNotSeal {
		t.Fatal("an interviewer-sealed session was recorded as an unsealed model end")
	}

	// A session where nobody asked is not one where the ask failed.
	quiet := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByGraceExpiry,
	}, measured())
	if quiet.ModelEndDidNotSeal {
		t.Fatal("a session the interviewer never tried to end was counted as a failed end")
	}
}

func TestTheMeasurementCarriesTheBoundaryItBelongsTo(t *testing.T) {
	// ICT-14 compares the controller against the loop it replaces per
	// boundary, so a number with no boundary on it cannot answer the
	// question the rollout exists to ask.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "screening", Shape: "shape_screen",
		PlanReference: "plan/shape_screen", PlanDigest: "sha256:screen",
		SealedBy: interview.SealByCandidate,
	}, measured())

	if metrics.Mode != "screening" || metrics.Shape != "shape_screen" {
		t.Fatalf("boundary = %+v", metrics)
	}
	if metrics.PlanDigest != "sha256:screen" {
		t.Fatalf("plan digest = %q", metrics.PlanDigest)
	}
	// The model that ran it, from the turns rather than from configuration:
	// what a session was actually served by is not always what was
	// configured when somebody later asks.
	if metrics.ModelVersion != "anthropic:claude" {
		t.Fatalf("model = %q", metrics.ModelVersion)
	}
}

func TestTheMeasurementCarriesNoTranscriptContent(t *testing.T) {
	// Metrics leave the tenant boundary in dashboards and alerts. Counts,
	// durations and identifiers can go there; what somebody said in an
	// interview cannot, and the way that leaks is a field added later that
	// nobody thought of as content.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByCandidate,
	}, measured())

	body, err := json.Marshal(metrics)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	for _, said := range []string{
		"booking", "read path", "Consistency", "trade off", "Tell me about",
	} {
		if strings.Contains(strings.ToLower(string(body)), strings.ToLower(said)) {
			t.Fatalf("the measurement carries %q from the transcript: %s", said, body)
		}
	}
}

func TestAnInterviewWithNothingInItMeasuresAsEmptyRatherThanFailing(t *testing.T) {
	// A candidate who joined and left says nothing about the loop's quality
	// and must not divide by zero on the way to saying so.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByGraceExpiry,
	}, nil)

	if metrics.QuestionsAsked != 0 || metrics.CandidateTurns != 0 {
		t.Fatalf("metrics = %+v", metrics)
	}
	if metrics.FinalsPerAnswer() != 0 {
		t.Fatalf("finals per answer = %v with no answers", metrics.FinalsPerAnswer())
	}
	if metrics.MedianDecisionMS != 0 || metrics.SlowestDecisionMS != 0 {
		t.Fatalf("latency from no decisions: %+v", metrics)
	}
}
