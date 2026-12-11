package candidate_test

import (
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// A fact in words: which field of a stored fact says it, by kind. The
// extraction schema is this context's, so reading it is too; it was read in
// the api's adapter, which had to know the shape of every kind.

func fact(kind, value string) candidate.EffectiveFact {
	return candidate.EffectiveFact{Kind: kind, Value: json.RawMessage(value)}
}

func TestEachKindIsSaidByItsOwnField(t *testing.T) {
	for _, tc := range []struct{ kind, value, want string }{
		{"role", `{"title":" Staff Engineer at Northgate ","company":"Northgate"}`, "Staff Engineer at Northgate"},
		{"skill", `{"name":"Go"}`, "Go"},
		{"achievement", `{"text":"Halved the on-call load"}`, "Halved the on-call load"},
		// A plain string is said as it is, whatever its kind.
		{"date_range", `"2019 to 2023"`, "2019 to 2023"},
	} {
		if got := fact(tc.kind, tc.value).Words(); got != tc.want {
			t.Errorf("%s %s: Words() = %q, want %q", tc.kind, tc.value, got, tc.want)
		}
	}
}

func TestAFactThatIsNotASubjectHasNoWords(t *testing.T) {
	for _, f := range []candidate.EffectiveFact{
		fact("date_range", `{"start":"2019","end":"2023"}`),
		fact("unparsed", `{"text":"volunteer coding club"}`),
		fact("role", `{"title":42}`),
		fact("role", `{"company":"Northgate"}`),
		fact("skill", `[1,2]`),
		fact("skill", `not json`),
	} {
		if got := f.Words(); got != "" {
			t.Errorf("%s %s: Words() = %q, want none", f.Kind, f.Value, got)
		}
	}
}
