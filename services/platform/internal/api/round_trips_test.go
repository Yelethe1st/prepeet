package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// ICT-17 (ADR-0023): the two merged answers that halve the agent's calls to
// the platform on every turn. Both are opt-in, and a request that does not
// ask gets exactly the response it always did.

const roundTripSession = "/api/v1/internal/interviews/00000000-0000-7000-8000-0000000000e1"

func servicePost(t *testing.T, handler http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, roundTripSession+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer agent-secret-agent-secret")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	return recorder
}

func decoded(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding %s: %v", response.Body, err)
	}
	return body
}

func contextReads(interviews *fakeInterviews) int {
	reads := 0
	for _, call := range interviews.users {
		if strings.HasPrefix(call, "context:") {
			reads++
		}
	}
	return reads
}

func TestAServiceBatchThatAsksForTheContextGetsItAfterTheFold(t *testing.T) {
	interviews := &fakeInterviews{ack: api.ControlAck{Epoch: 1, Accepted: 1}}
	handler := serveInterviews(t, interviews)

	asking := strings.Replace(serviceBatch, `"events":`, `"return_context":true,"events":`, 1)
	body := decoded(t, servicePost(t, handler, "/events", asking))

	context, ok := body["context"].(map[string]any)
	if !ok || context["schema_version"] != "controller-context-1" {
		t.Fatalf("context = %v, want the controller context", body["context"])
	}
	// Read after the ingest, so it describes the state the batch left.
	if got := interviews.users; len(got) < 2 || !strings.HasPrefix(got[0], "service:") || !strings.HasPrefix(got[1], "context:") {
		t.Fatalf("calls = %v, want the ingest and then the context read", got)
	}
}

func TestAServiceBatchThatDoesNotAskGetsNoContextAndCostsNoRead(t *testing.T) {
	interviews := &fakeInterviews{ack: api.ControlAck{Epoch: 1, Accepted: 1}}
	handler := serveInterviews(t, interviews)

	body := decoded(t, servicePost(t, handler, "/events", serviceBatch))
	if _, present := body["context"]; present {
		t.Fatalf("an acknowledgment nobody asked a context of carries one: %v", body["context"])
	}
	if reads := contextReads(interviews); reads != 0 {
		t.Fatalf("the context was read %d times for a batch that did not ask", reads)
	}
}

const proposalBody = `{"candidate_id":"00000000-0000-7000-8000-0000000000f9",%s"proposal":{` +
	`"schema_version":"action-proposal-1","proposal_id":"00000000-0000-7000-8000-0000000000b1",` +
	`"connection_epoch":1,"based_on_cursor":4,"expected_state_digest":"sha256:abc",` +
	`"action":"ask_question","stage_id":"competencies","reason_code":"EXPLORE",` +
	`"content":"What did you weigh?","model_provenance":{"route":"interviewer-primary","model":"claude"}}}`

func accepted(claimed *bool) api.ProposalOutcomeView {
	return api.ProposalOutcomeView{
		Result: "accepted",
		Directive: &api.AcceptedDirectiveView{
			DirectiveID: "00000000-0000-7000-8000-0000000000b1", Action: "ask_question",
			StageID: "competencies", Content: "What did you weigh?", Status: "speaking",
		},
		Claimed: claimed,
	}
}

func TestAProposalThatAsksToClaimPassesTheRequestOnAndAnswersTheClaim(t *testing.T) {
	won := true
	interviews := &fakeInterviews{outcome: accepted(&won)}
	handler := serveInterviews(t, interviews)

	body := decoded(t, servicePost(t, handler, "/proposals",
		strings.Replace(proposalBody, "%s", `"claim_for_speech":true,`, 1)))

	if !interviews.proposed.ClaimForSpeech {
		t.Fatal("the request to claim did not reach the flow")
	}
	if body["claimed"] != true {
		t.Fatalf("claimed = %v, want true", body["claimed"])
	}
}

func TestAProposalThatDoesNotAskToClaimIsAnsweredWithoutAClaim(t *testing.T) {
	interviews := &fakeInterviews{outcome: accepted(nil)}
	handler := serveInterviews(t, interviews)

	body := decoded(t, servicePost(t, handler, "/proposals", strings.Replace(proposalBody, "%s", "", 1)))

	if interviews.proposed.ClaimForSpeech {
		t.Fatal("a claim was requested that the agent did not ask for")
	}
	if _, present := body["claimed"]; present {
		t.Fatalf("an outcome nobody asked to claim says claimed=%v", body["claimed"])
	}
}

func TestARefusalCarriesItsExplanationAndWhatWouldHaveBeenAccepted(t *testing.T) {
	// The agent decides again once after a refusal. What it is told is what
	// the model can use: the detail says what was wrong, and the admissible
	// actions say what this moment would take instead.
	interviews := &fakeInterviews{outcome: api.ProposalOutcomeView{
		Result: "refused_terminal", ReasonCode: "PHASE_FORBIDS_ACTION",
		Detail:     "ask_question is not something the interview can do while listening",
		Admissible: []string{"end_session", "wait"},
	}}
	handler := serveInterviews(t, interviews)

	body := decoded(t, servicePost(t, handler, "/proposals", strings.Replace(proposalBody, "%s", "", 1)))

	if body["detail"] != "ask_question is not something the interview can do while listening" {
		t.Fatalf("detail = %v", body["detail"])
	}
	got, _ := body["admissible"].([]any)
	if len(got) != 2 || got[0] != "end_session" || got[1] != "wait" {
		t.Fatalf("admissible = %v, want [end_session wait]", body["admissible"])
	}
}

func TestAnAcceptanceNamesNoAdmissibleActions(t *testing.T) {
	// Present only on a refusal: on an acceptance it would read as a menu
	// offered alongside a decision already made.
	interviews := &fakeInterviews{outcome: accepted(nil)}
	handler := serveInterviews(t, interviews)

	body := decoded(t, servicePost(t, handler, "/proposals", strings.Replace(proposalBody, "%s", "", 1)))

	if _, present := body["admissible"]; present {
		t.Fatalf("an acceptance carries admissible = %v", body["admissible"])
	}
}
