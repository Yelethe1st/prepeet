package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// What a CV fact becomes in the interviewer's brief.
//
// Extraction stores every fact as a JSON object, and a correction must be one
// too (validCorrection refuses anything else). The mapping used to read each
// value as a bare string and skip what was not, which skipped every fact the
// extractor has ever produced: no practice interview was grounded in a CV, and
// the tests that said otherwise built their facts as strings.

func effective(kind, value string) candidate.EffectiveFact {
	return candidate.EffectiveFact{Kind: kind, Value: json.RawMessage(value)}
}

func TestEachExtractedKindIsSaidInItsOwnWords(t *testing.T) {
	got := groundingFacts([]candidate.EffectiveFact{
		effective("role", `{"title":"Senior Backend Engineer at Northgate"}`),
		effective("skill", `{"name":"Go"}`),
		effective("achievement", `{"text":"Cut settlement failures by a third"}`),
	})

	want := []string{
		"Senior Backend Engineer at Northgate",
		"Go",
		"Cut settlement failures by a third",
	}
	var values []string
	for _, fact := range got {
		values = append(values, fact.Value)
	}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("grounded %q, want %q", values, want)
	}
	if got[0].Kind != "role" || got[1].Kind != "skill" || got[2].Kind != "achievement" {
		t.Fatalf("kinds = %+v", got)
	}
}

func TestWhatIsNotSomethingToAskAboutIsLeftOut(t *testing.T) {
	// A date range alone is not a subject, and unparsed text is what the
	// extractor could not read: saying it aloud as a fact would state a
	// guess about the candidate's life as though it were established.
	got := groundingFacts([]candidate.EffectiveFact{
		effective("date_range", `{"start":"2019","end":"2023"}`),
		effective("unparsed", `{"text":"volunteer coding club"}`),
		effective("skill", `{"name":"   "}`),
		effective("role", `{"title":42}`),
		effective("skill", `not json`),
	})
	if len(got) != 0 {
		t.Fatalf("grounded %+v, want nothing", got)
	}
}

func TestAPlainStringIsStillSaidAsItIs(t *testing.T) {
	// The shape the pinning tests use; kept so a fact stored as text is not
	// silently dropped either.
	got := groundingFacts([]candidate.EffectiveFact{effective("role", `"Led the migration"`)})
	if len(got) != 1 || got[0].Value != "Led the migration" {
		t.Fatalf("grounded %+v", got)
	}
}
