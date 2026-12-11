package main

// What a practice interview may be grounded in: the candidate's own facts and
// the job they are practising for. Split from interview_adapter.go by concern
// (T-08). What this file keeps is reading and translation: which field of a
// stored fact says it in words is candidate's (EffectiveFact.Words), and how
// an advert becomes requirement lines is interview's (JobLines).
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
		inputs.JobRequirements = interview.JobLines(config.JobDescription)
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

// groundingFacts maps the candidate context's facts onto the interview's.
//
// The correction travels with the reading it corrects rather than replacing
// it here, because which one to use is the interview's rule to apply and not
// this adapter's to decide.
func groundingFacts(facts []candidate.EffectiveFact) []interview.GroundingFact {
	grounded := make([]interview.GroundingFact, 0, len(facts))
	for _, fact := range facts {
		value := fact.Words()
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
