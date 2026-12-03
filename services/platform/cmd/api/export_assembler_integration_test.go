//go:build integration

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// SEC-05's first box against real PostgreSQL: the copy carries the person's
// account, their sessions with what was said in them, and for a screening
// interview the disclosures and consents they gave and the result at the
// level their campaign permits. And it carries nobody else's.

func testAssembler() exportAssembler {
	practice := liveAdapter()
	practice.results = evaluation.NewStore(usagePool)
	candidateStore := candidate.NewStore(usagePool)
	return exportAssembler{
		identity:   identity.NewService(identity.NewRepository(usagePool), time.Now),
		profiles:   candidate.NewService(candidateStore),
		examples:   candidateStore,
		documents:  candidate.NewDocuments(candidateStore, nil, outbox.New(usagePool)),
		history:    progression.NewStore(usagePool),
		sessions:   interview.NewStore(usagePool),
		events:     interview.NewEvents(interview.NewStore(usagePool)),
		practice:   practice,
		screening:  consentAdapterWithResults(),
		recruiting: recruiting.NewStore(usagePool),
		requests:   privacy.NewStore(usagePool),
		now:        time.Now,
	}
}

// consentAdapterWithResults is the screening adapter with the evaluation
// store its result read needs.
func consentAdapterWithResults() screeningAdapter {
	adapter := consentAdapter()
	adapter.results = evaluation.NewStore(usagePool)
	return adapter
}

func decodeExport(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("the export is not JSON: %v", err)
	}
	return out
}

func TestTheCopyCarriesAScreeningInterviewWithItsConsentsAndPermittedResult(t *testing.T) {
	ctx := context.Background()
	setup, sessionID := startedScreening(t)
	_, otherSession := startedScreening(t)

	body, err := testAssembler().Assemble(ctx, setup.candidate)
	if err != nil {
		t.Fatalf("assembling: %v", err)
	}
	export := decodeExport(t, body)
	if export["format"] != exportFormat {
		t.Fatalf("format = %v", export["format"])
	}
	account := export["account"].(map[string]any)
	if account["id"] != setup.candidate || !strings.HasPrefix(account["email"].(string), "consent-") {
		t.Fatalf("account = %v", account)
	}

	screening := export["screening"].([]any)
	if len(screening) != 1 {
		t.Fatalf("screening sections = %d, want exactly this person's one", len(screening))
	}
	section := screening[0].(map[string]any)
	if section["session"].(map[string]any)["id"] != sessionID {
		t.Fatalf("section = %v", section)
	}
	if strings.Contains(string(body), otherSession) {
		t.Fatal("another candidate's interview is in this person's copy")
	}
	consents := section["consent_decisions"].([]any)
	if len(consents) == 0 {
		t.Fatalf("the consent the gate recorded is missing: %v", section)
	}
	if len(section["disclosures_accepted"].([]any)) != 1 {
		t.Fatalf("disclosures = %v", section["disclosures_accepted"])
	}
	result := section["result"].(map[string]any)
	if _, has := result["disclosure"]; !has {
		t.Fatalf("result = %v, want it filtered to a disclosure level", result)
	}
	if notes := export["not_included"].([]any); len(notes) == 0 {
		t.Fatal("the copy does not say what it leaves out")
	}
}

func TestTheCopyCarriesWhatWasSaidInAPracticeInterview(t *testing.T) {
	ctx := context.Background()
	practice := agentSession(t, "practice")
	ack, err := liveAdapter().IngestEvents(ctx, agentCandidate, practice.ID, practice.ConnectionEpoch, []api.ControlEventIn{{
		EventID: id.New().String(), Sequence: 1, Type: "transcript.segment.final",
		Payload: json.RawMessage(`{"speaker":"candidate","text":"I would shard by tenant.",
			"start_ms":0,"end_ms":1800,"confidence":0.9,
			"words":[{"w":"I","start_ms":0,"end_ms":100,"confidence":0.9}]}`),
		OccurredAt: time.Now(),
	}})
	if err != nil || ack.Accepted != 1 {
		t.Fatalf("ingesting: %+v %v", ack, err)
	}

	body, err := testAssembler().Assemble(ctx, agentCandidate)
	if err != nil {
		t.Fatalf("assembling: %v", err)
	}
	export := decodeExport(t, body)
	sessions := export["practice"].(map[string]any)["sessions"].([]any)
	for _, raw := range sessions {
		session := raw.(map[string]any)
		if session["id"] != practice.ID {
			continue
		}
		transcript := session["transcript"].([]any)
		if len(transcript) != 1 || transcript[0].(map[string]any)["text"] != "I would shard by tenant." {
			t.Fatalf("transcript = %v", transcript)
		}
		return
	}
	t.Fatalf("the practice session %s is not in the copy", practice.ID)
}
