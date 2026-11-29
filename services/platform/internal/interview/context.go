package interview

import "sort"

// The controller's projection: what the model is told (ICT-13).
//
// The prompt used to say "follow this plan in order", list some stage names,
// and hope. A model told about a budget in prose is a model that believes it
// has a budget, which is a different thing from an interview that has one, and
// the difference arrives as a candidate asked a ninth question in an
// eight-question stage.
//
// So Go computes what is true and hands it over: where the interview is, what
// coverage is still owed, which actions are admissible right now, how long is
// left, and what to say if the provider does not answer. The model reasons
// inside constraints it can read and cannot change.
//
// Two properties make this safe. It is a projection, rebuildable from
// authoritative state, so it is never a second source of truth handed to the
// one component that must not hold one. And it carries no judgement: the model
// is deciding what to ask next, and a hint about how the candidate is doing
// would make that decision an assessment nobody reviewed.

// ContextSchemaVersion names the projection's shape.
//
// Versioned because a model prompted against one shape and judged against
// another is being tested on something it was never given.
const ContextSchemaVersion = "controller-context-1"

// CoverageBrief is one obligation as the model sees it.
type CoverageBrief struct {
	ID string `json:"id"`
	// StageID is the stage that owns this item, and so the only stage a
	// proposal may name it in. The ledger spans the whole plan while a
	// coverage target is judged against the one stage the question enters,
	// so without this the model is shown topics it cannot tell apart from
	// the ones it may actually ask about, and an opening question naming any
	// of them is refused UNKNOWN_COVERAGE_ITEM with nothing to learn from.
	StageID  string         `json:"stage_id"`
	Required bool           `json:"required"`
	Priority int            `json:"priority"`
	Status   CoverageStatus `json:"status"`
	// Dimensions is what this item may be explored along, so a proposal
	// naming something else is a mistake the model can avoid rather than a
	// refusal it has to learn from.
	Dimensions []string `json:"dimensions"`
	// Explored is what the conversation already contains for each
	// dimension, so the model can tell an unexplored angle from one it has
	// already covered.
	Explored map[string]ExplorationStatus `json:"explored,omitempty"`

	// UnreachedReason and Explanation travel with an unreached item, never
	// apart from it. A status with no reason beside it is a bare fraction,
	// and a bare fraction in front of a reviewer reads as a statement about
	// the candidate rather than about the interview.
	UnreachedReason UnreachedReason `json:"unreached_reason,omitempty"`
	Explanation     string          `json:"explanation,omitempty"`
}

// ControllerContext is the state the model reasons from.
type ControllerContext struct {
	SchemaVersion string `json:"schema_version"`
	SessionID     string `json:"session_id"`
	Mode          string `json:"mode"`
	BundleDigest  string `json:"bundle_digest"`

	// The three fields a proposal must echo back, so its answer can be
	// bound to the state it actually saw. Without them a proposal computed
	// before the candidate finished speaking cannot be told from one
	// computed after.
	ConnectionEpoch     int    `json:"connection_epoch"`
	BasedOnCursor       int    `json:"based_on_cursor"`
	ExpectedStateDigest string `json:"expected_state_digest"`

	Phase Phase `json:"phase"`
	// StageID is the stage a next question belongs to, resolved through the
	// same function the validator uses, so the model is told the stage its
	// proposal will be judged against rather than the one the last question
	// landed in. They differ at every stage boundary.
	StageID   string `json:"stage_id"`
	StageKind string `json:"stage_kind"`
	// CurrentStageID is where non-question actions belong. StageID may
	// already name the next stage when the last question spent this one's budget.
	CurrentStageID string `json:"current_stage_id"`

	// AllowedActions is what is admissible right now, computed rather than
	// described. Offering an action the validator would refuse wastes a
	// provider call and teaches the model a rule that is not true.
	AllowedActions []ActionKind `json:"allowed_actions"`

	// PendingDirective is an utterance already authorized and not yet
	// spoken, which a worker joining the room owes the candidate before it
	// asks the model for anything.
	//
	// This is what makes a restart lose no position (criterion 5). The
	// directive was persisted before the previous worker started speaking,
	// so the new one finds the question that was owed rather than asking
	// the model to decide again, which would either repeat a question the
	// candidate already heard or skip one they were about to.
	PendingDirective *PendingDirective `json:"pending_directive,omitempty"`

	QuestionsRemainingInStage int `json:"questions_remaining_in_stage"`
	FollowUpsPerTopic         int `json:"follow_ups_per_topic"`

	RemainingMS int64     `json:"remaining_ms"`
	Threshold   Threshold `json:"threshold"`
	// MustWrapUp is whether the controller owes the candidate a closing.
	//
	// Derivable from Threshold and stated anyway, because the obligation is
	// the thing the model has to act on and a threshold name is a fact it
	// would have to interpret. It had no reader at all until this: the clock
	// computed that a closing was owed and nothing was ever told, so the only
	// way the interview wrapped up was the model deciding to on its own.
	MustWrapUp bool `json:"must_wrap_up"`

	Coverage []CoverageBrief `json:"coverage"`
	// NextRequired is what the fair-opportunity scheduler says to reach
	// next, so the model does not have to derive fairness for itself.
	NextRequired string `json:"next_required,omitempty"`
	// Schedule is the scheduler's whole answer, rule and reason included,
	// so a model told to reach something next is also told why, and a
	// reviewer can read the same why afterwards.
	Schedule Schedule `json:"schedule"`

	// ObligationsOwed are the required disclosures the interview has not
	// yet delivered, with the pinned words each must be spoken in. A
	// controller obligation rather than a prompt suggestion: the validator
	// refuses to leave a stage, or to end, while one is owed, and refuses a
	// disclosure spoken in any other words.
	ObligationsOwed []ObligationBrief `json:"obligations_owed,omitempty"`

	// RecentQuestions are the words already used, so a repeat is something
	// the model can avoid rather than something it is refused for.
	RecentQuestions []string `json:"recent_questions,omitempty"`

	// Fallbacks are the approved words for each thing this stage may need
	// to say. Plan-aware, because a generic question asked at a moment the
	// plan had a specific obligation for is how a provider outage quietly
	// costs a candidate their coverage.
	Fallbacks map[string]string `json:"fallbacks,omitempty"`

	// Rules are the mode's standing constraints, in the words the model is
	// held to. They restate what the validator enforces: a model told the
	// rule can comply, and one that is only refused afterwards has already
	// spent a turn.
	Rules []string `json:"rules"`

	// Warnings are conditions relevant to the next action, such as an
	// interruption the candidate should not be blamed for.
	Warnings []string `json:"warnings,omitempty"`

	// LastCandidateTurn is the answer the model should reason about,
	// assembled from every recognition final that made it up.
	//
	// The agent used to see one final and treat it as a completed answer,
	// which is what let the interviewer reply to half a sentence. Assembly
	// lives here rather than in the agent so there is one algorithm over the
	// durable events, and a resumed session assembles the same answer a
	// replay does.
	LastCandidateTurn *TurnBrief `json:"last_candidate_turn,omitempty"`

	// Conversation is the exchange so far, oldest first, as it was heard.
	// For a worker joining a session already under way, which has no
	// history of its own to reason from. Omitted before anything is said.
	Conversation []ConversationEntry `json:"conversation,omitempty"`

	// Pacing is the policy the agent waits by, so the silence that ends an
	// answer is the platform's number and not one compiled into the agent.
	Pacing PacingPolicy `json:"pacing"`
	// Speech is how the interviewer's own voice is delivered: rate, for a
	// candidate who reads captions alongside or needs slower speech. Read
	// from the accommodation on every projection, so it survives a
	// reconnect and an agent restart by construction.
	Speech SpeechPolicy `json:"speech"`

	// Grounding is the job somebody is practising for and the work they have
	// actually done, where the session is a practice one.
	//
	// Empty for screening, and Reason says so: two candidates for one role
	// must sit comparable interviews, and one shaped by a candidate's own
	// documents is by construction not the same interview as another's.
	//
	// Nothing here is evidence. It decides what the interviewer asks about and
	// never what it concludes, which is stated to the model in Grounding.Rules
	// as well as enforced by there being nowhere to put a conclusion.
	Grounding Grounding `json:"grounding,omitempty"`

	// BargeIn is when the candidate may cut the interviewer off.
	//
	// The rules are decided here and applied there. The decision runs once per
	// audio frame while the interviewer is speaking, and a round trip per
	// frame is not an interruption, it is a delay, so the agent has to hold
	// the policy locally. What it must not hold is the choice of policy: an
	// agent inventing its own thresholds is the false-cutoff problem, and an
	// agent that cannot see FromAccommodation cannot tell a preference it may
	// bend from a need it may not.
	BargeIn BargeInPolicy `json:"barge_in"`
}

// TurnBrief is one assembled candidate answer as the model sees it.
type TurnBrief struct {
	Text       string   `json:"text"`
	SegmentIDs []string `json:"segment_ids"`
	StartMS    int64    `json:"start_ms"`
	EndMS      int64    `json:"end_ms"`
	// CompletionKind says why the answer ended, which changes what a good
	// next question is: somebody cut off by a length bound has more to say,
	// and somebody who pressed "done" does not.
	CompletionKind CompletionKind `json:"completion_kind"`
	// Interrupted and Truncated are things that happened to the interview.
	// The model is told so it can be gracious about it, never so it can
	// hold it against the candidate.
	Interrupted bool `json:"interrupted,omitempty"`
	Truncated   bool `json:"truncated,omitempty"`
	// LowConfidenceSegments are flagged rather than dropped, so a
	// clarification is available where the recognition was doubtful.
	LowConfidenceSegments []string `json:"low_confidence_segments,omitempty"`
}

// ProjectionInputs is everything the projection is built from.
type ProjectionInputs struct {
	// Pending is the directive in flight, if any. Nil is ordinary: most of
	// an interview is spent listening.
	Pending         *Directive
	Runtime         RuntimeInputs
	State           RuntimeState
	Mode            string
	Coverage        *Coverage
	Timing          TimingPolicy
	RecentQuestions []string
	// Turns are the candidate's assembled answers, newest last. The last one
	// is what the model reasons about.
	Turns []CandidateTurn
	// Interviewer is what the interviewer said, as heard, oldest first.
	Interviewer []InterviewerUtterance
	Pacing      PacingPolicy
	Speech      SpeechPolicy
	BargeIn     BargeInPolicy
	Grounding   Grounding
}

// Project builds the model's context from authoritative state.
//
// Deterministic: the same state projects identically, which is what makes it a
// projection rather than a second record. Nothing is read here that the
// controller does not already hold.
func Project(inputs ProjectionInputs) ControllerContext {
	plan := inputs.Runtime.Plan
	standing := StandingOf(plan, inputs.State, inputs.Timing)

	context := ControllerContext{
		SchemaVersion: ContextSchemaVersion,
		SessionID:     inputs.State.SessionID,
		Mode:          inputs.Mode,
		BundleDigest:  inputs.State.BundleDigest,

		ConnectionEpoch:     inputs.State.ConnectionEpoch,
		BasedOnCursor:       inputs.State.FoldedCursor,
		ExpectedStateDigest: inputs.State.StateDigest,

		Phase:           inputs.State.Phase,
		StageID:         inputs.State.Stage.ID,
		CurrentStageID:  inputs.State.Stage.ID,
		RemainingMS:     standing.RemainingMS,
		Threshold:       standing.Threshold,
		MustWrapUp:      standing.MustWrapUp,
		RecentQuestions: inputs.RecentQuestions,
		Fallbacks:       map[string]string{},
		Rules:           rulesFor(inputs.Mode),
	}
	if inputs.Pending != nil {
		context.PendingDirective = &PendingDirective{
			DirectiveID: inputs.Pending.ID, Action: string(inputs.Pending.Action),
			StageID: inputs.Pending.StageID, Content: inputs.Pending.Content,
			Status: string(inputs.Pending.Status),
		}
	}

	// The stage a next question would enter, and its budget. A model told
	// about the stage the last question landed in would propose into a
	// stage that has no room and be refused for it.
	if next, room := plan.StageForNextQuestion(inputs.State.Stage); room {
		context.StageID = next.ID
		context.StageKind = string(next.Kind)
		asked := 0
		if next.ID == inputs.State.Stage.ID {
			asked = inputs.State.Stage.QuestionsAsked
		}
		context.QuestionsRemainingInStage = next.MaxQuestions - asked
		if next.MaxFollowUpsPerTopic != nil {
			context.FollowUpsPerTopic = *next.MaxFollowUpsPerTopic
		}
		context.Fallbacks = fallbacksFor(plan, next)
	}

	if inputs.Coverage != nil {
		context.Coverage = coverageBriefs(plan, inputs.Coverage)
		// The scheduler's answer, rule and reason included. NextRequired stays
		// as the model's one-line instruction; Schedule is the same decision
		// with its justification, which a reviewer reads and a test checks.
		context.Schedule = Decide(ScheduleInputs{
			Ledger: inputs.Coverage, Stage: scheduledStage(plan, inputs.State), Standing: standing,
		})
		context.NextRequired = context.Schedule.NextRequired
		context.ObligationsOwed = ObligationsOwed(plan, inputs.State)
	}
	context.AllowedActions = allowedActions(inputs.State.Phase, standing,
		context.QuestionsRemainingInStage)

	context.Pacing = inputs.Pacing
	context.Speech = inputs.Speech
	if context.Speech.Version == "" {
		// A caller that resolved no speech policy gets the unaccommodated
		// voice rather than a rate of zero, which no voice can speak at.
		context.Speech = DefaultSpeechPolicy()
	}
	context.BargeIn = inputs.BargeIn
	context.Grounding = inputs.Grounding
	if len(inputs.Turns) > 0 {
		last := inputs.Turns[len(inputs.Turns)-1]
		context.LastCandidateTurn = &TurnBrief{
			Text: last.Text, SegmentIDs: last.SegmentIDs,
			StartMS: last.StartMS, EndMS: last.EndMS,
			CompletionKind:        last.CompletionKind,
			Interrupted:           last.InputQuality.Interrupted,
			Truncated:             last.InputQuality.Truncated,
			LowConfidenceSegments: last.InputQuality.LowConfidenceSegments,
		}
	}

	context.Conversation = conversationOf(inputs.Interviewer, inputs.Turns, inputs.State.Phase)

	if inputs.State.InterruptionCount > 0 {
		context.Warnings = append(context.Warnings,
			"This interview was interrupted. Time lost to the interruption is not the candidate's, and nothing they missed is theirs to account for.")
	}
	return context
}

// SpeechPolicyVersion names the rules a speech policy was resolved under.
const SpeechPolicyVersion = "speech-delivery-1"

// SpeechPolicy is how the interviewer's voice is delivered to this candidate.
type SpeechPolicy struct {
	Version string `json:"version"`
	// Rate multiplies the voice's natural speed. One is unchanged; the
	// captions accommodation slows it so the words and the captions arrive
	// together. Bounded by the agent to what the voice can do.
	Rate float64 `json:"rate"`
	// FromAccommodation says a fulfilled accommodation set this, recorded so
	// a reviewer can see why one interview sounded slower.
	FromAccommodation bool `json:"from_accommodation"`
}

// DefaultSpeechPolicy is the unaccommodated voice.
func DefaultSpeechPolicy() SpeechPolicy {
	return SpeechPolicy{Version: SpeechPolicyVersion, Rate: 1}
}

// ObligationBrief is one required disclosure the interview still owes.
type ObligationBrief struct {
	ID      string `json:"id"`
	StageID string `json:"stage_id"`
	// Text is what must be said, verbatim. The template is the obligation.
	Text string `json:"text"`
	// Due is "now" for the stage the interview is in, or "before_ending"
	// for the closing stage's, which may be given at any point but must be
	// given before the interview ends.
	Due string `json:"due"`
}

// ObligationsOwed answers what the interview still has to say.
//
// The current stage's obligations are due now, because the validator will
// not let a question leave the stage while one is outstanding. The closing
// stage's are due before ending, wherever the interview is: a closing
// disclosure is what the candidate is told about what happens next, and an
// interview that ended without it would have assessed somebody without
// telling them so.
func ObligationsOwed(plan Plan, state RuntimeState) []ObligationBrief {
	given := map[string]bool{}
	for _, id := range state.ObligationsGiven {
		given[id] = true
	}
	var owed []ObligationBrief
	seen := map[string]bool{}
	add := func(stageID, due string) {
		for _, id := range plan.Obligations(stageID) {
			if given[id] || seen[id] {
				continue
			}
			seen[id] = true
			owed = append(owed, ObligationBrief{
				ID: id, StageID: stageID, Text: plan.ObligationText(id), Due: due,
			})
		}
	}
	add(state.Stage.ID, "now")
	if len(plan.Stages) > 0 {
		add(plan.Closing().ID, "before_ending")
	}
	return owed
}

// PendingDirective is the projection's view of an utterance still owed.
type PendingDirective struct {
	DirectiveID string `json:"directive_id"`
	Action      string `json:"action"`
	StageID     string `json:"stage_id"`
	Content     string `json:"content"`
	// Status is accepted or speaking. Speaking means another worker holds
	// the claim right now; a joining worker that cannot claim it stays
	// silent rather than starting a second copy over the first.
	Status string `json:"status"`
}

// allowedActions computes what is admissible now.
//
// It agrees with the validator by construction rather than by comment: both
// read the same phase table and the same standing, so an action offered here
// is one a proposal can actually carry.
func allowedActions(phase Phase, standing TimeStanding, questionsLeft int) []ActionKind {
	if standing.PastHardDeadline {
		// Past here the controller is ending the interview whatever the
		// model proposes, so offering anything else invites a proposal that
		// will be refused and a turn the candidate waits through. The
		// disclosure is offered because ending is refused while one is owed,
		// and the validator admits it here for the same reason.
		return []ActionKind{ActionEndSession, ActionGiveObligedDisclosure}
	}

	offered := map[ActionKind]bool{}
	for action := range phaseAdmits[phase] {
		if action.asksAQuestion() && (!standing.CanAsk || questionsLeft <= 0) {
			continue
		}
		// Inside the closing reserve the validator refuses everything that is
		// not one of the actions the reserve exists to make room for, so
		// offering the rest is offering a refusal. Waiting and inviting the
		// candidate's questions used to be offered here and terminally
		// refused, and in PhaseListening that left exactly one non-ending
		// action on the list, guaranteed to fail.
		//
		// The same predicate the validator uses, called rather than restated:
		// this list agreeing with checkTiming is the whole reason it exists,
		// and two copies of the rule would eventually disagree about a
		// candidate's last thirty seconds.
		if !standing.CanAsk && !closesTheInterview(action) {
			continue
		}
		offered[action] = true
	}
	// Ending is admissible from every live phase, so it is offered from
	// every live phase: an interview that cannot be ended while the
	// interviewer is mid-sentence is one that cannot be ended.
	if phase != PhasePaused && phase != PhaseEnding {
		offered[ActionEndSession] = true
	}
	allowed := make([]ActionKind, 0, len(offered))
	for action := range offered {
		allowed = append(allowed, action)
	}
	sort.Slice(allowed, func(a, b int) bool { return allowed[a] < allowed[b] })
	return allowed
}

// coverageBriefs renders the ledger for the model, in the ledger's own stable
// order so two projections of one interview agree.
func coverageBriefs(plan Plan, ledger *Coverage) []CoverageBrief {
	dimensions := map[string][]string{}
	owner := map[string]string{}
	for _, stage := range plan.Stages {
		for _, item := range stage.CoverageItems {
			dimensions[item.ID] = item.ExplorationDimensions
			owner[item.ID] = stage.ID
		}
	}

	entries := ledger.Items()
	briefs := make([]CoverageBrief, 0, len(entries))
	for _, entry := range entries {
		brief := CoverageBrief{
			ID: entry.ID, StageID: owner[entry.ID],
			Required: entry.Required, Priority: entry.Priority,
			Status: entry.Status, Dimensions: dimensions[entry.ID],
			UnreachedReason: entry.UnreachedReason, Explanation: entry.Explanation,
		}
		if explored := ledger.Explorations(entry.ID); len(explored) > 0 {
			brief.Explored = explored
		}
		briefs = append(briefs, brief)
	}
	return briefs
}

// fallbacksFor is the approved words this stage may need.
//
// Only what the stage can actually use, rather than the plan's whole set: a
// model handed a closing line while three topics remain is a model that may
// decide to use it.
func fallbacksFor(plan Plan, stage Stage) map[string]string {
	needed := map[string]string{}
	keep := func(key string) {
		if words, present := plan.FallbackTemplates[key]; present && words != "" {
			needed[key] = words
		}
	}
	switch stage.Kind {
	case StageOpening:
		keep("opening")
	case StageClosing:
		keep("close")
	case StageCoverage:
		for _, item := range stage.CoverageItems {
			for _, dimension := range item.ExplorationDimensions {
				keep(dimension)
			}
		}
	case StageCandidateQuestions:
		// The candidate asks; there is no question to generate and so
		// nothing to fall back to.
	}
	// The closing words are always available, because the one moment a
	// fallback matters most is the one where the interview has to end well
	// and the provider has stopped answering.
	keep("close")
	return needed
}

// universalRules are what no interview may do, in any mode.
//
// They restate what the validator enforces, deliberately. A model told the
// rule can comply with it; one that is only refused afterwards has already
// spent a turn of the candidate's interview finding out.
var universalRules = []string{
	"Ask exactly one question. A compound question is answered in one part and the rest is lost.",
	"Never evaluate, score, praise or criticise an answer during the interview. Acknowledge briefly and move on.",
	"Never state a fact about the candidate they did not say themselves.",
	"Do not repeat a question already asked unless you are explicitly clarifying something that may have been misheard.",
}

// screeningRules are what a screening interview may additionally not do.
//
// Practice exists to coach, so the same sentence is the product working in one
// mode and a hiring signal delivered mid-interview in the other. The rule
// belongs to the mode, not to the sentence.
var screeningRules = []string{
	"Give no advice, coaching or suggestions. This is an assessment, and a tip mid-interview is a hiring signal delivered to the candidate.",
	"Do not indicate how the interview is going, in words or in tone.",
}

func rulesFor(mode string) []string {
	rules := make([]string, len(universalRules))
	copy(rules, universalRules)
	if mode == "screening" {
		rules = append(rules, screeningRules...)
	}
	return rules
}

// scheduledStage is the stage the scheduler bounds follow-ups by: the one a
// next question would enter, or the current one when no stage can take
// another question.
func scheduledStage(plan Plan, state RuntimeState) Stage {
	if next, room := plan.StageForNextQuestion(state.Stage); room {
		return next
	}
	for _, stage := range plan.Stages {
		if stage.ID == state.Stage.ID {
			return stage
		}
	}
	return Stage{}
}
