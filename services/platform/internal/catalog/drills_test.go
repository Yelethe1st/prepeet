package catalog_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
)

// Drills as catalogued content (PRC-04's third box).
//
// The drill list was a constant in the web application, which made adding
// one a deployment and made the coaching's drill keys unverifiable against
// anything. Catalogued, the keys the coaching selects can be held to the
// list somebody actually wrote.

func drillDocument(t *testing.T, drills string) json.RawMessage {
	t.Helper()
	return json.RawMessage(`{
		"disciplines":[{"id":"engineering","name":"Engineering"}],
		"shapes":[{"id":"shape_behavioural","name":"Behavioural","minutes":[30]}],
		"personas":[{"id":"ama","name":"Ama"}],
		"roles":[{"id":"backend","discipline":"engineering","title":"Backend",
			"competencies":["Systems design"],"shapes":["shape_behavioural"]}],
		"drills":` + drills + `}`)
}

func TestDrillsAreCataloguedContentWithEverythingNeededToDoThem(t *testing.T) {
	catalogue, err := catalog.Parse(drillDocument(t, `[
		{"id":"headline_first","title":"Headline first","minutes":5,
		 "how":"Say the decision first, then the reasoning.","dimension":"structure"},
		{"id":"playback_and_redo","title":"Playback and redo","minutes":8,
		 "how":"Listen back, then answer again."}
	]`))
	if err != nil {
		t.Fatalf("a coherent catalogue with drills refused: %v", err)
	}
	if len(catalogue.Drills) != 2 {
		t.Fatalf("drills = %+v", catalogue.Drills)
	}
	drill, known := catalogue.Drill("headline_first")
	if !known || drill.Minutes != 5 || drill.How == "" || drill.Dimension != "structure" {
		t.Fatalf("drill = %+v (%v)", drill, known)
	}
	// A drill the coaching never selects on its own has no dimension, and
	// that is not a defect: playback is offered to everybody.
	if unselected, _ := catalogue.Drill("playback_and_redo"); unselected.Dimension != "" {
		t.Fatalf("drill = %+v", unselected)
	}
	if _, known := catalogue.Drill("invented"); known {
		t.Fatal("a drill nobody catalogued answered")
	}
}

func TestACatalogueWithoutDrillsStillServesInterviews(t *testing.T) {
	// Every catalogue authored before drills were content. Parsing must
	// not start refusing them, because a session composed against one
	// still resolves it by digest.
	catalogue, err := catalog.Parse(json.RawMessage(`{
		"disciplines":[{"id":"engineering","name":"Engineering"}],
		"shapes":[{"id":"shape_behavioural","name":"Behavioural","minutes":[30]}],
		"personas":[{"id":"ama","name":"Ama"}],
		"roles":[{"id":"backend","discipline":"engineering","title":"Backend",
			"competencies":["Systems design"],"shapes":["shape_behavioural"]}]}`))
	if err != nil {
		t.Fatalf("a catalogue predating drills refused: %v", err)
	}
	if len(catalogue.Drills) != 0 {
		t.Fatalf("drills = %+v", catalogue.Drills)
	}
}

func TestAnIncoherentDrillIsRefusedAtParse(t *testing.T) {
	cases := map[string]string{
		"a drill with no id":         `[{"id":"","title":"T","minutes":5,"how":"Do it."}]`,
		"a drill with no title":      `[{"id":"d","title":"","minutes":5,"how":"Do it."}]`,
		"a drill nobody can do":      `[{"id":"d","title":"T","minutes":5,"how":""}]`,
		"a drill that takes no time": `[{"id":"d","title":"T","minutes":0,"how":"Do it."}]`,
		"the same drill twice": `[{"id":"d","title":"T","minutes":5,"how":"Do it."},
			{"id":"d","title":"T2","minutes":5,"how":"Do it."}]`,
	}
	for name, drills := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := catalog.Parse(drillDocument(t, drills)); !errors.Is(err, catalog.ErrIncoherent) {
				t.Fatalf("%s = %v, want ErrIncoherent", name, err)
			}
		})
	}
}

func TestTheProposedCatalogueOffersADrillForEveryDimensionTheCoachingSelects(t *testing.T) {
	// The cross-check the constant could never have: every drill key the
	// delivery coaching selects has to be a drill somebody wrote. A key
	// with no drill behind it would render as an empty card, which reads
	// as a bug in the coaching rather than a gap in the content.
	raw, err := os.ReadFile("../../../intelligence/artifacts-proposed/catalogue/catalog@1.1.0.json")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	var envelope struct {
		Type string          `json:"type"`
		Body json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Type != "catalogue" {
		t.Fatalf("envelope: %v (%s)", err, envelope.Type)
	}
	catalogue, err := catalog.Parse(envelope.Body)
	if err != nil {
		t.Fatalf("the proposed catalogue does not parse: %v", err)
	}
	if len(catalogue.Drills) < 8 {
		t.Fatalf("%d drills; the delivery screen offers eight", len(catalogue.Drills))
	}

	// The keys the Python coaching can select, read from its own source
	// rather than restated here: a list restated is a list that drifts.
	coaching, err := os.ReadFile("../../../intelligence/src/prepeet_ai/articulation/coaching.py")
	if err != nil {
		t.Fatalf("reading the coaching: %v", err)
	}
	selected := selectedDrillKeys(string(coaching))
	if len(selected) == 0 {
		t.Fatal("no drill keys were found in the coaching; the reader has drifted from the file")
	}
	for _, key := range selected {
		drill, known := catalogue.Drill(key)
		if !known {
			t.Errorf("the coaching selects drill %q, which the catalogue does not offer", key)
			continue
		}
		if drill.Dimension == "" {
			t.Errorf("drill %q is selected by the coaching and names no dimension, "+
				"so a candidate cannot see which observation chose it", key)
		}
	}
}

// selectedDrillKeys reads the drill key out of each entry in the coaching's
// PRIORITY_COPY table, which is the third element of each tuple.
func selectedDrillKeys(source string) []string {
	block := source
	if start := strings.Index(source, "PRIORITY_COPY"); start >= 0 {
		block = source[start:]
	}
	if end := strings.Index(block, "\nASK_HEADLINE"); end >= 0 {
		block = block[:end]
	}
	keys := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, `"`) || !strings.HasSuffix(trimmed, `",`) {
			continue
		}
		value := strings.Trim(trimmed, `",`)
		// A drill key is a bare identifier; the copy lines are sentences.
		if value == "" || strings.ContainsAny(value, " .,;") {
			continue
		}
		if !seen[value] {
			seen[value] = true
			keys = append(keys, value)
		}
	}
	return keys
}
