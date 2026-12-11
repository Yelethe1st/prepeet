//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// A retake, end to end under the structured controller (PRC-03).
//
// The review asked for exactly this: a retake run by the controller as one
// question and one answer, with the closing disclosure still owed and given,
// and nothing the parent interview owed left behind to be closed as unreached
// when the retake ends. Every step goes through the adapter the internal
// endpoints call, against real PostgreSQL, in the order a driving agent takes
// them.

const retakenQuestion = "Tell me about a time you changed a design after it shipped."

func retakeUnderController(t *testing.T) (interviewAdapter, interview.Session) {
	t.Helper()
	n := gateFixture.Add(1)
	session := connected(t, briefSessionWith(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": publishObligatedPlan(t, fmt.Sprintf("2.95%d.0", n))},
		{"artifact_type": "catalogue", "digest": publishCatalogue(t, fmt.Sprintf("9.95%d.0", n), "Senior Backend Engineer")},
	}, map[string]any{
		"minutes": interview.RedoMinutes,
		"redo_of": map[string]any{
			"session_id": id.New().String(), "sequence": 3, "question": retakenQuestion,
		},
	}))
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	return interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		completer: interview.NewCompleter(store),
		rollout:   drivingRollout(),
	}, session
}

func projectRetake(t *testing.T, adapter interviewAdapter, session interview.Session) map[string]any {
	t.Helper()
	document, err := adapter.ControllerContext(context.Background(), session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	encoded, _ := json.Marshal(document)
	var generic map[string]any
	if err := json.Unmarshal(encoded, &generic); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	return generic
}

// sayAccepted speaks an accepted directive the way the agent does: started,
// the words as a final segment tagged with the action, then completed.
func sayAccepted(t *testing.T, adapter interviewAdapter, session interview.Session, directiveID, text, action, obligation string) {
	t.Helper()
	ctx := context.Background()
	if _, err := adapter.ReportSpeech(ctx, session.ID, session.CandidateID, directiveID, "started", ""); err != nil {
		t.Fatalf("starting speech: %v", err)
	}
	fields := map[string]any{
		"speaker": "interviewer", "text": text, "start_ms": 0, "end_ms": 1000,
		"confidence": 1, "action": action,
		"words": []map[string]any{{"w": text, "start_ms": 0, "end_ms": 1000, "confidence": 1}},
	}
	if obligation != "" {
		fields["obligation_id"] = obligation
	}
	payload, _ := json.Marshal(fields)
	if _, err := adapter.events.IngestAsService(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID,
		[]interview.ControlEvent{
			{EventID: id.New().String(), Type: "transcript.segment.final", Payload: payload, OccurredAt: time.Now().UTC()},
			{EventID: id.New().String(), Type: "turn.boundary", Payload: json.RawMessage(`{"speaker":"interviewer"}`), OccurredAt: time.Now().UTC()},
		}); err != nil {
		t.Fatalf("ingesting what was said: %v", err)
	}
	if _, err := adapter.ReportSpeech(ctx, session.ID, session.CandidateID, directiveID, "completed", text); err != nil {
		t.Fatalf("completing speech: %v", err)
	}
}

func submit(t *testing.T, adapter interviewAdapter, session interview.Session, document map[string]any,
	action interview.ActionKind, content, obligation string) (string, string) {
	t.Helper()
	proposal := proposalAgainst(document, content)
	proposal.Action = string(action)
	proposal.ObligationID = obligation
	outcome, err := adapter.SubmitProposal(context.Background(), session.ID, session.CandidateID, proposal)
	if err != nil {
		t.Fatalf("submitting %s: %v", action, err)
	}
	if outcome.Directive == nil {
		return "", outcome.ReasonCode
	}
	return outcome.Directive.DirectiveID, ""
}

func TestARetakeRunsUnderTheControllerAsOneQuestionAndOneAnswer(t *testing.T) {
	ctx := context.Background()
	adapter, session := retakeUnderController(t)

	// The plan the controller runs is the retake's: one question, the
	// parent's disclosures, the question itself as the opening's fallback,
	// and no coverage owed.
	document := projectRetake(t, adapter, session)
	if coverage, _ := document["coverage"].([]any); len(coverage) != 0 {
		t.Fatalf("a retake owes coverage: %v", coverage)
	}
	fallbacks, _ := document["fallbacks"].(map[string]any)
	if fallbacks["opening"] != retakenQuestion {
		t.Fatalf("opening fallback = %v; a provider failure would ask something else", fallbacks["opening"])
	}
	owed, _ := document["obligations_owed"].([]any)
	if len(owed) != 2 {
		t.Fatalf("owed = %v, want the recording reminder and the completion explanation", owed)
	}
	reminder := owed[0].(map[string]any)["text"].(string)

	// The recording reminder first, in its pinned words.
	directive, refused := submit(t, adapter, session, document, interview.ActionGiveObligedDisclosure, reminder, "recording-reminder")
	if directive == "" {
		t.Fatalf("the reminder was refused: %s", refused)
	}
	sayAccepted(t, adapter, session, directive, reminder, "give_obliged_disclosure", "recording-reminder")

	// A paraphrase of the question is refused by name; the original words,
	// introduced the way the agent introduces them, are accepted.
	document = projectRetake(t, adapter, session)
	if _, refused := submit(t, adapter, session, document, interview.ActionAskQuestion,
		"Tell me about a design you changed once it was live.", ""); refused != interview.RefusalRetakeQuestionNotVerbatim {
		t.Fatalf("a paraphrase was answered %q", refused)
	}
	asked := "Let us take that one again. " + retakenQuestion
	directive, refused = submit(t, adapter, session, document, interview.ActionAskQuestion, asked, "")
	if directive == "" {
		t.Fatalf("the original question was refused: %s", refused)
	}
	sayAccepted(t, adapter, session, directive, asked, "ask_question", "")

	// The candidate answers.
	answer, _ := json.Marshal(map[string]any{
		"speaker": "candidate", "text": "We rolled the cache back a week after launch and rebuilt it.",
		"start_ms": 2000, "end_ms": 9000, "confidence": 0.95,
		"words": []map[string]any{{"w": "We", "start_ms": 2000, "end_ms": 2100, "confidence": 0.95}},
	})
	if _, err := adapter.events.IngestAsService(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID,
		[]interview.ControlEvent{
			{EventID: id.New().String(), Type: "transcript.segment.final", Payload: answer, OccurredAt: time.Now().UTC()},
			{EventID: id.New().String(), Type: "turn.boundary", Payload: json.RawMessage(`{"speaker":"candidate"}`), OccurredAt: time.Now().UTC()},
		}); err != nil {
		t.Fatalf("ingesting the answer: %v", err)
	}

	// One question means one: neither a second question nor a probe of the
	// answer is admitted, and the interview may not end while the completion
	// explanation is owed.
	document = projectRetake(t, adapter, session)
	if directive, _ := submit(t, adapter, session, document, interview.ActionAskQuestion, asked, ""); directive != "" {
		t.Fatal("a second question was admitted into a retake")
	}
	document = projectRetake(t, adapter, session)
	if _, refused := submit(t, adapter, session, document, interview.ActionEndSession, "", ""); refused != interview.RefusalObligationOwed {
		t.Fatalf("ending before the completion explanation was answered %q", refused)
	}

	// The closing disclosure, then the seal a retake ends with.
	document = projectRetake(t, adapter, session)
	owed, _ = document["obligations_owed"].([]any)
	if len(owed) != 1 || owed[0].(map[string]any)["id"] != "completion-explanation" {
		t.Fatalf("owed before closing = %v", owed)
	}
	closing := owed[0].(map[string]any)["text"].(string)
	directive, refused = submit(t, adapter, session, document, interview.ActionGiveObligedDisclosure, closing, "completion-explanation")
	if directive == "" {
		t.Fatalf("the completion explanation was refused: %s", refused)
	}
	sayAccepted(t, adapter, session, directive, closing, "give_obliged_disclosure", "completion-explanation")

	store := interview.NewStore(usagePool)
	running, err := store.Get(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if _, err := store.Transition(ctx, running, interview.StateInProgress, interview.Effects{},
		interview.Actor{ID: session.CandidateID, Type: "user"}); err != nil {
		t.Fatalf("to in_progress: %v", err)
	}
	if _, err := adapter.EndAsService(ctx, session.ID, session.CandidateID, "retake"); err != nil {
		t.Fatalf("sealing the retake: %v", err)
	}

	// Nothing owed, nothing closed as unreached: the parent's coverage was
	// never the retake's to owe.
	events, err := adapter.events.Replay(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		t.Fatalf("replaying: %v", err)
	}
	for _, event := range events {
		if event.Type == "runtime.coverage.updated" {
			t.Fatalf("a retake recorded coverage at its close: %s", event.Payload)
		}
	}
	document = projectRetake(t, adapter, session)
	if owed, _ := document["obligations_owed"].([]any); len(owed) != 0 {
		t.Fatalf("a sealed retake still owes %v", owed)
	}
}

// The same parent plan, without redo_of, is still the full interview: the
// retake derivation must not leak into an ordinary session.
func TestAnOrdinarySessionOnTheSamePlanStillOwesItsCoverage(t *testing.T) {
	n := gateFixture.Add(1)
	session := connected(t, briefSession(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": publishObligatedPlan(t, fmt.Sprintf("2.96%d.0", n))},
		{"artifact_type": "catalogue", "digest": publishCatalogue(t, fmt.Sprintf("9.96%d.0", n), "Senior Backend Engineer")},
	}))
	adapter, _ := retakeUnderController(t)
	document := projectRetake(t, adapter, session)
	if coverage, _ := document["coverage"].([]any); len(coverage) == 0 {
		t.Fatal("an ordinary session lost its coverage")
	}
}
