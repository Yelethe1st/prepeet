package interview_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

func TestUnsupportedLanguageCannotBypassTheNormalizedUncertainty(t *testing.T) {
	state := decidingState(t)
	check := validation(t, state)
	reading := anInterpretation()
	reading.Language.Supported = false
	reading.Uncertainty.Level = interview.WellSupported
	proposal := aProposal(t, state)
	proposal.Interpretation = &reading
	if got := check.Validate(proposal); got.ReasonCode != interview.RefusalUncertaintyForbidsAction {
		t.Fatalf("unsupported language accepted as a well-supported follow-up: %+v", got)
	}
}

// An accepted proposal carries the reading validation produced, never the one
// the model asserted, and validating leaves the caller's own copy alone.
//
// The action here is a transition because that is what the specification
// permits once a reading is unassessable: "abstain from semantic update and
// use controller fallback/transition". Clarifying is deliberately not on that
// list, and interpretation.go gives the reason - a clarification of something
// nobody could read is a question about noise - so the interviewer moves on
// rather than asking the candidate about audio it could not read.
func TestAnAcceptedProposalCarriesTheValidatedReading(t *testing.T) {
	state := decidingState(t)
	check := validation(t, state)
	reading := anInterpretation()
	reading.Language.Supported = false
	reading.Uncertainty.Level = interview.WellSupported
	proposal := aProposal(t, state)
	proposal.Action = interview.ActionTransitionTopic
	proposal.Interpretation = &reading
	got := check.Validate(proposal)
	if got.Result != interview.ProposalAccepted {
		t.Fatalf("transition refused: %+v", got)
	}
	accepted := got.Normalized.Interpretation
	if accepted == nil || accepted.Uncertainty.Level != interview.Unassessable || len(accepted.Observations) != 0 {
		t.Fatalf("accepted proposal retained the original unsupported reading: %+v", accepted)
	}
	if reading.Uncertainty.Level != interview.WellSupported {
		t.Fatal("validation mutated the caller's original proposal evidence")
	}
}

// The other half of the same rule, kept explicit because the earlier version
// of this file asserted the opposite: an unreadable answer does not become
// clarifiable by being downgraded. Changing that is a product decision about
// what a candidate hears when the system could not read them, and it belongs
// in the specification and an ADR rather than in a validation table.
func TestAnUnassessableReadingDoesNotPermitAClarification(t *testing.T) {
	state := decidingState(t)
	check := validation(t, state)
	reading := anInterpretation()
	reading.Language.Supported = false
	reading.Uncertainty.Level = interview.WellSupported
	proposal := aProposal(t, state)
	proposal.Action = interview.ActionClarifyTranscript
	proposal.Interpretation = &reading

	if got := check.Validate(proposal); got.ReasonCode != interview.RefusalUncertaintyForbidsAction {
		t.Fatalf("a clarification of an unreadable answer was answered %q", got.ReasonCode)
	}
}

func TestOnlyTheFullPinnedDisclosureDischargesItsObligation(t *testing.T) {
	plan := runtimePlan(t)
	for _, full := range []bool{false, true} {
		text := plan.ObligationText("recording-reminder")
		if !full {
			text = "Before we begin"
		}
		payload, err := json.Marshal(map[string]string{
			"speaker": "interviewer", "text": text, "action": "give_obliged_disclosure",
			"obligation_id": "recording-reminder",
		})
		if err != nil {
			t.Fatal(err)
		}
		state, err := interview.Fold(interview.RuntimeInputs{
			SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: plan,
		}, []interview.ControlEvent{
			at(1, "connection.established", `{}`, 0),
			at(2, "transcript.segment.final", string(payload), time.Second),
		})
		if err != nil {
			t.Fatal(err)
		}
		if (len(state.ObligationsGiven) == 1) != full {
			t.Fatalf("full=%v, delivered obligations=%v", full, state.ObligationsGiven)
		}
	}
}

func TestDisclosureDoesNotSpendAQuestionOrHandOverTheFloor(t *testing.T) {
	state, err := interview.Fold(interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}, []interview.ControlEvent{
		at(1, "connection.established", `{}`, 0),
		at(2, "transcript.segment.final", `{"speaker":"interviewer","text":"This is recorded.","action":"give_obliged_disclosure"}`, time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if state.QuestionsAsked != 0 || state.Stage.QuestionsAsked != 0 || state.Phase != interview.PhaseDeciding {
		t.Fatalf("disclosure consumed an interview question or left the agent waiting: %+v", state)
	}
}

func TestTranscriptCorrectionDoesNotAskAnotherQuestion(t *testing.T) {
	state, err := interview.Fold(interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}, []interview.ControlEvent{
		at(1, "connection.established", `{}`, 0),
		at(2, "transcript.segment.final", `{"speaker":"interviewer","text":"Tell me about work."}`, time.Second),
		at(3, "transcript.segment.corrected", `{"speaker":"interviewer","text":"Tell me about your work.","supersedes_sequence":2}`, 2*time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if state.QuestionsAsked != 1 {
		t.Fatalf("correction spent a second question: %+v", state)
	}
}
