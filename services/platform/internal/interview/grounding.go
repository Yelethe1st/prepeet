package interview

import (
	"sort"
	"strings"
)

// Practice grounded in the job somebody is preparing for and the work they
// have actually done.
//
// A practice interview that ignores which job the person is rehearsing for,
// and ignores what they have done, is a worse rehearsal for no gain. An
// interviewer who has read your CV asks about the payments migration by name,
// and that is most of what makes a rehearsal feel like the real thing.
//
// Practice only, and the reason is the whole design rather than caution. In
// screening two candidates for one role must sit comparable interviews, so an
// interview shaped by one candidate's CV is by construction not the same
// interview, and letting job text steer the questions would build inequality
// into the product with everybody's approval. In practice nobody is compared
// to anybody.
//
// The property most of this file protects is negative. A CV is unverified
// self-report, extracted with a confidence score and correctable by the person
// it describes. It may decide what somebody is asked about. It may never
// become evidence about them, and a mismatch between what a CV claims and what
// somebody says must never be recorded as a finding: that is the system
// accusing somebody of misrepresenting themselves on the strength of its own
// extraction.

// GroundingVersion names the rules a session was grounded under, so two
// practice interviews prepared differently are distinguishable afterwards.
const GroundingVersion = "practice-grounding-1"

// MaxGroundingFacts bounds what reaches the model.
//
// A CV with two hundred bullet points would otherwise fill the context with
// somebody's history and leave no room for the conversation they are actually
// having. Six is enough to make an interview feel prepared and small enough
// that the model still reasons about what is being said now.
const MaxGroundingFacts = 6

// minGroundingConfidence is the floor below which an extraction is not offered
// as something the person did.
//
// A reading the extractor was unsure of, asked about as established fact, is
// an interviewer telling somebody about their own career and getting it wrong.
// Cheap to avoid and memorably bad when it happens.
const minGroundingConfidence = 0.6

// GroundingFact is one thing a person's document said about them.
type GroundingFact struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	// Corrected is the person's own version, where they have told us the
	// extraction was wrong. Preferred over Value always: asking about the
	// uncorrected reading is ignoring somebody to their face.
	Corrected  string  `json:"corrected,omitempty"`
	Confidence float64 `json:"confidence"`
}

// text answers what should actually be said about this fact.
func (f GroundingFact) text() string {
	if strings.TrimSpace(f.Corrected) != "" {
		return strings.TrimSpace(f.Corrected)
	}
	return strings.TrimSpace(f.Value)
}

// GroundingInputs is what a session can be grounded in.
type GroundingInputs struct {
	Mode  string
	Facts []GroundingFact
	// JobRequirements is what the job asks for, as sentences from the
	// description rather than as an interpretation of them.
	JobRequirements []string
}

// Grounding is what the projection carries to the model.
//
// Three lists and no fourth. There is deliberately no field for how well the
// person matches the job, because the moment such a field exists somebody
// downstream reads it as an assessment, and the assessment will have been made
// by a text extractor rather than by a person.
type Grounding struct {
	Version string `json:"version"`
	// MayAskAbout is what the interviewer may raise by name.
	MayAskAbout []string `json:"may_ask_about,omitempty"`
	// JobAsksFor is what the job description emphasises, in its own words.
	JobAsksFor []string `json:"job_asks_for,omitempty"`
	// Rules are the standing constraints, stated to the model rather than only
	// enforced after it. A model told the rule can comply; one that is only
	// refused afterwards has already spent a turn, and here the turn it spent
	// was one where it questioned somebody's honesty.
	Rules []string `json:"rules,omitempty"`
	// Reason says why a session carries no grounding, so a silent absence is
	// distinguishable from a deliberate refusal.
	Reason string `json:"reason,omitempty"`
}

// groundingRules are what the model is told about the material it has been
// given.
var groundingRules = []string{
	"What follows is unverified: it was read out of a document by software and " +
		"the candidate may have corrected it.",
	"You may ask about any of it. You may never treat it as established, and you " +
		"must never suggest the candidate has misremembered or misrepresented " +
		"anything.",
	"If what they say appears to contradict it, follow what they say. Do not " +
		"raise the difference, and do not record it.",
	"Nothing here is evidence. It decides what you ask about and never what you " +
		"conclude.",
}

// BuildGrounding assembles what a session may be grounded in.
func BuildGrounding(inputs GroundingInputs) Grounding {
	grounding := Grounding{Version: GroundingVersion}

	if inputs.Mode != "practice" {
		// Stated rather than silent. An absence nobody explains reads as a
		// feature that failed rather than one that was refused.
		grounding.Reason = "grounding is a practice capability: a screening interview " +
			"shaped by one candidate's documents is not the same interview as another " +
			"candidate's, and screening candidates are compared to each other"
		return grounding
	}

	for _, fact := range inputs.Facts {
		if len(grounding.MayAskAbout) >= MaxGroundingFacts {
			break
		}
		if fact.Confidence < minGroundingConfidence {
			continue
		}
		if text := fact.text(); text != "" {
			grounding.MayAskAbout = append(grounding.MayAskAbout, text)
		}
	}

	for _, requirement := range inputs.JobRequirements {
		if len(grounding.JobAsksFor) >= MaxGroundingFacts {
			break
		}
		if trimmed := strings.TrimSpace(requirement); trimmed != "" {
			grounding.JobAsksFor = append(grounding.JobAsksFor, trimmed)
		}
	}

	if len(grounding.MayAskAbout) > 0 || len(grounding.JobAsksFor) > 0 {
		grounding.Rules = append([]string{}, groundingRules...)
	}
	return grounding
}

// Emphasis orders coverage items by what a job description dwells on.
//
// Order, never membership. A short interview then covers what the job cares
// about first and a full one still covers everything; dropping a competency
// because a job advert did not mention it would quietly narrow the rehearsal,
// and the person would have no way to know what they were not asked.
//
// That distinction is also what makes this safe to compute from free text. A
// bad match reorders an interview that would have covered the same ground
// anyway, where a bad match that removed an item would cost somebody the
// practice they came for.
func Emphasis(items []string, jobText []string) []string {
	ordered := make([]string, len(items))
	copy(ordered, items)

	haystack := strings.ToLower(strings.Join(jobText, " "))
	if strings.TrimSpace(haystack) == "" {
		return ordered
	}

	// Weight by how many of an item's own words the description uses. Crude on
	// purpose: a cleverer matcher would be a second thing to explain when an
	// interview came out in a surprising order, and the consequence of being
	// wrong here is only an order.
	weight := make(map[string]int, len(ordered))
	for _, item := range ordered {
		for _, word := range strings.FieldsFunc(item, func(r rune) bool {
			return r == '-' || r == '_' || r == ' '
		}) {
			if len(word) < 4 {
				// Short words match everything and mean nothing.
				continue
			}
			weight[item] += strings.Count(haystack, strings.ToLower(word))
		}
	}

	// Stable: ties keep the plan's own order, so a description that says
	// nothing leaves the interview exactly as the plan wrote it.
	sort.SliceStable(ordered, func(a, b int) bool {
		return weight[ordered[a]] > weight[ordered[b]]
	})
	return ordered
}
