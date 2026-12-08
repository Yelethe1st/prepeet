package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-07: nothing a model says changes the interview until Go accepts it.
//
// Plain question text and an [END] string are control signals a model can
// emit by accident, and the current loop treats both as commands. A proposal
// names its action, its topic, its reason and the exact state it was computed
// from, so a proposal computed against a world that has since moved is
// refused by name rather than applied to a different interview.
//
// The refusals below each have their own code because they are each a
// different thing to do next: recompute, fall back to a template, or stop.
// One generic refusal would make all three indistinguishable to the caller
// and invisible in the record afterwards.

// aProposal is a valid follow-up against the state the fixtures produce, and
// the base every refusal below mutates.
func aProposal(t *testing.T, state interview.RuntimeState) interview.ActionProposal {
	t.Helper()
	// The stage a next question belongs to, which is what the projection
	// handed to the model resolves too, so a valid proposal names the stage
	// it will actually be judged against.
	stage, room := unobligatedPlan(t).StageForNextQuestion(state.Stage)
	if !room {
		t.Fatalf("the fixture state has no stage left to ask in: %+v", state.Stage)
	}
	return interview.ActionProposal{
		SchemaVersion:       interview.ProposalSchemaVersion,
		ProposalID:          "prop-1",
		SessionID:           state.SessionID,
		ConnectionEpoch:     state.ConnectionEpoch,
		BasedOnCursor:       state.FoldedCursor,
		ExpectedStateDigest: state.StateDigest,
		Action:              interview.ActionFollowUp,
		StageID:             stage.ID,
		TopicID:             "systems-design",
		CoverageTargets: []interview.CoverageTarget{
			{ItemID: "systems-design", Dimensions: []string{"tradeoffs"}},
		},
		Content:          "What alternatives did you weigh, and what did you give up?",
		ReasonCode:       "EXPLORE_TRADEOFF",
		SourceSegmentIDs: []string{"seg-3"},
		Provenance: interview.ModelProvenance{
			Route: "interviewer-primary", Model: "claude", ModelRevision: "rev-1",
			PromptVersion: "interviewer-2", PolicyVersion: "model-policy-2",
		},
	}
}

// decidingState is a session between turns, which is when a follow-up is a
// legal thing to propose.
func decidingState(t *testing.T) interview.RuntimeState {
	t.Helper()
	state, err := interview.Fold(interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: unobligatedPlan(t),
	}, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	return state
}

func validation(t *testing.T, state interview.RuntimeState) interview.Validation {
	t.Helper()
	return interview.Validation{
		Inputs: interview.RuntimeInputs{
			SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: unobligatedPlan(t),
		},
		State: state,
		Mode:  "practice",
		// The questions already asked come from the transcript, because the
		// transcript is where questions actually live. The validator does
		// not go looking for them: it judges what it is handed, and the
		// caller that owns the transcript hands them over.
		RecentQuestions: []string{
			"Tell me about a system you designed.",
			"What did you trade off?",
		},
	}
}

func TestAWellFormedProposalIsAccepted(t *testing.T) {
	state := decidingState(t)
	outcome := validation(t, state).Validate(aProposal(t, state))

	if outcome.Result != interview.ProposalAccepted {
		t.Fatalf("result = %s (%s: %s)", outcome.Result, outcome.ReasonCode, outcome.Detail)
	}
	if outcome.Normalized.Content == "" {
		t.Fatal("an accepted proposal carries no content to speak")
	}
}

func TestAProposalComputedAgainstAWorldThatMovedIsRefusedByName(t *testing.T) {
	state := decidingState(t)

	// The three ways a proposal can be about a different interview than the
	// one it arrived at, and each is its own refusal because each has its
	// own answer: recompute, or stop.
	cases := map[string]struct {
		mutate func(*interview.ActionProposal)
		code   string
		result interview.ProposalResult
	}{
		"a cursor behind the accepted one": {
			mutate: func(p *interview.ActionProposal) { p.BasedOnCursor = state.FoldedCursor - 1 },
			code:   interview.RefusalStaleCursor,
			result: interview.ProposalStaleRecompute,
		},
		"a state digest from before the last answer": {
			mutate: func(p *interview.ActionProposal) { p.ExpectedStateDigest = "sha256:earlier" },
			code:   interview.RefusalStaleState,
			result: interview.ProposalStaleRecompute,
		},
		"an epoch a resume has superseded": {
			mutate: func(p *interview.ActionProposal) { p.ConnectionEpoch = state.ConnectionEpoch - 1 },
			code:   interview.RefusalEpochStale,
			result: interview.ProposalStaleRecompute,
		},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			proposal := aProposal(t, state)
			test.mutate(&proposal)
			outcome := validation(t, state).Validate(proposal)

			if outcome.Result != test.result {
				t.Fatalf("result = %s, want %s", outcome.Result, test.result)
			}
			if outcome.ReasonCode != test.code {
				t.Fatalf("code = %q, want %q", outcome.ReasonCode, test.code)
			}
			// A stale proposal is recomputed, not spoken, so nothing may
			// come back that a caller could mistake for approved words.
			if outcome.Normalized.Content != "" {
				t.Fatal("a refused proposal carried content")
			}
		})
	}
}

func TestEachWayAProposalCanBeWrongRefusesWithItsOwnCode(t *testing.T) {
	state := decidingState(t)

	cases := map[string]struct {
		mutate func(*interview.ActionProposal)
		code   string
	}{
		"an action nothing implements": {
			mutate: func(p *interview.ActionProposal) { p.Action = "improvise" },
			code:   interview.RefusalUnknownAction,
		},
		"a stage the plan does not contain": {
			mutate: func(p *interview.ActionProposal) { p.StageID = "somewhere_else" },
			code:   interview.RefusalUnknownStage,
		},
		"a stage the next question does not belong to": {
			mutate: func(p *interview.ActionProposal) { p.StageID = "close" },
			code:   interview.RefusalWrongStage,
		},
		"a coverage target the stage does not owe": {
			mutate: func(p *interview.ActionProposal) {
				p.CoverageTargets = []interview.CoverageTarget{{ItemID: "ghost", Dimensions: []string{"outcome"}}}
			},
			code: interview.RefusalUnknownCoverageItem,
		},
		"a dimension the item does not explore": {
			mutate: func(p *interview.ActionProposal) {
				p.CoverageTargets = []interview.CoverageTarget{
					{ItemID: "systems-design", Dimensions: []string{"vibes"}}}
			},
			code: interview.RefusalUnknownDimension,
		},
		"two questions in one turn": {
			mutate: func(p *interview.ActionProposal) {
				p.Content = "What did you trade off? And what happened after?"
			},
			code: interview.RefusalCompoundQuestion,
		},
		"nothing to say for an action that speaks": {
			mutate: func(p *interview.ActionProposal) { p.Content = "   " },
			code:   interview.RefusalEmptyContent,
		},
		"an evaluation the candidate must not hear": {
			mutate: func(p *interview.ActionProposal) {
				p.Content = "That was a strong answer, so tell me about a failure."
			},
			code: interview.RefusalProhibitedContent,
		},
		"a question already asked in these words": {
			mutate: func(p *interview.ActionProposal) {
				p.Content = "What did you trade off?"
			},
			code: interview.RefusalRepeatedQuestion,
		},
		"no reason given": {
			mutate: func(p *interview.ActionProposal) { p.ReasonCode = "" },
			code:   interview.RefusalNoReason,
		},
		"a follow-up citing nothing the candidate said": {
			mutate: func(p *interview.ActionProposal) { p.SourceSegmentIDs = nil },
			code:   interview.RefusalUngroundedFollowUp,
		},
		"a schema this validator does not implement": {
			mutate: func(p *interview.ActionProposal) { p.SchemaVersion = "action-proposal-1" },
			code:   interview.RefusalUnknownSchema,
		},
		"a wait long enough to be an extension": {
			mutate: func(p *interview.ActionProposal) {
				p.Action = interview.ActionWait
				p.Content = ""
				p.RequestedWaitMS = 60_000
			},
			code: interview.RefusalWaitTooLong,
		},
		"content longer than anyone would listen to": {
			mutate: func(p *interview.ActionProposal) {
				p.Content = strings.Repeat("a very long preamble ", 60) + "and so what happened?"
			},
			code: interview.RefusalContentTooLong,
		},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			proposal := aProposal(t, state)
			test.mutate(&proposal)
			outcome := validation(t, state).Validate(proposal)

			if outcome.Result == interview.ProposalAccepted {
				t.Fatalf("%s was accepted", name)
			}
			if outcome.ReasonCode != test.code {
				t.Fatalf("code = %q, want %q (%s)", outcome.ReasonCode, test.code, outcome.Detail)
			}
			if outcome.Detail == "" {
				t.Fatal("the refusal carries no detail, so nothing can explain it later")
			}
		})
	}
}

func TestAnActionTheCurrentPhaseDoesNotAdmitIsRefused(t *testing.T) {
	// The phase is what makes an action legal or not, and the model does not
	// hold the phase. Asking while the interviewer is already speaking, or
	// following up before anyone has answered, are both proposals a fluent
	// model will make and neither is a thing the interview can do.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: unobligatedPlan(t),
	}
	listening, err := interview.Fold(inputs, aFullInterview()[:2])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	if listening.Phase != interview.PhaseListening {
		t.Fatalf("the fixture is %s, not listening", listening.Phase)
	}

	proposal := aProposal(t, listening)
	outcome := validation(t, listening).Validate(proposal)
	if outcome.ReasonCode != interview.RefusalPhaseForbidsAction {
		t.Fatalf("code = %q, want the phase refusal (%s)", outcome.ReasonCode, outcome.Detail)
	}

	// And a paused session takes no proposal at all: the candidate is not
	// there to hear it, and speaking into a dropped connection is how a
	// question is lost without anyone knowing it was asked.
	paused, err := interview.Fold(inputs, aFullInterview()[:8])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	if got := validation(t, paused).Validate(aProposal(t, paused)); got.ReasonCode != interview.RefusalPhaseForbidsAction {
		t.Fatalf("a paused session accepted %s", got.Result)
	}
}

func TestAPhaseRefusalNamesWhatThePhaseWouldHaveAccepted(t *testing.T) {
	// The agent decides again once after a refusal, and a model told only a
	// code guesses at what went wrong. Told what this moment admits, it can
	// propose one of those instead of a second refusal, which is silence for
	// a candidate waiting for a question. Ending is always among them,
	// because an interview that cannot be stopped is worse than one that
	// cannot continue.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: unobligatedPlan(t),
	}
	listening, err := interview.Fold(inputs, aFullInterview()[:2])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	outcome := validation(t, listening).Validate(aProposal(t, listening))
	assertAdmissible(t, outcome, interview.ActionEndSession, interview.ActionWait)

	paused, err := interview.Fold(inputs, aFullInterview()[:8])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	assertAdmissible(t, validation(t, paused).Validate(aProposal(t, paused)),
		interview.ActionEndSession)
}

// assertAdmissible checks a refusal names exactly these actions, in order.
func assertAdmissible(t *testing.T, outcome interview.ProposalOutcome, want ...interview.ActionKind) {
	t.Helper()
	if len(outcome.Admissible) != len(want) {
		t.Fatalf("admissible = %v, want %v (%s)", outcome.Admissible, want, outcome.Detail)
	}
	for index := range want {
		if outcome.Admissible[index] != want[index] {
			t.Fatalf("admissible = %v, want %v", outcome.Admissible, want)
		}
	}
}

func TestAQuestionEntersTheNextStageWhenTheCurrentOneIsSpent(t *testing.T) {
	// The stage the interview is in and the stage a next question belongs to
	// are different questions, and they differ at exactly the boundary. A
	// validator that conflated them would refuse every first question of
	// every stage.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: unobligatedPlan(t),
	}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	// The opening allows one question and has asked it, so the interview is
	// still in intro and the next question is not.
	if state.Stage.ID != "intro" || state.Stage.QuestionsAsked != 1 {
		t.Fatalf("the fixture is not at the boundary: %+v", state.Stage)
	}

	proposal := aProposal(t, state)
	if proposal.StageID != "competencies" {
		t.Fatalf("the next question belongs to %q", proposal.StageID)
	}
	if got := validation(t, state).Validate(proposal); got.Result != interview.ProposalAccepted {
		t.Fatalf("the first question of the next stage was refused: %s (%s)",
			got.ReasonCode, got.Detail)
	}
}

func TestAProposalPastThePlansWholeBudgetIsRefused(t *testing.T) {
	// The plan states the budget and Go enforces it. A model told about a
	// limit in a prompt will exceed it eventually, and the interview it
	// exceeds it in is a real one.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: unobligatedPlan(t),
	}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	// The closing stage asks nothing, so an interview that has reached it
	// has no stage left that can take a question.
	state.Stage = interview.StageState{ID: "close", Index: 3, QuestionsAsked: 0}
	state.StateDigest = state.Digest()

	proposal := interview.ActionProposal{
		SchemaVersion: interview.ProposalSchemaVersion, ProposalID: "prop-2",
		SessionID: state.SessionID, ConnectionEpoch: state.ConnectionEpoch,
		BasedOnCursor: state.FoldedCursor, ExpectedStateDigest: state.StateDigest,
		Action: interview.ActionAskQuestion, StageID: "close",
		Content: "One more thing?", ReasonCode: "ONE_MORE",
		Provenance: interview.ModelProvenance{Route: "interviewer-primary", Model: "claude"},
	}

	if got := validation(t, state).Validate(proposal); got.ReasonCode != interview.RefusalStageBudgetSpent {
		t.Fatalf("code = %q, want the budget refusal (%s)", got.ReasonCode, got.Detail)
	}
}

func TestScreeningRefusesContentPracticeWouldAllow(t *testing.T) {
	// Practice coaches; screening must not. The same sentence is helpful in
	// one mode and is a hiring signal delivered to a candidate mid-interview
	// in the other, so the rule is the mode's, not the sentence's.
	state := decidingState(t)
	proposal := aProposal(t, state)
	proposal.Content = "A useful tip: name the constraint first. What did you trade off?"

	screening := validation(t, state)
	screening.Mode = "screening"
	if got := screening.Validate(proposal); got.ReasonCode != interview.RefusalProhibitedContent {
		t.Fatalf("screening accepted coaching: %s (%s)", got.Result, got.Detail)
	}
}

func TestSafeNormalizationTidiesAndNeverRewrites(t *testing.T) {
	// The boundary that keeps normalization honest: whitespace is the
	// server's to tidy, and meaning is never the server's to change. A
	// prohibited or compound proposal is refused so a template or a fresh
	// proposal answers it, rather than being edited into something the model
	// did not propose and nobody reviewed.
	state := decidingState(t)
	proposal := aProposal(t, state)
	proposal.Content = "  What alternatives did you weigh,\n\n  and what did you give up?  "

	outcome := validation(t, state).Validate(proposal)
	if outcome.Result != interview.ProposalNormalized {
		t.Fatalf("result = %s, want the normalization to be declared rather than silent",
			outcome.Result)
	}
	if outcome.Normalized.Content != "What alternatives did you weigh, and what did you give up?" {
		t.Fatalf("normalized to %q", outcome.Normalized.Content)
	}
}

func TestEndSessionIsAcceptedFromAnyLivePhase(t *testing.T) {
	// A model-requested end has to work without the browser, which is
	// ICT-10's whole point, and an end refused because the interviewer was
	// mid-sentence is an interview that cannot be stopped.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: unobligatedPlan(t),
	}
	for _, cut := range []int{2, 4, 7} {
		state, err := interview.Fold(inputs, aFullInterview()[:cut])
		if err != nil {
			t.Fatalf("folding to %d: %v", cut, err)
		}
		proposal := aProposal(t, state)
		proposal.Action = interview.ActionEndSession
		proposal.Content = ""
		proposal.CoverageTargets = nil
		proposal.SourceSegmentIDs = nil

		if got := validation(t, state).Validate(proposal); got.Result != interview.ProposalAccepted {
			t.Fatalf("an end from cursor %d was refused: %s (%s)", cut, got.ReasonCode, got.Detail)
		}
	}
}

func TestEveryRefusalCodeIsDistinctAndStable(t *testing.T) {
	// Refusal codes are durable: they are written into the record and read
	// by monitoring afterwards. Two codes with one string would make a
	// question refused for one reason indistinguishable from another.
	seen := map[string]bool{}
	for _, code := range interview.RefusalCodes() {
		if code == "" {
			t.Fatal("a refusal code is empty")
		}
		if seen[code] {
			t.Fatalf("two refusals share the code %q", code)
		}
		seen[code] = true
	}
	if len(seen) < 15 {
		t.Fatalf("only %d refusal codes; the spec names more ways a proposal is wrong", len(seen))
	}
}

func TestAnAttachedInterpretationBoundsWhatTheProposalMayBe(t *testing.T) {
	// The cognitive layer's report is only worth having if it constrains
	// something. A model permitted to follow up on an answer it flagged as
	// unreadable would be using its own uncertainty as decoration, and the
	// candidate would be asked about something they may never have said.
	state := decidingState(t)
	check := validation(t, state)
	check.CandidateSegments = map[string]bool{"seg-3": true}

	unreadable := anInterpretation()
	unreadable.Observations = nil
	unreadable.Relations = nil
	unreadable.Ambiguities = nil
	unreadable.Uncertainty.Level = interview.Unassessable

	proposal := aProposal(t, state)
	proposal.Interpretation = &unreadable

	outcome := check.Validate(proposal)
	if outcome.ReasonCode != interview.RefusalUncertaintyForbidsAction {
		t.Fatalf("code = %q, want the uncertainty refusal (%s)", outcome.ReasonCode, outcome.Detail)
	}
	// What an unreadable answer permits that deciding also admits: a fresh
	// question or a move on, never a clarification of noise and never a
	// recovery acknowledgement nobody needs.
	assertAdmissible(t, outcome,
		interview.ActionAskQuestion, interview.ActionEndSession,
		interview.ActionGiveObligedDisclosure, interview.ActionInviteCandidateQuestion,
		interview.ActionTransitionTopic, interview.ActionWait, interview.ActionWrapUp)

	// And a well-supported reading permits the same follow-up, so the limit
	// is the uncertainty rather than the attachment.
	confident := anInterpretation()
	confident.Observations[0].SourceSegmentIDs = []string{"seg-3"}
	confident.Observations[1].SourceSegmentIDs = []string{"seg-3"}
	confident.Ambiguities[0].SourceSegmentIDs = []string{"seg-3"}
	confident.Uncertainty.Level = interview.WellSupported
	proposal.Interpretation = &confident

	if got := check.Validate(proposal); got.Result != interview.ProposalAccepted {
		t.Fatalf("a well-supported reading was refused: %s (%s)", got.ReasonCode, got.Detail)
	}
}

func TestAnUngroundedInterpretationRefusesTheWholeProposal(t *testing.T) {
	// A proposal is a package. Accepting the question while discarding the
	// reasoning that produced it would speak words justified by something
	// the system had already rejected.
	state := decidingState(t)
	check := validation(t, state)
	check.CandidateSegments = map[string]bool{"seg-3": true}

	fabricated := anInterpretation()
	fabricated.Observations[0].SourceSegmentIDs = []string{"seg-nobody-said-this"}

	proposal := aProposal(t, state)
	proposal.Interpretation = &fabricated

	if got := check.Validate(proposal); got.ReasonCode != interview.RefusalUngroundedInterpretation {
		t.Fatalf("code = %q (%s)", got.ReasonCode, got.Detail)
	}
}
