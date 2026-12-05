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

// extraTimeFactor widens the silence tolerance for somebody granted extra
// thinking time.
//
// Doubling rather than a small increment. The point of extra time is that the
// pause which reads as "finished" for most people reads as "still thinking"
// for this person, and a ten per cent adjustment would not change which side
// of the threshold they fall on. It changes the clock and never the scoring:
// response latency is excluded from evaluation for every candidate, so there
// is nothing here for extra time to distort.
const extraTimeFactor = 2.0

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
			switch interview.BargeInMode(persona.Interruption) {
			case interview.BargeInStop:
				return interview.BargeInStop
			case interview.BargeInDuck:
				return interview.BargeInDuck
			default:
				// Including "disabled". Switching automatic interruption off
				// is an accessibility decision about one candidate, not a
				// style a persona may adopt for everybody who picks it.
				return ""
			}
		}
	}
	return ""
}

// adjustmentsFor is what this session runs with, from whichever record
// answers for its mode.
//
// Screening reads the accommodations a recruiter granted and the start
// command applied. Practice reads the choices the candidate made on the
// prepare screen (PRO-01), recorded on the session before it started. Both
// arrive in the same vocabulary so one mapping turns them into pacing: a
// practice candidate who asks for extra time gets exactly the clock a
// screening candidate granted it gets, and no second interpretation of
// "extra time" can drift from the first.
//
// A record that cannot be read leaves the session unadjusted rather than
// failing it, which is the same reading the screening path always had.
func (a interviewAdapter) adjustmentsFor(ctx context.Context, session interview.Session) []recruiting.Adjustment {
	if session.Mode == "practice" {
		var chosen []recruiting.Adjustment
		if session.Adjustments.Captions {
			chosen = append(chosen, recruiting.AdjustmentCaptions)
		}
		if session.Adjustments.PushToTalk {
			chosen = append(chosen, recruiting.AdjustmentPushToTalk)
		}
		if session.Adjustments.ExtraTime {
			chosen = append(chosen, recruiting.AdjustmentExtraTime)
		}
		return chosen
	}
	if a.accommodations == nil || session.TenantID == "" {
		return nil
	}
	applied, err := a.accommodations.AccommodationsForSession(ctx, session.TenantID, session.ID)
	if err != nil {
		return nil
	}
	adjustments := make([]recruiting.Adjustment, 0, len(applied))
	for _, each := range applied {
		adjustments = append(adjustments, each.Adjustment)
	}
	return adjustments
}

// The unadjusted pacing every session starts from (T-16), before a persona's
// patience or an accommodation scales it. Named so the numbers are found in
// one place rather than read out of a struct literal.
const (
	// defaultSilenceToleranceMS is how long the interviewer waits through a
	// silence before taking an answer as finished. Extra time and captions
	// scale it; push-to-talk and an explicit turn mode end answers without it.
	defaultSilenceToleranceMS = 2_000
	// defaultMaximumAnswerMS is the longest one answer may run.
	defaultMaximumAnswerMS = 180_000
	// defaultFlushAfterDoneMS is how long the interviewer waits after the
	// candidate says they are done, so the last words are transcribed before
	// the turn is assembled.
	defaultFlushAfterDoneMS = 1_500
)

// captionsRate is how much slower the interviewer speaks for somebody reading
// captions alongside. Slow enough that the caption line and the voice arrive
// together, fast enough that it is still a person talking.
const captionsRate = 0.85

// captionsFactor widens the silence tolerance for the same candidate: reading
// a caption and then answering takes longer than hearing and answering.
const captionsFactor = 1.5

// interactionPolicies resolves everything an accommodation changes about how
// the interview listens and speaks: pacing, interruption and voice.
//
// Read from the fulfilled accommodation on every projection rather than held
// anywhere, which is what makes criterion 19 true by construction: a
// reconnecting browser and a restarted agent both compute the same policy
// from the same durable row, and there is no in-memory copy to lose.
//
// Four adjustments, each mapped to what it changes and nothing else. Extra
// time widens the silence tolerance. Push-to-talk switches automatic
// interruption off, because every audio threshold over that microphone is now
// measuring something the candidate did not offer as speech. Captions slow
// the voice and widen the tolerance, because the candidate is reading and
// then answering. The alternative path puts the turn in explicit mode, so a
// pause is a pause and only the candidate ends an answer - the accommodation
// for somebody who thinks in silences or speaks through a device, and a mode
// rather than a longer tolerance because no tolerance is long enough for
// every pause.
func (a interviewAdapter) interactionPolicies(
	ctx context.Context, session interview.Session,
) (interview.PacingPolicy, interview.BargeInPolicy, interview.SpeechPolicy) {
	pacing := interview.PacingPolicy{
		Version:              interview.PacingPolicyVersion,
		SilenceToleranceMS:   defaultSilenceToleranceMS,
		MaximumAnswerMS:      defaultMaximumAnswerMS,
		FlushAfterDoneMS:     defaultFlushAfterDoneMS,
		AccommodationFactor:  1,
		PersonaPatienceScale: 1,
	}
	// The unaccommodated default, which lives in the domain rather than here:
	// the agent's mirror of the decision is proven against a table generated
	// from the same function, and a threshold that moved in this file alone
	// would leave the two enforcing different rules.
	bargeIn := interview.DefaultBargeInPolicy()

	// The persona's own interruption behaviour, where the pinned catalogue
	// gives one. Personas differ in how hard they interrupt and the catalogue
	// says so in prose - "Interrupts less politely than Ama" - which is not
	// something to infer from: a copy edit would change what a candidate
	// hears, and nobody editing that sentence would expect to.
	//
	// Read before the accommodations below, so an accommodation still
	// overrides a persona rather than the other way round. A persona is an
	// interview style; an accommodation is somebody's access to the
	// interview, and style never wins that argument.
	if mode := a.personaInterruption(ctx, session); mode != "" {
		bargeIn.Mode = mode
	}

	speech := interview.DefaultSpeechPolicy()
	for _, adjustment := range a.adjustmentsFor(ctx, session) {
		switch adjustment {
		case recruiting.AdjustmentExtraTime:
			pacing.AccommodationFactor = extraTimeFactor
		case recruiting.AdjustmentCaptions:
			speech = interview.SpeechPolicy{
				Version: interview.SpeechPolicyVersion, Rate: captionsRate, FromAccommodation: true,
			}
			if pacing.AccommodationFactor < captionsFactor {
				pacing.AccommodationFactor = captionsFactor
			}
		case recruiting.AdjustmentAlternativePath:
			pacing.TurnMode = interview.TurnModeExplicit
			// Nothing over the open microphone may interrupt somebody whose
			// answer is ended only by them; the deliberate press still does.
			bargeIn.Mode = interview.BargeInDisabled
			bargeIn.FromAccommodation = true
		case recruiting.AdjustmentPushToTalk:
			// Push-to-talk replaces the open microphone with a control the
			// candidate holds, so every audio threshold over that microphone
			// is now measuring something they did not offer as speech.
			// Automatic interruption goes off with it.
			//
			// The deliberate press still interrupts: DecideBargeIn ranks it
			// above a disabled mode, because switching off the automatic kind
			// must not leave this candidate with no way to stop the
			// interviewer at all.
			bargeIn.Mode = interview.BargeInDisabled
			bargeIn.FromAccommodation = true
		}
	}
	return pacing, bargeIn, speech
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
