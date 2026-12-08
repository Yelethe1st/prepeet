package interview_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-13: the model is given the interview's state, not a description of it.
//
// The prompt used to say "follow this plan in order" and list some stage
// names, then hope. A model told about a budget in prose is a model that
// believes it has a budget, which is a different thing from an interview with
// one, and the difference arrives as a candidate asked a ninth question in an
// eight-question stage.
//
// So Go computes what is true and hands it over: where the interview is, what
// coverage is still owed, which actions are admissible right now, how long is
// left, and what to say if the provider does not answer. The model reasons
// inside constraints it can read and cannot change.

func projection(t *testing.T) interview.ControllerContext {
	t.Helper()
	plan := runtimePlan(t)
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: plan,
	}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	ledger := interview.NewCoverage(plan)
	if err := ledger.Offered("systems-design", 2); err != nil {
		t.Fatalf("offering: %v", err)
	}
	return interview.Project(interview.ProjectionInputs{
		Runtime: inputs, State: state, Mode: "practice", Coverage: ledger,
		Timing:          interview.TimingPolicy{Version: 1, MaxOverrunSeconds: 300},
		RecentQuestions: []string{"Tell me about a system you designed."},
	})
}

func TestTheModelIsToldWhereTheInterviewIs(t *testing.T) {
	context := projection(t)

	if context.SchemaVersion != interview.ContextSchemaVersion {
		t.Fatalf("schema = %q", context.SchemaVersion)
	}
	// The cursor and the digest a proposal must be computed against, so the
	// model can bind its answer to the state it actually saw. Without these
	// a proposal cannot be checked for staleness at all.
	if context.BasedOnCursor != 4 || context.ExpectedStateDigest == "" {
		t.Fatalf("context = %+v", context)
	}
	if context.ConnectionEpoch != 1 {
		t.Fatalf("epoch = %d", context.ConnectionEpoch)
	}
	if context.Phase != interview.PhaseDeciding {
		t.Fatalf("phase = %s", context.Phase)
	}
	// The stage a next question belongs to, resolved by the same function
	// the validator uses, so the model is told the stage its proposal will
	// be judged against rather than the one the last question landed in.
	if context.StageID != "competencies" {
		t.Fatalf("stage = %q", context.StageID)
	}
}

func TestTheAllowedActionsAreComputedRatherThanDescribed(t *testing.T) {
	// The prompt cannot enumerate what is legal right now, because what is
	// legal depends on the phase, the budget and the clock. Handing the
	// model the computed list is the difference between a rule it might
	// follow and a rule it cannot break without being refused.
	context := projection(t)

	allowed := map[interview.ActionKind]bool{}
	for _, action := range context.AllowedActions {
		allowed[action] = true
	}
	if !allowed[interview.ActionAskQuestion] || !allowed[interview.ActionFollowUp] {
		t.Fatalf("allowed = %v while deciding between turns", context.AllowedActions)
	}
	// Nothing that would be refused: offering an action the validator will
	// reject wastes a provider call and teaches the model a rule that is
	// not true.
	for _, action := range context.AllowedActions {
		if action == interview.ActionEndSession {
			continue
		}
		if !phaseWouldAdmit(t, context, action) {
			t.Fatalf("%s is offered and would be refused", action)
		}
	}
}

func TestTheModelSeesWhatCoverageIsStillOwed(t *testing.T) {
	context := projection(t)

	if len(context.Coverage) != 1 {
		t.Fatalf("coverage = %+v", context.Coverage)
	}
	item := context.Coverage[0]
	if item.ID != "systems-design" || !item.Required {
		t.Fatalf("item = %+v", item)
	}
	// Offered, because the interviewer asked: the model needs the
	// difference between "not yet raised" and "raised and not yet answered"
	// to decide whether to follow up or move on.
	if item.Status != interview.CoverageOpportunityOffered {
		t.Fatalf("status = %s", item.Status)
	}
	if len(item.Dimensions) == 0 {
		t.Fatalf("the model is not told what %q can be explored along", item.ID)
	}
}

func TestTheBudgetsAreNumbersRatherThanAdvice(t *testing.T) {
	context := projection(t)

	// What the stage has left, so a model deciding whether to probe once
	// more can see whether there is room rather than guess.
	if context.QuestionsRemainingInStage != 6 {
		t.Fatalf("questions remaining = %d", context.QuestionsRemainingInStage)
	}
	if context.FollowUpsPerTopic != 2 {
		t.Fatalf("follow-ups = %d", context.FollowUpsPerTopic)
	}
	if context.RemainingMS <= 0 {
		t.Fatalf("remaining = %dms", context.RemainingMS)
	}
	if context.Threshold != interview.ThresholdRunning {
		t.Fatalf("threshold = %s", context.Threshold)
	}
}

func TestTheModelIsGivenTheWordsToUseWhenItCannotAnswer(t *testing.T) {
	// The fallback has to be plan-aware. A generic question asked at a
	// moment the plan had a specific obligation for is how a provider
	// outage quietly costs a candidate their coverage, and it is not
	// visible afterwards as anything but a slightly odd interview.
	context := projection(t)

	if len(context.Fallbacks) == 0 {
		t.Fatal("the model has nothing approved to fall back to")
	}
	for _, dimension := range context.Coverage[0].Dimensions {
		if strings.TrimSpace(context.Fallbacks[dimension]) == "" {
			t.Fatalf("no fallback for %q, which the stage may need to explore", dimension)
		}
	}
	// And the closing words, because the one moment a fallback matters most
	// is the one where the interview has to end well.
	if strings.TrimSpace(context.Fallbacks["close"]) == "" {
		t.Fatal("no closing fallback")
	}
}

func TestScreeningCarriesItsOwnRules(t *testing.T) {
	// The same model, told different things, because the same sentence is
	// the product working in practice and a hiring signal delivered
	// mid-interview in screening.
	plan := runtimePlan(t)
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:b", Plan: plan}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	screening := interview.Project(interview.ProjectionInputs{
		Runtime: inputs, State: state, Mode: "screening",
		Coverage: interview.NewCoverage(plan),
	})

	joined := strings.ToLower(strings.Join(screening.Rules, " "))
	if !strings.Contains(joined, "coach") && !strings.Contains(joined, "advice") {
		t.Fatalf("screening was not told not to coach: %v", screening.Rules)
	}
	practice := projection(t)
	if len(practice.Rules) == len(screening.Rules) {
		t.Fatal("practice and screening were given the same rules")
	}
	// Both are told the things no interview may do, whatever the mode.
	for _, rules := range [][]string{practice.Rules, screening.Rules} {
		if !strings.Contains(strings.ToLower(strings.Join(rules, " ")), "evaluat") {
			t.Fatalf("no rule against evaluating mid-interview: %v", rules)
		}
	}
}

func TestTheProjectionIsRebuildableAndCarriesNoJudgement(t *testing.T) {
	// Rebuildable, because a projection that could not be recomputed from
	// authoritative state would be a second source of truth handed to the
	// one component that must not hold one.
	first := projection(t)
	second := projection(t)

	firstBody, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	secondBody, err := json.Marshal(second)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	if string(firstBody) != string(secondBody) {
		t.Fatalf("two projections of one state differ:\n%s\n%s", firstBody, secondBody)
	}

	// And nothing it carries reads as an assessment. The model is deciding
	// what to ask next; a hint about how the candidate is doing would make
	// that decision an assessment nobody reviewed.
	//
	// The rules are excluded because they are where the words legitimately
	// appear: a rule against scoring has to say "score". Everything else is
	// data about the interview and has no business containing any of them.
	carried := first
	carried.Rules = nil
	body, err := json.Marshal(carried)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	for _, word := range []string{"score", "band", "strong", "weak", "rating", "grade"} {
		if strings.Contains(strings.ToLower(string(body)), word) {
			t.Fatalf("the projection carries %q: %s", word, body)
		}
	}

	// And the rules do forbid it, which is the other half: excluding them
	// from the scan above is only safe because this holds.
	if !strings.Contains(strings.ToLower(strings.Join(first.Rules, " ")), "score") {
		t.Fatalf("no rule against scoring mid-interview: %v", first.Rules)
	}
}

func TestInsideTheClosingReserveTheModelIsOnlyOfferedTheWayOut(t *testing.T) {
	// The clock's rules reach the model as the list of things it may do,
	// not as a sentence about time. A model offered ask_question with two
	// minutes of reserve left will use it.
	plan := runtimePlan(t)
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:b", Plan: plan}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	state.ActiveTimeMS = 1_380_000
	state.StateDigest = state.Digest()

	context := interview.Project(interview.ProjectionInputs{
		Runtime: inputs, State: state, Mode: "practice",
		Coverage: interview.NewCoverage(plan),
		Timing:   interview.TimingPolicy{Version: 1, MaxOverrunSeconds: 300},
	})

	if context.Threshold != interview.ThresholdCloseReserve {
		t.Fatalf("threshold = %s", context.Threshold)
	}
	for _, action := range context.AllowedActions {
		switch action {
		case interview.ActionAskQuestion, interview.ActionFollowUp,
			interview.ActionClarifyTranscript, interview.ActionTransitionTopic:
			t.Fatalf("%s was offered inside the closing reserve", action)
		}
	}
	if len(context.AllowedActions) == 0 {
		t.Fatal("the model was offered nothing at all, which is a deadlock with a person in it")
	}
	// The obligation itself, and not only the threshold's name. This had no
	// reader anywhere: the clock computed that a closing was owed and the
	// model was never told, so the only way an interview wrapped up was the
	// model deciding to on its own.
	if !context.MustWrapUp {
		t.Fatal("inside the closing reserve and the model is not told it owes a closing")
	}
	// Everything still offered has to be something the validator will accept,
	// or the model picks it, the proposal is refused, and the candidate sits
	// through a silent turn in the part of the interview with the least time
	// to spare.
	for _, action := range context.AllowedActions {
		if !phaseWouldAdmit(t, context, action) {
			t.Fatalf("%s is offered inside the reserve and refused by the validator", action)
		}
	}
}

// phaseWouldAdmit checks an offered action against the validator, which is
// the thing that will actually judge the proposal.
func phaseWouldAdmit(t *testing.T, context interview.ControllerContext, action interview.ActionKind) bool {
	t.Helper()
	plan := runtimePlan(t)
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: plan,
	}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	proposal := interview.ActionProposal{
		SchemaVersion: interview.ProposalSchemaVersion, ProposalID: "prop-check",
		SessionID: state.SessionID, ConnectionEpoch: state.ConnectionEpoch,
		BasedOnCursor: state.FoldedCursor, ExpectedStateDigest: state.StateDigest,
		Action: action, StageID: context.StageID,
		Content: "A question?", ReasonCode: "CHECK",
		SourceSegmentIDs: []string{"seg-3"},
		Provenance:       interview.ModelProvenance{Route: "r", Model: "m"},
	}
	outcome := interview.Validation{
		Inputs: inputs, State: state, Mode: "practice",
		Timing: interview.TimingPolicy{Version: 1, MaxOverrunSeconds: 300},
	}.Validate(proposal)
	return outcome.ReasonCode != interview.RefusalPhaseForbidsAction &&
		outcome.ReasonCode != interview.RefusalCloseReserve &&
		outcome.ReasonCode != interview.RefusalStageBudgetSpent
}

func TestAnUnreachedItemNeverReachesTheModelAsABareStatus(t *testing.T) {
	// The invariant behind the criterion. A coverage status with no reason
	// beside it is a bare fraction, and a bare fraction in front of a
	// reviewer reads as a statement about the candidate rather than about
	// the interview. They travel together or not at all.
	plan := runtimePlan(t)
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:b", Plan: plan}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}

	for _, reason := range []interview.UnreachedReason{
		interview.UnreachedTimeExpired, interview.UnreachedInterruption,
		interview.UnreachedDeclined, interview.UnreachedNotScheduled,
	} {
		ledger := interview.NewCoverage(plan)
		if err := ledger.Unreached("systems-design", reason); err != nil {
			t.Fatalf("closing: %v", err)
		}
		context := interview.Project(interview.ProjectionInputs{
			Runtime: inputs, State: state, Mode: "practice", Coverage: ledger,
		})

		item := context.Coverage[0]
		if item.Status != interview.CoverageUnreached {
			t.Fatalf("status = %s", item.Status)
		}
		if item.UnreachedReason != reason {
			t.Fatalf("reason = %q, want %q", item.UnreachedReason, reason)
		}
		if item.Explanation == "" {
			t.Fatalf("%s carries no explanation, so a surface could show the status alone", reason)
		}
	}
}

func TestTheAgentIsToldWhenItMayBeInterrupted(t *testing.T) {
	// The policy exists and is decided in Go, but the decision has to be made
	// in the agent: it runs per audio frame while the interviewer is speaking,
	// and a round trip per frame is not an interruption, it is a delay. So the
	// rules travel to the enforcer, and the projection is how they travel.
	//
	// Without this the agent has no policy at all, which in practice means the
	// most permissive one: interrupt on anything, or never interrupt. Both are
	// wrong for somebody, and neither is a decision anybody made.
	context := interview.Project(interview.ProjectionInputs{
		Runtime: interview.RuntimeInputs{SessionID: "ses-1", Plan: runtimePlan(t)},
		Mode:    "practice",
		Timing:  interview.TimingPolicy{Version: 1},
		BargeIn: interview.BargeInPolicy{
			Version: interview.BargeInPolicyVersion, Mode: interview.BargeInStop,
			MinimumSpeechMS: 400, MinimumEnergy: 0.15, ProtectedOpeningMS: 700,
		},
	})

	if context.BargeIn.Version != interview.BargeInPolicyVersion {
		t.Fatalf("policy = %+v", context.BargeIn)
	}
	if context.BargeIn.Mode != interview.BargeInStop {
		t.Fatalf("mode = %q", context.BargeIn.Mode)
	}
	// The thresholds themselves, because an agent given a mode and no numbers
	// has to invent them, and invented numbers are the false-cutoff problem.
	if context.BargeIn.MinimumSpeechMS != 400 || context.BargeIn.ProtectedOpeningMS != 700 {
		t.Fatalf("thresholds = %+v", context.BargeIn)
	}
}

func TestAnAccommodationAgainstInterruptionSurvivesTheProjection(t *testing.T) {
	// The one that matters. A policy resolved from an accommodation and then
	// dropped on the way to the agent is worse than never having resolved it,
	// because the record says the accommodation was applied.
	context := interview.Project(interview.ProjectionInputs{
		Runtime: interview.RuntimeInputs{SessionID: "ses-1", Plan: runtimePlan(t)},
		Mode:    "screening",
		Timing:  interview.TimingPolicy{Version: 1},
		BargeIn: interview.BargeInPolicy{
			Version: interview.BargeInPolicyVersion, Mode: interview.BargeInDisabled,
			FromAccommodation: true,
		},
	})

	if context.BargeIn.Mode != interview.BargeInDisabled {
		t.Fatalf("the accommodation did not reach the agent: %+v", context.BargeIn)
	}
	if !context.BargeIn.FromAccommodation {
		t.Fatal("the agent cannot tell an accommodation from a persona preference")
	}

	// And it survives the wire, because the agent reads JSON rather than a Go
	// struct. A field that marshals away is one the agent never sees.
	encoded, err := json.Marshal(context)
	if err != nil {
		t.Fatalf("marshalling: %v", err)
	}
	var wire struct {
		BargeIn struct {
			Mode              string `json:"mode"`
			FromAccommodation bool   `json:"from_accommodation"`
		} `json:"barge_in"`
	}
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if wire.BargeIn.Mode != string(interview.BargeInDisabled) || !wire.BargeIn.FromAccommodation {
		t.Fatalf("on the wire = %+v", wire.BargeIn)
	}
}

func TestAPracticeSessionIsGroundedAndAScreeningOneIsNot(t *testing.T) {
	// The projection is where grounding reaches the model, so it is where the
	// practice-only rule has to hold. A screening context that carried a
	// candidate's CV would be an interview shaped around one person, served to
	// the surface that decides whether they get a job.
	grounded := interview.BuildGrounding(interview.GroundingInputs{
		Mode:  "practice",
		Facts: []interview.GroundingFact{{Kind: "achievement", Value: "Led a migration", Confidence: 0.9}},
	})
	context := interview.Project(interview.ProjectionInputs{
		Runtime: interview.RuntimeInputs{SessionID: "ses-1", Plan: runtimePlan(t)},
		Mode:    "practice", Timing: interview.TimingPolicy{Version: 1},
		Grounding: grounded,
	})
	if len(context.Grounding.MayAskAbout) == 0 {
		t.Fatal("a practice session reached the model with no grounding")
	}
	if len(context.Grounding.Rules) == 0 {
		t.Fatal("the grounding arrived without the rules that bound it")
	}

	refused := interview.BuildGrounding(interview.GroundingInputs{
		Mode:  "screening",
		Facts: []interview.GroundingFact{{Kind: "achievement", Value: "Led a migration", Confidence: 0.9}},
	})
	screening := interview.Project(interview.ProjectionInputs{
		Runtime: interview.RuntimeInputs{SessionID: "ses-2", Plan: runtimePlan(t)},
		Mode:    "screening", Timing: interview.TimingPolicy{Version: 1},
		Grounding: refused,
	})
	if len(screening.Grounding.MayAskAbout) != 0 {
		t.Fatalf("a screening context carried a candidate's documents: %+v",
			screening.Grounding)
	}
	if screening.Grounding.Reason == "" {
		t.Fatal("the absence is silent, so it reads as a failure rather than a refusal")
	}
}

func TestTheProjectionHasNowhereToPutAJudgementAboutADocument(t *testing.T) {
	// Criterion 11's sibling, for the new material. The projection is served
	// to the component that decides the next question, and a field saying how
	// well somebody matches a job would be read as an assessment made by a
	// text extractor.
	grounded := interview.BuildGrounding(interview.GroundingInputs{
		Mode:            "practice",
		Facts:           []interview.GroundingFact{{Kind: "skill", Value: "Distributed systems", Confidence: 0.9}},
		JobRequirements: []string{"we need distributed systems experience"},
	})
	context := interview.Project(interview.ProjectionInputs{
		Runtime: interview.RuntimeInputs{SessionID: "ses-1", Plan: runtimePlan(t)},
		Mode:    "practice", Timing: interview.TimingPolicy{Version: 1},
		Grounding: grounded,
	})

	encoded, err := json.Marshal(context.Grounding)
	if err != nil {
		t.Fatalf("marshalling: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	for _, forbidden := range []string{
		"match", "fit", "score", "gap", "strength", "weakness", "assessment",
	} {
		if _, present := wire[forbidden]; present {
			t.Fatalf("the grounding carries %q", forbidden)
		}
	}
}

// Every coverage item the model is shown says which stage owns it.
//
// The ledger spans the whole plan, and the validator accepts a coverage target
// only if the stage the question enters owns that item. Without the owning
// stage on each brief the model is shown four topics, told which ones are
// still owed an opportunity, and given no way to tell that none of them may be
// named in the stage it is asking into.
//
// That is not a refusal it can learn from. A live interview opened, gave its
// disclosure, and then refused three consecutive opening questions with
// UNKNOWN_COVERAGE_ITEM because the opening stage owns no coverage items at
// all. The refusal is terminal and nothing retries it, so the candidate sat in
// silence having heard only the recording notice.
func TestEachCoverageItemSaysWhichStageOwnsIt(t *testing.T) {
	context := projection(t)

	if len(context.Coverage) == 0 {
		t.Fatal("no coverage to check")
	}
	for _, item := range context.Coverage {
		if item.StageID == "" {
			t.Fatalf("%q does not say which stage owns it, so the model cannot "+
				"tell whether it may name it in the stage it is asking into", item.ID)
		}
		var owned bool
		for _, stage := range runtimePlan(t).Stages {
			if stage.ID != item.StageID {
				continue
			}
			for _, candidate := range stage.CoverageItems {
				if candidate.ID == item.ID {
					owned = true
				}
			}
		}
		if !owned {
			t.Fatalf("stage %q does not own %q", item.StageID, item.ID)
		}
	}
}

func TestWithEveryStageFullFollowUpsAreStillBoundedByTheStageTheInterviewIsIn(t *testing.T) {
	// No stage can take another question, so there is no "next" stage to
	// bound follow-ups by. The bound must then be the current stage's, not
	// no bound at all: an interview with its questions spent is exactly when
	// an unbounded probe would monopolize what is left of it.
	plan := runtimePlan(t)
	last := len(plan.Stages) - 1
	limit := 3
	plan.Stages[last].MaxFollowUpsPerTopic = &limit
	final := plan.Stages[last]
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: plan}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	state.Stage = interview.StageState{ID: final.ID, Index: last, QuestionsAsked: final.MaxQuestions}
	ledger := interview.NewCoverage(plan)
	if err := ledger.Offered("systems-design", 2); err != nil {
		t.Fatalf("offering: %v", err)
	}
	if err := ledger.FollowedUp("systems-design"); err != nil {
		t.Fatalf("following up: %v", err)
	}

	context := interview.Project(interview.ProjectionInputs{
		Runtime: inputs, State: state, Mode: "practice", Coverage: ledger,
		Timing: interview.TimingPolicy{Version: 1, MaxOverrunSeconds: 300},
	})
	if context.QuestionsRemainingInStage != 0 {
		t.Fatalf("questions remaining = %d, want none", context.QuestionsRemainingInStage)
	}
	left, bounded := context.Schedule.FollowUpsRemaining["systems-design"]
	if !bounded || left != *final.MaxFollowUpsPerTopic-1 {
		t.Fatalf("follow-ups remaining = %d (bounded %v), want the current stage's %d less the one spent",
			left, bounded, *final.MaxFollowUpsPerTopic)
	}
}
