//go:build integration

package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// PRO-05's evidence bank through the adapter the API serves, against real
// PostgreSQL: the owner writes, edits and deletes; a refusal carries the
// rule's own words; and the data export carries every example.

func bankAdapter() evidenceBankAdapter {
	return evidenceBankAdapter{store: candidate.NewStore(usagePool)}
}

func TestTheOwnerWritesEditsAndDeletesAnExample(t *testing.T) {
	ctx := context.Background()
	owner := freshCandidate(t)
	bank := bankAdapter()

	created, err := bank.CreateExample(ctx, owner, api.EvidenceExampleInput{Title: "Duplicate orders", Situation: "It broke."})
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if !created.Draft || created.ID == "" {
		t.Fatalf("created = %+v; a half-written example is a draft", created)
	}
	finished, err := bank.UpdateExample(ctx, owner, created.ID, api.EvidenceExampleInput{
		Title: "Duplicate orders", Situation: "It broke.", Task: "Fix it.", Action: "I fixed it.", Result: "It held.",
	})
	if err != nil || finished.Draft {
		t.Fatalf("finished = %+v, %v", finished, err)
	}
	listed, err := bank.Examples(ctx, owner)
	if err != nil || len(listed) != 1 || listed[0].Result != "It held." {
		t.Fatalf("listed = %+v, %v", listed, err)
	}

	stranger := freshCandidate(t)
	if err := bank.DeleteExample(ctx, stranger, created.ID); !errors.Is(err, api.ErrEvidenceExampleMissing) {
		t.Fatalf("a stranger's delete = %v", err)
	}
	if _, err := bank.UpdateExample(ctx, stranger, created.ID, api.EvidenceExampleInput{Title: "mine now"}); !errors.Is(err, api.ErrEvidenceExampleMissing) {
		t.Fatalf("a stranger's edit = %v", err)
	}
	if err := bank.DeleteExample(ctx, owner, created.ID); err != nil {
		t.Fatalf("deleting: %v", err)
	}
	if listed, _ := bank.Examples(ctx, owner); len(listed) != 0 {
		t.Fatalf("still listed: %+v", listed)
	}
}

func TestARefusedExampleSaysWhy(t *testing.T) {
	_, err := bankAdapter().CreateExample(context.Background(), freshCandidate(t), api.EvidenceExampleInput{Title: "  "})
	if !errors.Is(err, api.ErrEvidenceExampleInvalid) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "an example needs a short title") || strings.Contains(err.Error(), "candidate:") {
		t.Fatalf("the reason is not the rule's own words: %v", err)
	}
}

func TestTheCopyCarriesTheEvidenceBank(t *testing.T) {
	ctx := context.Background()
	owner := freshCandidate(t)
	if _, err := bankAdapter().CreateExample(ctx, owner, api.EvidenceExampleInput{Title: "Pricing split", Action: "I wrote it up."}); err != nil {
		t.Fatal(err)
	}
	body, err := testAssembler().Assemble(ctx, owner)
	if err != nil {
		t.Fatalf("assembling: %v", err)
	}
	examples, _ := decodeExport(t, body)["evidence_bank"].([]any)
	if len(examples) != 1 {
		t.Fatalf("evidence_bank = %v", decodeExport(t, body)["evidence_bank"])
	}
	example := examples[0].(map[string]any)
	if example["title"] != "Pricing split" || example["action"] != "I wrote it up." {
		t.Fatalf("example = %v", example)
	}
}
