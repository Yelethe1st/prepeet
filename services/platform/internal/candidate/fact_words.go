package candidate

import (
	"encoding/json"
	"strings"
)

// factWords names, per kind, the field that says the fact in words.
//
// Extraction stores each fact as an object (a role's title, a skill's name, an
// achievement's text) and a correction must be one too. A date range is left
// out because a span of years is not a subject to ask about, and unparsed text
// because it is what the extractor could not read: said aloud as a fact it
// would be a guess about somebody's life presented as established.
var factWords = map[string]string{
	"role":        "title",
	"skill":       "name",
	"achievement": "text",
}

// Words is the fact as somebody may say it, or empty when it is not a
// subject to raise by name. A plain string is said as it is.
//
// Here because the shape of each kind is this context's extraction schema;
// interview grounding is its reader, and should not have to know it.
func (fact EffectiveFact) Words() string {
	var plain string
	if err := json.Unmarshal(fact.Value, &plain); err == nil {
		return strings.TrimSpace(plain)
	}
	field, speakable := factWords[fact.Kind]
	if !speakable {
		return ""
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(fact.Value, &object); err != nil {
		return ""
	}
	var words string
	if err := json.Unmarshal(object[field], &words); err != nil {
		return ""
	}
	return strings.TrimSpace(words)
}
