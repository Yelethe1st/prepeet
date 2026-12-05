package main

// What a practice interview may be grounded in: the candidate's own facts and
// the job they are practising for. Split from interview_adapter.go by concern
// (T-08); moved, not changed.
import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// groundingFor assembles what a practice session may be grounded in.
//
// Two sources, both already stored with provenance and neither previously
// read by anything: the advert the person pinned when they created the
// session, and the facts extraction read out of their own documents.
//
// A failure to read either leaves the session ungrounded rather than failing
// it. A rehearsal that is less informed than it could have been is a worse
// rehearsal; a rehearsal that would not start because a document store was
// briefly unavailable is no rehearsal at all.
func (a interviewAdapter) groundingFor(
	ctx context.Context, session interview.Session,
) interview.Grounding {
	inputs := interview.GroundingInputs{Mode: session.Mode}
	if session.Mode != "practice" {
		// Built anyway, so the projection carries the stated reason rather
		// than a silent absence somebody would read as a failure.
		return interview.BuildGrounding(inputs)
	}

	var config struct {
		JobDescription string `json:"job_description"`
	}
	if err := json.Unmarshal(session.Config, &config); err == nil &&
		strings.TrimSpace(config.JobDescription) != "" {
		inputs.JobRequirements = jobLines(config.JobDescription)
	}

	inputs.Facts = a.pinnedFacts(ctx, session)
	return interview.BuildGrounding(inputs)
}

// pinnedFacts is what the interview was told about the candidate, frozen the
// first time it asked.
//
// The live profile is read only until a pin exists. An edit made after that,
// or a document reviewed mid-interview, belongs to the next session, because
// this one's questions were chosen from what the interviewer had been told.
//
// A profile that cannot be read is not pinned: an empty pin would freeze an
// outage into the brief, and the next read may succeed. A pin that cannot be
// written leaves this read grounded in the live profile, which is what every
// read did before pins existed, rather than failing the question.
func (a interviewAdapter) pinnedFacts(ctx context.Context, session interview.Session) []interview.GroundingFact {
	if a.candidates == nil {
		return nil
	}
	// The pin first, so a pinned session never reads the profile again.
	if pinned, found, err := a.sessions.GroundingPin(ctx, session); err == nil && found {
		return pinned
	}
	live, err := a.candidates.EffectiveFacts(ctx, session.CandidateID)
	if err != nil {
		return nil
	}
	facts := groundingFacts(live)
	pinned, err := a.sessions.PinGrounding(ctx, session, facts)
	if err != nil {
		return facts
	}
	return pinned
}

// candidateFacts is what grounding reads of a person's own documents.
// *candidate.Documents in production; an interface so a test can edit a
// profile between two reads without uploading and extracting a document.
type candidateFacts interface {
	EffectiveFacts(ctx context.Context, userID string) ([]candidate.EffectiveFact, error)
}

// jobLines splits an advert into the sentences a model is shown.
//
// Lines rather than a wall of text, and the whole description is not sent: the
// model is told what the job asks for, not given an advert to read. Bounded by
// BuildGrounding, so a very long description contributes its opening rather
// than crowding out the conversation.
func jobLines(description string) []string {
	var lines []string
	for _, line := range strings.Split(description, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(line, "-*• \t"))
		// Short lines are headings and page furniture, and a heading offered
		// as something the job asks for reads as a requirement nobody wrote.
		if len(trimmed) < 12 {
			continue
		}
		lines = append(lines, trimmed)
	}
	return lines
}

// groundingFacts maps the candidate context's facts onto the interview's.
//
// The correction travels with the reading it corrects rather than replacing
// it here, because which one to use is the interview's rule to apply and not
// this adapter's to decide.
func groundingFacts(facts []candidate.EffectiveFact) []interview.GroundingFact {
	grounded := make([]interview.GroundingFact, 0, len(facts))
	for _, fact := range facts {
		value := spokenFact(fact)
		if value == "" {
			continue
		}
		grounded = append(grounded, interview.GroundingFact{
			Kind: fact.Kind, Value: value,
			// EffectiveFact already resolves the correction, so the value is
			// the person's own where they gave one.
			Confidence: 1,
		})
	}
	return grounded
}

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

// spokenFact is a fact as the interviewer may say it, or empty when it is not
// something to raise by name. A plain string is said as it is.
func spokenFact(fact candidate.EffectiveFact) string {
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
