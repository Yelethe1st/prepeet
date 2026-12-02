package recruiting_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
)

// The disclosure a campaign pins, read as a document, and the gate a
// candidate's answers pass before any screening session exists.
//
// Before this, a candidate's answers were stored with every purpose marked
// optional and the interview went ahead whatever they said: MayProceed
// existed and nothing asked it, because no campaign said which purposes it
// asked about.

// disclosureBody is a complete disclosure with one required purpose and one
// optional one, in the shape an employer publishes.
func disclosureBody(t *testing.T, mutate func(map[string]any)) json.RawMessage {
	t.Helper()
	sections := map[string]any{}
	for _, area := range recruiting.RequiredDisclosureAreas() {
		sections[area] = "What the candidate is told about " + area + "."
	}
	document := map[string]any{
		"sections": sections,
		"purposes": []any{
			map[string]any{"name": "interview", "required": true,
				"statement": "I agree to this interview being recorded and reviewed."},
			map[string]any{"name": "model_improvement", "required": false,
				"statement": "Prepeet may use my answers to improve its models."},
		},
	}
	if mutate != nil {
		mutate(document)
	}
	body, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestACompleteDisclosureReadsAsItsPurposes(t *testing.T) {
	disclosure, err := recruiting.ParseDisclosure(disclosureBody(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := []recruiting.Purpose{
		{Name: "interview", Required: true, Statement: "I agree to this interview being recorded and reviewed."},
		{Name: "model_improvement", Statement: "Prepeet may use my answers to improve its models."},
	}
	if len(disclosure.Purposes) != 2 || disclosure.Purposes[0] != want[0] || disclosure.Purposes[1] != want[1] {
		t.Fatalf("purposes = %+v", disclosure.Purposes)
	}
}

func TestADisclosureThatCannotBeShownIsRefused(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]any)
		want   error
	}{
		{"an area missing", func(d map[string]any) {
			delete(d["sections"].(map[string]any), "human_decision_ownership")
		}, recruiting.ErrDisclosureIncomplete},
		{"an area blank", func(d map[string]any) {
			d["sections"].(map[string]any)["retention"] = "   "
		}, recruiting.ErrDisclosureIncomplete},
		{"no purposes", func(d map[string]any) { d["purposes"] = []any{} }, recruiting.ErrDisclosurePurposes},
		{"nothing required", func(d map[string]any) {
			d["purposes"] = []any{map[string]any{"name": "analytics", "required": false}}
		}, recruiting.ErrDisclosurePurposes},
		{"a purpose with no name", func(d map[string]any) {
			d["purposes"] = []any{map[string]any{"name": " ", "required": true}}
		}, recruiting.ErrDisclosurePurposes},
		{"a purpose asked twice", func(d map[string]any) {
			d["purposes"] = []any{
				map[string]any{"name": "interview", "required": true},
				map[string]any{"name": "interview", "required": false},
			}
		}, recruiting.ErrDisclosurePurposes},
		{"model improvement required", func(d map[string]any) {
			d["purposes"] = []any{map[string]any{"name": "model_improvement", "required": true, "statement": "Yes."}}
		}, recruiting.ErrPurposeCannotBeRequired},
		// The statement is the sentence the candidate ticks. Without it the
		// screen would have to write the words consented to itself, and those
		// words would be pinned by nobody.
		{"a purpose with no statement", func(d map[string]any) {
			d["purposes"] = []any{map[string]any{"name": "interview", "required": true, "statement": "  "}}
		}, recruiting.ErrDisclosurePurposes},
		// A section outside the ten is text no screen is obliged to show, so
		// publishing it would be a promise the candidate may never read.
		{"an area nobody reads", func(d map[string]any) {
			d["sections"].(map[string]any)["small_print"] = "Also, everything else."
		}, recruiting.ErrDisclosureIncomplete},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := recruiting.ParseDisclosure(disclosureBody(t, c.mutate))
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestADisclosureThatIsNotJSONIsRefused(t *testing.T) {
	if _, err := recruiting.ParseDisclosure(json.RawMessage(`{"sections":`)); err == nil {
		t.Fatal("a truncated disclosure parsed")
	}
}

func TestADisclosureWithFieldsNobodyReadsIsRefused(t *testing.T) {
	// A field the reader ignores is a promise to the candidate nobody keeps:
	// "required_for_retake": true would be shown and never enforced.
	body := disclosureBody(t, func(d map[string]any) { d["bundled"] = true })
	if _, err := recruiting.ParseDisclosure(body); err == nil {
		t.Fatal("an unknown field was accepted")
	}
}

func TestSectionsReadInTheOrderACandidateIsTold(t *testing.T) {
	disclosure, err := recruiting.ParseDisclosure(disclosureBody(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	sections := disclosure.OrderedSections()
	areas := recruiting.RequiredDisclosureAreas()
	if len(sections) != len(areas) {
		t.Fatalf("sections = %d, want %d", len(sections), len(areas))
	}
	for i, section := range sections {
		if section.Area != areas[i] || section.Text != "What the candidate is told about "+areas[i]+"." {
			t.Fatalf("section %d = %+v, want %s", i, section, areas[i])
		}
	}
}

func admit(t *testing.T, answers ...recruiting.Answer) ([]recruiting.ConsentDecision, error) {
	t.Helper()
	disclosure, err := recruiting.ParseDisclosure(disclosureBody(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	return disclosure.Admit(answers)
}

func TestTheGateStampsWhatTheDisclosureRequired(t *testing.T) {
	decisions, err := admit(t,
		recruiting.Answer{Purpose: "interview", Granted: true},
		recruiting.Answer{Purpose: "model_improvement", Granted: false})
	if err != nil {
		t.Fatal(err)
	}
	// Required comes from the disclosure, never from the candidate's request:
	// stored as the candidate sent it, every purpose read as optional.
	want := []recruiting.ConsentDecision{
		{Purpose: "interview", Required: true, Granted: true},
		{Purpose: "model_improvement", Required: false, Granted: false},
	}
	if len(decisions) != 2 || decisions[0] != want[0] || decisions[1] != want[1] {
		t.Fatalf("decisions = %+v", decisions)
	}
}

func TestOptionalProcessingMayGoUnanswered(t *testing.T) {
	decisions, err := admit(t, recruiting.Answer{Purpose: "interview", Granted: true})
	if err != nil || len(decisions) != 1 {
		t.Fatalf("err = %v, decisions = %+v", err, decisions)
	}
}

func TestTheGateRefusesWhatTheInterviewCannotRunWithout(t *testing.T) {
	cases := []struct {
		name    string
		answers []recruiting.Answer
		want    error
	}{
		{"the required purpose refused", []recruiting.Answer{{Purpose: "interview", Granted: false}}, recruiting.ErrConsentRefused},
		{"nothing answered", nil, recruiting.ErrConsentMissing},
		{"only the optional answered", []recruiting.Answer{{Purpose: "model_improvement", Granted: true}}, recruiting.ErrConsentMissing},
		// An answer to a question nobody asked is not consent to anything,
		// and storing it would put words in the record the candidate never saw.
		{"a purpose the disclosure never asked", []recruiting.Answer{
			{Purpose: "interview", Granted: true}, {Purpose: "marketing", Granted: true},
		}, recruiting.ErrUnknownPurpose},
		{"one purpose answered twice", []recruiting.Answer{
			{Purpose: "interview", Granted: true}, {Purpose: "interview", Granted: false},
		}, recruiting.ErrUnknownPurpose},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := admit(t, c.answers...)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if err != nil && c.want != recruiting.ErrUnknownPurpose && !strings.Contains(err.Error(), "interview") {
				t.Fatalf("err = %v does not name the purpose", err)
			}
		})
	}
}
