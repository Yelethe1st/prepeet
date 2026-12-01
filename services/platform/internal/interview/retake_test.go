package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// A retake under the structured controller (PRC-03).
//
// A retake is one question and one answer. Bound to the parent's full plan,
// the controller opened with the plan's first question rather than the one
// being retaken, and when the retake sealed, every item the parent plan owed
// and the retake never asked was closed as unreached: a single-answer session
// recorded as an interview that skipped most of what it owed. RetakePlan is
// the plan a retake actually runs, and the validator holds its one question
// to the words the candidate was originally asked.

const retakeQuestion = "Tell me about a time you changed a design after it shipped."

func retakePlan(t *testing.T) interview.Plan {
	t.Helper()
	plan, err := interview.RetakePlan(runtimePlan(t), retakeQuestion)
	if err != nil {
		t.Fatalf("the retake plan was refused: %v", err)
	}
	return plan
}

func TestARetakePlanIsOneQuestionAndTheParentsDisclosures(t *testing.T) {
	plan := retakePlan(t)

	if len(plan.Stages) != 2 {
		t.Fatalf("stages = %+v", plan.Stages)
	}
	opening, closing := plan.Stages[0], plan.Stages[1]
	if opening.Kind != interview.StageOpening || opening.MinQuestions != 1 || opening.MaxQuestions != 1 {
		t.Fatalf("opening = %+v", opening)
	}
	if closing.Kind != interview.StageClosing || closing.MaxQuestions != 0 {
		t.Fatalf("closing = %+v", closing)
	}
	// The disclosures are the parent's: a retake is still recorded, and
	// still owes the candidate the explanation of what happens next.
	if strings.Join(opening.RequiredObligations, ",") != "recording-reminder" ||
		strings.Join(closing.RequiredObligations, ",") != "completion-explanation" {
		t.Fatalf("obligations = %v / %v", opening.RequiredObligations, closing.RequiredObligations)
	}
	if plan.ObligationText("completion-explanation") == "" || plan.ObligationText("recording-reminder") == "" {
		t.Fatal("an obligation lost its words")
	}
	if plan.RequiredQuestions() != 1 {
		t.Fatalf("a retake owes %d questions", plan.RequiredQuestions())
	}
	if plan.Time.TargetMinutes != interview.RedoMinutes {
		t.Fatalf("target = %d minutes", plan.Time.TargetMinutes)
	}
	if plan.RetakeQuestion != retakeQuestion {
		t.Fatalf("the plan does not carry the question: %q", plan.RetakeQuestion)
	}
	// The fallback for the opening is the question itself, so a provider
	// failure still asks what the candidate chose to retake.
	if plan.FallbackTemplates["opening"] != retakeQuestion {
		t.Fatalf("opening fallback = %q", plan.FallbackTemplates["opening"])
	}
}

// Nothing in a retake is owed beyond its one question, so nothing can be
// closed as unreached when it ends.
func TestARetakeOwesNoCoverage(t *testing.T) {
	plan := retakePlan(t)
	for _, stage := range plan.Stages {
		if len(stage.CoverageItems) > 0 || stage.CoverageFromRole != nil {
			t.Fatalf("stage %q carries coverage: %+v", stage.ID, stage)
		}
	}
	parent := runtimePlan(t)
	if _, err := interview.RetakePlan(parent, retakeQuestion); err != nil {
		t.Fatal(err)
	}
	if len(parent.Stages) != 4 {
		t.Fatal("building a retake plan changed the parent's")
	}
}

func TestARetakeWithNoQuestionIsRefused(t *testing.T) {
	if _, err := interview.RetakePlan(runtimePlan(t), "   "); err == nil {
		t.Fatal("a retake of nothing was given a plan")
	}
}

func retakeValidation(t *testing.T, given ...string) (interview.Validation, interview.RuntimeState) {
	t.Helper()
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:b", Plan: retakePlan(t)}
	var events []interview.ControlEvent
	for index, obligation := range given {
		events = append(events, obligationEvent(t, index+1, obligation))
	}
	state, err := interview.Fold(inputs, events)
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	return interview.Validation{Inputs: inputs, State: state, Mode: "practice"}, state
}

func TestTheRetakeQuestionIsAskedInItsOriginalWords(t *testing.T) {
	validation, state := retakeValidation(t, "recording-reminder")

	accepted := validation.Validate(proposalIn(state, interview.ActionAskQuestion, "intro",
		"Let us take that one again. "+retakeQuestion))
	if accepted.Result != interview.ProposalAccepted {
		t.Fatalf("the original question, introduced, was refused: %s %s", accepted.ReasonCode, accepted.Detail)
	}

	paraphrase := validation.Validate(proposalIn(state, interview.ActionAskQuestion, "intro",
		"Tell me about a design you changed once it was live."))
	if paraphrase.Result != interview.ProposalTerminal ||
		paraphrase.ReasonCode != interview.RefusalRetakeQuestionNotVerbatim {
		t.Fatalf("a paraphrase was not refused by name: %s %s", paraphrase.ReasonCode, paraphrase.Detail)
	}
}

func TestARetakeDoesNotProbeItsAnswer(t *testing.T) {
	// The question asked and answered: the one question is spent, so neither
	// a probe nor a second question can be added to the retake.
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:b", Plan: retakePlan(t)}
	events := []interview.ControlEvent{
		obligationEvent(t, 1, "recording-reminder"),
		oblSaid(2, "interviewer", "Let us take that one again. "+retakeQuestion),
		oblBoundary(3, "interviewer"),
		oblSaid(4, "candidate", "We rolled back the cache after launch."),
		oblBoundary(5, "candidate"),
	}
	state, err := interview.Fold(inputs, events)
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	validation := interview.Validation{Inputs: inputs, State: state, Mode: "practice"}

	for _, action := range []interview.ActionKind{interview.ActionFollowUp, interview.ActionAskQuestion} {
		probe := proposalIn(state, action, "intro", retakeQuestion)
		probe.SourceSegmentIDs = []string{"seg-4"}
		if outcome := validation.Validate(probe); outcome.Result == interview.ProposalAccepted {
			t.Fatalf("%s after the retake's answer was accepted", action)
		}
	}
}

func TestARetakeStillOwesItsClosingExplanation(t *testing.T) {
	validation, state := retakeValidation(t, "recording-reminder")
	ending := proposalIn(state, interview.ActionEndSession, "close", "")

	outcome := validation.Validate(ending)
	if outcome.Result != interview.ProposalTerminal || outcome.ReasonCode != interview.RefusalObligationOwed {
		t.Fatalf("a retake ended without its completion explanation: %s %s", outcome.ReasonCode, outcome.Detail)
	}
}

func TestAnOrdinaryPlanIsNotHeldToARetakeQuestion(t *testing.T) {
	if runtimePlan(t).RetakeQuestion != "" {
		t.Fatal("a published plan read as a retake")
	}
	found := false
	for _, code := range interview.RefusalCodes() {
		found = found || code == interview.RefusalRetakeQuestionNotVerbatim
	}
	if !found {
		t.Fatal("the retake refusal is not enumerated for monitoring")
	}
}
