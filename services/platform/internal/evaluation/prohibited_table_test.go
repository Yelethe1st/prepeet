package evaluation_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// The prohibited-inference vocabulary, written down once so the validator
// in Go and the pre-check in Python refuse the same words.
//
// Python checks a model's explanation before the RPC answers, so a
// refusal costs a fallback rather than a round trip; Go checks it again
// before anything is stored, because Python is not a trust boundary. Two
// lists drift, and the list that drifts is the one that lets "credible"
// through on one side and refuses it on the other.
//
// Regenerate with: go test ./internal/evaluation/ -run ProhibitedTable -update-prohibited

var updateProhibitedTable = flag.Bool("update-prohibited", false, "rewrite the prohibited inference table")

const prohibitedTablePath = "../../../../packages/contracts/interaction/prohibited-inferences.json"

type prohibitedTable struct {
	Generator     string              `json:"generator"`
	NonNegotiable []string            `json:"non_negotiable"`
	Vocabulary    map[string][]string `json:"vocabulary"`
}

func TestProhibitedTableMatchesTheSharedFile(t *testing.T) {
	table := prohibitedTable{
		Generator: "services/platform/internal/evaluation/prohibited_table_test.go; " +
			"regenerate with go test ./internal/evaluation/ -run ProhibitedTable -update-prohibited",
		NonNegotiable: evaluation.NonNegotiableProhibitions(),
		Vocabulary:    map[string][]string{},
	}
	for _, inference := range evaluation.ProhibitedInferences() {
		table.Vocabulary[inference] = evaluation.ProhibitedVocabulary(inference)
	}
	rendered, err := json.MarshalIndent(table, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	rendered = append(rendered, '\n')
	path := filepath.Clean(prohibitedTablePath)
	if *updateProhibitedTable {
		if err := os.WriteFile(path, rendered, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the shared table: %v; regenerate with -update-prohibited", err)
	}
	if string(onDisk) != string(rendered) {
		t.Fatal("the shared prohibited-inference table disagrees with the vocabulary; regenerate with -update-prohibited")
	}
}
