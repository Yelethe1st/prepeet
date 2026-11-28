package interview_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Required disclosures as controller obligations (criterion 17).
//
// A plan named its obligations and nothing read them: not the fold, not the
// projection, not the validator. A "recording reminder" was an identifier in
// a JSON file, and whether a candidate ever heard one depended on a prompt
// suggesting it. These tests are the difference between an obligation and a
// suggestion: the interview cannot move past the stage that owes one, cannot
// end while the closing stage owes one, and cannot satisfy either with a
// paraphrase.

func obligationEvent(t *testing.T, sequence int, obligation string) interview.ControlEvent {
	t.Helper()
	payload, err := json.Marshal(map[string]string{"obligation_id": obligation, "stage_id": "intro"})
	if err != nil {
		t.Fatal(err)
	}
	// Through `at`, so the event sits on the same clock as the others. A
	// zero OccurredAt would put it in year one and the fold would count the
	// two millennia since as active time.
	return at(sequence, "runtime.obligation.given", string(payload), time.Duration(sequence)*5*time.Second)
}

// Event shorthands over runtime_test's `at`, named so they cannot collide
// with anything else in the package.
func oblSaid(sequence int, speaker, text string) interview.ControlEvent {
	payload, _ := json.Marshal(map[string]any{"speaker": speaker, "text": text})
	return at(sequence, "transcript.segment.final", string(payload), time.Duration(sequence)*5*time.Second)
}

func oblBoundary(sequence int, speaker string) interview.ControlEvent {
	return at(sequence, "turn.boundary", `{"speaker":"`+speaker+`"}`, time.Duration(sequence)*5*time.Second)
}

// unobligatedPlan is the fixture plan with its obligations removed, for tests
// about every other rule. They used runtimePlan and started failing the moment
// obligations were enforced, which is the enforcement working: the opening
// owes a disclosure and a question that leaves it is refused. Those tests are
// about compound questions and stage budgets, not disclosures, and stripping
// the obligations says so rather than padding every event stream with facts
// the test is not about.
func unobligatedPlan(t *testing.T) interview.Plan {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(encode(t), &body); err != nil {
		t.Fatalf("decoding the fixture: %v", err)
	}
	stages, _ := body["stages"].([]any)
	for _, raw := range stages {
		if stage, ok := raw.(map[string]any); ok {
			delete(stage, "required_obligations")
		}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := interview.ParsePlan(encoded)
	if err != nil {
		t.Fatalf("the unobligated fixture does not parse: %v", err)
	}
	return plan
}

func validationAt(t *testing.T, events []interview.ControlEvent) (interview.Validation, interview.RuntimeState) {
	t.Helper()
	plan := runtimePlan(t)
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:b", Plan: plan}
	state, err := interview.Fold(inputs, events)
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	return interview.Validation{Inputs: inputs, State: state, Mode: "screening"}, state
}

func proposalIn(state interview.RuntimeState, action interview.ActionKind, stage, content string) interview.ActionProposal {
	return interview.ActionProposal{
		SchemaVersion: interview.ProposalSchemaVersion, ProposalID: "p-1", SessionID: "ses-1",
		ConnectionEpoch: state.ConnectionEpoch, BasedOnCursor: state.FoldedCursor,
		ExpectedStateDigest: state.StateDigest,
		Action:              action, StageID: stage, Content: content, ReasonCode: "NEXT_PLANNED_QUESTION",
		Provenance: interview.ModelProvenance{Route: "r", Model: "m"},
	}
}

func TestAPlanMustGiveEveryObligationItsWords(t *testing.T) {
	// The five proposed plans named obligations with no words to say them
	// in. Under the rules below that is an obligation nobody could ever
	// satisfy and an interview that could never end, so it is refused at
	// parse time rather than discovered at the close.
	body := map[string]any{
		"schema_version": "2.0", "shape": "shape_technical",
		"time": map[string]any{"target_minutes": 25, "close_reserve_seconds": 120, "max_overrun_seconds": 300},
		"stages": []any{
			map[string]any{"id": "intro", "kind": "opening", "min_questions": 1, "max_questions": 1,
				"required_obligations": []any{"recording-reminder"}},
			map[string]any{"id": "close", "kind": "closing", "min_questions": 0, "max_questions": 0},
		},
		"fallback_templates": map[string]any{"opening": "Welcome.", "close": "Thank you."},
	}
	encoded, _ := json.Marshal(body)

	_, err := interview.ParsePlan(encoded)

	if err == nil || !strings.Contains(err.Error(), "recording-reminder") {
		t.Fatalf("a plan with a wordless obligation parsed: %v", err)
	}
}

func TestTheFoldRemembersWhichObligationsWereGiven(t *testing.T) {
	// Folded from a durable fact, so a resumed worker owes exactly what a
	// replayed one owes, and a model asserting it already said the words
	// changes nothing.
	plan := runtimePlan(t)
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:b", Plan: plan}

	before, err := interview.Fold(inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := interview.Fold(inputs, []interview.ControlEvent{obligationEvent(t, 1, "recording-reminder")})
	if err != nil {
		t.Fatal(err)
	}

	if len(before.ObligationsGiven) != 0 {
		t.Fatalf("a fresh session has given %v", before.ObligationsGiven)
	}
	if len(after.ObligationsGiven) != 1 || after.ObligationsGiven[0] != "recording-reminder" {
		t.Fatalf("given = %v", after.ObligationsGiven)
	}
	if before.StateDigest == after.StateDigest {
		t.Fatal("giving a disclosure did not change the state's identity, so a snapshot could not tell")
	}
}

func TestTheProjectionSaysWhatIsOwedAndInWhichWords(t *testing.T) {
	plan := runtimePlan(t)
	validation, state := validationAt(t, nil)

	context := interview.Project(interview.ProjectionInputs{
		Runtime: validation.Inputs, State: state, Mode: "screening",
		Coverage: interview.NewCoverage(plan),
	})

	if len(context.ObligationsOwed) != 2 {
		t.Fatalf("owed = %+v, want the opening's and the closing's", context.ObligationsOwed)
	}
	now, later := context.ObligationsOwed[0], context.ObligationsOwed[1]
	if now.ID != "recording-reminder" || now.Due != "now" || now.Text == "" {
		t.Fatalf("first = %+v", now)
	}
	if later.ID != "completion-explanation" || later.Due != "before_ending" {
		t.Fatalf("second = %+v", later)
	}
	if now.Text != plan.ObligationText("recording-reminder") {
		t.Fatal("the projection carries words other than the pinned ones")
	}
}

func TestAQuestionMayNotLeaveAStageThatStillOwesADisclosure(t *testing.T) {
	// The opening owes the recording reminder. The first question is asked
	// in the opening; the second would enter the coverage stage, and that
	// is the move the obligation blocks.
	validation, state := validationAt(t, []interview.ControlEvent{
		oblSaid(1, "interviewer", "Welcome. Tell me about yourself."),
		oblSaid(2, "candidate", "I build things."),
		oblBoundary(3, "candidate"),
	})

	outcome := validation.Validate(proposalIn(state, interview.ActionAskQuestion, "competencies",
		"Tell me about a system you designed."))

	if outcome.ReasonCode != interview.RefusalObligationOwed {
		t.Fatalf("code = %q detail=%q, want the stage's obligation to block the move", outcome.ReasonCode, outcome.Detail)
	}
	if outcome.Result != interview.ProposalTerminal {
		t.Fatalf("result = %s; recomputing will not give the disclosure", outcome.Result)
	}
}

func TestADisclosureIsAcceptedOnlyInItsPinnedWords(t *testing.T) {
	validation, state := validationAt(t, nil)
	pinned := runtimePlan(t).ObligationText("recording-reminder")

	verbatim := proposalIn(state, interview.ActionGiveObligedDisclosure, "intro", pinned)
	verbatim.ObligationID = "recording-reminder"
	if outcome := validation.Validate(verbatim); outcome.Result != interview.ProposalAccepted {
		t.Fatalf("the pinned words were refused: %s %s", outcome.ReasonCode, outcome.Detail)
	}

	paraphrased := verbatim
	paraphrased.Content = "Just so you know, we're recording this."
	if outcome := validation.Validate(paraphrased); outcome.ReasonCode != interview.RefusalDisclosureNotVerbatim {
		t.Fatalf("a paraphrase was answered %q", outcome.ReasonCode)
	}

	unknown := verbatim
	unknown.ObligationID = "gdpr-notice"
	if outcome := validation.Validate(unknown); outcome.ReasonCode != interview.RefusalUnknownObligation {
		t.Fatalf("an obligation the plan does not owe was answered %q", outcome.ReasonCode)
	}
}

func TestTheInterviewMayNotEndWhileTheClosingDisclosureIsOwed(t *testing.T) {
	validation, state := validationAt(t, []interview.ControlEvent{
		obligationEvent(t, 1, "recording-reminder"),
	})

	outcome := validation.Validate(proposalIn(state, interview.ActionEndSession, "intro", ""))

	if outcome.ReasonCode != interview.RefusalObligationOwed {
		t.Fatalf("ending with the completion explanation owed was answered %q", outcome.ReasonCode)
	}
	if !strings.Contains(outcome.Detail, "completion-explanation") {
		t.Fatalf("the refusal does not name what is owed: %s", outcome.Detail)
	}
}

func TestOnceEveryDisclosureIsGivenTheInterviewMayEnd(t *testing.T) {
	// The other half, and the reason the rule above is not a deadlock.
	validation, state := validationAt(t, []interview.ControlEvent{
		obligationEvent(t, 1, "recording-reminder"),
		obligationEvent(t, 2, "completion-explanation"),
	})

	outcome := validation.Validate(proposalIn(state, interview.ActionEndSession, "intro", ""))

	if outcome.ReasonCode == interview.RefusalObligationOwed {
		t.Fatalf("every disclosure was given and ending was still refused: %s", outcome.Detail)
	}
}

func TestADisclosureMayBeGivenPastTheCeiling(t *testing.T) {
	// Past the ceiling everything but ending is refused, and a disclosure
	// is the one exception: the agent gives what is owed and then ends,
	// which is the only order in which a candidate at their deadline is
	// both told what happens next and not held past it. Ending itself is
	// admissible there whatever is owed, so a skipped disclosure at the
	// ceiling is measured as a breach rather than prevented by a deadlock.
	validation, state := validationAt(t, []interview.ControlEvent{
		obligationEvent(t, 1, "recording-reminder"),
	})
	state.ActiveTimeMS = 40 * 60_000
	state.StateDigest = state.Digest()
	validation.State = state
	validation.Timing = interview.TimingPolicy{MaxOverrunSeconds: 300}

	disclosure := proposalIn(state, interview.ActionGiveObligedDisclosure, "intro",
		runtimePlan(t).ObligationText("completion-explanation"))
	disclosure.ObligationID = "completion-explanation"
	outcome := validation.Validate(disclosure)

	if outcome.ReasonCode == interview.RefusalPastHardDeadline {
		t.Fatal("the closing disclosure was refused past the ceiling, which leaves nothing admissible")
	}
	if outcome.Result != interview.ProposalAccepted {
		t.Fatalf("outcome = %s %s", outcome.ReasonCode, outcome.Detail)
	}
}

func TestAFollowUpPastTheStagesLimitIsRefused(t *testing.T) {
	// Rule 2 at the validator: the scheduler tells the model how many
	// probes remain, and this is the refusal for one that did not listen.
	plan := runtimePlan(t)
	ledger := interview.NewCoverage(plan)
	var stage interview.Stage
	for _, candidate := range plan.Stages {
		if candidate.Kind == interview.StageCoverage {
			stage = candidate
		}
	}
	if stage.MaxFollowUpsPerTopic == nil || len(stage.CoverageItems) == 0 {
		t.Skip("the fixture's coverage stage has no follow-up limit to exhaust")
	}
	item := stage.CoverageItems[0].ID
	if err := ledger.Offered(item, 1); err != nil {
		t.Fatal(err)
	}
	for range *stage.MaxFollowUpsPerTopic {
		if err := ledger.FollowedUp(item); err != nil {
			t.Fatal(err)
		}
	}
	validation, state := validationAt(t, []interview.ControlEvent{
		obligationEvent(t, 1, "recording-reminder"),
		oblSaid(2, "interviewer", "Welcome."),
		oblSaid(3, "candidate", "Hello."),
		oblBoundary(4, "candidate"),
		oblSaid(5, "interviewer", "Tell me about a system you designed."),
		oblSaid(6, "candidate", "We sharded by region."),
		oblBoundary(7, "candidate"),
	})
	validation.Coverage = ledger

	probe := proposalIn(state, interview.ActionFollowUp, stage.ID, "And what did you trade off?")
	probe.SourceSegmentIDs = []string{"seg-6"}
	probe.CoverageTargets = []interview.CoverageTarget{{ItemID: item}}
	outcome := validation.Validate(probe)

	if outcome.ReasonCode != interview.RefusalFollowUpsExhausted {
		t.Fatalf("code = %q detail=%q", outcome.ReasonCode, outcome.Detail)
	}
}

// A disclosure names the obligation it discharges, and that is what decides
// whether it may be given. Judging it against the stage the interview is in
// as well deadlocked a live practice interview: the candidate's first answer
// landed, the stage still owed its disclosure, and from there
//
//	ask_question             refused OBLIGATION_OWED
//	give_obliged_disclosure  refused WRONG_STAGE
//
// repeated until the session was sealed. The question could not be asked
// until the disclosure was given and the disclosure could not be given at
// all, so the interviewer simply stopped speaking.
//
// checkObligations already proves the obligation is owed here and carries its
// approved words, which is the whole of what makes a disclosure admissible.
// The stage on the proposal adds nothing to that and is the half that could
// refuse it, which is why the two now disagree here and not in production.
func TestADisclosureIsJudgedByItsObligationRatherThanItsStage(t *testing.T) {
	validation, state := validationAt(t, nil)
	plan := runtimePlan(t)

	// The closing stage's disclosure, offered while the interview is still
	// in the opening. ObligationsOwed says exactly this one "may be given at
	// any point but must be given before the interview ends", so a refusal
	// here contradicts the rule the projection reports to the agent.
	early := proposalIn(state, interview.ActionGiveObligedDisclosure, "close",
		plan.ObligationText("completion-explanation"))
	early.ObligationID = "completion-explanation"

	outcome := validation.Validate(early)

	if outcome.ReasonCode == interview.RefusalWrongStage {
		t.Fatalf("the closing disclosure was refused %q in stage %q, so an "+
			"obligation the interview owes cannot be discharged where it stands",
			outcome.ReasonCode, state.Stage.ID)
	}
	if outcome.Result != interview.ProposalAccepted {
		t.Fatalf("result = %s (%s: %s)", outcome.Result, outcome.ReasonCode, outcome.Detail)
	}
}

// The exemption is for disclosures and nothing else: a question still belongs
// to the stage it would enter, which is what stops a model asking its way
// into a stage the plan has not reached.
func TestAQuestionIsStillBoundToItsStage(t *testing.T) {
	validation, state := validationAt(t, nil)

	wandering := proposalIn(state, interview.ActionAskQuestion, "close",
		"What would you like to ask me?")

	if outcome := validation.Validate(wandering); outcome.ReasonCode != interview.RefusalWrongStage {
		t.Fatalf("a question into the closing stage was answered %q, want %q",
			outcome.ReasonCode, interview.RefusalWrongStage)
	}
}
