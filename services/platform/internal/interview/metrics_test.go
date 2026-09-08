package interview_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-03: measure the loop before replacing it.
//
// Without these numbers ICT-14's rollout has nothing to compare against and
// no way to say the controller is better than what it replaced. "It feels
// more natural" is not a rollout gate, and the alternative to measuring first
// is discovering the regression from a candidate complaint.
//
// Everything here is derived from events the session already holds, so the
// measurement adds no new writes to the live path and cannot itself be the
// thing that fails an interview. And it carries no transcript content: a test
// below reads the whole derived document looking for the words the candidate
// said.

// measured is one full interview's events, with two answers, a fallback
// question, an interruption and the latencies the agent recorded.
func measured() []interview.ControlEvent {
	return []interview.ControlEvent{
		at(1, "connection.established", `{}`, 0),
		at(2, "transcript.segment.final",
			`{"speaker":"interviewer","text":"Tell me about a system you designed."}`, 2*time.Second),
		at(3, "turn.boundary",
			`{"speaker":"interviewer","latency_ms":900,"model_version":"anthropic:claude"}`, 4*time.Second),
		// One answer, recognized as three finals, which is what a provider
		// does to somebody who pauses to think.
		at(4, "transcript.segment.final",
			`{"speaker":"candidate","text":"I led the booking rebuild."}`, 20*time.Second),
		at(5, "transcript.segment.final",
			`{"speaker":"candidate","text":"We split the read path"}`, 24*time.Second),
		at(6, "transcript.segment.final",
			`{"speaker":"candidate","text":"from the write path."}`, 27*time.Second),
		at(7, "turn.boundary", `{"speaker":"candidate"}`, 28*time.Second),

		at(8, "transcript.segment.final",
			`{"speaker":"interviewer","text":"What did you trade off?"}`, 30*time.Second),
		at(9, "turn.boundary",
			`{"speaker":"interviewer","latency_ms":2400,"model_version":"anthropic:claude/fallback"}`, 32*time.Second),
		at(10, "transcript.segment.final",
			`{"speaker":"candidate","text":"Consistency, for read latency."}`, 50*time.Second),
		at(11, "turn.boundary", `{"speaker":"candidate"}`, 52*time.Second),

		at(12, "connection.lost", `{}`, 60*time.Second),
		at(13, "connection.resumed", `{}`, 130*time.Second),
		at(14, "interruption", `{"cause":"connection_lost","duration_ms":70000}`, 130*time.Second),
		at(15, "session.leave", `{}`, 200*time.Second),
	}
}

func TestTheLoopIsMeasuredFromWhatTheSessionAlreadyHolds(t *testing.T) {
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", Shape: "shape_technical",
		PlanReference: "plan/shape_technical", PlanDigest: "sha256:plan",
		SealedBy: interview.SealByCandidate,
	}, measured())

	if metrics.QuestionsAsked != 2 {
		t.Fatalf("questions = %d", metrics.QuestionsAsked)
	}
	if metrics.CandidateTurns != 2 {
		t.Fatalf("turns = %d", metrics.CandidateTurns)
	}
	// Four candidate finals across two answers: the number that says whether
	// treating one final as a completed turn was costing questions.
	if metrics.CandidateFinalSegments != 4 {
		t.Fatalf("finals = %d", metrics.CandidateFinalSegments)
	}
	if metrics.FinalsPerAnswer() != 2.0 {
		t.Fatalf("finals per answer = %v", metrics.FinalsPerAnswer())
	}
	// One of the two questions came from the fallback list, which is a
	// degraded interview and has to be countable as one.
	if metrics.FallbackQuestions != 1 {
		t.Fatalf("fallbacks = %d", metrics.FallbackQuestions)
	}
	if metrics.Interruptions != 1 {
		t.Fatalf("interruptions = %d", metrics.Interruptions)
	}
	// Active time excludes the seventy seconds spent disconnected, as the
	// fold computes it: the candidate is not charged for the network.
	if metrics.ActiveSeconds != 130 {
		t.Fatalf("active seconds = %d", metrics.ActiveSeconds)
	}
}

func TestDecisionLatencyIsSummarisedRatherThanAveraged(t *testing.T) {
	// A mean hides the turn that took eight seconds, which is the one the
	// candidate noticed. The slowest decision is the one worth alerting on.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
	}, measured())

	if metrics.DecisionsMeasured != 2 {
		t.Fatalf("decisions = %d", metrics.DecisionsMeasured)
	}
	if metrics.SlowestDecisionMS != 2400 {
		t.Fatalf("slowest = %dms", metrics.SlowestDecisionMS)
	}
	if metrics.MedianDecisionMS != 900 {
		t.Fatalf("median = %dms", metrics.MedianDecisionMS)
	}
}

func TestAModelDrivenEndThatDidNotSealIsItsOwnCondition(t *testing.T) {
	// The condition the epic asks for by name. Before ICT-10 a model
	// returning [END] stopped Python without sealing anything, and the
	// session then expired later as though the candidate had walked away.
	// Inferring it from "expired with an interviewer nearby" would be a
	// guess; recording it is not.
	events := append(measured(), at(16, "interviewer.end_requested",
		`{"reason":"interviewer"}`, 205*time.Second))

	unsealed := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByGraceExpiry,
	}, events)
	if !unsealed.ModelEndDidNotSeal {
		t.Fatal("an interviewer that asked to end and a session that expired anyway looks fine")
	}

	// And the ordinary case, where the request and the seal agree.
	sealed := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByInterviewer,
	}, events)
	if sealed.ModelEndDidNotSeal {
		t.Fatal("an interviewer-sealed session was recorded as an unsealed model end")
	}

	// A session where nobody asked is not one where the ask failed.
	quiet := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByGraceExpiry,
	}, measured())
	if quiet.ModelEndDidNotSeal {
		t.Fatal("a session the interviewer never tried to end was counted as a failed end")
	}
}

func TestTheMeasurementCarriesTheBoundaryItBelongsTo(t *testing.T) {
	// ICT-14 compares the controller against the loop it replaces per
	// boundary, so a number with no boundary on it cannot answer the
	// question the rollout exists to ask.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "screening", Shape: "shape_screen",
		PlanReference: "plan/shape_screen", PlanDigest: "sha256:screen",
		SealedBy: interview.SealByCandidate,
	}, measured())

	if metrics.Mode != "screening" || metrics.Shape != "shape_screen" {
		t.Fatalf("boundary = %+v", metrics)
	}
	if metrics.PlanDigest != "sha256:screen" {
		t.Fatalf("plan digest = %q", metrics.PlanDigest)
	}
	// The model that ran it, from the turns rather than from configuration:
	// what a session was actually served by is not always what was
	// configured when somebody later asks.
	if metrics.ModelVersion != "anthropic:claude" {
		t.Fatalf("model = %q", metrics.ModelVersion)
	}
}

func TestTheMeasurementCarriesNoTranscriptContent(t *testing.T) {
	// Metrics leave the tenant boundary in dashboards and alerts. Counts,
	// durations and identifiers can go there; what somebody said in an
	// interview cannot, and the way that leaks is a field added later that
	// nobody thought of as content.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByCandidate,
	}, measured())

	body, err := json.Marshal(metrics)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	for _, said := range []string{
		"booking", "read path", "Consistency", "trade off", "Tell me about",
	} {
		if strings.Contains(strings.ToLower(string(body)), strings.ToLower(said)) {
			t.Fatalf("the measurement carries %q from the transcript: %s", said, body)
		}
	}
}

func TestAnInterviewWithNothingInItMeasuresAsEmptyRatherThanFailing(t *testing.T) {
	// A candidate who joined and left says nothing about the loop's quality
	// and must not divide by zero on the way to saying so.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByGraceExpiry,
	}, nil)

	if metrics.QuestionsAsked != 0 || metrics.CandidateTurns != 0 {
		t.Fatalf("metrics = %+v", metrics)
	}
	if metrics.FinalsPerAnswer() != 0 {
		t.Fatalf("finals per answer = %v with no answers", metrics.FinalsPerAnswer())
	}
	if metrics.MedianDecisionMS != 0 || metrics.SlowestDecisionMS != 0 {
		t.Fatalf("latency from no decisions: %+v", metrics)
	}
}

func TestTheControllersOwnQualityIsCounted(t *testing.T) {
	// A route whose proposals are refused a third of the time is one the
	// rollout has to see before a candidate does, and a refusal that lived
	// only in a log line cannot be counted per boundary.
	// Read from their own table rather than folded from the timeline. A
	// judgement recorded as a control event would advance the cursor a
	// proposal binds itself to, so judging one would make the next one stale
	// for a reason that had nothing to do with the conversation.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", SealedBy: interview.SealByCandidate,
		Judgements: []interview.ProposalJudgement{
			{Result: string(interview.ProposalAccepted)},
			{Result: string(interview.ProposalTerminal), ReasonCode: interview.RefusalProhibitedContent},
			{Result: string(interview.ProposalStaleRecompute), ReasonCode: interview.RefusalStaleCursor},
		},
	}, measured())

	if metrics.ProposalsJudged != 3 || metrics.ProposalsAccepted != 1 {
		t.Fatalf("metrics = %+v", metrics)
	}
	// Stale and terminal are counted apart, because they mean different
	// things about a route: one is thinking too slowly to keep up with the
	// conversation, the other is producing something it may not say.
	if metrics.ProposalsStale != 1 || metrics.ProposalsRefused != 1 {
		t.Fatalf("stale = %d refused = %d", metrics.ProposalsStale, metrics.ProposalsRefused)
	}
	if metrics.RefusalsByReason["PROHIBITED_CONTENT"] != 1 {
		t.Fatalf("by reason = %v", metrics.RefusalsByReason)
	}
}

func TestHowAnswersEndedIsMeasured(t *testing.T) {
	// A session where every turn timed out on silence is one where nobody
	// found the explicit control. That is a usability fact about the
	// product, and reading it as a fact about the candidate is the mistake
	// the whole coverage vocabulary exists to prevent.
	events := append(measured(),
		at(16, "candidate.push_to_talk_released", `{}`, 201*time.Second))

	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
	}, events)

	if metrics.TurnsClosedByExplicitEnd != 1 {
		t.Fatalf("explicit = %d", metrics.TurnsClosedByExplicitEnd)
	}
	// The two always sum to the turns taken, which is what makes the ratio
	// between them readable.
	if metrics.TurnsClosedBySilence+metrics.TurnsClosedByExplicitEnd != metrics.CandidateTurns {
		t.Fatalf("silence %d + explicit %d != turns %d",
			metrics.TurnsClosedBySilence, metrics.TurnsClosedByExplicitEnd, metrics.CandidateTurns)
	}
}

func TestRunningPastTheTargetIsMeasuredAgainstThePlansOwnNumber(t *testing.T) {
	// Zero when the plan could not be read, rather than measured against a
	// number nobody chose.
	unbounded := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
	}, measured())
	if unbounded.OverranTargetSeconds != 0 {
		t.Fatalf("overrun measured with no target: %d", unbounded.OverranTargetSeconds)
	}

	// The fixture runs 130 active seconds against a 100 second target.
	bounded := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", TargetSeconds: 100,
	}, measured())
	if bounded.OverranTargetSeconds != 30 {
		t.Fatalf("overran by %d", bounded.OverranTargetSeconds)
	}
}

func TestTheObjectivesThatMustNeverHappenAreNotRates(t *testing.T) {
	// Three of them are zero rather than a percentile, and those are the
	// ones that matter most. A duplicate spoken directive means somebody was
	// asked the same question twice; there is no acceptable frequency for
	// that, so there is no threshold to tune.
	never := map[string]bool{}
	for _, objective := range interview.Objectives() {
		if objective.Kind == interview.ObjectiveNever {
			never[objective.ID] = true
			if objective.TargetMS != 0 {
				t.Fatalf("%s carries a latency target", objective.ID)
			}
		}
	}
	for _, id := range []string{
		"duplicate_spoken_directives", "stale_or_unapproved_directives",
		"skipped_required_disclosure",
	} {
		if !never[id] {
			t.Fatalf("%s is expressed as a rate", id)
		}
	}
}

func TestABreachSaysWhatToDoAboutIt(t *testing.T) {
	breaches := interview.CheckObjectives(map[string]int64{
		"duplicate_spoken_directives": 1,
		"action_to_audible":           900,
		"resume_authorization":        1_000,
	})

	if len(breaches) != 2 {
		t.Fatalf("breaches = %+v", breaches)
	}
	for _, breach := range breaches {
		if breach.Why == "" {
			t.Fatalf("%s breached with nothing to act on", breach.Objective.ID)
		}
	}
	// A resume inside its target is not reported, and an objective nobody
	// measured is silently absent rather than reported as met: a promise
	// nothing checks is not a promise that was kept.
	unmeasured := interview.CheckObjectives(map[string]int64{})
	if len(unmeasured) != 0 {
		t.Fatalf("unmeasured objectives were judged: %+v", unmeasured)
	}
}

func TestNoTargetClaimsToBeValidated(t *testing.T) {
	// Every number here was chosen against a specification rather than
	// measured against a running stack. Saying so on the objective keeps a
	// dashboard from presenting a guess as a commitment.
	for _, objective := range interview.Objectives() {
		if objective.Validated {
			t.Fatalf("%s claims validation it has not had", objective.ID)
		}
	}
}

func TestWhatTheInterviewSpentIsSummedFromWhatEachProposalCost(t *testing.T) {
	// Criterion 20 names cost, and nothing measured it. The provider reports
	// it on every reply and the agent used to discard it one call later.
	//
	// Summed from the proposals rather than reported separately, so the spend
	// is attributable: to a stage, to a route, and to the refusals. A total
	// arriving on its own could not answer any of the questions worth asking
	// about cost.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "screening",
		Judgements: []interview.ProposalJudgement{
			{Result: string(interview.ProposalAccepted), InputTokens: tokens(1200), OutputTokens: tokens(20)},
			{Result: string(interview.ProposalAccepted), InputTokens: tokens(1800), OutputTokens: tokens(25)},
		},
	}, nil)

	if metrics.InputTokens == nil || *metrics.InputTokens != 3000 {
		t.Fatalf("input = %v", metrics.InputTokens)
	}
	if metrics.OutputTokens == nil || *metrics.OutputTokens != 45 {
		t.Fatalf("output = %v", metrics.OutputTokens)
	}
}

func TestARefusedProposalStillCostsWhatItCost(t *testing.T) {
	// The measurement a rollout most needs and would most easily miss. A route
	// whose proposals are refused a third of the time is paying full price for
	// every one of them, and counting only the accepted ones would make that
	// route look cheaper than the one that gets it right first time.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "screening",
		Judgements: []interview.ProposalJudgement{
			{Result: string(interview.ProposalAccepted), InputTokens: tokens(1000), OutputTokens: tokens(20)},
			{
				Result: string(interview.ProposalTerminal), ReasonCode: interview.RefusalProhibitedContent,
				InputTokens: tokens(1000), OutputTokens: tokens(30),
			},
			{
				Result: string(interview.ProposalStaleRecompute), ReasonCode: interview.RefusalStaleCursor,
				InputTokens: tokens(1000), OutputTokens: tokens(15),
			},
		},
	}, nil)

	if metrics.InputTokens == nil || *metrics.InputTokens != 3000 {
		t.Fatalf("input = %v; a refusal was billed as free", metrics.InputTokens)
	}
	if metrics.OutputTokens == nil || *metrics.OutputTokens != 65 {
		t.Fatalf("output = %v", metrics.OutputTokens)
	}
	// And the refusals are still counted as refusals, so cost per accepted
	// action is computable rather than merely cost per session.
	if metrics.ProposalsAccepted != 1 || metrics.ProposalsRefused != 1 || metrics.ProposalsStale != 1 {
		t.Fatalf("metrics = %+v", metrics)
	}
}

func TestASessionWhoseProviderReportedNothingSaysSoRatherThanReportingZero(t *testing.T) {
	// A provider that reports no usage. Zero would be a lie: the attempt was
	// made and it cost something, and the only honest answer is that nobody
	// knows how much. The count of unaccounted attempts carries that.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
		Judgements: []interview.ProposalJudgement{
			{Result: string(interview.ProposalAccepted)},
		},
	}, nil)

	// Unreported rather than zero, which is the whole point of the pair.
	if metrics.InputTokens != nil || metrics.OutputTokens != nil {
		t.Fatalf("an unreported attempt became a number: %v %v",
			metrics.InputTokens, metrics.OutputTokens)
	}
	if metrics.ProposalsWithUnknownUsage != 1 {
		t.Fatalf("unknown = %d", metrics.ProposalsWithUnknownUsage)
	}
	if metrics.ProposalsJudged != 1 {
		t.Fatalf("judged = %d", metrics.ProposalsJudged)
	}
}

func TestUnknownUsageIsNotZeroUsage(t *testing.T) {
	// The distinction a coalesce to zero destroys. "This provider did not tell
	// us what it spent" and "this cost nothing" are different facts, and only
	// the second is a number somebody should act on.
	//
	// A route reporting no usage looked, under the first version of this, like
	// the cheapest route available. That is the exact wrong conclusion: it is
	// the route nobody can account for.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
		Judgements: []interview.ProposalJudgement{
			{Result: string(interview.ProposalAccepted)},
			{Result: string(interview.ProposalAccepted)},
		},
	}, nil)

	if metrics.InputTokens != nil || metrics.OutputTokens != nil {
		t.Fatalf("unreported usage became a number: %v %v",
			metrics.InputTokens, metrics.OutputTokens)
	}
	if metrics.ProposalsWithUnknownUsage != 2 {
		t.Fatalf("unknown = %d", metrics.ProposalsWithUnknownUsage)
	}
}

func TestAPartlyReportedInterviewSumsWhatItKnowsAndSaysWhatItDoesNot(t *testing.T) {
	// The common case once a fallback route is in play. Two proposals reported
	// usage and one did not, so the total is a floor rather than a total, and
	// the count of unreported attempts is what says so.
	//
	// Dropping the known ones would throw away real measurement; presenting
	// the sum as complete would understate the interview by an unknown amount.
	// Both numbers together are the only honest answer.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "screening",
		Judgements: []interview.ProposalJudgement{
			{Result: string(interview.ProposalAccepted), InputTokens: tokens(1000), OutputTokens: tokens(20)},
			{Result: string(interview.ProposalTerminal), InputTokens: tokens(500), OutputTokens: tokens(10)},
			{Result: string(interview.ProposalAccepted)},
		},
	}, nil)

	if metrics.InputTokens == nil || *metrics.InputTokens != 1500 {
		t.Fatalf("input = %v", metrics.InputTokens)
	}
	if metrics.OutputTokens == nil || *metrics.OutputTokens != 30 {
		t.Fatalf("output = %v", metrics.OutputTokens)
	}
	if metrics.ProposalsWithUnknownUsage != 1 {
		t.Fatalf("unknown = %d; the total reads as complete", metrics.ProposalsWithUnknownUsage)
	}
	if !metrics.UsageIncomplete() {
		t.Fatal("a partial total does not announce itself as partial")
	}
}

func TestAFullyReportedInterviewSaysSoExplicitly(t *testing.T) {
	// The other half: a total that can be trusted has to be distinguishable
	// from one that happens to have no gaps recorded.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
		Judgements: []interview.ProposalJudgement{
			{Result: string(interview.ProposalAccepted), InputTokens: tokens(900), OutputTokens: tokens(15)},
		},
	}, nil)

	if metrics.UsageIncomplete() {
		t.Fatal("a fully reported interview claims to be partial")
	}
	if metrics.InputTokens == nil || *metrics.InputTokens != 900 {
		t.Fatalf("input = %v", metrics.InputTokens)
	}
}

func TestAnInterviewThatMadeNoModelCallsHasNoUsageRatherThanZero(t *testing.T) {
	// A scripted interview spent nothing on a model because it called none.
	// That is genuinely different from a model interview whose provider went
	// unreported, and both are different from an interview that cost zero,
	// which does not happen.
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
	}, nil)

	if metrics.InputTokens != nil {
		t.Fatalf("input = %v", metrics.InputTokens)
	}
	if metrics.ProposalsWithUnknownUsage != 0 {
		t.Fatalf("unknown = %d; no attempt was made, so none is unaccounted for",
			metrics.ProposalsWithUnknownUsage)
	}
	if metrics.UsageIncomplete() {
		t.Fatal("an interview with no model calls has an incomplete usage record")
	}
}

// tokens is a reported count. Absence is nil, which is the distinction every
// test in this area exists to protect.
func tokens(n int) *int { return &n }

// The measures criterion 20 names that nothing measured, and the objectives
// checked against them. Six of the nine had a column; coverage,
// reconstruction and the three that must be zero had none, so a controller
// that ran out of time on every third candidate looked in aggregate like one
// that did not, and the runbook's promise that the zeros were "monitored" was
// a sentence.

func measuredWithPlan(t *testing.T, events []interview.ControlEvent, directives ...interview.Directive) interview.LoopMetrics {
	t.Helper()
	plan := runtimePlan(t)
	return interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice", Plan: &plan, Directives: directives,
	}, events)
}

func coverageFact(sequence int, fact string) interview.ControlEvent {
	return at(sequence, "runtime.coverage.updated", fact, time.Duration(sequence)*5*time.Second)
}

func TestRequiredCoverageIsMeasuredAgainstThePlan(t *testing.T) {
	// One required item reached, one closed by the clock, one never
	// scheduled. The rate is about the interview, and so is the reason.
	plan := runtimePlan(t)
	var required []string
	for _, stage := range plan.Stages {
		for _, item := range stage.CoverageItems {
			if item.Required {
				required = append(required, item.ID)
			}
		}
	}
	if len(required) < 2 {
		t.Skip("the fixture plan owes fewer than two required items")
	}
	metrics := measuredWithPlan(t, []interview.ControlEvent{
		coverageFact(1, `{"item_id":"`+required[0]+`","kind":"offered","cursor":1}`),
		coverageFact(2, `{"item_id":"`+required[1]+`","kind":"unreached","reason":"time_expired"}`),
	})

	if metrics.RequiredItems != len(required) {
		t.Fatalf("required = %d, want %d", metrics.RequiredItems, len(required))
	}
	if metrics.RequiredReached != 1 || metrics.ClosedByTime != 1 {
		t.Fatalf("reached=%d closed_by_time=%d", metrics.RequiredReached, metrics.ClosedByTime)
	}
}

func TestASkippedDisclosureIsCountedAndBreachesItsObjective(t *testing.T) {
	// The plan owes two disclosures; one was given. That is one skipped,
	// and the objective for skipped disclosures is never.
	metrics := measuredWithPlan(t, []interview.ControlEvent{
		at(1, "runtime.obligation.given", `{"obligation_id":"recording-reminder","stage_id":"intro"}`, time.Second),
	})

	if metrics.SkippedDisclosures != 1 {
		t.Fatalf("skipped = %d, want 1", metrics.SkippedDisclosures)
	}
	if !breached(metrics, "skipped_required_disclosure") {
		t.Fatalf("a skipped disclosure did not breach the objective: %+v", metrics.ObjectiveBreaches)
	}
}

func TestAQuestionSpokenTwiceIsCountedOnce(t *testing.T) {
	// Case and whitespace do not make a second question, and asking it
	// three times is the same fact as asking it twice: it was asked again.
	metrics := measuredWithPlan(t, []interview.ControlEvent{
		said(1, "interviewer", "What did you weigh?"),
		said(2, "candidate", "Latency."),
		said(3, "interviewer", "what did  you weigh?"),
		said(4, "candidate", "I said latency."),
		said(5, "interviewer", "What did you weigh?"),
	})

	if metrics.DuplicateSpokenQuestions != 1 {
		t.Fatalf("duplicates = %d, want 1", metrics.DuplicateSpokenQuestions)
	}
	if !breached(metrics, "duplicate_spoken_directives") {
		t.Fatal("a repeated question did not breach the objective")
	}
}

func TestAnUnapprovedUtteranceIsCountedOnlyForAControlledSession(t *testing.T) {
	events := []interview.ControlEvent{
		said(1, "interviewer", "What did you weigh?"),
		said(2, "interviewer", "Also, how are you feeling about it?"),
	}
	authorized := interview.Directive{Content: "What did you weigh?"}

	controlled := measuredWithPlan(t, events, authorized)
	if !controlled.Controlled || controlled.UnapprovedSpokenQuestions != 1 {
		t.Fatalf("controlled: unapproved=%d controlled=%v", controlled.UnapprovedSpokenQuestions, controlled.Controlled)
	}
	if !breached(controlled, "stale_or_unapproved_directives") {
		t.Fatal("an unapproved utterance did not breach the objective")
	}

	// Uncontrolled: nothing authorizes anything, so nothing is unapproved
	// and the objective is unmeasured rather than met.
	uncontrolled := measuredWithPlan(t, events)
	if uncontrolled.Controlled || uncontrolled.UnapprovedSpokenQuestions != 0 {
		t.Fatalf("uncontrolled: %+v", uncontrolled)
	}
	if _, measured := interview.ObservedObjectives(uncontrolled)["stale_or_unapproved_directives"]; measured {
		t.Fatal("an uncontrolled session reported the unapproved objective as measured")
	}
}

func TestReconstructionsAndRouteFallbacksAreCounted(t *testing.T) {
	metrics := measuredWithPlan(t, []interview.ControlEvent{
		at(1, "agent.resumed", `{"cursor":9}`, time.Second),
		at(2, "turn.boundary", `{"speaker":"interviewer","latency_ms":400,"model_version":"other:model","route":"interviewer-fallback"}`, 2*time.Second),
		at(3, "turn.boundary", `{"speaker":"interviewer","latency_ms":300,"model_version":"main:model","route":"interviewer-primary"}`, 3*time.Second),
	})

	if metrics.Reconstructions != 1 {
		t.Fatalf("reconstructions = %d", metrics.Reconstructions)
	}
	if metrics.RouteFallbacks != 1 {
		t.Fatalf("route fallbacks = %d", metrics.RouteFallbacks)
	}
}

func TestACleanSessionBreachesNothingAndSaysItWasChecked(t *testing.T) {
	// Every disclosure given, no repeats, every utterance authorized, quick
	// decisions. Checked and met is an empty list, which is a different
	// answer from never checked.
	metrics := measuredWithPlan(t, []interview.ControlEvent{
		at(1, "runtime.obligation.given", `{"obligation_id":"recording-reminder","stage_id":"intro"}`, time.Second),
		at(2, "runtime.obligation.given", `{"obligation_id":"completion-explanation","stage_id":"close"}`, 2*time.Second),
		said(3, "interviewer", "What did you weigh?"),
		at(4, "turn.boundary", `{"speaker":"interviewer","latency_ms":500,"model_version":"m"}`, 4*time.Second),
	}, interview.Directive{Content: "What did you weigh?"})

	if metrics.ObjectiveBreaches == nil || len(metrics.ObjectiveBreaches) != 0 {
		t.Fatalf("breaches = %+v", metrics.ObjectiveBreaches)
	}
}

func TestASlowTailBreachesTheLatencyObjective(t *testing.T) {
	metrics := measuredWithPlan(t, []interview.ControlEvent{
		at(1, "runtime.obligation.given", `{"obligation_id":"recording-reminder","stage_id":"intro"}`, time.Second),
		at(2, "runtime.obligation.given", `{"obligation_id":"completion-explanation","stage_id":"close"}`, 2*time.Second),
		at(3, "turn.boundary", `{"speaker":"interviewer","latency_ms":400,"model_version":"m"}`, 3*time.Second),
		at(4, "turn.boundary", `{"speaker":"interviewer","latency_ms":8000,"model_version":"m"}`, 4*time.Second),
	})

	if !breached(metrics, "turn_close_to_action_tail") {
		t.Fatalf("an eight-second decision did not breach the tail objective: %+v", metrics.ObjectiveBreaches)
	}
}

func breached(metrics interview.LoopMetrics, objective string) bool {
	for _, breach := range metrics.ObjectiveBreaches {
		if breach.Objective.ID == objective {
			return true
		}
	}
	return false
}
