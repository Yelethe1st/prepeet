package candidate_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// What an evidence bank example must be before it is stored (PRO-05).
//
// A title is the one thing required, because a half-written example is a
// normal state and refusing it would lose the half. Everything is bounded,
// so a pasted document cannot become an example.

func TestAnExampleNeedsOnlyATitle(t *testing.T) {
	example, err := candidate.NewExample(candidate.ExampleInput{Title: "  Duplicate orders  "})
	if err != nil {
		t.Fatalf("a draft with only a title was refused: %v", err)
	}
	if example.Title != "Duplicate orders" {
		t.Fatalf("title = %q, want it trimmed", example.Title)
	}
	if !example.Draft() {
		t.Fatal("an example with no STAR parts is not a draft")
	}
}

func TestAnExampleWithEveryPartIsNotADraft(t *testing.T) {
	example, err := candidate.NewExample(candidate.ExampleInput{
		Title: "Tracking rewrite", Competency: "Systems design",
		Situation: "s", Task: "t", Action: "a", Result: "r",
	})
	if err != nil {
		t.Fatal(err)
	}
	if example.Draft() {
		t.Fatal("a complete example reads as a draft")
	}
}

func TestAnExampleIsRefusedWhenItCannotBeStored(t *testing.T) {
	long := strings.Repeat("x", 2001)
	for name, input := range map[string]candidate.ExampleInput{
		"no title":        {Title: "   "},
		"long title":      {Title: strings.Repeat("t", 121)},
		"long situation":  {Title: "t", Situation: long},
		"long task":       {Title: "t", Task: long},
		"long action":     {Title: "t", Action: long},
		"long result":     {Title: "t", Result: long},
		"long competency": {Title: "t", Competency: strings.Repeat("c", 121)},
	} {
		if _, err := candidate.NewExample(input); !errors.Is(err, candidate.ErrExampleInvalid) {
			t.Errorf("%s: err = %v, want ErrExampleInvalid", name, err)
		}
	}
}
