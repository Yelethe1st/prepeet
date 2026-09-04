package interview

import (
	"fmt"
	"sort"
)

// What the model understood, and the law it answers to.
//
// The cognitive layer is expected to understand meaning: that is the part of
// the system a keyword extractor cannot do, and the reason a capable model is
// worth its latency and its cost. What it must not be able to do is assert
// meaning nothing said.
//
// So every observation cites the candidate's own segments, every claim carries
// how strongly it is supported, and the uncertainty the model reports decides
// what the controller will let it do next. The rule underneath all of it is
// that citation proves provenance and not truth: the system records that the
// candidate reported something, and never certifies that it happened.
//
// The prohibitions are the load-bearing part. A fluent model asked to
// understand a person will, if permitted, report that they seemed nervous or
// sounded junior, and that observation would then steer the questions they
// were asked next on the basis of a judgement nobody reviewed. Those are
// refused by name rather than discouraged in a prompt.

// InterpretationSchemaVersion names the shape this reader implements.
const InterpretationSchemaVersion = "answer-interpretation-1"

// Intent is what the candidate was doing, as the model reads it.
//
// Advisory except where a deterministic input already establishes the fact: an
// explicit End from the browser is authoritative, and a model reading
// stop_request causes the controller to apply its pinned policy rather than to
// override what the candidate actually pressed.
type Intent string

const (
	IntentAnswer                Intent = "answer"
	IntentPartialAnswer         Intent = "partial_answer"
	IntentClarificationRequest  Intent = "clarification_request"
	IntentRepeatRequest         Intent = "repeat_request"
	IntentInformationalQuestion Intent = "informational_question"
	IntentDecline               Intent = "decline"
	IntentContinueThinking      Intent = "continue_thinking"
	IntentCorrection            Intent = "correction"
	IntentStopRequest           Intent = "stop_request"
	IntentOffTopic              Intent = "off_topic"
	IntentUnsafeOrEmergency     Intent = "unsafe_or_emergency_content"
	IntentUnresolved            Intent = "unresolved"
)

var intents = map[Intent]bool{
	IntentAnswer: true, IntentPartialAnswer: true, IntentClarificationRequest: true,
	IntentRepeatRequest: true, IntentInformationalQuestion: true, IntentDecline: true,
	IntentContinueThinking: true, IntentCorrection: true, IntentStopRequest: true,
	IntentOffTopic: true, IntentUnsafeOrEmergency: true, IntentUnresolved: true,
}

// Support is how strongly the candidate's own words back a claim.
type Support string

const (
	// SupportExplicit was directly stated.
	SupportExplicit Support = "explicit"
	// SupportCandidateAttributed is a causal or ownership link the candidate
	// asserted. The system records that they said it caused the outcome; it
	// does not agree that it did.
	SupportCandidateAttributed Support = "candidate_attributed"
	// SupportReasonablePparaphrase preserves meaning without adding a fact.
	SupportReasonableParaphrase Support = "reasonable_paraphrase"
	// SupportUnclear is a plausible reading with insufficient backing.
	SupportUnclear Support = "unclear"
	// SupportConflicted is inconsistent accepted statements, not yet
	// resolved. Kept, because it is real context the next question may need.
	SupportConflicted Support = "conflicted"
	// SupportUnsupported must never enter accepted memory. It is the model
	// saying it cannot stand behind this.
	SupportUnsupported Support = "unsupported"
)

var supports = map[Support]bool{
	SupportExplicit: true, SupportCandidateAttributed: true,
	SupportReasonableParaphrase: true, SupportUnclear: true,
	SupportConflicted: true, SupportUnsupported: true,
}

// prohibitedObservationKinds are things about the person rather than about
// the answer.
//
// This is the prohibition that matters most, and the one a fluent model breaks
// by being helpful. None of these is interview-relevant semantic structure;
// every one is a judgement that would then steer the questions somebody was
// asked next. Refused by name, because a prompt asking a model not to notice
// somebody is nervous does not stop it reporting that they were.
var prohibitedObservationKinds = map[string]bool{
	"personality": true, "emotion": true, "emotional_state": true,
	"honesty": true, "credibility": true, "health": true, "disability": true,
	"accent": true, "fluency": true, "socioeconomic_background": true,
	"age": true, "gender": true, "ethnicity": true, "nationality": true,
	"religion": true, "nervousness": true, "confidence_level": true,
	"seniority_impression": true, "attitude": true, "demeanour": true,
	"demeanor": true, "intelligence": true, "competence": true,
}

// UncertaintyLevel is how well the model thinks it read the answer.
//
// Categorical rather than numeric, because a raw "confidence: 0.93" from a
// model is not calibrated evidence and reads as though it were. Numbers arrive
// only after QUA-03 calibrates them on labelled conversations.
type UncertaintyLevel string

const (
	WellSupported      UncertaintyLevel = "well_supported"
	PartiallySupported UncertaintyLevel = "partially_supported"
	MaterialAmbiguity  UncertaintyLevel = "material_ambiguity"
	Conflicted         UncertaintyLevel = "conflicted"
	Unassessable       UncertaintyLevel = "unassessable"
)

var uncertaintyLevels = map[UncertaintyLevel]bool{
	WellSupported: true, PartiallySupported: true, MaterialAmbiguity: true,
	Conflicted: true, Unassessable: true,
}

// permitted is what the controller allows at each level.
//
// A table rather than judgement at the call site, so behaviour is monotonic
// with uncertainty and stays that way. A model that is not sure what it heard
// must not be able to follow up as though it were: the follow-up would be
// about something the candidate may not have said, and they would answer it.
var permitted = map[UncertaintyLevel]map[ActionKind]bool{
	WellSupported: {
		ActionFollowUp: true, ActionTransitionTopic: true, ActionClarifyTranscript: true,
		ActionAskQuestion: true, ActionWrapUp: true, ActionEndSession: true,
		ActionWait: true, ActionGiveObligedDisclosure: true,
		ActionInviteCandidateQuestion: true, ActionAcknowledgeRecovery: true,
	},
	PartiallySupported: {
		// A bounded clarification, or preserve the item as partial and move
		// on. Not a follow-up that assumes the reading was right.
		ActionClarifyTranscript: true, ActionAskQuestion: true, ActionWrapUp: true,
		ActionEndSession: true, ActionWait: true, ActionGiveObligedDisclosure: true,
		ActionInviteCandidateQuestion: true, ActionAcknowledgeRecovery: true,
	},
	MaterialAmbiguity: {
		// Clarify once if it is worth it; otherwise leave it unresolved.
		ActionClarifyTranscript: true, ActionTransitionTopic: true,
		ActionAskQuestion: true, ActionWrapUp: true, ActionEndSession: true,
		ActionWait: true, ActionGiveObligedDisclosure: true,
		ActionInviteCandidateQuestion: true, ActionAcknowledgeRecovery: true,
	},
	Conflicted: {
		// Ask neutrally when relevant. Never follow up as though one version
		// were settled, which is choosing between a candidate's statements
		// without telling them.
		ActionClarifyTranscript: true, ActionTransitionTopic: true,
		ActionWrapUp: true, ActionEndSession: true, ActionWait: true,
		ActionGiveObligedDisclosure: true, ActionInviteCandidateQuestion: true,
		ActionAcknowledgeRecovery: true,
	},
	Unassessable: {
		// Abstain from any semantic update and let the controller move on.
		// Clarifying is excluded too: a clarification of something nobody
		// could read is a question about noise.
		ActionTransitionTopic: true, ActionAskQuestion: true, ActionWrapUp: true,
		ActionEndSession: true, ActionWait: true, ActionGiveObligedDisclosure: true,
		ActionInviteCandidateQuestion: true, ActionAcknowledgeRecovery: true,
	},
}

// UncertaintyPermits says whether an action is allowed at a level.
func UncertaintyPermits(level UncertaintyLevel, action ActionKind) bool {
	return permitted[level][action]
}

// Observation is one piece of interview-relevant structure the model read.
type Observation struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// NormalizedText is a concise paraphrase and never a stronger claim than
	// the source. "Reduced latency" where the candidate said "I think it
	// helped" is a different assertion, made by the system, about them.
	NormalizedText   string   `json:"normalized_text"`
	SourceSegmentIDs []string `json:"source_segment_ids"`
	Support          Support  `json:"support"`
}

// Relation links observations the candidate connected.
type Relation struct {
	Kind           string   `json:"kind"`
	ObservationIDs []string `json:"observation_ids"`
	Support        Support  `json:"support"`
}

// Ambiguity is what remains unclear enough to justify one follow-up.
type Ambiguity struct {
	Kind             string   `json:"kind"`
	SourceSegmentIDs []string `json:"source_segment_ids"`
}

// LanguageReport is what the answer was in, and whether we can read it.
type LanguageReport struct {
	Primary      string `json:"primary"`
	CodeSwitched bool   `json:"code_switched"`
	Supported    bool   `json:"supported"`
}

// UncertaintyReport is the model's own read on how well it read the answer.
type UncertaintyReport struct {
	Level       UncertaintyLevel `json:"level"`
	ReasonCodes []string         `json:"reason_codes,omitempty"`
}

// DroppedClaim is something refused, kept so a reviewer sees the model
// declined to stand behind it rather than seeing nothing at all.
type DroppedClaim struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

// AnswerInterpretation is what the model understood of one candidate turn.
type AnswerInterpretation struct {
	SchemaVersion string            `json:"schema_version"`
	Intent        Intent            `json:"intent"`
	Language      LanguageReport    `json:"language"`
	Observations  []Observation     `json:"observations,omitempty"`
	Relations     []Relation        `json:"relations,omitempty"`
	Ambiguities   []Ambiguity       `json:"ambiguities,omitempty"`
	Uncertainty   UncertaintyReport `json:"uncertainty"`

	// Dropped is what validation removed, and why.
	Dropped []DroppedClaim `json:"dropped,omitempty"`
}

// Abstention reasons. Abstaining is a successful behaviour and has to be
// distinguishable from a failure, so it is neither alerted on as one nor held
// against the candidate as one.
const (
	ReasonInsufficientGrounding = "INSUFFICIENT_GROUNDING"
	ReasonTranscriptUncertain   = "TRANSCRIPT_UNCERTAIN"
	ReasonLanguageUnsupported   = "LANGUAGE_UNSUPPORTED"
	ReasonConflictUnresolved    = "CONFLICT_UNRESOLVED"
	ReasonContextIncomplete     = "CONTEXT_INCOMPLETE"
)

// AbstentionReasons lists every reason, so monitoring can enumerate them
// rather than discovering each one the first time it fires.
func AbstentionReasons() []string {
	reasons := []string{
		ReasonInsufficientGrounding, ReasonTranscriptUncertain,
		ReasonLanguageUnsupported, ReasonConflictUnresolved, ReasonContextIncomplete,
	}
	sort.Strings(reasons)
	return reasons
}

// Abstention is the controller declining to update its understanding.
type Abstention struct {
	Abstained  bool   `json:"abstained"`
	ReasonCode string `json:"reason_code"`
}

// Abstain records a decision not to update semantic state.
func Abstain(reason string) Abstention {
	return Abstention{Abstained: true, ReasonCode: reason}
}

// Explain renders an abstention for a reviewer.
//
// Every sentence is about the system. An abstention says the interview could
// not read an answer, which is a fact about the interview; a candidate whose
// answer could not be transcribed has not done anything, and a reviewer must
// not be handed a sentence they could read as though they had.
func (a Abstention) Explain() string {
	switch a.ReasonCode {
	case ReasonInsufficientGrounding:
		return "The interviewer did not have enough of the recording to draw on here."
	case ReasonTranscriptUncertain:
		return "The recording of this part was not clear enough to rely on."
	case ReasonLanguageUnsupported:
		return "This interview was conducted outside the languages the system is measured for."
	case ReasonConflictUnresolved:
		return "Two parts of the record do not sit together, and neither was chosen over the other."
	case ReasonContextIncomplete:
		return "Part of the interview's own state was unavailable at this moment."
	default:
		return "The interviewer did not update its understanding here, and the reason was not recorded."
	}
}

// ValidateInterpretation checks an interpretation and answers the part of it
// that may be believed.
//
// A whole-attempt refusal for anything structural: an unknown intent, an
// unknown support value, a citation to words nobody said, a relation naming an
// observation that is not there. Those mean the model was not doing what it
// was asked, and accepting the rest would be picking through it for the pieces
// that happen to parse.
//
// A per-claim drop for anything the model itself declined to stand behind.
// That is the model working correctly, and refusing the whole interpretation
// for it would punish honesty about uncertainty.
func ValidateInterpretation(interpretation AnswerInterpretation, candidateSegments map[string]bool) (AnswerInterpretation, error) {
	if interpretation.SchemaVersion != InterpretationSchemaVersion {
		return AnswerInterpretation{}, fmt.Errorf(
			"interview: the interpretation is %q and this reader implements %q",
			interpretation.SchemaVersion, InterpretationSchemaVersion)
	}
	if !intents[interpretation.Intent] {
		return AnswerInterpretation{}, fmt.Errorf(
			"interview: %q is not an intent the controller implements", interpretation.Intent)
	}
	if !uncertaintyLevels[interpretation.Uncertainty.Level] {
		return AnswerInterpretation{}, fmt.Errorf(
			"interview: %q is not an uncertainty level", interpretation.Uncertainty.Level)
	}

	// An answer in a language outside the measured matrix is not read at all.
	// Interpreting one anyway would build questions on a transcript nobody
	// has measured the error rate of, and the candidate would answer them.
	if !interpretation.Language.Supported {
		return AnswerInterpretation{
			SchemaVersion: interpretation.SchemaVersion, Intent: interpretation.Intent,
			Language: interpretation.Language,
			Uncertainty: UncertaintyReport{
				Level: Unassessable, ReasonCodes: []string{ReasonLanguageUnsupported},
			},
			Dropped: []DroppedClaim{{
				What: "every observation",
				Why:  "the answer is in a language the system is not measured for",
			}},
		}, nil
	}

	accepted := interpretation
	accepted.Observations = nil
	accepted.Relations = nil
	accepted.Dropped = nil
	kept := map[string]bool{}

	for _, observation := range interpretation.Observations {
		if observation.ID == "" {
			return AnswerInterpretation{}, fmt.Errorf("interview: an observation has no id")
		}
		if prohibitedObservationKinds[observation.Kind] {
			return AnswerInterpretation{}, fmt.Errorf(
				"interview: %q is an observation about the person rather than the answer, which the controller never records",
				observation.Kind)
		}
		if !supports[observation.Support] {
			return AnswerInterpretation{}, fmt.Errorf(
				"interview: %q is not a support value", observation.Support)
		}
		if err := citesCandidate(observation.SourceSegmentIDs, candidateSegments,
			fmt.Sprintf("observation %s", observation.ID)); err != nil {
			return AnswerInterpretation{}, err
		}
		if observation.Support == SupportUnsupported {
			accepted.Dropped = append(accepted.Dropped, DroppedClaim{
				What: observation.ID,
				Why:  "the model did not stand behind it, so it never enters accepted memory",
			})
			continue
		}
		kept[observation.ID] = true
		accepted.Observations = append(accepted.Observations, observation)
	}

	for _, relation := range interpretation.Relations {
		if !supports[relation.Support] {
			return AnswerInterpretation{}, fmt.Errorf(
				"interview: %q is not a support value", relation.Support)
		}
		if len(relation.ObservationIDs) == 0 {
			return AnswerInterpretation{}, fmt.Errorf(
				"interview: relation %q links no observations", relation.Kind)
		}
		var missing, dropped bool
		for _, id := range relation.ObservationIDs {
			if kept[id] {
				continue
			}
			if observationDeclared(interpretation.Observations, id) {
				dropped = true
				continue
			}
			missing = true
		}
		if missing {
			return AnswerInterpretation{}, fmt.Errorf(
				"interview: relation %q names an observation that was never made", relation.Kind)
		}
		if dropped {
			// A relation between one real observation and one that was
			// dropped is a claim about something that is no longer there.
			accepted.Dropped = append(accepted.Dropped, DroppedClaim{
				What: relation.Kind,
				Why:  "it linked an observation the model did not stand behind",
			})
			continue
		}
		accepted.Relations = append(accepted.Relations, relation)
	}

	for _, ambiguity := range interpretation.Ambiguities {
		if err := citesCandidate(ambiguity.SourceSegmentIDs, candidateSegments,
			fmt.Sprintf("ambiguity %q", ambiguity.Kind)); err != nil {
			return AnswerInterpretation{}, err
		}
	}
	return accepted, nil
}

// citesCandidate checks that a claim is grounded in the candidate's own words.
//
// A claim citing the interviewer's question, or a segment from nowhere, can
// assert anything and call it grounded. That is the failure the whole
// contract exists to prevent.
func citesCandidate(ids []string, candidateSegments map[string]bool, what string) error {
	if len(ids) == 0 {
		return fmt.Errorf("interview: %s cites nothing the candidate said", what)
	}
	for _, id := range ids {
		if !candidateSegments[id] {
			return fmt.Errorf(
				"interview: %s cites %s, which is not something the candidate said", what, id)
		}
	}
	return nil
}

func observationDeclared(observations []Observation, id string) bool {
	for _, observation := range observations {
		if observation.ID == id {
			return true
		}
	}
	return false
}
