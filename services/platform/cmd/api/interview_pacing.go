package main

// How an interview is paced and when the interviewer may be interrupted,
// including the adjustments that change both. Split from interview_adapter.go
// by concern (T-08); moved, not changed.
import (
	"context"
	"encoding/json"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
)

// personaInterruption answers the pinned persona's interruption mode, or empty.
//
// Empty for everything that cannot be resolved - no catalogue pinned, a
// catalogue that predates the field, a persona that leaves it unset - because
// the platform default is a working policy and a session should not lose its
// interruption behaviour to a read that did not come back. What it must never
// do is guess: an unrecognised value is empty rather than a mode, so a typo in
// a catalogue leaves the default rather than switching interruption off.
func (a interviewAdapter) personaInterruption(
	ctx context.Context, session interview.Session,
) interview.BargeInMode {
	if a.catalogue == nil {
		return ""
	}
	var config struct {
		Persona string `json:"persona"`
	}
	if err := json.Unmarshal(session.Config, &config); err != nil || config.Persona == "" {
		return ""
	}
	bundle, err := a.sessions.Bundle(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
	if err != nil {
		return ""
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return ""
	}
	for _, pin := range pinned.PinnedInputs {
		if pin.ArtifactType != "catalogue" {
			continue
		}
		catalogue, err := a.catalogue.ByDigest(ctx, pin.Digest, session.TenantID)
		if err != nil {
			return ""
		}
		for _, persona := range catalogue.Personas {
			if persona.ID != config.Persona {
				continue
			}
			return interview.PersonaBargeIn(persona.Interruption)
		}
	}
	return ""
}

// accommodationsFor is what this session runs with, from whichever record
// answers for its mode.
//
// Screening reads the accommodations a recruiter granted and the start
// command applied. Practice reads the choices the candidate made on the
// prepare screen (PRO-01), recorded on the session before it started. Both
// arrive as interview.Accommodations, so one set of rules turns them into
// pacing (interview.InteractionPolicies).
//
// A record that cannot be read leaves the session unadjusted rather than
// failing it, which is the same reading the screening path always had.
func (a interviewAdapter) accommodationsFor(ctx context.Context, session interview.Session) interview.Accommodations {
	if session.Mode == "practice" {
		return interview.Accommodations{
			Captions:   session.Adjustments.Captions,
			PushToTalk: session.Adjustments.PushToTalk,
			ExtraTime:  session.Adjustments.ExtraTime,
		}
	}
	var granted interview.Accommodations
	if a.accommodations == nil || session.TenantID == "" {
		return granted
	}
	applied, err := a.accommodations.AccommodationsForSession(ctx, session.TenantID, session.ID)
	if err != nil {
		return granted
	}
	for _, each := range applied {
		switch each.Adjustment {
		case recruiting.AdjustmentExtraTime:
			granted.ExtraTime = true
		case recruiting.AdjustmentCaptions:
			granted.Captions = true
		case recruiting.AdjustmentPushToTalk:
			granted.PushToTalk = true
		case recruiting.AdjustmentAlternativePath:
			granted.AlternativePath = true
		}
	}
	return granted
}

// interactionPolicies is how this session listens and speaks: its
// accommodations and its pinned persona, read here, decided by
// interview.InteractionPolicies.
func (a interviewAdapter) interactionPolicies(
	ctx context.Context, session interview.Session,
) (interview.PacingPolicy, interview.BargeInPolicy, interview.SpeechPolicy) {
	return interview.InteractionPolicies(a.accommodationsFor(ctx, session), a.personaInterruption(ctx, session))
}

// questionsAsked lists the interviewer's own words from the event stream, so
// the model can avoid repeating one rather than be refused for it.
func questionsAsked(events []interview.ControlEvent) []string {
	var asked []string
	for _, event := range events {
		if event.Type != "transcript.segment.final" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
			Text    string `json:"text"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker == "interviewer" && segment.Text != "" {
			asked = append(asked, segment.Text)
		}
	}
	return asked
}

// interviewerSaid is what the interviewer said, as heard, oldest first.
//
// For the projection's conversation, which a worker joining a session already
// under way resumes from. The final segment's text is what the candidate heard,
// so an interrupted question is read back as far as it got. An empty final is
// a wait or an ending, which said nothing and has nothing to restore. A final
// with no action predates actions being recorded and was a question, which is
// how the runtime fold reads it as well.
func interviewerSaid(events []interview.ControlEvent) []interview.InterviewerUtterance {
	var said []interview.InterviewerUtterance
	for _, event := range events {
		if event.Type != "transcript.segment.final" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
			Text    string `json:"text"`
			StartMs int64  `json:"start_ms"`
			Action  string `json:"action"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker != "interviewer" || segment.Text == "" {
			continue
		}
		action := segment.Action
		if action == "" {
			action = string(interview.ActionAskQuestion)
		}
		said = append(said, interview.InterviewerUtterance{
			SegmentID: event.EventID, Text: segment.Text, Action: action, StartMS: segment.StartMs,
		})
	}
	return said
}
