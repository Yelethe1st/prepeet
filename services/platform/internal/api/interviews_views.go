package api

// What the interview operations answer with: the views the port returns and
// the errors it names. Split from interviews.go by concern (T-09); moved, not
// changed.
import (
	"encoding/json"
	"errors"
	"time"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// InsightFeedbackInput is one verdict on its way in.
type InsightFeedbackInput struct {
	Kind      string
	Key       string
	Dimension string
	Helpful   bool
}

// InsightVerdictView is one verdict on its way back out, so the screen can
// show which thumb is already pressed rather than asking again.
type InsightVerdictView struct {
	Kind      string
	Key       string
	Dimension string
	Helpful   bool
}

// BaselineView mirrors the contract at the port.
type BaselineView struct {
	BaselineVersion  string
	SessionsMeasured int
	MinimumSessions  int
	Ready            bool
	Ranges           map[string][2]float64
	Note             string
}

// ErrFeedbackMissingBody says the request carried no verdict to record.
var ErrFeedbackMissingBody = errors.New("api: insight feedback needs a verdict")

// ErrFeedbackUnknownInsight says the verdict names an insight this session's
// analysis never generated.
//
// Refused rather than stored. The rate per artifact version is what QUA-06
// reads, and a verdict about an insight nobody was shown is a wrong answer to
// the question that measurement exists to ask.
var ErrFeedbackUnknownInsight = errors.New("api: that insight is not part of this analysis")

// ErrFeedbackPracticeOnly says the evaluation store refused feedback on a
// screening evaluation, the second line behind the route's own mode check.
//
// A screening candidate rating their own assessment would be a channel for
// pressure, so it is refused rather than quietly ignored.
var ErrFeedbackPracticeOnly = errors.New("api: insight feedback is practice only")

// ErrDeliveryOmitted says the delivery analysis was deliberately not run.
//
// Terminal. An optional stage that a session could not afford is omitted and
// recorded, which is a fact to state rather than a failure to retry.
var ErrDeliveryOmitted = errors.New("api: the delivery analysis was not run for this session")

// ErrDeliveryFailed says the delivery analysis failed and will not be retried.
//
// Also terminal. Distinct from omitted because the two mean different things
// to a person: one is a decision and the other is something that went wrong.
var ErrDeliveryFailed = errors.New("api: the delivery analysis could not be produced")

// ErrDeliveryNotReady says the delivery analysis has not landed yet.
var ErrDeliveryNotReady = errors.New("api: the delivery analysis is not ready")

// DeliveryAnalysisView mirrors the contract at the port.
type DeliveryAnalysisView struct {
	SessionID          string
	Status             string
	Warnings           []string
	CalculationVersion string
	PolicyVersion      string
	Analysis           json.RawMessage
	CreatedAt          time.Time
	// Feedback is this candidate's own verdicts on these insights, and only
	// theirs. Empty when they have given none.
	Feedback []InsightVerdictView
}

// ReviewView mirrors the contract at the port.
type ReviewView struct {
	SessionID         string
	CoachingVersion   string
	CoachingAvailable bool
	Note              string
	Answers           []AnswerCoachingView
}

// AnswerCoachingView is one answer's coaching.
type AnswerCoachingView struct {
	Sequence  int
	Strengths []CoachingPointView
	Gaps      []CoachingPointView
	Rewrite   []RewritePartView
	// RewriteSource says who arranged the rewrite: floor or model.
	RewriteSource string
}

// CoachingPointView is one statement about one exact quote.
type CoachingPointView struct {
	Statement string
	Quote     string
}

// RewritePartView is a candidate quote or a bracketed question.
type RewritePartView struct {
	Kind string
	Text string
}

// The recording's states, as a candidate reads them.
const (
	// RecordingAvailable means every track landed and is playable.
	RecordingAvailable = "available"
	// RecordingNotRecorded means the session chose transcript only, so no
	// durable audio was ever captured. The strongest honouring of that
	// choice and the one the consent text promised.
	RecordingNotRecorded = "not_recorded"
	// RecordingMissing means a track was expected and is not there. A fact
	// about the capture, never about the candidate.
	RecordingMissing = "missing"
	// RecordingPending means the session has not finished reconciling.
	RecordingPending = "pending"
)

// The words each state is served with. Server-supplied so no surface can
// soften "this was never recorded" into "this is unavailable", which are
// different promises to somebody who chose one of them.
const (
	NoteRecordingAvailable = "This is your own recording of this session. " +
		"The two voices are stored separately and mixed as you play them."
	NoteRecordingNotRecorded = "You chose transcript only for this session, so no audio was " +
		"ever recorded. There is nothing stored to play, and nothing to delete. " +
		"Delivery measurements that need audio are absent for the same reason."
	NoteRecordingMissing = "Part of this session's audio did not reach storage, so replay is " +
		"not available. Your transcript, results and coaching are complete and unaffected."
	NoteRecordingPending = "This session is still being finalised. Replay appears here once " +
		"the recording is checked."
)

// RecordingView is the session's own audio, as links that expire.
type RecordingView struct {
	SessionID string
	Status    string
	Tracks    []RecordingTrackView
}

// RecordingTrackView is one track's time-bound link.
type RecordingTrackView struct {
	Track     string
	URL       string
	ExpiresAt time.Time
	MediaType string
	SizeBytes int64
}

// recordingTrackBody is the contract's own shape for one track. An alias
// to the generated anonymous struct, so this stays an assignment.
type recordingTrackBody = struct {
	ExpiresAt time.Time                           `json:"expires_at"`
	MediaType string                              `json:"media_type"`
	SizeBytes *int                                `json:"size_bytes,omitempty"`
	Track     prepeetapi.RecordingViewTracksTrack `json:"track"`

	// URL A short-lived presigned GET of the artifact itself. It
	// expires; a surface that keeps one is holding a link that
	// will stop working rather than a permission that will not.
	URL string `json:"url"`
}

// RecordingNote is what a candidate is told about a recording's state.
func RecordingNote(status string) string {
	switch status {
	case RecordingAvailable:
		return NoteRecordingAvailable
	case RecordingNotRecorded:
		return NoteRecordingNotRecorded
	case RecordingMissing:
		return NoteRecordingMissing
	default:
		return NoteRecordingPending
	}
}

// ErrResultNotReady says evaluation has not landed yet: the session is
// real and the caller's own, so this is a state, never a 404.
var ErrResultNotReady = errors.New("api: the evaluation result is not ready")

// EvaluationResultView mirrors the contract at the port.
type EvaluationResultView struct {
	SessionID          string
	Rubric             RubricPinView
	AggregationVersion string
	ExtractionVersion  string
	ModelVersion       string
	PolicyVersion      string
	Competencies       []CompetencyResultView
	Evidence           []EvidenceSpanView
	Contradictions     []ContradictionView
	Delivery           DeliveryView
	Omissions          []OmissionView
	CoverageReached    []string
	CoverageNotReached []string
	// CoverageItems is what happened to each competency and why, where the
	// session kept a ledger. Empty for sessions that predate one, and the
	// surface then says the reason is unavailable rather than inventing it.
	CoverageItems       []ReviewCoverageItemView
	CoveredCompetencies int
	TotalCompetencies   int
	ResultDigest        string
	Warnings            []string
	CreatedAt           time.Time
}

// RubricPinView is the rubric the session composed with, echoed so a
// result is always read against exactly what judged it.
type RubricPinView struct {
	Reference string
	Version   string
	Digest    string
}

// FramingUnverified ships beside every unverified count. Server-supplied
// so no consumer can drop or reword it: unverified does not mean untrue.
const FramingUnverified = "Unverified means nobody checked this claim during the session. " +
	"It does not mean the claim is untrue."

// FramingContradictions ships beside every contradiction pair.
const FramingContradictions = "These statements appear to conflict. " +
	"Treat this as something to ask about, not as a conclusion about the person."

// FramingConfidence ships beside every confidence label (ADR-0015).
const FramingConfidence = "Confidence describes how much verifiable evidence this session produced " +
	"for each competency. It is not a prediction of performance in any role."

// DeliveryView is the delivery analysis's assessability, from its own
// workflow. Status pending while it has not landed.
type DeliveryView struct {
	Status   string
	Warnings []string
	Note     string
}

// OmissionView is one optional part of the evaluation that is not here.
type OmissionView struct {
	Stage     string
	Reason    string
	Retryable bool
}

// omissionNote is what a candidate is told about a missing optional part.
//
// The two cases need different words because they call for different
// things: a retryable failure is worth waiting for, and an exhausted
// budget is not - telling someone to wait for something that will never
// arrive is worse than telling them it is not coming.
func omissionNote(omission OmissionView) string {
	part := "This part of the evaluation"
	switch omission.Stage {
	case "articulation":
		part = "Delivery measurement"
	case "coaching":
		part = "Coaching"
	}
	if omission.Retryable {
		return part + " is not here yet: it did not finish, and it is being retried. " +
			"Your results above are complete and unaffected."
	}
	return part + " is not part of this session's evaluation. " +
		"Your results above are complete and unaffected."
}

// FramingDeliveryNotAssessable ships with every not-assessable delivery:
// a statement about the recording or transcript, never about the person.
const FramingDeliveryNotAssessable = "Delivery was not assessable for this session. That is a statement " +
	"about the recording or the transcript, not about you: it is not a low result, and it has not " +
	"affected any score."

// EvidenceSpanView is one stored span: the exact sentence behind a score.
type EvidenceSpanView struct {
	ID              string
	CompetencyID    string
	Kind            string
	Quote           string
	SegmentSequence int
	StartMs         int
	EndMs           int
}

// ContradictionView pairs two statements that appear to conflict, both
// sides quoted with timestamps. A clarification prompt, never a judgment.
type ContradictionView struct {
	Topic []string
	SideA ContradictionSideView
	SideB ContradictionSideView
}

// ContradictionSideView is one quoted side on the room clock.
type ContradictionSideView struct {
	SegmentSequence int
	Quote           string
	StartMs         int
	EndMs           int
}

// CompetencyResultView is one competency's outcome. Band is empty
// whenever Status is unassessed: unknown is a state, never a low score.
type CompetencyResultView struct {
	CompetencyID  string
	Status        string
	Confidence    string
	Band          string
	EvidenceCount int
	Supporting    int
	Contradictory int
	Unverified    int
	Gaps          int
	EvidenceIDs   []string
	ReasonCodes   []string
	// BandSource says what placed the band: the arithmetic floor, or an
	// assessor reasoning against the rubric's anchors. A floor result is
	// never presented as equivalent to an assessed one (ADR-0022).
	BandSource string
	// BandBasis, Criteria and UnresolvedQuestions are the assessor's
	// reasoning, empty where the floor placed the band. For a practice
	// candidate the criteria and the questions are the useful half: they
	// say which answer would have reached the next anchor.
	Criteria            []CriterionFindingView
	BandBasis           string
	UnresolvedQuestions []string
}

// CriterionFindingView is what the evidence did against one criterion.
type CriterionFindingView struct {
	CriterionID           string
	Status                string
	Band                  string
	SupportingEvidenceIDs []string
	LimitingEvidenceIDs   []string
	Basis                 string
	HigherAnchorGap       string
}

// CompletionReceiptView mirrors the contract at the port.
type CompletionReceiptView struct {
	SessionID        string
	State            string
	SealedEpoch      int
	SealedSequence   int
	Gaps             [][2]int
	TranscriptDigest string
	BundleDigest     string
	MediaStatus      string
	Warnings         []string
	SealedAt         time.Time
}

// TranscriptView mirrors the contract at the port.
type TranscriptView struct {
	Segments          []TranscriptSegmentView
	OrphanCorrections []int
}

// TranscriptSegmentView is one segment with its provenance links.
type TranscriptSegmentView struct {
	Epoch               int
	Sequence            int
	Type                string
	Speaker             string
	Text                string
	StartMs             int
	EndMs               int
	Confidence          float64
	Words               []TranscriptWordView
	Superseded          bool
	CorrectedBySequence int
	Supersedes          int
	// RedoSessionID is the retake session for this answer, empty if none.
	RedoSessionID string
}

// TranscriptWordView is one word on the room clock.
type TranscriptWordView struct {
	Word       string
	StartMs    int
	EndMs      int
	Confidence float64
}

// ControlEventIn is one envelope from the browser.
type ControlEventIn struct {
	EventID    string
	Sequence   int
	Type       string
	Payload    json.RawMessage
	OccurredAt time.Time
}

// ControlEventOut is one stored event, replayed.
type ControlEventOut struct {
	EventID    string
	Epoch      int
	Sequence   int
	Type       string
	Payload    json.RawMessage
	OccurredAt time.Time
}

// ControlAck mirrors the contract's acknowledgment at the port.
type ControlAck struct {
	Epoch    int
	Accepted int
	Missing  [][2]int
	Outcomes []ControlOutcome
}

// ControlOutcome is one event's verdict.
type ControlOutcome struct {
	EventID string
	Status  string
	Reason  string
}

// StartRefusedError is one of start's distinct refusals, carried with the
// stable code the response repeats.
type StartRefusedError struct {
	Code    string
	Message string
}

func (e *StartRefusedError) Error() string { return "api: start refused: " + e.Code }

// StartedInterview is the start command's answer at the port.
type StartedInterview struct {
	Session  InterviewSession
	Realtime RoomGrantView
	Timing   TimingPolicyView
}

// ResumedInterview is the resume command's answer at the port: the session
// on its new epoch, a fresh grant, the stamped timing, and the recovery
// cursor naming what the superseded epoch durably holds.
type ResumedInterview struct {
	Session  InterviewSession
	Realtime RoomGrantView
	Timing   TimingPolicyView
	Recovery RecoveryView
}

// RecoveryView is the cursor a reconnecting client reconciles against.
type RecoveryView struct {
	PreviousEpoch    int
	AcceptedSequence int
	Missing          [][2]int
}

// TimingPolicyView is the versioned timing rules stamped at start. The
// client renders grace countdowns from these; it compiles in none.
type TimingPolicyView struct {
	PolicyVersion         int
	ReconnectGraceSeconds int
	MaxOverrunSeconds     int
}

// RoomGrantView mirrors the contract's RoomGrant.
type RoomGrantView struct {
	URL       string
	Room      string
	Token     string
	ExpiresAt time.Time
}

// ErrSessionMissing covers absence and somebody else's session alike.
var ErrSessionMissing = errors.New("api: no such session")

// ProposalIn is one typed proposal as it arrives from the agent.
//
// Every field the model chose, plus the three that bind it to the state it
// reasoned from. Without those three a proposal computed before the candidate
// finished answering cannot be told from one computed after.
type ProposalIn struct {
	SchemaVersion       string
	ProposalID          string
	ConnectionEpoch     int
	BasedOnCursor       int
	ExpectedStateDigest string
	// AnswersTurnDigest declares the answer a question generated during the
	// pause responds to (ICT-19). Empty for every other proposal.
	AnswersTurnDigest string

	Action           string
	StageID          string
	TopicID          string
	Content          string
	ReasonCode       string
	SourceSegmentIDs []string
	CoverageTargets  []CoverageTargetIn
	CoverageUpdates  []CoverageUpdateIn
	// Interpretation is the model's reading of the answer, as the raw
	// document it sent. Decoded in cmd, because the shape belongs to the
	// interview context and this port must not know it.
	Interpretation  map[string]any
	RequestedWaitMS int
	// ObligationID names the required disclosure a give_obliged_disclosure
	// proposal delivers.
	ObligationID string

	Route         string
	Model         string
	ModelRevision string
	PromptVersion string
	PolicyVersion string
	// ClaimForSpeech asks for an accepted directive to be claimed in the
	// same transaction (ICT-17), so the agent need not report "started".
	ClaimForSpeech bool
}

// CoverageTargetIn is what a proposal intends to give the candidate a chance
// to speak to. An intention, never a claim that anything was covered.
type CoverageTargetIn struct {
	ItemID     string
	Dimensions []string
}

// CoverageUpdateIn is what the model observed in the candidate's answer.
//
// Kept apart from a target for the reason the ledger keeps offering and
// reaching apart: one is what the interview did and the other is what the
// candidate said, and collapsing them lets a question record itself as an
// answer.
type CoverageUpdateIn struct {
	ItemID             string
	Dimension          string
	Status             string
	EvidenceSegmentIDs []string
}

// ProposalOutcomeView is what validation decided, and the directive when it
// accepted. Empty of content on any refusal, so a caller cannot mistake
// refused words for approved ones.
type ProposalOutcomeView struct {
	Result     string
	ReasonCode string
	Detail     string
	Directive  *AcceptedDirectiveView
	// Claimed is set only when the proposal asked to claim: true when this
	// caller is the one to speak the directive (ICT-17).
	Claimed *bool
	// AdmittedBy names the rule that admitted an accepted proposal (ICT-19).
	AdmittedBy string
	// Admissible is what the moment would have accepted, on a phase or
	// reading refusal: the agent's second decision is chosen from it.
	Admissible []string
}

// AcceptedDirectiveView is exactly what the interviewer may say.
type AcceptedDirectiveView struct {
	DirectiveID string
	Action      string
	StageID     string
	TopicID     string
	Content     string
	Status      string
}

// DirectiveStateView is a directive after a speech report.
//
// Claimed says whether this caller took responsibility for speaking, which is
// how a redelivered directive is spoken once: the worker that did not claim
// is told so rather than starting a second copy over the first.
type DirectiveStateView struct {
	DirectiveID string
	Status      string
	Claimed     bool
}

// ErrBriefUnpinned says the session's bundle names no catalogue, so the
// persona and role it was composed against cannot be recovered.
//
// It exists so this case is loud. Bundles composed before ICT-02 pinned the
// plan but not the catalogue, and the only alternative to refusing is to
// read whatever is published now, which is precisely the drift the pin was
// added to prevent, done silently.
var ErrBriefUnpinned = errors.New("api: the session's bundle pins no catalogue")

// InterviewSelection is the wizard's validated choice set.
type InterviewSelection struct {
	Discipline string
	Role       string
	Shape      string
	Minutes    int
	Persona    string
	// JobDescription is the advert this practice interview prepares for, and
	// is empty for most sessions. It reorders what the interview reaches for
	// first and never changes what it covers.
	JobDescription string
	Recording      RecordingConsent
	// RequirementIDs are the candidate's own active personal requirements
	// this session should look for, pinned at creation.
	RequirementIDs []string
}

// RecordingConsent is what the session keeps and which text said so.
type RecordingConsent struct {
	Preference     string
	ConsentVersion string
}

// PracticeConsent mirrors the contract's consent document at the port.
type PracticeConsent struct {
	Version            string
	Title              string
	Statements         []string
	AudioAndTranscript ConsentChoiceView
	TranscriptOnly     ConsentChoiceView
}

// ConsentChoiceView is one recording choice, explained, costs named.
type ConsentChoiceView struct {
	Label       string
	Explanation string
	Forfeits    []string
}

// InterviewSession mirrors the contract's InterviewSession at the port.
type InterviewSession struct {
	ID                  string
	Mode                string
	State               string
	Config              InterviewSelection
	RecordingPreference string
	ConsentVersion      string
	FailureCode         string
	// ConnectionEpoch and AcceptedSequence are the durable timeline's
	// cursor: what completion seals at. Zero before any attempt.
	ConnectionEpoch  int
	AcceptedSequence int
	// Seal is the durable completion receipt, nil until sealed.
	Seal *SealView
	// RedoOf names the answer this session retakes, nil otherwise.
	RedoOf *RedoOfView
	// Requirements are the personal requirements pinned to this session,
	// at the versions it looks for.
	Requirements []PinnedRequirementView
	// Adjustments are the accessibility choices a practice session runs
	// with (PRO-01). Nil for screening, whose adjustments are campaign
	// accommodations with their own record.
	Adjustments *SessionAdjustments
	CreatedAt   time.Time
}

// SessionAdjustments are a practice session's accessibility choices: the
// profile's defaults as the candidate confirmed or changed them on the
// prepare screen. They change pacing and presentation, never scoring.
type SessionAdjustments struct {
	Captions   bool
	PushToTalk bool
	ExtraTime  bool
}

// SessionRequirementOutcomeView is one pinned requirement and, once judged,
// what the session showed about it.
type SessionRequirementOutcomeView struct {
	RequirementID string
	Version       int
	Intent        string
	Criteria      []RequirementCriterionView
	Judged        bool
	Outcome       string
	Reason        string
	Demonstrated  []string
	Missing       []string
	Evidence      []string
	NextActions   []string
}

// PinnedRequirementView is one personal requirement as a session pinned it.
type PinnedRequirementView struct {
	RequirementID string
	Version       int
	Intent        string
	Criteria      []RequirementCriterionView
}

// RedoOfView is a retake's origin.
type RedoOfView struct {
	SessionID string
	Sequence  int
	Question  string
}

// SealView is the receipt's durable summary.
type SealView struct {
	SealedAt    time.Time
	MediaStatus string
	Warnings    []string
	// SealedBy is which ending sealed it, as the seals table records it.
	// "unrecorded" or empty is a seal from before the ending was kept, and
	// is not passed on.
	SealedBy string
}
