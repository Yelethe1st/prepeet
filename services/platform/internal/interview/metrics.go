package interview

import (
	"encoding/json"
	"sort"
	"strings"
)

// Measuring the loop, so replacing it can be judged (ICT-03).
//
// Without these numbers the rollout in ICT-14 has nothing to compare against
// and no way to say the controller is better than what it replaced. "It feels
// more natural" is not a rollout gate, and the alternative to measuring first
// is discovering a regression from a candidate's complaint.
//
// Everything is derived from events the session already holds. The live path
// writes nothing extra, so the measurement cannot itself be the thing that
// fails an interview, and a session recorded before this existed can still be
// measured by replaying it.
//
// It carries no transcript content. Metrics leave the tenant boundary in
// dashboards and alerts, where counts, durations and identifiers can go and
// what somebody said in an interview cannot. The way that leaks is a field
// added later by somebody who did not think of it as content, so a test reads
// the whole encoded document looking for the words.

// LoopInputs are the facts about the session that the events do not carry.
type LoopInputs struct {
	SessionID string
	Mode      string
	// The boundary this session belongs to. ICT-14 compares the controller
	// against the loop it replaces per boundary, so a number with no
	// boundary on it cannot answer the question the rollout exists to ask.
	Shape         string
	PlanReference string
	PlanDigest    string
	// SealedBy is which ending sealed it, from the seal row.
	SealedBy SealOrigin
	// TargetSeconds and AskingSeconds come from the pinned plan: the whole
	// budget, and the part of it before the closing reserve. Zero when the
	// plan could not be read, which leaves the overrun measures unset rather
	// than measured against a number nobody chose.
	TargetSeconds int
	AskingSeconds int
	// Judgements are what validation decided, read from their own table
	// rather than folded from the timeline.
	//
	// They are deliberately not control events. Recording one there would
	// advance the accepted cursor, which is the very thing a proposal binds
	// itself to, so judging a proposal would invalidate the state the model
	// was working from and every proposal after the first would come back
	// stale for a reason that had nothing to do with the conversation.
	// The spec says the same thing from the other direction: proposals and
	// their outcomes are separate storage, because they answer a different
	// audit question from the transcript.
	Judgements []ProposalJudgement
	// Plan is the session's pinned plan, for the measures that are about
	// what the plan owed: required coverage, and disclosures. Nil where the
	// caller could not resolve one, and those measures then stay unset
	// rather than being computed against a plan nobody chose.
	Plan *Plan
	// Directives are what the interviewer was authorized to say, for the
	// measure that compares it with what was said. Empty for an
	// uncontrolled session, where there is nothing to compare against and
	// the measure stays unset.
	Directives []Directive
}

// ProposalJudgement is one recorded validation outcome.
type ProposalJudgement struct {
	Result     string
	ReasonCode string
	// Route is the route the proposal was made on, which is how a recovery
	// after two refusals is told apart from the model's own (ADR-0030).
	Route string
	// What the proposal cost to produce, as the provider reported it. Carried
	// on the judgement rather than beside it, because a refused proposal cost
	// full price and a route that gets refused often is paying for every one:
	// counting only the accepted ones would make the worse route look cheaper.
	//
	// Nil means the provider did not report, which is a different fact from
	// zero. Collapsing the two made a route that reports nothing look like the
	// cheapest one available, when it is the route nobody can account for.
	InputTokens  *int
	OutputTokens *int
}

// LoopMetrics is one session's measurement.
//
// Every field is a count, a duration, an identifier or a boundary. Nothing
// here is content, and nothing here is a judgement about the candidate.
type LoopMetrics struct {
	SessionID string `json:"session_id"`
	Mode      string `json:"mode"`

	Shape         string     `json:"shape,omitempty"`
	PlanReference string     `json:"plan_reference,omitempty"`
	PlanDigest    string     `json:"plan_digest,omitempty"`
	ModelVersion  string     `json:"model_version,omitempty"`
	SealedBy      SealOrigin `json:"sealed_by,omitempty"`

	QuestionsAsked int `json:"questions_asked"`
	CandidateTurns int `json:"candidate_turns"`
	// CandidateFinalSegments is how many recognition finals made up those
	// turns. The ratio between the two is the number that says whether
	// treating one final as a completed answer was costing the candidate
	// questions, which is what ICT-04 exists to fix.
	CandidateFinalSegments int `json:"candidate_final_segments"`
	// FallbackQuestions counts questions no model chose. A degraded
	// interview has to be countable as one, or a provider outage looks like
	// an ordinary day in the aggregate.
	FallbackQuestions int `json:"fallback_questions"`
	Interruptions     int `json:"interruptions"`

	ActiveSeconds int `json:"active_seconds"`

	DecisionsMeasured int   `json:"decisions_measured"`
	MedianDecisionMS  int64 `json:"median_decision_ms"`
	// SlowestDecisionMS rather than a mean. A mean hides the turn that took
	// eight seconds, which is the one the candidate noticed.
	SlowestDecisionMS int64 `json:"slowest_decision_ms"`

	// TurnSteps is where each reply's time went, step by step (ICT-16): the
	// silence the answer waited, the calls to Go, the model and the voice,
	// plus end of speech to first audio split by how the answer closed. Nil
	// for a session whose agent recorded no timings.
	TurnSteps map[string]StepTiming `json:"turn_steps,omitempty"`

	// SemanticClose is how the semantic close behaved (ICT-18): answers it
	// ended, answers resumed after it, and the same in shadow. Nil for a
	// session whose agent never closed or shadowed by it.
	SemanticClose *SemanticCloseCounts `json:"semantic_close,omitempty"`

	// PromptCache is what the provider's prompt cache served the interviewer
	// (ICT-20). Nil for a session whose route reported no cache counts.
	PromptCache *PromptCacheCounts `json:"prompt_cache,omitempty"`

	// Speculation is how questions started during the pause fared (ICT-19):
	// hits, discards and refusals, and their shares. Nil for a session that
	// never speculated.
	Speculation *SpeculationCounts `json:"speculation,omitempty"`

	// RefusalRecovery is how the plan's question fared when it was proposed
	// after two refused proposals (ADR-0030). Nil for a session that never
	// needed one.
	RefusalRecovery *RecoveryCounts `json:"refusal_recovery,omitempty"`

	// The controller's own quality, per session. A route whose proposals are
	// refused a third of the time is one the rollout has to see before a
	// candidate does, and the reason breakdown is what says whether it is
	// producing prohibited content, repeating itself, or simply thinking too
	// slowly to keep up with the conversation.
	ProposalsJudged   int            `json:"proposals_judged"`
	ProposalsAccepted int            `json:"proposals_accepted"`
	ProposalsStale    int            `json:"proposals_stale"`
	ProposalsRefused  int            `json:"proposals_refused"`
	RefusalsByReason  map[string]int `json:"refusals_by_reason,omitempty"`

	// How answers ended, which is how the pacing policy is judged. A session
	// where every turn timed out on silence is one where nobody found the
	// explicit control, and that is a usability fact rather than a candidate
	// one.
	TurnsClosedBySilence     int `json:"turns_closed_by_silence"`
	TurnsClosedByExplicitEnd int `json:"turns_closed_by_explicit_end"`

	// Interruptions the candidate caused, as distinct from the connection
	// ones counted above. Barge-in that never fires means an accommodation
	// nobody can use; barge-in that fires constantly means a threshold
	// cutting people off mid-sentence.
	BargeIns int `json:"barge_ins"`

	// Reconnections, so a rollout can tell a controller problem from a
	// network one before blaming the wrong thing.
	Reconnections int `json:"reconnections"`

	// Whether the interview ran past its target, and whether anything was
	// asked out of the time held for closing.
	OverranTargetSeconds int  `json:"overran_target_seconds"`
	ClosingReserveBreach bool `json:"closing_reserve_breach"`

	// CorrectionsAfterAction counts transcript corrections that arrived
	// after the interviewer had already acted. Each is an exchange where the
	// record and what the interviewer heard differ, which is the case a
	// reviewer most needs pointing at.
	CorrectionsAfterAction int `json:"corrections_after_action"`

	// What the interview spent, summed across every proposal including the
	// refused ones. Tokens rather than money: a price list belongs to a
	// contract that changes without the interview changing, and a stored
	// currency figure would be wrong the first time a rate did.
	//
	// Nil when no attempt reported usage at all, so an unmeasured interview is
	// never shown as a free one. Where some attempts reported and others did
	// not, this is the sum of what was reported, which is a floor rather than
	// a total, and ProposalsWithUnknownUsage is what says so.
	InputTokens  *int `json:"input_tokens"`
	OutputTokens *int `json:"output_tokens"`
	// ProposalsWithUnknownUsage counts the model attempts whose provider
	// reported nothing. Zero with a total present means the total is complete;
	// anything else means it understates the interview by an unknown amount.
	ProposalsWithUnknownUsage int `json:"proposals_with_unknown_usage"`

	// The measures criterion 20 names that nothing measured, each a fact
	// about the interview and none about the candidate.
	//
	// RequiredItems and RequiredReached are the coverage rate the rollout is
	// judged by: how many required opportunities the plan owed, and how many
	// were given at least once. ClosedByTime is how many the clock took.
	RequiredItems   int `json:"required_items"`
	RequiredReached int `json:"required_reached"`
	ClosedByTime    int `json:"closed_by_time"`
	// Reconstructions counts agents that joined with state to rebuild.
	Reconstructions int `json:"reconstructions"`
	// RouteFallbacks counts questions the approved equivalent route asked
	// because the primary did not answer, as distinct from FallbackQuestions
	// which no model asked at all.
	RouteFallbacks int `json:"route_fallbacks"`
	// The three that must be zero. SkippedDisclosures is what the plan owed
	// and the interview never gave. DuplicateSpokenQuestions is the same
	// words spoken twice. UnapprovedSpokenQuestions is, for a controlled
	// session, anything the interviewer said that no accepted directive
	// authorized; unset for an uncontrolled one, which has no directives to
	// compare against.
	SkippedDisclosures        int  `json:"skipped_disclosures"`
	DuplicateSpokenQuestions  int  `json:"duplicate_spoken_questions"`
	UnapprovedSpokenQuestions int  `json:"unapproved_spoken_questions"`
	Controlled                bool `json:"controlled"`
	// ObjectiveBreaches is what the checker said about this session, stored
	// beside the numbers it read so a reader does not recompute against a
	// target that has since moved. Empty means checked and met.
	ObjectiveBreaches []ObjectiveBreach `json:"objective_breaches"`

	// ModelEndDidNotSeal is the condition the epic asks for by name: the
	// interviewer asked to end and something else sealed the session. Before
	// ICT-10 a model returning [END] stopped the agent without sealing, and
	// the session expired later as though the candidate had walked away.
	// Recorded rather than inferred, because inferring it from "expired with
	// an interviewer nearby" is a guess.
	ModelEndDidNotSeal bool `json:"model_end_did_not_seal"`
}

// FinalsPerAnswer is how many recognition finals the average answer took.
//
// Zero when nothing was said, rather than a division by zero: a candidate who
// joined and left says nothing about the loop's quality and must not crash the
// measurement on the way to saying so.
func (m LoopMetrics) FinalsPerAnswer() float64 {
	if m.CandidateTurns == 0 {
		return 0
	}
	return float64(m.CandidateFinalSegments) / float64(m.CandidateTurns)
}

// MeasureLoop derives one session's measurement from its accepted events.
func MeasureLoop(inputs LoopInputs, events []ControlEvent) LoopMetrics {
	metrics := LoopMetrics{
		SessionID: inputs.SessionID, Mode: inputs.Mode,
		Shape: inputs.Shape, PlanReference: inputs.PlanReference,
		PlanDigest: inputs.PlanDigest, SealedBy: inputs.SealedBy,
	}
	metrics.RefusalsByReason = map[string]int{}
	fold := loopFold{metrics: &metrics, given: map[string]bool{}, spoken: map[string]int{}, authorized: map[string]bool{}, steps: map[string][]int64{}}
	if inputs.Plan != nil {
		fold.ledger = NewCoverage(*inputs.Plan)
	}
	for _, directive := range inputs.Directives {
		fold.authorized[normalizedWords(directive.Content)] = true
	}
	metrics.Controlled = len(inputs.Directives) > 0
	fold.countJudgements(inputs.Judgements)
	for _, event := range events {
		fold.observe(event)
	}
	fold.finish(inputs)

	metrics.ObjectiveBreaches = CheckObjectives(ObservedObjectives(metrics))
	if metrics.ObjectiveBreaches == nil {
		metrics.ObjectiveBreaches = []ObjectiveBreach{}
	}
	return metrics
}

// loopFold is MeasureLoop's running state while it reads a session (T-13).
// The measurement was one 233-line function nested five deep; the state it
// carried between events is named here, and each kind of event is read by its
// own method, in the order and with the rules it always had.
type loopFold struct {
	metrics    *LoopMetrics
	ledger     *Coverage
	given      map[string]bool
	spoken     map[string]int
	authorized map[string]bool
	latencies  []int64
	steps      map[string][]int64

	endRequested, actedAtLeastOnce              bool
	firstMS, lastMS, pausedAtMS, disconnectedMS int64
}

// countJudgements tallies every judged proposal and the tokens it reported.
func (f *loopFold) countJudgements(judgements []ProposalJudgement) {
	metrics := f.metrics
	for _, judged := range judgements {
		metrics.ProposalsJudged++
		f.observeRecovery(judged)
		// Summed only where reported. A missing count contributes nothing to
		// the total and one to the tally of what is unaccounted for, so the
		// two questions a reader has, "how much" and "how much of it do we
		// know", stay answerable separately.
		if judged.InputTokens == nil && judged.OutputTokens == nil {
			metrics.ProposalsWithUnknownUsage++
		}
		if judged.InputTokens != nil {
			metrics.InputTokens = addTokens(metrics.InputTokens, *judged.InputTokens)
		}
		if judged.OutputTokens != nil {
			metrics.OutputTokens = addTokens(metrics.OutputTokens, *judged.OutputTokens)
		}
		switch judged.Result {
		case string(ProposalAccepted), string(ProposalNormalized):
			metrics.ProposalsAccepted++
		case string(ProposalStaleRecompute):
			// Counted apart from a terminal refusal, because the two mean
			// different things about a route: one is thinking too slowly to
			// keep up with the conversation, the other is producing
			// something it may not say.
			metrics.ProposalsStale++
			metrics.RefusalsByReason[judged.ReasonCode]++
		default:
			metrics.ProposalsRefused++
			metrics.RefusalsByReason[judged.ReasonCode]++
		}
	}
}

// observe reads one event into the fold.
func (f *loopFold) observe(event ControlEvent) {
	metrics := f.metrics
	milliseconds := event.OccurredAt.UnixMilli()
	if f.firstMS == 0 {
		f.firstMS = milliseconds
	}
	f.lastMS = milliseconds

	switch event.Type {
	case "transcript.segment.final", "transcript.segment.corrected":
		f.observeSegment(event)

	case "turn.boundary":
		f.observeBoundary(event)

	case "interruption":
		metrics.Interruptions++

	case "connection.lost":
		if f.pausedAtMS == 0 {
			f.pausedAtMS = milliseconds
		}

	case "connection.established", "connection.resumed":
		if f.pausedAtMS != 0 {
			f.disconnectedMS += milliseconds - f.pausedAtMS
			f.pausedAtMS = 0
		}
		if event.Type == "connection.resumed" {
			metrics.Reconnections++
		}

	case "interviewer.end_requested":
		f.endRequested = true

	case "agent.resumed":
		metrics.Reconstructions++

	case "runtime.coverage.updated":
		if f.ledger != nil {
			var fact CoverageEvent
			if err := json.Unmarshal(event.Payload, &fact); err == nil {
				_ = f.ledger.Apply(fact)
			}
		}

	case "runtime.obligation.given":
		var fact struct {
			ObligationID string `json:"obligation_id"`
		}
		if err := json.Unmarshal(event.Payload, &fact); err == nil && fact.ObligationID != "" {
			f.given[fact.ObligationID] = true
		}

	case "candidate.push_to_talk_released":
		metrics.TurnsClosedByExplicitEnd++
	}
}

// observeSegment reads a final or corrected transcript segment.
func (f *loopFold) observeSegment(event ControlEvent) {
	metrics := f.metrics
	speaker, _ := speakerOf(event.Payload)
	switch speaker {
	case "interviewer":
		metrics.QuestionsAsked++
		f.actedAtLeastOnce = true
		if event.Type == "transcript.segment.final" {
			f.observeSpokenQuestion(normalizedWords(textOf(event.Payload)))
		}
	case "candidate":
		metrics.CandidateFinalSegments++
	}
	// A correction arriving after the interviewer had already acted
	// is an exchange where the record and what it heard differ,
	// which is exactly the case a reviewer needs pointing at.
	if event.Type == "transcript.segment.corrected" && f.actedAtLeastOnce {
		metrics.CorrectionsAfterAction++
	}
}

// observeSpokenQuestion counts a question the interviewer spoke: repeated, or
// not one any directive authorized.
func (f *loopFold) observeSpokenQuestion(words string) {
	metrics := f.metrics
	f.spoken[words]++
	if f.spoken[words] == 2 {
		// Counted once per repeated question rather than
		// per repetition, so "asked twice" and "asked
		// three times" are the same fact: a question was
		// spoken again.
		metrics.DuplicateSpokenQuestions++
	}
	if metrics.Controlled && words != "" && !f.authorized[words] {
		metrics.UnapprovedSpokenQuestions++
	}
}

// observeBoundary reads a turn boundary.
func (f *loopFold) observeBoundary(event ControlEvent) {
	metrics := f.metrics
	boundary := decodeBoundary(event.Payload)
	if boundary.Speaker == "candidate" {
		metrics.CandidateTurns++
		f.observeAnswerClose(boundary)
		return
	}
	if boundary.Interrupted {
		// The candidate spoke over the interviewer, which is the
		// signal a barge-in threshold is judged by from both ends.
		metrics.BargeIns++
	}
	if boundary.LatencyMS > 0 {
		f.latencies = append(f.latencies, boundary.LatencyMS)
	}
	f.observeSteps(boundary)
	f.observePromptCache(boundary)
	f.observeSpeculation(boundary)
	// The version the agent recorded is what actually served this
	// session, which is not always what was configured when somebody
	// later asks. A fallback question is marked in the same field,
	// because the agent had nothing else to say about it.
	if version := boundary.ModelVersion; version != "" {
		if base, isFallback := strings.CutSuffix(version, "/fallback"); isFallback {
			metrics.FallbackQuestions++
			version = base
		}
		if metrics.ModelVersion == "" {
			metrics.ModelVersion = version
		}
	}
	if boundary.Route == "interviewer-fallback" {
		metrics.RouteFallbacks++
	}
}

// finish derives what is measured over the whole session once every event is
// read: active time, decision latency, how turns closed, time and reserve
// breaches, and coverage.
func (f *loopFold) finish(inputs LoopInputs) {
	metrics := f.metrics
	// The same clock the fold keeps: elapsed less time spent disconnected,
	// because reconnecting is the platform's problem and never the
	// candidate's.
	if f.pausedAtMS != 0 {
		f.disconnectedMS += f.lastMS - f.pausedAtMS
	}
	if active := f.lastMS - f.firstMS - f.disconnectedMS; active > 0 {
		metrics.ActiveSeconds = int(active / 1000)
	}

	metrics.TurnSteps = summariseSteps(f.steps)
	metrics.DecisionsMeasured = len(f.latencies)
	if len(f.latencies) > 0 {
		latencies := f.latencies
		sort.Slice(latencies, func(a, b int) bool { return latencies[a] < latencies[b] })
		metrics.MedianDecisionMS = latencies[(len(latencies)-1)/2]
		metrics.SlowestDecisionMS = latencies[len(latencies)-1]
	}

	// Every answer that did not end explicitly or by the semantic close
	// ended on silence. Derived rather than counted, so the split always sums
	// to the turns taken and the ratio between them is readable.
	if silent := metrics.CandidateTurns - metrics.TurnsClosedByExplicitEnd - metrics.semanticClosed(); silent > 0 {
		metrics.TurnsClosedBySilence = silent
	}

	if inputs.TargetSeconds > 0 && metrics.ActiveSeconds > inputs.TargetSeconds {
		metrics.OverranTargetSeconds = metrics.ActiveSeconds - inputs.TargetSeconds
	}
	if inputs.AskingSeconds > 0 && metrics.ActiveSeconds > inputs.AskingSeconds {
		// Something was asked out of the time held for closing, which is the
		// reserve failing at the one thing it exists for.
		metrics.ClosingReserveBreach = metrics.QuestionsAsked > 0
	}

	metrics.ModelEndDidNotSeal = f.endRequested &&
		inputs.SealedBy != "" && inputs.SealedBy != SealByInterviewer

	if inputs.Plan != nil {
		f.countCoverage(*inputs.Plan)
	}
}

// countCoverage counts required items reached, closed by time, and the
// disclosures the plan required that were never given.
func (f *loopFold) countCoverage(plan Plan) {
	metrics := f.metrics
	for _, entry := range f.ledger.Items() {
		if !entry.Required {
			continue
		}
		metrics.RequiredItems++
		switch entry.Status {
		case CoverageOpportunityOffered, CoverageResponseReceived:
			metrics.RequiredReached++
		case CoverageUnreached:
			if entry.UnreachedReason == UnreachedTimeExpired {
				metrics.ClosedByTime++
			}
		}
	}
	for _, stage := range plan.Stages {
		for _, obligation := range stage.RequiredObligations {
			if !f.given[obligation] {
				metrics.SkippedDisclosures++
			}
		}
	}
}

// ObservedObjectives is what this session measured for each objective it can
// speak to, keyed by objective id.
//
// The three that must be zero are counts from the record. The two latency
// objectives this session can observe are the median decision time, against
// the p50 target, and the slowest decision, against the p95 target: one
// session has no percentile of its own, and its worst turn is the honest
// stand-in for the tail because it is the turn the candidate noticed. An
// objective the session cannot observe is absent, and CheckObjectives treats
// absent as unmeasured rather than as met.
func ObservedObjectives(metrics LoopMetrics) map[string]int64 {
	observed := map[string]int64{
		"duplicate_spoken_directives": int64(metrics.DuplicateSpokenQuestions),
		"skipped_required_disclosure": int64(metrics.SkippedDisclosures),
	}
	if metrics.Controlled {
		observed["stale_or_unapproved_directives"] = int64(metrics.UnapprovedSpokenQuestions)
	}
	if metrics.DecisionsMeasured > 0 {
		observed["turn_close_to_action_median"] = metrics.MedianDecisionMS
		observed["turn_close_to_action_tail"] = metrics.SlowestDecisionMS
	}
	return observed
}

// normalizedWords is a question reduced to what a candidate would hear as the
// same words: case and whitespace do not make a second question.
func normalizedWords(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

// textOf reads a segment's text, empty where the payload does not carry one.
func textOf(payload json.RawMessage) string {
	var segment struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(payload, &segment)
	return segment.Text
}

// boundary is what a turn.boundary event carries about a decision.
type boundary struct {
	Speaker      string `json:"speaker"`
	LatencyMS    int64  `json:"latency_ms"`
	ModelVersion string `json:"model_version"`
	Route        string `json:"route"`
	Interrupted  bool   `json:"interrupted"`
	// Timings and ClosedBy are where this reply's time went and how the
	// answer it follows closed (ICT-16).
	Timings  map[string]int64 `json:"timings"`
	ClosedBy string           `json:"closed_by"`
	// What a candidate boundary says about the semantic close (ICT-18).
	CompletionKind            string `json:"completion_kind"`
	ResumedAfterSemanticClose bool   `json:"resumed_after_semantic_close"`
	ShadowWouldClose          bool   `json:"shadow_would_close"`
	ShadowResumed             bool   `json:"shadow_resumed"`
	// What the prompt cache served this reply (ICT-20).
	PromptCache *promptCacheCounts `json:"prompt_cache"`
	// How speculation fared for this reply (ICT-19).
	Speculation *speculationFacts `json:"speculation"`
}

// decodeBoundary reads a boundary payload, answering the zero value for one
// it cannot read.
//
// Silent rather than an error: a malformed payload costs one measurement, and
// failing the whole measurement over it would lose every other session's
// numbers to one bad row.
func decodeBoundary(payload json.RawMessage) boundary {
	var decoded boundary
	if len(payload) == 0 {
		return decoded
	}
	_ = json.Unmarshal(payload, &decoded)
	return decoded
}

// addTokens adds a reported count into a running total that may not exist yet.
//
// The first reported count is what turns an absent total into a present one,
// which is why this is not a plain addition: a total of zero and no total are
// different answers, and only the second may be shown as "not reported".
func addTokens(running *int, reported int) *int {
	if running == nil {
		total := reported
		return &total
	}
	*running += reported
	return running
}

// UsageIncomplete says whether the interview's usage total understates it.
//
// True when any model attempt went unreported. A reader seeing a total needs
// to know whether it is the interview's cost or a floor under it, and a number
// presented without that distinction gets treated as the first.
func (m LoopMetrics) UsageIncomplete() bool { return m.ProposalsWithUnknownUsage > 0 }
