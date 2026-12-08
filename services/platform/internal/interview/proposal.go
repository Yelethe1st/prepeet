package interview

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/interview/db"
)

// Typed action proposals, and the validation that stands between a model and
// an interview (ICT-07).
//
// The loop this replaces took the model's reply text as the next question and
// the literal string [END] as a command to stop. Both are control signals a
// model can emit by accident, in a system where the accident happens to a
// person sitting in a live interview. Worse, neither carries what the model
// was looking at when it decided, so a reply computed before the candidate
// finished answering is indistinguishable from one computed after.
//
// A proposal names its action, its stage, its topic, its reason, and the exact
// state it was computed from. Go decides whether that proposal is admissible
// against the state as it now stands, and only an accepted proposal changes
// anything. Refusals carry their own codes because a stale proposal, a
// prohibited one and an over-budget one each have a different answer:
// recompute, fall back to a template, or stop.

// ProposalSchemaVersion is the proposal shape this validator implements.
const ProposalSchemaVersion = "action-proposal-2"

// ActionKind is what the model is proposing to do. Closed: an unknown action
// is one the controller has no implementation for, and accepting it would
// mean deciding at the last moment what it meant.
type ActionKind string

const (
	// ActionAskQuestion opens a new topic or the interview.
	ActionAskQuestion ActionKind = "ask_question"
	// ActionFollowUp probes what the candidate just said, and so must cite it.
	ActionFollowUp ActionKind = "follow_up"
	// ActionClarifyTranscript asks about content the system may have
	// misheard. It never accuses the candidate of inconsistency.
	ActionClarifyTranscript ActionKind = "clarify_transcript"
	// ActionTransitionTopic moves to the next topic in the plan.
	ActionTransitionTopic ActionKind = "transition_topic"
	// ActionGiveObligedDisclosure speaks a pinned disclosure verbatim.
	ActionGiveObligedDisclosure ActionKind = "give_obliged_disclosure"
	// ActionInviteCandidateQuestion hands the floor to the candidate.
	ActionInviteCandidateQuestion ActionKind = "invite_candidate_question"
	// ActionWait holds, bounded, and is not a way to extend the interview.
	ActionWait ActionKind = "wait"
	// ActionAcknowledgeRecovery says something after a reconnection.
	ActionAcknowledgeRecovery ActionKind = "acknowledge_recovery"
	// ActionWrapUp begins closing.
	ActionWrapUp ActionKind = "wrap_up"
	// ActionEndSession requests the seal.
	ActionEndSession ActionKind = "end_session"
)

// speaks says whether an action puts words in the candidate's ears, which is
// what makes content required and content rules apply.
func (a ActionKind) speaks() bool {
	switch a {
	case ActionWait, ActionEndSession:
		return false
	default:
		return known[a]
	}
}

// asksAQuestion says whether an action consumes a question from the stage's
// budget.
func (a ActionKind) asksAQuestion() bool {
	switch a {
	case ActionAskQuestion, ActionFollowUp, ActionClarifyTranscript, ActionTransitionTopic:
		return true
	default:
		return false
	}
}

var known = map[ActionKind]bool{
	ActionAskQuestion: true, ActionFollowUp: true, ActionClarifyTranscript: true,
	ActionTransitionTopic: true, ActionGiveObligedDisclosure: true,
	ActionInviteCandidateQuestion: true, ActionWait: true,
	ActionAcknowledgeRecovery: true, ActionWrapUp: true, ActionEndSession: true,
}

// maxWaitMS bounds a requested wait. Long enough for a candidate gathering
// their thoughts, short enough that a sequence of waits is not a way for the
// model to extend an interview it is not allowed to extend.
const maxWaitMS = 15_000

// maxContentRunes bounds what the interviewer may say in one turn. A question
// nobody can hold in their head is a worse question however well written, and
// an unbounded field is a place for a model to put a monologue.
const maxContentRunes = 400

// CoverageTarget is what a proposal intends to give the candidate a chance to
// speak to. It is an intention, never a claim that anything was covered.
type CoverageTarget struct {
	ItemID     string   `json:"item_id"`
	Dimensions []string `json:"dimensions"`
}

// ModelProvenance records which route, model and versions produced a
// proposal, so a question can be attributed after the fact.
type ModelProvenance struct {
	Route         string `json:"route"`
	Model         string `json:"model"`
	ModelRevision string `json:"model_revision"`
	PromptVersion string `json:"prompt_version"`
	PolicyVersion string `json:"policy_version"`
	// What this proposal cost to produce, as the provider reported it. It
	// travels with the proposal that spent it so the spend is attributable to
	// a stage, a route and an outcome: a total arriving on its own could not
	// answer any of the questions worth asking about cost.
	//
	// Zero for a scripted turn, for a fallback the plan supplied, and for a
	// provider that reports nothing. An estimate summed with real counts would
	// make the total read as measured.
	// Nil means the provider did not report, which is not the same as zero:
	// a route that reports nothing would otherwise look like the cheapest one
	// available rather than the one nobody can account for.
	InputTokens  *int `json:"input_tokens,omitempty"`
	OutputTokens *int `json:"output_tokens,omitempty"`
}

// ActionProposal is one typed thing the model proposes to do next.
type ActionProposal struct {
	SchemaVersion   string `json:"schema_version"`
	ProposalID      string `json:"proposal_id"`
	SessionID       string `json:"session_id"`
	ConnectionEpoch int    `json:"connection_epoch"`
	// BasedOnCursor and ExpectedStateDigest are what the model was looking
	// at. Together they make "the world moved while you were thinking" a
	// detectable condition rather than an invisible one.
	BasedOnCursor       int    `json:"based_on_cursor"`
	ExpectedStateDigest string `json:"expected_state_digest"`
	// AnswersTurnDigest is TurnDigest of the answer this proposal responds
	// to, as the model saw it. Set only by a question generated during the
	// pause in that answer (ICT-19): it is what lets the compatible-advance
	// rule admit the proposal after the answer's boundary moved the cursor.
	AnswersTurnDigest string `json:"answers_turn_digest,omitempty"`

	Action          ActionKind       `json:"action"`
	StageID         string           `json:"stage_id"`
	TopicID         string           `json:"topic_id"`
	CoverageTargets []CoverageTarget `json:"coverage_targets"`
	Content         string           `json:"content"`
	// ReasonCode is the model's concise typed rationale. Codes, not prose,
	// and never private chain of thought: what is stored is what a reviewer
	// may read and a candidate may be told.
	ReasonCode string `json:"reason_code"`
	// SourceSegmentIDs ground a follow-up in what the candidate actually
	// said, which is what separates a follow-up from a new question wearing
	// the word "and".
	SourceSegmentIDs []string `json:"source_segment_ids"`
	// CoverageUpdates are what the model observed in the candidate's answer:
	// which dimensions their words actually spoke to. Separate from
	// CoverageTargets, which is what this proposal intends to ask about.
	// Collapsing the two would let an intention record itself as an
	// observation, so asking about a topic would mark it covered.
	CoverageUpdates []CoverageUpdate `json:"coverage_updates,omitempty"`
	// Interpretation is what the model understood of the answer it is
	// responding to, when the cognitive layer produced one. Its uncertainty
	// bounds what this proposal may be: a model that is not sure what it
	// heard must not follow up as though it were, because the follow-up
	// would be about something the candidate may not have said and they
	// would answer it.
	Interpretation  *AnswerInterpretation `json:"interpretation,omitempty"`
	RequestedWaitMS int                   `json:"requested_wait_ms"`
	Provenance      ModelProvenance       `json:"model_provenance"`
	// ObligationID names the required disclosure a give_obliged_disclosure
	// proposal delivers. The validator holds Content to that obligation's
	// pinned words, so a disclosure is either the approved sentence or it
	// is refused; there is no paraphrase.
	ObligationID string `json:"obligation_id,omitempty"`
}

// ProposalResult is what validation decided.
type ProposalResult string

const (
	// ProposalAccepted may be executed as proposed.
	ProposalAccepted ProposalResult = "accepted"
	// ProposalNormalized was accepted after whitespace tidying only.
	ProposalNormalized ProposalResult = "accepted_with_safe_normalization"
	// ProposalTerminal cannot be fixed by recomputing. The caller falls back
	// to an approved template or asks for a different action.
	ProposalTerminal ProposalResult = "refused_terminal"
	// ProposalStaleRecompute was computed against a world that has moved.
	// The caller recomputes against the current state.
	ProposalStaleRecompute ProposalResult = "refused_stale_recompute"
)

// Refusal codes. Stable strings, because they are written into the durable
// record and read by monitoring afterwards: renaming one silently breaks
// every query about how often it happens.
const (
	RefusalUnknownSchema        = "UNKNOWN_SCHEMA"
	RefusalWrongSession         = "WRONG_SESSION"
	RefusalStaleCursor          = "STALE_CURSOR"
	RefusalStaleState           = "STALE_STATE"
	RefusalEpochStale           = "EPOCH_STALE"
	RefusalUnknownAction        = "UNKNOWN_ACTION"
	RefusalPhaseForbidsAction   = "PHASE_FORBIDS_ACTION"
	RefusalUnknownStage         = "UNKNOWN_STAGE"
	RefusalWrongStage           = "WRONG_STAGE"
	RefusalStageBudgetSpent     = "STAGE_BUDGET_SPENT"
	RefusalUnknownCoverageItem  = "UNKNOWN_COVERAGE_ITEM"
	RefusalUnknownDimension     = "UNKNOWN_DIMENSION"
	RefusalEmptyContent         = "EMPTY_CONTENT"
	RefusalContentTooLong       = "CONTENT_TOO_LONG"
	RefusalCompoundQuestion     = "COMPOUND_QUESTION"
	RefusalProhibitedContent    = "PROHIBITED_CONTENT"
	RefusalRepeatedQuestion     = "REPEATED_QUESTION"
	RefusalNoReason             = "NO_REASON"
	RefusalUngroundedFollowUp   = "UNGROUNDED_FOLLOW_UP"
	RefusalWaitTooLong          = "WAIT_TOO_LONG"
	RefusalMissingProvenance    = "MISSING_PROVENANCE"
	RefusalNoProposalIdentifier = "NO_PROPOSAL_IDENTIFIER"
	// RefusalUncertaintyForbidsAction is the cognitive layer's own limit:
	// the model said how well it read the answer, and this action needs a
	// better reading than it reported.
	RefusalUncertaintyForbidsAction = "UNCERTAINTY_FORBIDS_ACTION"
	// RefusalUngroundedInterpretation means the interpretation attached to
	// this proposal cited something the candidate did not say.
	RefusalUngroundedInterpretation = "UNGROUNDED_INTERPRETATION"
	// RefusalControllerNotDriving means the proposal was admissible and the
	// rollout does not let this session's controller speak.
	//
	// Distinct from every other code because it is not about the proposal.
	// The model did nothing wrong and the state is fine; the deployment has
	// not been given permission to turn this into sound for this session. A
	// shadow session that recorded its refusals as content or staleness
	// problems would be unreadable as a measurement, which is the one thing
	// shadow is for.
	RefusalControllerNotDriving = "CONTROLLER_NOT_DRIVING"
	// RefusalObligationOwed means the interview may not leave this stage,
	// or end, until a required disclosure has been delivered. Actionable:
	// the projection carries the words, and the agent can give them
	// without a model.
	RefusalObligationOwed = "OBLIGATION_OWED"
	// RefusalUnknownObligation means the disclosure names something the
	// plan does not owe here, or has already given.
	RefusalUnknownObligation = "UNKNOWN_OBLIGATION"
	// RefusalDisclosureNotVerbatim means a disclosure was proposed in words
	// other than the approved ones. A paraphrase of a legal disclosure is a
	// different disclosure.
	RefusalDisclosureNotVerbatim = "DISCLOSURE_NOT_VERBATIM"
	// RefusalFollowUpsExhausted means this item has had every probe the
	// stage allows. One interesting answer must not monopolize the
	// interview, whatever the model thinks of it.
	RefusalFollowUpsExhausted = "FOLLOW_UPS_EXHAUSTED"
	// RefusalRetakeQuestionNotVerbatim means a retake proposed something
	// other than its one question in its original words: a paraphrase, or a
	// probe of the answer. Actionable: the projection's opening fallback is
	// the question itself.
	RefusalRetakeQuestionNotVerbatim = "RETAKE_QUESTION_NOT_VERBATIM"
)

// RefusalCodes lists every code this validator can produce, so monitoring and
// the surfaces that explain a refusal can enumerate them rather than
// discovering each one the first time it fires.
func RefusalCodes() []string {
	codes := []string{
		RefusalUnknownSchema, RefusalWrongSession, RefusalStaleCursor, RefusalStaleState,
		RefusalEpochStale, RefusalUnknownAction, RefusalPhaseForbidsAction,
		RefusalUnknownStage, RefusalWrongStage, RefusalStageBudgetSpent,
		RefusalUnknownCoverageItem, RefusalUnknownDimension, RefusalEmptyContent,
		RefusalContentTooLong, RefusalCompoundQuestion, RefusalProhibitedContent,
		RefusalRepeatedQuestion, RefusalNoReason, RefusalUngroundedFollowUp,
		RefusalWaitTooLong, RefusalMissingProvenance, RefusalNoProposalIdentifier,
		RefusalCloseReserve, RefusalPastHardDeadline,
		RefusalUncertaintyForbidsAction, RefusalUngroundedInterpretation,
		RefusalControllerNotDriving, RefusalObligationOwed, RefusalUnknownObligation,
		RefusalDisclosureNotVerbatim, RefusalFollowUpsExhausted,
		RefusalRetakeQuestionNotVerbatim,
	}
	sort.Strings(codes)
	return codes
}

// ProposalOutcome is validation's answer: durable, and enough on its own to
// explain later why a question was or was not asked.
type ProposalOutcome struct {
	Result     ProposalResult `json:"result"`
	ReasonCode string         `json:"reason_code,omitempty"`
	// Detail is for a person reading the record. It never reaches the
	// candidate, and it never carries raw provider text.
	Detail string `json:"detail,omitempty"`
	// Normalized is the proposal as it will be executed, and is empty on
	// any refusal so a caller cannot mistake a refused proposal's words for
	// approved ones.
	Normalized ActionProposal `json:"normalized,omitempty"`
	// AdmittedBy says which rule admitted an accepted proposal:
	// exact_cursor, or compatible_advance (ICT-19). Empty on a refusal.
	AdmittedBy string `json:"admitted_by,omitempty"`
	// Admissible is what this moment would have accepted, on the two
	// refusals that are about the action rather than its content: the
	// phase's and the reading's. The agent decides again once after a
	// refusal, and a model told only a code guesses at what went wrong; told
	// this, it can propose one of these rather than earn a second refusal,
	// which is silence for a candidate waiting for a question. Sorted, so
	// the same refusal always reads the same.
	Admissible []ActionKind `json:"admissible,omitempty"`
}

// Validation is everything Go needs to judge a proposal.
type Validation struct {
	Inputs RuntimeInputs
	State  RuntimeState
	Mode   string
	// RecentQuestions are the questions already asked, so a proposal that
	// repeats one is caught. Supplied by the caller from the transcript,
	// because the transcript is where questions actually live.
	RecentQuestions []string
	// Timing is the policy the session stamped at start, which sets the
	// overrun ceiling the plan may tighten but never loosen.
	Timing TimingPolicy
	// CandidateSegments are the segments the candidate authored, which is
	// what an attached interpretation must be grounded in.
	CandidateSegments map[string]bool
	// Coverage is the ledger as it stands, which bounds follow-ups. Nil
	// where the caller has none, and then nothing is bounded, which is the
	// caller's problem to know about.
	Coverage *Coverage
	// Since is every event after the proposal's cursor up to the folded one,
	// and ClosedTurnText is the text of the candidate turn the last of them
	// closed, as the assembler stores it. Both are needed only to admit a
	// proposal behind the cursor under the compatible-advance rule (ICT-19);
	// without them such a proposal is stale, as it always was.
	Since          []ControlEvent
	ClosedTurnText string
}

// Validate judges one proposal against the state as it now stands.
//
// The order is deliberate: identity and staleness first, because a proposal
// about a different interview should not be judged on its merits at all; then
// lifecycle, then the clock, then the plan, then content. A proposal wrong in
// several ways is refused for the first, which is the one the caller has to
// fix before the others even mean anything.
//
// The clock comes before the plan because a stage with budget left and no time
// left is out of time, and telling a caller to ask a shorter question would be
// the wrong instruction.
func (v Validation) Validate(proposal ActionProposal) ProposalOutcome {
	if outcome, refused := v.checkIdentity(proposal); refused {
		return outcome
	}
	if outcome, refused := v.checkLifecycle(proposal); refused {
		return outcome
	}
	if outcome, refused := v.checkInterpretation(&proposal); refused {
		return outcome
	}
	if outcome, refused := v.checkTiming(proposal); refused {
		return outcome
	}
	if outcome, refused := v.checkPlan(proposal); refused {
		return outcome
	}
	if outcome, refused := v.checkObligations(proposal); refused {
		return outcome
	}
	if outcome, refused := v.checkRetake(proposal); refused {
		return outcome
	}
	outcome := v.checkContent(proposal)
	if outcome.Result == ProposalAccepted || outcome.Result == ProposalNormalized {
		outcome.AdmittedBy = AdmittedByExactCursor
		if proposal.BasedOnCursor < v.State.FoldedCursor {
			outcome.AdmittedBy = AdmittedByCompatibleAdvance
		}
	}
	return outcome
}

// checkObligations holds the interview to the disclosures the plan requires.
//
// Three rules. A disclosure names an obligation this stage or the closing
// stage owes and has not given, and speaks it verbatim. A question may not
// leave a stage whose obligations are outstanding. And the interview may not
// end, or begin ending, while the closing stage's are. Each refusal is
// actionable in the same way: the projection carries the words, and giving
// them is admissible from every phase the interview can be in.
func (v Validation) checkObligations(proposal ActionProposal) (ProposalOutcome, bool) {
	owed := ObligationsOwed(v.Inputs.Plan, v.State)

	if proposal.Action == ActionGiveObligedDisclosure {
		for _, obligation := range owed {
			if obligation.ID != proposal.ObligationID {
				continue
			}
			if collapseWhitespace(proposal.Content) != collapseWhitespace(obligation.Text) {
				return terminal(RefusalDisclosureNotVerbatim, fmt.Sprintf(
					"%q must be spoken in its approved words and the proposal says something else",
					obligation.ID)), true
			}
			return ProposalOutcome{}, false
		}
		return terminal(RefusalUnknownObligation, fmt.Sprintf(
			"the interview owes no disclosure %q here", proposal.ObligationID)), true
	}

	var dueNow, dueBeforeEnding []string
	for _, obligation := range owed {
		if obligation.Due == "now" {
			dueNow = append(dueNow, obligation.ID)
		} else {
			dueBeforeEnding = append(dueBeforeEnding, obligation.ID)
		}
	}
	if proposal.Action.asksAQuestion() && len(dueNow) > 0 {
		if next, room := v.Inputs.Plan.StageForNextQuestion(v.State.Stage); room && next.ID != v.State.Stage.ID {
			return terminal(RefusalObligationOwed, fmt.Sprintf(
				"stage %q still owes %v, which must be given before the interview moves on",
				v.State.Stage.ID, dueNow)), true
		}
	}
	// Ending, and only ending: wrapping up is the moment the closing
	// disclosure gets given, so refusing it would refuse the way to satisfy
	// the rule. Past the ceiling ending is always admissible, because the
	// alternative is a candidate held past their deadline by a disclosure
	// the agent is already trying to give; a disclosure skipped there is
	// measured as a breach rather than prevented by a deadlock.
	if proposal.Action == ActionEndSession && !StandingOf(v.Inputs.Plan, v.State, v.Timing).PastHardDeadline {
		if outstanding := append(dueNow, dueBeforeEnding...); len(outstanding) > 0 {
			return terminal(RefusalObligationOwed, fmt.Sprintf(
				"the interview owes %v and may not end until they are given", outstanding)), true
		}
	}
	return ProposalOutcome{}, false
}

// checkIdentity answers whether the proposal is about this interview, as it
// stands now.
func (v Validation) checkIdentity(proposal ActionProposal) (ProposalOutcome, bool) {
	switch {
	case proposal.SchemaVersion != ProposalSchemaVersion:
		return terminal(RefusalUnknownSchema, fmt.Sprintf(
			"the proposal is %q and this validator implements %q",
			proposal.SchemaVersion, ProposalSchemaVersion)), true
	case proposal.ProposalID == "":
		return terminal(RefusalNoProposalIdentifier,
			"a proposal with no identifier cannot be deduplicated or referred to afterwards"), true
	case proposal.SessionID != v.State.SessionID:
		return terminal(RefusalWrongSession, fmt.Sprintf(
			"the proposal names session %q", proposal.SessionID)), true
	case proposal.Provenance.Model == "" || proposal.Provenance.Route == "":
		return terminal(RefusalMissingProvenance,
			"a question nobody can attribute to a route and a model cannot be explained later"), true

	// Staleness is recomputable rather than terminal: the model was not
	// wrong, the world moved while it was thinking, which is ordinary in a
	// live conversation and is exactly what the cursor is for.
	case proposal.ConnectionEpoch != v.State.ConnectionEpoch:
		return stale(RefusalEpochStale, fmt.Sprintf(
			"the proposal is for epoch %d and the session is at %d; a superseded connection may not speak into a resumed one",
			proposal.ConnectionEpoch, v.State.ConnectionEpoch)), true
	// Behind, and declaring the answer it responds to: the compatible-advance
	// rule decides. Admitted, it skips the state digest, which describes the
	// state at N; everything after this is judged at M.
	case proposal.BasedOnCursor < v.State.FoldedCursor && proposal.AnswersTurnDigest != "":
		if why := v.admitsAdvance(proposal); why != "" {
			return stale(RefusalStaleCursor, fmt.Sprintf(
				"the proposal was computed at cursor %d and the session is at %d, and it is not a compatible advance: %s",
				proposal.BasedOnCursor, v.State.FoldedCursor, why)), true
		}
	case proposal.BasedOnCursor != v.State.FoldedCursor:
		return stale(RefusalStaleCursor, fmt.Sprintf(
			"the proposal was computed at cursor %d and the session is at %d",
			proposal.BasedOnCursor, v.State.FoldedCursor)), true
	case proposal.ExpectedStateDigest != v.State.StateDigest:
		return stale(RefusalStaleState,
			"the proposal expected a state this session is no longer in"), true
	}
	return ProposalOutcome{}, false
}

// checkInterpretation holds the proposal to what the model said it understood.
//
// The cognitive layer reports how well it read the answer, and that report is
// only worth having if it constrains something. A model permitted to follow up
// on an answer it flagged as unreadable would be using its own uncertainty as
// decoration, and the candidate would be asked about something they may never
// have said.
//
// Terminal rather than recomputable: the reading will not improve by asking
// again with the same input, and the answer is a different action.
func (v Validation) checkInterpretation(proposal *ActionProposal) (ProposalOutcome, bool) {
	if proposal.Interpretation == nil {
		return ProposalOutcome{}, false
	}
	reading, err := ValidateInterpretation(*proposal.Interpretation, v.CandidateSegments)
	if err != nil {
		return terminal(RefusalUngroundedInterpretation, err.Error()), true
	}
	// Validation may remove unsupported claims or downgrade an unreadable
	// answer. Both action eligibility and the persisted proposal must use that
	// reading, not the model's original confidence assertion.
	proposal.Interpretation = &reading
	level := reading.Uncertainty.Level
	if !UncertaintyPermits(level, proposal.Action) {
		refused := terminal(RefusalUncertaintyForbidsAction, fmt.Sprintf(
			"the model read this answer as %s, which does not support %s",
			level, proposal.Action))
		refused.Admissible = admissible(v.State.Phase, permitted[level])
		return refused, true
	}
	return ProposalOutcome{}, false
}

// phaseAdmits is which actions each runtime phase allows.
//
// The phase is a fact about the interview that the model does not hold, so
// this is where a fluent and entirely reasonable proposal gets refused for
// arriving at the wrong moment. Asking while the interviewer is still
// speaking, or following up before anyone has answered, are both things a
// model will propose and neither is a thing the interview can do.
var phaseAdmits = map[Phase]map[ActionKind]bool{
	PhaseAwaitingOpening: {
		ActionAskQuestion: true, ActionGiveObligedDisclosure: true,
	},
	PhaseDeciding: {
		ActionAskQuestion: true, ActionFollowUp: true, ActionClarifyTranscript: true,
		ActionTransitionTopic: true, ActionGiveObligedDisclosure: true,
		ActionInviteCandidateQuestion: true, ActionWait: true, ActionWrapUp: true,
	},
	PhaseListening: {
		ActionWait: true,
	},
	PhaseAssembling: {
		ActionWait: true,
	},
	// Nothing is spoken into a dropped connection. A question asked while
	// the candidate is not there is lost without anyone knowing it was
	// asked, and the record would show it as answered by silence.
	PhasePaused: {},
	PhaseEnding: {},
}

// checkLifecycle answers whether this action is legal in this phase.
func (v Validation) checkLifecycle(proposal ActionProposal) (ProposalOutcome, bool) {
	if !known[proposal.Action] {
		return terminal(RefusalUnknownAction, fmt.Sprintf(
			"%q is not an action the controller implements", proposal.Action)), true
	}
	// An end is admissible from every live phase. ICT-10 makes every ending
	// converge on one server-owned seal, and an end refused because the
	// interviewer was mid-sentence is an interview that cannot be stopped.
	if proposal.Action == ActionEndSession {
		return ProposalOutcome{}, false
	}
	if !phaseAdmits[v.State.Phase][proposal.Action] {
		refused := terminal(RefusalPhaseForbidsAction, fmt.Sprintf(
			"%s is not something the interview can do while %s",
			proposal.Action, v.State.Phase))
		refused.Admissible = admissible(v.State.Phase, nil)
		return refused, true
	}
	return ProposalOutcome{}, false
}

// admissible is what the phase admits, narrowed to what the reading permits
// when there is one, with an ending always among them: checkLifecycle admits
// end_session from every live phase, so leaving it out would tell the model
// the interview cannot be stopped when it can.
func admissible(phase Phase, reading map[ActionKind]bool) []ActionKind {
	actions := []ActionKind{ActionEndSession}
	for action := range phaseAdmits[phase] {
		if reading == nil || reading[action] {
			actions = append(actions, action)
		}
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i] < actions[j] })
	return actions
}

// checkPlan answers whether the plan permits this here and now.
func (v Validation) checkPlan(proposal ActionProposal) (ProposalOutcome, bool) {
	if proposal.Action == ActionEndSession || proposal.Action == ActionWait {
		if proposal.RequestedWaitMS > maxWaitMS {
			return terminal(RefusalWaitTooLong, fmt.Sprintf(
				"a wait of %dms exceeds the %dms bound; waiting is not a way to extend the interview",
				proposal.RequestedWaitMS, maxWaitMS)), true
		}
		return ProposalOutcome{}, false
	}

	stage, found := stageByID(v.Inputs.Plan, proposal.StageID)
	if !found {
		return terminal(RefusalUnknownStage, fmt.Sprintf(
			"the pinned plan has no stage %q", proposal.StageID)), true
	}

	// A question is judged against the stage it would enter, which is not
	// always the stage the interview is in: a stage that has spent its
	// budget is still where the last question landed. Everything else is
	// judged against the current stage, because a disclosure or an
	// acknowledgement belongs to where the interview actually is.
	expected := v.State.Stage.ID
	if proposal.Action.asksAQuestion() {
		next, room := v.Inputs.Plan.StageForNextQuestion(v.State.Stage)
		if !room {
			return terminal(RefusalStageBudgetSpent, fmt.Sprintf(
				"no stage after %q can take another question; the plan's budget is spent",
				v.State.Stage.ID)), true
		}
		expected = next.ID
		stage = next
	}
	// A disclosure is judged by the obligation it names, not by where the
	// interview happens to be standing. checkObligations has already proved
	// this one is owed here and carries its approved words, which is the
	// whole of what makes it admissible; the stage adds nothing to that and
	// is the half that can refuse it.
	//
	// Enforcing both deadlocked a live interview. A stage that still owed a
	// disclosure refused every question with OBLIGATION_OWED, and the
	// disclosure that would have discharged it was refused WRONG_STAGE for
	// naming the stage it belonged to rather than the one the interview was
	// in. Neither move was legal and the interviewer stopped speaking. The
	// closing stage's disclosures make it unavoidable rather than unlucky:
	// ObligationsOwed says they may be given at any point and must be given
	// before the end, and a stage check refuses them everywhere but the end.
	if proposal.StageID != expected && proposal.Action != ActionGiveObligedDisclosure {
		return terminal(RefusalWrongStage, fmt.Sprintf(
			"the proposal is for stage %q and %s belongs to %q",
			proposal.StageID, proposal.Action, expected)), true
	}

	for _, target := range proposal.CoverageTargets {
		item, owed := coverageItem(stage, target.ItemID)
		if !owed {
			return terminal(RefusalUnknownCoverageItem, fmt.Sprintf(
				"stage %q owes no coverage of %q", stage.ID, target.ItemID)), true
		}
		// A follow-up spends one of the item's probes, and the stage says
		// how many it has. The scheduler tells the model how many remain,
		// so this is the refusal for a model that did not listen.
		if proposal.Action == ActionFollowUp && v.Coverage != nil && stage.MaxFollowUpsPerTopic != nil {
			if spent := v.Coverage.followUpsOn(target.ItemID); spent >= *stage.MaxFollowUpsPerTopic {
				return terminal(RefusalFollowUpsExhausted, fmt.Sprintf(
					"%q has had %d follow-ups, which is every probe stage %q allows",
					target.ItemID, spent, stage.ID)), true
			}
		}
		for _, dimension := range target.Dimensions {
			if !explores(item, dimension) {
				return terminal(RefusalUnknownDimension, fmt.Sprintf(
					"%q is not a dimension %q explores", dimension, item.ID)), true
			}
		}
	}
	return ProposalOutcome{}, false
}

// checkContent judges the words themselves, and normalizes what it may.
func (v Validation) checkContent(proposal ActionProposal) ProposalOutcome {
	if proposal.ReasonCode == "" {
		return terminal(RefusalNoReason,
			"a proposal with no reason code cannot be explained to a reviewer or a candidate")
	}
	if proposal.Action == ActionFollowUp && len(proposal.SourceSegmentIDs) == 0 {
		return terminal(RefusalUngroundedFollowUp,
			"a follow-up cites what the candidate said; one that cites nothing is a new question")
	}
	if !proposal.Action.speaks() {
		return ProposalOutcome{Result: ProposalAccepted, Normalized: proposal}
	}

	tidied := collapseWhitespace(proposal.Content)
	if tidied == "" {
		return terminal(RefusalEmptyContent, fmt.Sprintf(
			"%s speaks and the proposal carries nothing to say", proposal.Action))
	}
	if utf8.RuneCountInString(tidied) > maxContentRunes {
		return terminal(RefusalContentTooLong, fmt.Sprintf(
			"%d characters exceeds the %d a candidate can hold in their head",
			utf8.RuneCountInString(tidied), maxContentRunes))
	}
	if count := strings.Count(tidied, "?"); count > 1 {
		return terminal(RefusalCompoundQuestion, fmt.Sprintf(
			"the proposal asks %d questions; a compound question is answered in one part and the rest is lost",
			count))
	}
	if phrase := prohibitedIn(tidied, v.Mode); phrase != "" {
		return terminal(RefusalProhibitedContent, fmt.Sprintf(
			"the content evaluates or coaches (%q), which the candidate must not hear mid-interview", phrase))
	}
	for _, asked := range v.RecentQuestions {
		if equivalent(asked, tidied) && proposal.Action != ActionClarifyTranscript {
			return terminal(RefusalRepeatedQuestion, fmt.Sprintf(
				"this repeats %q, which was already asked", asked))
		}
	}

	normalized := proposal
	normalized.Content = tidied
	if tidied != proposal.Content {
		// Declared rather than silent. Normalization is whitespace only, so
		// saying it happened costs nothing and hides nothing; a prohibited
		// or compound proposal is refused instead, because editing one into
		// acceptable words would speak something no model proposed and
		// nobody reviewed.
		return ProposalOutcome{Result: ProposalNormalized, Normalized: normalized}
	}
	return ProposalOutcome{Result: ProposalAccepted, Normalized: normalized}
}

// prohibitedPhrases are the things an interviewer must not say mid-interview,
// in every mode.
//
// A candidate told their answer was strong learns their standing before the
// interview is over, which changes how they answer everything after it. This
// is a floor and not a content filter: the real guarantee is that evaluation
// happens after the seal, and this catches the obvious ways a fluent model
// leaks a judgement into a question.
var prohibitedPhrases = []string{
	"strong answer", "good answer", "great answer", "excellent answer",
	"weak answer", "poor answer", "wrong answer",
	"well done", "that was strong", "that was weak",
	"you scored", "your score", "you passed", "you failed",
	"i would recommend you", "you should have",
}

// coachingPhrases are additionally prohibited in screening.
//
// Practice exists to coach, so the same sentence is the product working in
// one mode and a hiring signal delivered mid-interview in the other. The rule
// belongs to the mode, not to the sentence.
var coachingPhrases = []string{
	"a useful tip", "a better answer would", "try instead",
	"next time", "my advice", "here is a tip",
}

// prohibitedIn answers which prohibited phrase the content contains, or "".
func prohibitedIn(content, mode string) string {
	lowered := strings.ToLower(content)
	for _, phrase := range prohibitedPhrases {
		if strings.Contains(lowered, phrase) {
			return phrase
		}
	}
	if mode == "screening" {
		for _, phrase := range coachingPhrases {
			if strings.Contains(lowered, phrase) {
				return phrase
			}
		}
	}
	return ""
}

var whitespace = regexp.MustCompile(`\s+`)

// collapseWhitespace is the whole of safe normalization: runs of space,
// newlines and tabs become one space, and the ends are trimmed.
func collapseWhitespace(content string) string {
	return strings.TrimSpace(whitespace.ReplaceAllString(content, " "))
}

// equivalent says whether two questions are materially the same.
//
// Case and punctuation only. A cleverer comparison would refuse legitimately
// different questions that happen to share words, and refusing a good
// question costs the candidate an opportunity, which is worse than letting a
// near-repeat through for a human reviewer to notice.
func equivalent(first, second string) bool {
	return normalizeQuestion(first) == normalizeQuestion(second)
}

func normalizeQuestion(text string) string {
	lowered := strings.ToLower(collapseWhitespace(text))
	return strings.Trim(lowered, " .,?!;:")
}

// stageByID finds a stage in the pinned plan.
func stageByID(plan Plan, id string) (Stage, bool) {
	for _, stage := range plan.Stages {
		if stage.ID == id {
			return stage, true
		}
	}
	return Stage{}, false
}

// coverageItem finds one of a stage's coverage items.
func coverageItem(stage Stage, id string) (CoverageItem, bool) {
	for _, item := range stage.CoverageItems {
		if item.ID == id {
			return item, true
		}
	}
	return CoverageItem{}, false
}

// explores says whether an item lists a dimension.
func explores(item CoverageItem, dimension string) bool {
	for _, listed := range item.ExplorationDimensions {
		if listed == dimension {
			return true
		}
	}
	return false
}

func terminal(code, detail string) ProposalOutcome {
	return ProposalOutcome{Result: ProposalTerminal, ReasonCode: code, Detail: detail}
}

func stale(code, detail string) ProposalOutcome {
	return ProposalOutcome{Result: ProposalStaleRecompute, ReasonCode: code, Detail: detail}
}

// RecordOutcome stores what validation decided about one proposal.
//
// Deliberately not a control event. A control event advances the accepted
// cursor, and the cursor is what a proposal binds itself to, so recording a
// judgement there would invalidate the state the model was working from and
// every proposal after the first would come back stale for a reason that had
// nothing to do with the conversation.
//
// Idempotent on the proposal's own id, so a redelivered proposal judged twice
// converges rather than counting twice against the route that produced it.
func (s *Store) RecordOutcome(ctx context.Context, session Session,
	proposal ActionProposal, outcome ProposalOutcome,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("interview: beginning the outcome write: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return err
	}
	if err := db.New(tx).RecordProposalOutcome(ctx, db.RecordProposalOutcomeParams{
		ID: proposal.ProposalID, SessionID: session.ID,
		CandidateID: session.CandidateID, TenantID: session.TenantID,
		Action: string(proposal.Action), StageID: proposal.StageID,
		Result: string(outcome.Result), ReasonCode: outcome.ReasonCode,
		Route: proposal.Provenance.Route, Model: proposal.Provenance.Model,
		// Recorded for a refusal as much as for an acceptance. A refused
		// proposal cost full price, and a route judged only on the ones it got
		// right would look cheaper the more often it got things wrong.
		//
		// Nullable through: a provider that reported nothing stores NULL, not
		// zero, so the attempt is visibly unaccounted for rather than free.
		InputTokens:  nullableTokens(proposal.Provenance.InputTokens),
		OutputTokens: nullableTokens(proposal.Provenance.OutputTokens),
		AdmittedBy:   outcome.AdmittedBy,
	}); err != nil {
		return fmt.Errorf("interview: recording the outcome: %w", err)
	}
	return tx.Commit(ctx)
}

// JudgementsFor answers every recorded outcome for one session.
func (s *Store) JudgementsFor(ctx context.Context, session Session) ([]ProposalJudgement, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: beginning the outcome read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).ProposalOutcomesFor(ctx, session.ID)
	if err != nil {
		return nil, fmt.Errorf("interview: reading the outcomes: %w", err)
	}
	judgements := make([]ProposalJudgement, 0, len(rows))
	for _, row := range rows {
		judgements = append(judgements, ProposalJudgement{
			Result: row.Result, ReasonCode: row.ReasonCode, Route: row.Route,
			InputTokens: tokensFrom(row.InputTokens), OutputTokens: tokensFrom(row.OutputTokens),
		})
	}
	return judgements, nil
}
