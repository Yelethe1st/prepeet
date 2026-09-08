package interview_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The qualification checks, written down once so the suite that demonstrates
// them and the verifier that requires them cannot disagree about their names.
//
// Go verifies a record; Python produces one by running the suite against a
// route. A check the suite does not run is a check no route ever demonstrates,
// and a check the verifier does not require is one a route may fail and still
// be approved. The shared file is asserted from both sides.
//
// Regenerate with: go test ./internal/interview/ -run QualificationTable -update-qualification

var updateQualificationTable = flag.Bool("update-qualification", false, "rewrite the qualification check table")

const qualificationTablePath = "../../../../packages/contracts/interaction/qualification-checks.json"

type qualificationTable struct {
	Generator string   `json:"generator"`
	Checks    []string `json:"checks"`
}

func TestQualificationTableMatchesTheSharedFile(t *testing.T) {
	table := qualificationTable{
		Generator: "services/platform/internal/interview/qualification_table_test.go; " +
			"regenerate with go test ./internal/interview/ -run QualificationTable -update-qualification",
		Checks: interview.QualificationChecks(),
	}
	rendered, err := json.MarshalIndent(table, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	rendered = append(rendered, '\n')
	path := filepath.Clean(qualificationTablePath)
	if *updateQualificationTable {
		if err := os.WriteFile(path, rendered, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the shared table: %v; regenerate with -update-qualification", err)
	}
	if string(onDisk) != string(rendered) {
		t.Fatal("the shared qualification table disagrees with QualificationChecks; regenerate with -update-qualification")
	}
}

func TestAQualificationRecordTheSuiteProducedVerifiesHere(t *testing.T) {
	// The cross-language proof: Python's suite writes this sample from a
	// compliant route, and the verifier that gates a deployment accepts it.
	// A shape the two disagreed about would fail here rather than at the
	// moment somebody tried to qualify a real route.
	body, err := os.ReadFile(filepath.Clean("../../../../packages/contracts/interaction/qualification-sample.json"))
	if err != nil {
		t.Fatalf("reading the sample the suite wrote: %v", err)
	}
	var record interview.QualificationRecord
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if err := interview.VerifyQualification(record); err != nil {
		t.Fatalf("the suite's own compliant record does not verify: %v", err)
	}
}
