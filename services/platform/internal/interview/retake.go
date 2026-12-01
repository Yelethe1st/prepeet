package interview

import (
	"fmt"
	"strings"
)

// The plan a retake runs (PRC-03, under the structured controller).
//
// A retake inherits its parent's pinned bundle, so composition bound it to
// the parent's whole plan: an opening, every competency the role owes, the
// candidate's questions and a close. The controller then opened with the
// plan's first question rather than the one being retaken, and when the
// retake sealed, every coverage item the parent owed was closed as unreached,
// recording a one-answer session as an interview that skipped most of what it
// owed the candidate.
//
// The retake's plan is derived from the parent's rather than authored apart
// from it, so the disclosures are the parent's own in the parent's own words:
// a retake is still recorded, and still owes the candidate the explanation of
// what happens next. Everything else is one question.

// RetakePlan derives the plan a retake of one question runs from the plan its
// parent pinned.
func RetakePlan(parent Plan, question string) (Plan, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return Plan{}, fmt.Errorf("interview: a retake names no question to ask")
	}
	var opening Stage
	for _, stage := range parent.Stages {
		if stage.Kind == StageOpening {
			opening = stage
			break
		}
	}
	closing := parent.Closing()

	retake := Plan{
		SchemaVersion: parent.SchemaVersion,
		Shape:         parent.Shape,
		Time: PlanTime{
			TargetMinutes:       RedoMinutes,
			CloseReserveSeconds: parent.Time.CloseReserveSeconds,
			MaxOverrunSeconds:   parent.Time.MaxOverrunSeconds,
		},
		Stages: []Stage{
			{
				ID: firstNonEmpty(opening.ID, "retake"), Kind: StageOpening,
				MinQuestions: 1, MaxQuestions: 1,
				RequiredObligations: append([]string(nil), opening.RequiredObligations...),
			},
			{
				ID: closing.ID, Kind: StageClosing,
				RequiredObligations: append([]string(nil), closing.RequiredObligations...),
			},
		},
		FallbackTemplates: map[string]string{
			// The opening's fallback is the question itself, so a provider
			// that fails asks exactly what the candidate chose to retake.
			"opening": question,
			"close":   parent.FallbackTemplates["close"],
		},
		FeasibilityVersion: parent.FeasibilityVersion,
		RetakeQuestion:     question,
	}
	for _, stage := range retake.Stages {
		for _, obligation := range stage.RequiredObligations {
			retake.FallbackTemplates[obligation] = parent.FallbackTemplates[obligation]
		}
	}

	if err := validateStages(retake.Stages); err != nil {
		return Plan{}, err
	}
	if err := validateTime(retake); err != nil {
		return Plan{}, err
	}
	if err := validateFallbacks(retake); err != nil {
		return Plan{}, err
	}
	return retake, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// checkRetake holds a retake to its one question.
//
// The question must carry the original words, introduced or not: a retake is
// worth comparing with the first attempt only if the candidate was asked the
// same thing twice, and a model's paraphrase is a different question with the
// same topic.
//
// It is never probed, and that needs no rule of its own here: before the
// question there is no answer to follow up on, which the phase refuses, and
// after it the plan's single question is spent, which the stage budget
// refuses. A second rule saying the same thing would be a second place for it
// to drift.
func (v Validation) checkRetake(proposal ActionProposal) (ProposalOutcome, bool) {
	question := v.Inputs.Plan.RetakeQuestion
	if question == "" || !proposal.Action.asksAQuestion() {
		return ProposalOutcome{}, false
	}
	if !strings.Contains(collapseWhitespace(proposal.Content), collapseWhitespace(question)) {
		return terminal(RefusalRetakeQuestionNotVerbatim,
			"a retake asks the question the candidate chose to retake, in its original words"), true
	}
	return ProposalOutcome{}, false
}
