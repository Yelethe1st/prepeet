package main

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/platform/realtime"
)

// The enforcement seam: the catalogue's refusals become the API's field
// errors with nothing dropped and nothing renamed. The catalogue's own rules
// are its package's suite; the store's behaviour is the interview suite's.

func TestSelectionErrorsCarryEveryRefusal(t *testing.T) {
	catalogue, err := catalog.Parse(json.RawMessage(`{
		"disciplines": [{"id": "d", "name": "D"}],
		"shapes": [{"id": "s", "name": "S", "description": "x", "minutes": [15]}],
		"personas": [{"id": "p", "name": "P", "style": "s", "voice": "v", "description": "x", "best_for": "b", "shapes": []}],
		"roles": [{"id": "r", "discipline": "d", "title": "T", "organisation": "O", "competencies": [], "shapes": ["s"]}]
	}`))
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}

	refused := selectionErrors(catalogue, api.InterviewSelection{
		Discipline: "d", Role: "r", Shape: "s", Minutes: 99, Persona: "ghost",
	})
	if refused == nil {
		t.Fatal("an invalid selection passed")
	}
	if len(refused.Fields) != 2 {
		t.Fatalf("refusals = %+v, want minutes and persona", refused.Fields)
	}
	byField := map[string]string{}
	for _, field := range refused.Fields {
		byField[field.Field] = field.Code
	}
	if byField["minutes"] != "DURATION_NOT_OFFERED" || byField["persona"] != "PERSONA_UNKNOWN" {
		t.Fatalf("codes = %v", byField)
	}

	if valid := selectionErrors(catalogue, api.InterviewSelection{
		Discipline: "d", Role: "r", Shape: "s", Minutes: 15, Persona: "p",
	}); valid != nil {
		t.Fatalf("a valid selection was refused: %+v", valid)
	}
}

// The grant the browser carries is also the instruction that sends the
// interviewer, so this asserts the adapter asks for one. It is the seam where
// a session stopped being an interview: the token minted here named no agent,
// the SFU dispatched nobody, and the candidate joined a room that stayed empty
// however healthy every other part of the stack looked.
func TestTheJoinGrantSendsTheInterviewerIntoTheRoom(t *testing.T) {
	grants, err := realtime.NewGrants(realtime.Config{
		URL: "wss://rtc.local", APIKey: "devkey", APISecret: "a-secret-of-sufficient-length",
	})
	if err != nil {
		t.Fatalf("NewGrants: %v", err)
	}

	grant, err := grantsPort{grants: grants}.MintJoin("ses_1", "usr_1", time.Minute)
	if err != nil {
		t.Fatalf("MintJoin: %v", err)
	}

	claims := claimsOf(t, grant.Token)
	config, ok := claims["roomConfig"].(map[string]any)
	if !ok {
		t.Fatalf("no roomConfig in %v; nobody is dispatched and the room stays empty", claims)
	}
	agents, ok := config["agents"].([]any)
	if !ok || len(agents) != 1 {
		t.Fatalf("agents = %v, want exactly one", config["agents"])
	}
	agent, _ := agents[0].(map[string]any)
	if agent["agentName"] != interviewerAgent {
		t.Fatalf("agentName = %v, want %q", agent["agentName"], interviewerAgent)
	}
}

// claimsOf decodes the token's claims the way the SFU will, without trusting
// the struct we just built to describe what we actually signed.
func claimsOf(t *testing.T, token string) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decoding claims: %v", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("claims: %v", err)
	}
	return claims
}
