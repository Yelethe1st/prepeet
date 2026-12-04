package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// The interview creation surface: CAT-04's server half. The wizard submits a
// catalogue selection; the server validates it against the catalogue - the
// browser's filtering is a courtesy, never the rule - and only practice can
// be created here at all. A screening interview is a recruiter's act through
// campaign endpoints, and the contract's mode enum refuses anything else
// before a handler runs.

// Interviews is what the API needs from the interview context, declared here
// per ADR-0005 and wired in cmd.
type Interviews interface {
	// CreatePractice validates the selection and creates a composing
	// practice session owned by the given user. A selection the catalogue
	// does not offer - or a consent version that is no longer the published
	// one - fails with a *ValidationError naming every bad field.
	CreatePractice(ctx context.Context, userID string, selection InterviewSelection) (InterviewSession, error)
	// PracticeConsent answers the currently published consent text, whose
	// version is what creation must echo back.
	PracticeConsent(ctx context.Context) (PracticeConsent, error)
	// GetPractice answers one practice session as its owner sees it.
	// Somebody else's session fails with ErrSessionMissing, exactly like
	// none: existence is not answered across owners.
	GetPractice(ctx context.Context, userID, sessionID string) (InterviewSession, error)
	// StartPractice starts a ready session and mints its room grant. Each
	// refusal is a *StartRefusedError with its own stable code. Adjustments
	// are the prepare screen's accessibility choices, recorded on the
	// session before it starts; nil records none. ImprovementConsent is the
	// prepare screen's optional consent to use the session to improve
	// Prepeet; true records it, false records nothing.
	StartPractice(ctx context.Context, userID, sessionID string, adjustments *SessionAdjustments, improvementConsent bool) (StartedInterview, error)
	// ResumePractice opens the next connection attempt for a session the
	// caller lost, answering the recovery cursor the client rebuilds on.
	// Refusals arrive as *StartRefusedError: SESSION_NOT_RESUMABLE when no
	// interview is in flight, GRACE_EXPIRED when the window lapsed.
	ResumePractice(ctx context.Context, userID, sessionID string) (ResumedInterview, error)
	// IngestEvents accepts one control event batch for the current epoch.
	// A superseded epoch refuses whole with a *StartRefusedError carrying
	// EPOCH_STALE or NO_ATTEMPT.
	IngestEvents(ctx context.Context, userID, sessionID string, epoch int, events []ControlEventIn) (ControlAck, error)
	// ReplayEvents answers the durable timeline after a cursor.
	ReplayEvents(ctx context.Context, userID, sessionID string, afterEpoch, afterSequence int) ([]ControlEventOut, error)
	// Transcript answers the assembled read model, provenance included.
	Transcript(ctx context.Context, userID, sessionID string) (TranscriptView, error)
	// Recording answers time-bound links to the session's own tracks, or
	// the honest absence. Never an error for "there is no recording": a
	// session that chose transcript only has a status saying so.
	Recording(ctx context.Context, userID, sessionID string) (RecordingView, error)
	// CompleteInterview seals at the final cursor, idempotently to the
	// receipt. Refusals arrive as *StartRefusedError with their codes.
	CompleteInterview(ctx context.Context, userID, sessionID string, epoch, finalSequence int) (CompletionReceiptView, error)

	// The screening live room: the same protocol as the practice methods
	// above, for the caller's own screening session, written under the
	// employer's tenant. Somebody else's session, or a practice one, is
	// ErrSessionMissing. The screening wire carries no practice session, so
	// a started answer leaves Session empty and a resumed one fills only its
	// ConnectionEpoch, the epoch the new connection must speak.
	StartScreening(ctx context.Context, userID, sessionID string) (StartedInterview, error)
	ResumeScreening(ctx context.Context, userID, sessionID string) (ResumedInterview, error)
	IngestScreeningEvents(ctx context.Context, userID, sessionID string, epoch int, events []ControlEventIn) (ControlAck, error)
	ReplayScreeningEvents(ctx context.Context, userID, sessionID string, afterEpoch, afterSequence int) ([]ControlEventOut, error)
	CompleteScreening(ctx context.Context, userID, sessionID string, epoch, finalSequence int) (CompletionReceiptView, error)
	// DeletePractice deletes one of the caller's own practice sessions, its
	// retakes and everything derived from them (DEC-37). ErrSessionMissing
	// for anyone else's or a screening session, ErrPracticeSessionBusy for
	// one something is still working on.
	DeletePractice(ctx context.Context, userID, sessionID string) (PracticeErasedView, error)
	// Results answers the stored evaluation. ErrResultNotReady while
	// evaluation has not landed; ErrSessionMissing when the session is
	// not the caller's to see.
	Results(ctx context.Context, userID, sessionID string) (EvaluationResultView, error)
	// RequirementOutcomes answers what the session showed about each
	// personal requirement it pinned, in pin order, with an unjudged entry
	// for one whose outcome is not recorded yet.
	RequirementOutcomes(ctx context.Context, userID, sessionID string) ([]SessionRequirementOutcomeView, error)
	// Confidence answers the caller's own self-ratings for one of their
	// practice sessions; ErrSessionMissing for anyone else's or a
	// screening session.
	Confidence(ctx context.Context, userID, sessionID string) (ConfidenceView, error)
	// RecordConfidence records or corrects one phase's self-rating and
	// answers both, with the same refusals as Confidence.
	RecordConfidence(ctx context.Context, userID, sessionID, phase string, rating int) (ConfidenceView, error)
	// CreateRedo creates the retake session for one of the caller's own
	// answers. Refusals arrive as *StartRefusedError with their codes.
	CreateRedo(ctx context.Context, userID, sessionID string, sequence int) (InterviewSession, error)
	// Brief assembles what the interviewer needs, scoped as the candidate
	// the agent heard. ErrSessionMissing for anything it may not see.
	//
	// The agent names only the participant it observed; mode and tenant are
	// the session's own and are resolved here rather than asserted.
	Brief(ctx context.Context, sessionID, candidateID string) (BriefView, error)
	// IngestServiceEvents lands the agent's events for a session under the
	// candidate the agent heard, epoch and sequences assigned server-side,
	// and the session's own mode and tenant deciding the write's authority.
	IngestServiceEvents(ctx context.Context, sessionID, candidateID string, events []ControlEventIn) (ControlAck, error)
	// EndAsService seals on the interviewer's own request, with no browser
	// involved and no cursor asserted: the server seals at what is accepted
	// now. reason names which of ICT-10's endings this is.
	EndAsService(ctx context.Context, sessionID, candidateID, reason string) (CompletionReceiptView, error)
	// SubmitProposal validates one typed proposal and, when it is
	// admissible, durably accepts a directive before anything is spoken.
	// The outcome distinguishes a stale proposal from a terminal refusal,
	// because the agent's next move differs: recompute, or fall back.
	SubmitProposal(ctx context.Context, sessionID, candidateID string, proposal ProposalIn) (ProposalOutcomeView, error)
	// ReportSpeech records what the candidate actually heard. Claiming is
	// idempotent, so a redelivered directive is spoken once.
	ReportSpeech(ctx context.Context, sessionID, candidateID, directiveID, event, heardText string) (DirectiveStateView, error)
	// ControllerContext answers the state the model reasons from (ICT-13),
	// as an already-encoded document: its shape is versioned by the
	// controller rather than by this port, because the projection changes
	// with the controller and pinning it here would make every controller
	// change an API change.
	ControllerContext(ctx context.Context, sessionID, candidateID string) (map[string]any, error)
	// MySessions answers every session the caller owns, newest first,
	// every lifecycle state included.
	MySessions(ctx context.Context, userID string) ([]InterviewSession, error)
	// DeliveryBaseline answers the caller's own ranges, or the honest
	// absence with its count.
	DeliveryBaseline(ctx context.Context, userID string) (BaselineView, error)
	// Delivery answers the stored articulation analysis. ErrDeliveryNotReady
	// while it has not landed; ErrSessionMissing otherwise as Results.
	Delivery(ctx context.Context, userID, sessionID string) (DeliveryAnalysisView, error)
	// Review answers the derived coaching. Same refusals as Results; a
	// coaching failure is NOT an error here - it arrives as a view with
	// CoachingAvailable false, because the evaluation stands either way.
	Review(ctx context.Context, userID, sessionID string) (ReviewView, error)
	// RecordInsightFeedback stores whether one generated insight described
	// the candidate. Idempotent per insight: the same one answered again
	// replaces the previous answer. A screening session is ErrSessionMissing,
	// like every practice route (IAM-06); ErrFeedbackPracticeOnly remains for
	// the evaluation store's own refusal underneath.
	RecordInsightFeedback(ctx context.Context, userID, sessionID string, verdict InsightFeedbackInput) error
}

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

// interviews handles the /interviews operations.
type interviews struct {
	authentication *authentication
	flows          Interviews
	// agentToken is the service credential the internal operations check,
	// in constant time. Empty means no internal surface exists.
	agentToken string
}

// CreateInterview creates a practice session from a catalogue selection.
func (i *interviews) CreateInterview(ctx context.Context, request prepeetapi.CreateInterviewRequestObject) (prepeetapi.CreateInterviewResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	// The contract's enum names practice alone, and the check is enforced
	// here because the generated decoder does not: a screening interview is
	// a recruiter's act, and no candidate token makes it otherwise.
	if request.Body.Mode != prepeetapi.CreateInterviewRequestMode("practice") {
		return i.authentication.failed(ctx, Invalid("mode", "MODE_NOT_CREATABLE",
			"Only a practice interview can be created here. Screening interviews are created by a recruiter.")), nil
	}

	// The generated decoder does not enforce enums; the preference is
	// checked here for the same reason the mode is.
	preference := string(request.Body.Recording.Preference)
	if preference != "audio_and_transcript" && preference != "transcript_only" {
		return i.authentication.failed(ctx, Invalid("recording.preference", "RECORDING_PREFERENCE_UNKNOWN",
			"Choose what the session keeps: the audio and the transcript, or the transcript only.")), nil
	}

	created, err := i.flows.CreatePractice(ctx, principal.UserID, InterviewSelection{
		Discipline:     request.Body.Discipline,
		Role:           request.Body.Role,
		Shape:          request.Body.Shape,
		Minutes:        request.Body.Minutes,
		Persona:        request.Body.Persona,
		JobDescription: jobDescriptionFrom(request.Body.JobDescription),
		RequirementIDs: requirementIDsFrom(request.Body.RequirementIds),
		Recording: RecordingConsent{
			Preference:     preference,
			ConsentVersion: request.Body.Recording.ConsentVersion,
		},
	})
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body, err := interviewSessionBody(created)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.CreateInterview201JSONResponse{
		Body:    body,
		Headers: prepeetapi.CreateInterview201ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// requirementIDsFrom reads the chosen requirement identifiers, which the
// request may omit.
func requirementIDsFrom(ids *[]uuid.UUID) []string {
	if ids == nil {
		return nil
	}
	chosen := make([]string, 0, len(*ids))
	for _, id := range *ids {
		chosen = append(chosen, id.String())
	}
	return chosen
}

// pinnedRequirementsBody encodes a session's pinned requirements, or
// nothing for a session that pinned none.
func pinnedRequirementsBody(pinned []PinnedRequirementView) (*[]prepeetapi.PinnedRequirement, error) {
	if len(pinned) == 0 {
		return nil, nil
	}
	body := make([]prepeetapi.PinnedRequirement, 0, len(pinned))
	for _, requirement := range pinned {
		id, err := uuid.Parse(requirement.RequirementID)
		if err != nil {
			return nil, err
		}
		encoded := prepeetapi.PinnedRequirement{
			RequirementID: id, Version: requirement.Version, Intent: requirement.Intent,
			Criteria: make([]prepeetapi.RequirementCriterion, 0, len(requirement.Criteria)),
		}
		for _, criterion := range requirement.Criteria {
			encoded.Criteria = append(encoded.Criteria, prepeetapi.RequirementCriterion{
				ID: criterion.ID, Statement: criterion.Statement, Observable: criterion.Observable,
			})
		}
		body = append(body, encoded)
	}
	return &body, nil
}

// interviewSessionBody encodes one session for the wire.
func interviewSessionBody(session InterviewSession) (prepeetapi.InterviewSession, error) {
	id, err := uuid.Parse(session.ID)
	if err != nil {
		return prepeetapi.InterviewSession{}, err
	}
	body := prepeetapi.InterviewSession{
		ID:    id,
		Mode:  prepeetapi.InterviewSessionMode(session.Mode),
		State: session.State,
		Config: prepeetapi.InterviewConfig{
			Discipline: session.Config.Discipline,
			Role:       session.Config.Role,
			Shape:      session.Config.Shape,
			Minutes:    session.Config.Minutes,
			Persona:    session.Config.Persona,
		},
		RecordingPreference: prepeetapi.InterviewSessionRecordingPreference(session.RecordingPreference),
		ConsentVersion:      session.ConsentVersion,
		CreatedAt:           session.CreatedAt,
	}
	if session.Adjustments != nil {
		body.Adjustments = &prepeetapi.SessionAdjustments{
			Captions:   session.Adjustments.Captions,
			PushToTalk: session.Adjustments.PushToTalk,
			ExtraTime:  session.Adjustments.ExtraTime,
		}
	}
	if session.FailureCode != "" {
		code := session.FailureCode
		body.FailureCode = &code
	}
	if session.ConnectionEpoch > 0 {
		body.Cursor = &struct {
			AcceptedSequence int `json:"accepted_sequence"`
			ConnectionEpoch  int `json:"connection_epoch"`
		}{AcceptedSequence: session.AcceptedSequence, ConnectionEpoch: session.ConnectionEpoch}
	}
	if session.RedoOf != nil {
		origin, err := uuid.Parse(session.RedoOf.SessionID)
		if err != nil {
			return prepeetapi.InterviewSession{}, err
		}
		body.RedoOf = &struct {
			Question  string             `json:"question"`
			Sequence  int                `json:"sequence"`
			SessionID openapi_types.UUID `json:"session_id"`
		}{Question: session.RedoOf.Question, Sequence: session.RedoOf.Sequence, SessionID: origin}
	}
	requirements, err := pinnedRequirementsBody(session.Requirements)
	if err != nil {
		return prepeetapi.InterviewSession{}, err
	}
	body.Requirements = requirements
	if session.Seal != nil {
		warnings := session.Seal.Warnings
		if warnings == nil {
			warnings = []string{}
		}
		// An origin from before endings were recorded is left out rather
		// than passed on as a value every screen would have to interpret.
		var sealedBy *prepeetapi.InterviewSessionSealSealedBy
		if origin := session.Seal.SealedBy; origin != "" && origin != "unrecorded" {
			value := prepeetapi.InterviewSessionSealSealedBy(origin)
			sealedBy = &value
		}
		body.Seal = &struct {
			MediaStatus prepeetapi.InterviewSessionSealMediaStatus `json:"media_status"`
			SealedAt    time.Time                                  `json:"sealed_at"`

			// SealedBy Which ending sealed the session. provider_failure is an
			// interview the system could not carry, which a screen must
			// present as one that broke rather than one that finished.
			// Absent for sessions sealed before the ending was recorded.
			SealedBy *prepeetapi.InterviewSessionSealSealedBy `json:"sealed_by,omitempty"`
			Warnings []string                                 `json:"warnings"`
		}{
			MediaStatus: prepeetapi.InterviewSessionSealMediaStatus(session.Seal.MediaStatus),
			SealedAt:    session.Seal.SealedAt,
			SealedBy:    sealedBy,
			Warnings:    warnings,
		}
	}
	return body, nil
}

// GetInterview answers one session for the prepare screen.
func (i *interviews) GetInterview(ctx context.Context, request prepeetapi.GetInterviewRequestObject) (prepeetapi.GetInterviewResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	session, err := i.flows.GetPractice(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body, err := interviewSessionBody(session)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.GetInterview200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetInterview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// StartInterview starts a ready session and answers with its room grant.
func (i *interviews) StartInterview(ctx context.Context, request prepeetapi.StartInterviewRequestObject) (prepeetapi.StartInterviewResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	var adjustments *SessionAdjustments
	improvement := request.Body != nil && request.Body.ImprovementConsent != nil && *request.Body.ImprovementConsent
	if request.Body != nil && request.Body.Adjustments != nil {
		chosen := request.Body.Adjustments
		adjustments = &SessionAdjustments{
			Captions: chosen.Captions, PushToTalk: chosen.PushToTalk, ExtraTime: chosen.ExtraTime,
		}
	}
	started, err := i.flows.StartPractice(ctx, principal.UserID, request.SessionID.String(), adjustments, improvement)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	session, err := interviewSessionBody(started.Session)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.StartInterview200JSONResponse{
		Body: prepeetapi.StartedInterview{
			Session: session,
			Realtime: prepeetapi.RoomGrant{
				URL:       started.Realtime.URL,
				Room:      started.Realtime.Room,
				Token:     started.Realtime.Token,
				ExpiresAt: started.Realtime.ExpiresAt,
			},
			Timing: prepeetapi.TimingPolicyView{
				PolicyVersion:         started.Timing.PolicyVersion,
				ReconnectGraceSeconds: started.Timing.ReconnectGraceSeconds,
				MaxOverrunSeconds:     started.Timing.MaxOverrunSeconds,
			},
		},
		Headers: prepeetapi.StartInterview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ResumeInterview opens the next connection attempt for a dropped session
// and answers with the recovery cursor and a fresh room grant.
func (i *interviews) ResumeInterview(ctx context.Context, request prepeetapi.ResumeInterviewRequestObject) (prepeetapi.ResumeInterviewResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	resumed, err := i.flows.ResumePractice(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	session, err := interviewSessionBody(resumed.Session)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.ResumedInterview{
		Session: session,
		Realtime: prepeetapi.RoomGrant{
			URL:       resumed.Realtime.URL,
			Room:      resumed.Realtime.Room,
			Token:     resumed.Realtime.Token,
			ExpiresAt: resumed.Realtime.ExpiresAt,
		},
		Timing: prepeetapi.TimingPolicyView{
			PolicyVersion:         resumed.Timing.PolicyVersion,
			ReconnectGraceSeconds: resumed.Timing.ReconnectGraceSeconds,
			MaxOverrunSeconds:     resumed.Timing.MaxOverrunSeconds,
		},
	}
	body.Recovery.PreviousEpoch = resumed.Recovery.PreviousEpoch
	body.Recovery.AcceptedSequence = resumed.Recovery.AcceptedSequence
	body.Recovery.Missing = make([]struct {
		From int `json:"from"`
		To   int `json:"to"`
	}, 0, len(resumed.Recovery.Missing))
	for _, gap := range resumed.Recovery.Missing {
		body.Recovery.Missing = append(body.Recovery.Missing, struct {
			From int `json:"from"`
			To   int `json:"to"`
		}{From: gap[0], To: gap[1]})
	}
	return prepeetapi.ResumeInterview200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ResumeInterview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// BriefView mirrors the contract at the port.
type BriefView struct {
	SessionID    string
	Minutes      int
	PersonaName  string
	PersonaStyle string
	PersonaAbout string
	RoleTitle    string
	Competencies []string
	Plan         json.RawMessage
	RedoOf       *RedoOfView
}

// CreateRedo creates the retake session for one of the caller's answers.
func (i *interviews) CreateRedo(ctx context.Context, request prepeetapi.CreateRedoRequestObject) (prepeetapi.CreateRedoResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	created, err := i.flows.CreateRedo(ctx, principal.UserID, request.SessionID.String(), request.TurnID)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body, err := interviewSessionBody(created)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.CreateRedo201JSONResponse{
		Body:    body,
		Headers: prepeetapi.CreateRedo201ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetInterviewBrief answers the agent's brief under the service token.
func (i *interviews) GetInterviewBrief(ctx context.Context, request prepeetapi.GetInterviewBriefRequestObject) (prepeetapi.GetInterviewBriefResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	brief, err := i.flows.Brief(ctx, request.SessionID.String(),
		request.Params.CandidateID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	sessionID, err := uuid.Parse(brief.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the brief's session id is not a uuid: %w", err)
	}
	var plan map[string]any
	if len(brief.Plan) > 0 {
		if err := json.Unmarshal(brief.Plan, &plan); err != nil {
			return nil, fmt.Errorf("api: the pinned plan is not an object: %w", err)
		}
	}
	if plan == nil {
		plan = map[string]any{}
	}
	competencies := brief.Competencies
	if competencies == nil {
		competencies = []string{}
	}
	body := prepeetapi.InterviewBrief{SessionID: sessionID, Minutes: brief.Minutes, Plan: plan}
	body.Persona.Name = brief.PersonaName
	body.Persona.Style = brief.PersonaStyle
	body.Persona.Description = brief.PersonaAbout
	body.Role.Title = brief.RoleTitle
	body.Role.Competencies = competencies
	if brief.RedoOf != nil {
		origin, err := uuid.Parse(brief.RedoOf.SessionID)
		if err != nil {
			return nil, fmt.Errorf("api: the redo origin is not a uuid: %w", err)
		}
		body.RedoOf = &struct {
			Question  string             `json:"question"`
			Sequence  int                `json:"sequence"`
			SessionID openapi_types.UUID `json:"session_id"`
		}{Question: brief.RedoOf.Question, Sequence: brief.RedoOf.Sequence, SessionID: origin}
	}
	return prepeetapi.GetInterviewBrief200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetInterviewBrief200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ackBody encodes an acknowledgment for the wire, shared by both ingest
// paths so the agent and the browser read the same shape.
func ackBody(ack ControlAck) (prepeetapi.ControlAcknowledgment, error) {
	body := prepeetapi.ControlAcknowledgment{
		ConnectionEpoch:  ack.Epoch,
		AcceptedSequence: ack.Accepted,
		Missing: make([]struct {
			From int `json:"from"`
			To   int `json:"to"`
		}, 0, len(ack.Missing)),
	}
	for _, gap := range ack.Missing {
		body.Missing = append(body.Missing, struct {
			From int `json:"from"`
			To   int `json:"to"`
		}{From: gap[0], To: gap[1]})
	}
	for _, outcome := range ack.Outcomes {
		id, err := uuid.Parse(outcome.EventID)
		if err != nil {
			return prepeetapi.ControlAcknowledgment{}, err
		}
		encoded := struct {
			EventID uuid.UUID                                      `json:"event_id"`
			Reason  *string                                        `json:"reason,omitempty"`
			Status  prepeetapi.ControlAcknowledgmentOutcomesStatus `json:"status"`
		}{EventID: id, Status: prepeetapi.ControlAcknowledgmentOutcomesStatus(outcome.Status)}
		if outcome.Reason != "" {
			reason := outcome.Reason
			encoded.Reason = &reason
		}
		body.Outcomes = append(body.Outcomes, encoded)
	}
	return body, nil
}

// IngestServiceEvents lands the voice agent's events (ADR-0019). The
// credential is the deployment's service token, compared in constant
// time; a missing or wrong token, or a deployment with none configured,
// answers the same 401 so the surface reveals nothing about itself.
func (i *interviews) IngestServiceEvents(ctx context.Context, request prepeetapi.IngestServiceEventsRequestObject) (prepeetapi.IngestServiceEventsResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	events := make([]ControlEventIn, 0, len(request.Body.Events))
	for _, event := range request.Body.Events {
		var payload json.RawMessage
		if event.Payload != nil {
			encoded, err := json.Marshal(event.Payload)
			if err != nil {
				return i.authentication.failed(ctx, err), nil
			}
			payload = encoded
		}
		events = append(events, ControlEventIn{
			EventID: event.EventID.String(), Type: event.Type,
			Payload: payload, OccurredAt: event.OccurredAt,
		})
	}

	ack, err := i.flows.IngestServiceEvents(ctx, request.SessionID.String(),
		request.Body.CandidateID.String(), events)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body, err := ackBody(ack)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.IngestServiceEvents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.IngestServiceEvents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// IngestControlEvents accepts a control event batch.
func (i *interviews) IngestControlEvents(ctx context.Context, request prepeetapi.IngestControlEventsRequestObject) (prepeetapi.IngestControlEventsResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	events := make([]ControlEventIn, 0, len(request.Body.Events))
	for _, event := range request.Body.Events {
		var payload json.RawMessage
		if event.Payload != nil {
			encoded, err := json.Marshal(event.Payload)
			if err != nil {
				return i.authentication.failed(ctx, err), nil
			}
			payload = encoded
		}
		events = append(events, ControlEventIn{
			EventID: event.EventID.String(), Sequence: event.Sequence,
			Type: event.Type, Payload: payload, OccurredAt: event.OccurredAt,
		})
	}

	ack, err := i.flows.IngestEvents(ctx, principal.UserID, request.SessionID.String(),
		request.Body.ConnectionEpoch, events)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body, err := ackBody(ack)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.IngestControlEvents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.IngestControlEvents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ReplayControlEvents answers the timeline after a cursor.
func (i *interviews) ReplayControlEvents(ctx context.Context, request prepeetapi.ReplayControlEventsRequestObject) (prepeetapi.ReplayControlEventsResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	afterEpoch, afterSequence := 0, 0
	if request.Params.AfterEpoch != nil {
		afterEpoch = *request.Params.AfterEpoch
	}
	if request.Params.AfterSequence != nil {
		afterSequence = *request.Params.AfterSequence
	}
	replayed, err := i.flows.ReplayEvents(ctx, principal.UserID, request.SessionID.String(), afterEpoch, afterSequence)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body := prepeetapi.ControlEventList{}
	for _, event := range replayed {
		id, err := uuid.Parse(event.EventID)
		if err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		var payload map[string]interface{}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		body.Events = append(body.Events, struct {
			ConnectionEpoch int                    `json:"connection_epoch"`
			EventID         uuid.UUID              `json:"event_id"`
			OccurredAt      time.Time              `json:"occurred_at"`
			Payload         map[string]interface{} `json:"payload"`
			Sequence        int                    `json:"sequence"`
			Type            string                 `json:"type"`
		}{
			ConnectionEpoch: event.Epoch, EventID: id, OccurredAt: event.OccurredAt,
			Payload: payload, Sequence: event.Sequence, Type: event.Type,
		})
	}
	if body.Events == nil {
		body.Events = []struct {
			ConnectionEpoch int                    `json:"connection_epoch"`
			EventID         uuid.UUID              `json:"event_id"`
			OccurredAt      time.Time              `json:"occurred_at"`
			Payload         map[string]interface{} `json:"payload"`
			Sequence        int                    `json:"sequence"`
			Type            string                 `json:"type"`
		}{}
	}
	return prepeetapi.ReplayControlEvents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ReplayControlEvents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// CompleteInterview seals the session.
func (i *interviews) CompleteInterview(ctx context.Context, request prepeetapi.CompleteInterviewRequestObject) (prepeetapi.CompleteInterviewResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	receipt, err := i.flows.CompleteInterview(ctx, principal.UserID, request.SessionID.String(),
		request.Body.ConnectionEpoch, request.Body.FinalSequence)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body, err := receiptBody(receipt)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.CompleteInterview200JSONResponse{
		Body:    body,
		Headers: prepeetapi.CompleteInterview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// receiptBody encodes a seal for the wire, shared by the browser's completion
// and the agent's, so the five endings ICT-10 converges answer identically.
// An ending that produced a differently shaped receipt would be a second
// record of one interview by the back door.
func receiptBody(receipt CompletionReceiptView) (prepeetapi.CompletionReceipt, error) {
	sessionID, err := uuid.Parse(receipt.SessionID)
	if err != nil {
		return prepeetapi.CompletionReceipt{}, err
	}
	body := prepeetapi.CompletionReceipt{
		SessionID: sessionID, State: receipt.State,
		SealedEpoch: receipt.SealedEpoch, SealedSequence: receipt.SealedSequence,
		TranscriptDigest: receipt.TranscriptDigest,
		MediaStatus:      prepeetapi.CompletionReceiptMediaStatus(receipt.MediaStatus),
		Warnings:         receipt.Warnings,
		SealedAt:         receipt.SealedAt,
		Gaps: make([]struct {
			From int `json:"from"`
			To   int `json:"to"`
		}, 0, len(receipt.Gaps)),
	}
	if body.Warnings == nil {
		body.Warnings = []string{}
	}
	if receipt.BundleDigest != "" {
		digest := receipt.BundleDigest
		body.BundleDigest = &digest
	}
	for _, gap := range receipt.Gaps {
		body.Gaps = append(body.Gaps, struct {
			From int `json:"from"`
			To   int `json:"to"`
		}{From: gap[0], To: gap[1]})
	}
	return body, nil
}

// SubmitActionProposal is the only route from a model to a candidate's ears.
//
// A refusal answers 200 with a typed outcome rather than an error status,
// because the agent has to act on which kind it was. Collapsing
// "recompute against current state" and "this will never be admissible"
// into one HTTP error would turn the second into a retry loop with a person
// waiting through it.
func (i *interviews) SubmitActionProposal(ctx context.Context, request prepeetapi.SubmitActionProposalRequestObject) (prepeetapi.SubmitActionProposalResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	body := request.Body.Proposal
	proposal := ProposalIn{
		SchemaVersion: body.SchemaVersion, ProposalID: body.ProposalID.String(),
		ConnectionEpoch: body.ConnectionEpoch, BasedOnCursor: body.BasedOnCursor,
		ExpectedStateDigest: body.ExpectedStateDigest,
		Action:              string(body.Action), StageID: body.StageID,
		ReasonCode: body.ReasonCode,
		Route:      body.ModelProvenance.Route, Model: body.ModelProvenance.Model,
	}
	if body.TopicID != nil {
		proposal.TopicID = *body.TopicID
	}
	if body.Content != nil {
		proposal.Content = *body.Content
	}
	if body.RequestedWaitMs != nil {
		proposal.RequestedWaitMS = *body.RequestedWaitMs
	}
	if body.ObligationID != nil {
		proposal.ObligationID = *body.ObligationID
	}
	if body.SourceSegmentIds != nil {
		proposal.SourceSegmentIDs = *body.SourceSegmentIds
	}
	if body.ModelProvenance.ModelRevision != nil {
		proposal.ModelRevision = *body.ModelProvenance.ModelRevision
	}
	if body.ModelProvenance.PromptVersion != nil {
		proposal.PromptVersion = *body.ModelProvenance.PromptVersion
	}
	if body.ModelProvenance.PolicyVersion != nil {
		proposal.PolicyVersion = *body.ModelProvenance.PolicyVersion
	}
	if body.Interpretation != nil {
		proposal.Interpretation = *body.Interpretation
	}
	if body.CoverageUpdates != nil {
		for _, update := range *body.CoverageUpdates {
			into := CoverageUpdateIn{
				ItemID: update.CoverageItemID, Dimension: update.Dimension,
				Status: string(update.Status),
			}
			if update.EvidenceSegmentIds != nil {
				into.EvidenceSegmentIDs = *update.EvidenceSegmentIds
			}
			proposal.CoverageUpdates = append(proposal.CoverageUpdates, into)
		}
	}
	if body.CoverageTargets != nil {
		for _, target := range *body.CoverageTargets {
			into := CoverageTargetIn{ItemID: target.ItemID}
			if target.Dimensions != nil {
				into.Dimensions = *target.Dimensions
			}
			proposal.CoverageTargets = append(proposal.CoverageTargets, into)
		}
	}

	outcome, err := i.flows.SubmitProposal(ctx, request.SessionID.String(),
		request.Body.CandidateID.String(), proposal)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	answer := prepeetapi.ProposalOutcome{
		Result: prepeetapi.ProposalOutcomeResult(outcome.Result),
	}
	if outcome.ReasonCode != "" {
		code := outcome.ReasonCode
		answer.ReasonCode = &code
	}
	if outcome.Detail != "" {
		detail := outcome.Detail
		answer.Detail = &detail
	}
	if outcome.Directive != nil {
		directiveID, err := uuid.Parse(outcome.Directive.DirectiveID)
		if err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		directive := prepeetapi.AcceptedDirective{
			DirectiveID: directiveID, Action: outcome.Directive.Action,
			StageID: outcome.Directive.StageID, Content: outcome.Directive.Content,
			Status: outcome.Directive.Status,
		}
		if outcome.Directive.TopicID != "" {
			topic := outcome.Directive.TopicID
			directive.TopicID = &topic
		}
		answer.Directive = &directive
	}
	return prepeetapi.SubmitActionProposal200JSONResponse{
		Body:    answer,
		Headers: prepeetapi.SubmitActionProposal200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ReportDirectiveSpeech records what the candidate actually heard.
func (i *interviews) ReportDirectiveSpeech(ctx context.Context, request prepeetapi.ReportDirectiveSpeechRequestObject) (prepeetapi.ReportDirectiveSpeechResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	heard := ""
	if request.Body.HeardText != nil {
		heard = *request.Body.HeardText
	}
	state, err := i.flows.ReportSpeech(ctx, request.SessionID.String(),
		request.Body.CandidateID.String(), request.DirectiveID.String(),
		string(request.Body.Event), heard)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	directiveID, err := uuid.Parse(state.DirectiveID)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	claimed := state.Claimed
	return prepeetapi.ReportDirectiveSpeech200JSONResponse{
		Body: prepeetapi.DirectiveState{
			DirectiveID: directiveID,
			Status:      prepeetapi.DirectiveStateStatus(state.Status),
			Claimed:     &claimed,
		},
		Headers: prepeetapi.ReportDirectiveSpeech200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetControllerContext answers what the interviewer needs to decide (ICT-13).
func (i *interviews) GetControllerContext(ctx context.Context, request prepeetapi.GetControllerContextRequestObject) (prepeetapi.GetControllerContextResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	document, err := i.flows.ControllerContext(ctx, request.SessionID.String(),
		request.Params.CandidateID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.GetControllerContext200JSONResponse{
		Body:    document,
		Headers: prepeetapi.GetControllerContext200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// EndInterviewAsService is the interviewer's own ending (ICT-10).
//
// The browser does not participate, which is the point: an interview that
// could only be ended by the browser could not be ended once the browser had
// gone, and that is exactly the session that most needs ending. No cursor
// arrives with the request because the agent does not know one; the server
// seals at what is accepted now.
func (i *interviews) EndInterviewAsService(ctx context.Context, request prepeetapi.EndInterviewAsServiceRequestObject) (prepeetapi.EndInterviewAsServiceResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	receipt, err := i.flows.EndAsService(ctx, request.SessionID.String(),
		request.Body.CandidateID.String(), string(request.Body.Reason))
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body, err := receiptBody(receipt)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.EndInterviewAsService200JSONResponse{
		Body:    body,
		Headers: prepeetapi.EndInterviewAsService200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetRecording answers time-bound links to the session's own tracks.
//
// The absence cases are answers rather than errors, because each means
// something different to the person asking and only one of them is a
// fault: "you chose not to record this" is a promise kept.
func (i *interviews) GetRecording(ctx context.Context, request prepeetapi.GetRecordingRequestObject) (prepeetapi.GetRecordingResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	recording, err := i.flows.Recording(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	sessionID, err := uuid.Parse(recording.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the recording's session id is not a uuid: %w", err)
	}

	body := prepeetapi.RecordingView{
		SessionID: sessionID,
		Status:    prepeetapi.RecordingViewStatus(recording.Status),
		Note:      RecordingNote(recording.Status),
		Tracks:    make([]recordingTrackBody, 0, len(recording.Tracks)),
	}
	for _, track := range recording.Tracks {
		size := int(track.SizeBytes)
		body.Tracks = append(body.Tracks, recordingTrackBody{
			ExpiresAt: track.ExpiresAt, MediaType: track.MediaType, SizeBytes: &size,
			Track: prepeetapi.RecordingViewTracksTrack(track.Track), URL: track.URL,
		})
	}
	return prepeetapi.GetRecording200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetRecording200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetTranscript answers the assembled transcript.
func (i *interviews) GetTranscript(ctx context.Context, request prepeetapi.GetTranscriptRequestObject) (prepeetapi.GetTranscriptResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	transcript, err := i.flows.Transcript(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body := prepeetapi.TranscriptView{
		Segments:          make([]prepeetapi.TranscriptSegment, 0, len(transcript.Segments)),
		OrphanCorrections: transcript.OrphanCorrections,
	}
	if body.OrphanCorrections == nil {
		body.OrphanCorrections = []int{}
	}
	for _, segment := range transcript.Segments {
		encoded := prepeetapi.TranscriptSegment{
			Epoch: segment.Epoch, Sequence: segment.Sequence,
			Type:    prepeetapi.TranscriptSegmentType(segment.Type),
			Speaker: prepeetapi.TranscriptSegmentSpeaker(segment.Speaker),
			Text:    segment.Text, StartMs: segment.StartMs, EndMs: segment.EndMs,
			Confidence: float32(segment.Confidence), Superseded: segment.Superseded,
		}
		if segment.CorrectedBySequence != 0 {
			linked := segment.CorrectedBySequence
			encoded.CorrectedBySequence = &linked
		}
		if segment.Supersedes != 0 {
			linked := segment.Supersedes
			encoded.Supersedes = &linked
		}
		if segment.RedoSessionID != "" {
			redo, err := uuid.Parse(segment.RedoSessionID)
			if err != nil {
				return i.authentication.failed(ctx, err), nil
			}
			encoded.RedoSessionID = &redo
		}
		if len(segment.Words) > 0 {
			transcriptWords := make([]struct {
				Confidence float32 `json:"confidence"`
				EndMs      int     `json:"end_ms"`
				StartMs    int     `json:"start_ms"`
				W          string  `json:"w"`
			}, 0, len(segment.Words))
			for _, word := range segment.Words {
				transcriptWords = append(transcriptWords, struct {
					Confidence float32 `json:"confidence"`
					EndMs      int     `json:"end_ms"`
					StartMs    int     `json:"start_ms"`
					W          string  `json:"w"`
				}{Confidence: float32(word.Confidence), EndMs: word.EndMs, StartMs: word.StartMs, W: word.Word})
			}
			encoded.Words = &transcriptWords
		}
		body.Segments = append(body.Segments, encoded)
	}
	return prepeetapi.GetTranscript200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetTranscript200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetResults answers the stored evaluation with sufficiency and coverage.
func (i *interviews) GetResults(ctx context.Context, request prepeetapi.GetResultsRequestObject) (prepeetapi.GetResultsResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	result, err := i.flows.Results(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	sessionID, err := uuid.Parse(result.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the result's session id is not a uuid: %w", err)
	}
	body := prepeetapi.EvaluationResultView{
		SessionID:           sessionID,
		AggregationVersion:  result.AggregationVersion,
		ExtractionVersion:   result.ExtractionVersion,
		ModelVersion:        result.ModelVersion,
		PolicyVersion:       result.PolicyVersion,
		Competencies:        make([]prepeetapi.CompetencyResultView, 0, len(result.Competencies)),
		CoveredCompetencies: result.CoveredCompetencies,
		TotalCompetencies:   result.TotalCompetencies,
		ResultDigest:        result.ResultDigest,
		Warnings:            result.Warnings,
		CreatedAt:           result.CreatedAt,
	}
	body.Rubric.Reference = result.Rubric.Reference
	body.Rubric.Version = result.Rubric.Version
	body.Rubric.Digest = result.Rubric.Digest
	body.Coverage.Reached = result.CoverageReached
	body.Coverage.NotReached = result.CoverageNotReached
	if body.Coverage.Reached == nil {
		body.Coverage.Reached = []string{}
	}
	if body.Coverage.NotReached == nil {
		body.Coverage.NotReached = []string{}
	}
	if len(result.CoverageItems) > 0 {
		items := make([]struct {
			CompetencyID string                                              `json:"competency_id"`
			Explanation  *string                                             `json:"explanation,omitempty"`
			Reason       *prepeetapi.EvaluationResultViewCoverageItemsReason `json:"reason,omitempty"`
			Status       prepeetapi.EvaluationResultViewCoverageItemsStatus  `json:"status"`
		}, 0, len(result.CoverageItems))
		for _, item := range result.CoverageItems {
			encoded := struct {
				CompetencyID string                                              `json:"competency_id"`
				Explanation  *string                                             `json:"explanation,omitempty"`
				Reason       *prepeetapi.EvaluationResultViewCoverageItemsReason `json:"reason,omitempty"`
				Status       prepeetapi.EvaluationResultViewCoverageItemsStatus  `json:"status"`
			}{
				CompetencyID: item.CompetencyID,
				Status:       prepeetapi.EvaluationResultViewCoverageItemsStatus(item.Status),
			}
			// The reason and the sentence travel together, so a surface
			// cannot render one without the other and end up back at a bare
			// list of names.
			if item.Reason != "" {
				reason := prepeetapi.EvaluationResultViewCoverageItemsReason(item.Reason)
				encoded.Reason = &reason
				explanation := item.Explanation
				encoded.Explanation = &explanation
			}
			items = append(items, encoded)
		}
		body.Coverage.Items = &items
	}
	if body.Warnings == nil {
		body.Warnings = []string{}
	}
	body.Evidence = make([]prepeetapi.EvidenceSpanView, 0, len(result.Evidence))
	for _, span := range result.Evidence {
		body.Evidence = append(body.Evidence, prepeetapi.EvidenceSpanView{
			ID: span.ID, CompetencyID: span.CompetencyID,
			Kind:  prepeetapi.EvidenceSpanViewKind(span.Kind),
			Quote: span.Quote, SegmentSequence: span.SegmentSequence,
			StartMs: span.StartMs, EndMs: span.EndMs,
		})
	}
	body.Contradictions = make([]prepeetapi.ContradictionView, 0, len(result.Contradictions))
	for _, pair := range result.Contradictions {
		encoded := prepeetapi.ContradictionView{Topic: pair.Topic}
		if encoded.Topic == nil {
			encoded.Topic = []string{}
		}
		encoded.SideA = prepeetapi.ContradictionSideView{
			SegmentSequence: pair.SideA.SegmentSequence, Quote: pair.SideA.Quote,
			StartMs: pair.SideA.StartMs, EndMs: pair.SideA.EndMs,
		}
		encoded.SideB = prepeetapi.ContradictionSideView{
			SegmentSequence: pair.SideB.SegmentSequence, Quote: pair.SideB.Quote,
			StartMs: pair.SideB.StartMs, EndMs: pair.SideB.EndMs,
		}
		body.Contradictions = append(body.Contradictions, encoded)
	}
	// The framing ships from the server so no consumer can drop or reword
	// it: unverified does not mean untrue, and a contradiction is a
	// question, not a conclusion.
	body.Framing.Unverified = FramingUnverified
	body.Framing.Contradictions = FramingContradictions
	body.Framing.Confidence = FramingConfidence
	body.Omissions = make([]struct {
		Note      string `json:"note"`
		Reason    string `json:"reason"`
		Retryable bool   `json:"retryable"`
		Stage     string `json:"stage"`
	}, 0, len(result.Omissions))
	for _, omission := range result.Omissions {
		body.Omissions = append(body.Omissions, struct {
			Note      string `json:"note"`
			Reason    string `json:"reason"`
			Retryable bool   `json:"retryable"`
			Stage     string `json:"stage"`
		}{
			Note: omissionNote(omission), Reason: omission.Reason,
			Retryable: omission.Retryable, Stage: omission.Stage,
		})
	}
	body.Delivery.Status = prepeetapi.EvaluationResultViewDeliveryStatus(result.Delivery.Status)
	if body.Delivery.Status == "" {
		body.Delivery.Status = "pending"
	}
	body.Delivery.Warnings = result.Delivery.Warnings
	if body.Delivery.Warnings == nil {
		body.Delivery.Warnings = []string{}
	}
	body.Delivery.Note = result.Delivery.Note
	if body.Delivery.Status == "not_assessable" {
		body.Delivery.Note = FramingDeliveryNotAssessable
	}
	for _, competency := range result.Competencies {
		encoded := prepeetapi.CompetencyResultView{
			CompetencyID:  competency.CompetencyID,
			Status:        prepeetapi.CompetencyResultViewStatus(competency.Status),
			Confidence:    prepeetapi.CompetencyResultViewConfidence(competency.Confidence),
			EvidenceIds:   competency.EvidenceIDs,
			EvidenceCount: competency.EvidenceCount,
			Supporting:    competency.Supporting,
			Contradictory: competency.Contradictory,
			Unverified:    competency.Unverified,
			Gaps:          competency.Gaps,
			ReasonCodes:   competency.ReasonCodes,
		}
		if encoded.ReasonCodes == nil {
			encoded.ReasonCodes = []string{}
		}
		if encoded.EvidenceIds == nil {
			encoded.EvidenceIds = []string{}
		}
		if competency.Band != "" {
			band := competency.Band
			encoded.Band = &band
		}
		if competency.BandSource != "" {
			source := competency.BandSource
			encoded.BandSource = &source
		}
		if competency.BandBasis != "" {
			basis := competency.BandBasis
			encoded.BandBasis = &basis
		}
		if len(competency.UnresolvedQuestions) > 0 {
			questions := competency.UnresolvedQuestions
			encoded.UnresolvedQuestions = &questions
		}
		if findings := criterionFindings(competency.Criteria); findings != nil {
			encoded.Criteria = findings
		}
		body.Competencies = append(body.Competencies, encoded)
	}
	return prepeetapi.GetResults200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetResults200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetDeliveryBaseline answers the caller's personal delivery ranges.
func (i *interviews) GetDeliveryBaseline(ctx context.Context, _ prepeetapi.GetDeliveryBaselineRequestObject) (prepeetapi.GetDeliveryBaselineResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	baseline, err := i.flows.DeliveryBaseline(ctx, principal.UserID)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	ranges := map[string]struct {
		High float32 `json:"high"`
		Low  float32 `json:"low"`
	}{}
	for metric, span := range baseline.Ranges {
		ranges[metric] = struct {
			High float32 `json:"high"`
			Low  float32 `json:"low"`
		}{High: float32(span[1]), Low: float32(span[0])}
	}
	return prepeetapi.GetDeliveryBaseline200JSONResponse{
		Body: prepeetapi.DeliveryBaseline{
			BaselineVersion: baseline.BaselineVersion, SessionsMeasured: baseline.SessionsMeasured,
			MinimumSessions: baseline.MinimumSessions, Ready: baseline.Ready,
			Ranges: ranges, Note: baseline.Note,
		},
		Headers: prepeetapi.GetDeliveryBaseline200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetDelivery answers the stored delivery analysis.
func (i *interviews) GetDelivery(ctx context.Context, request prepeetapi.GetDeliveryRequestObject) (prepeetapi.GetDeliveryResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	delivery, err := i.flows.Delivery(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	sessionID, err := uuid.Parse(delivery.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the delivery's session id is not a uuid: %w", err)
	}
	var analysis map[string]any
	if len(delivery.Analysis) > 0 {
		if err := json.Unmarshal(delivery.Analysis, &analysis); err != nil {
			return nil, fmt.Errorf("api: the stored analysis is not an object: %w", err)
		}
	}
	if analysis == nil {
		analysis = map[string]any{}
	}
	warnings := delivery.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	note := ""
	if delivery.Status == "not_assessable" {
		note = FramingDeliveryNotAssessable
	}
	return prepeetapi.GetDelivery200JSONResponse{
		Body: prepeetapi.DeliveryView{
			SessionID: sessionID, Status: prepeetapi.DeliveryViewStatus(delivery.Status),
			Warnings: warnings, Note: note,
			CalculationVersion: delivery.CalculationVersion, PolicyVersion: delivery.PolicyVersion,
			Analysis: analysis, CreatedAt: delivery.CreatedAt,
			InsightFeedback: insightVerdicts(delivery.Feedback),
		},
		Headers: prepeetapi.GetDelivery200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// insightVerdicts maps the port's verdicts onto the contract's.
//
// A nil slice rather than an empty one would serialise as null, and a screen
// reading null where it expects a list is a screen that crashes on the
// candidate who has never pressed anything, which is most of them.
func insightVerdicts(given []InsightVerdictView) *[]prepeetapi.InsightVerdict {
	verdicts := make([]prepeetapi.InsightVerdict, 0, len(given))
	for _, verdict := range given {
		mapped := prepeetapi.InsightVerdict{
			InsightKind: prepeetapi.InsightVerdictInsightKind(verdict.Kind),
			InsightKey:  verdict.Key,
			Helpful:     verdict.Helpful,
		}
		if verdict.Dimension != "" {
			dimension := verdict.Dimension
			mapped.Dimension = &dimension
		}
		verdicts = append(verdicts, mapped)
	}
	return &verdicts
}

// RecordInsightFeedback stores one verdict about one generated insight.
//
// 204 and nothing back, because nothing changed: the verdict is a report
// about the coaching, not a way to edit it, and returning the coaching again
// would suggest otherwise.
func (i *interviews) RecordInsightFeedback(ctx context.Context, request prepeetapi.RecordInsightFeedbackRequestObject) (prepeetapi.RecordInsightFeedbackResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	if request.Body == nil {
		return i.authentication.failed(ctx, ErrFeedbackMissingBody), nil
	}

	dimension := ""
	if request.Body.Dimension != nil {
		dimension = *request.Body.Dimension
	}
	err = i.flows.RecordInsightFeedback(ctx, principal.UserID, request.SessionID.String(),
		InsightFeedbackInput{
			Kind:      string(request.Body.InsightKind),
			Key:       request.Body.InsightKey,
			Dimension: dimension,
			Helpful:   request.Body.Helpful,
		})
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.RecordInsightFeedback204Response{
		Headers: prepeetapi.RecordInsightFeedback204ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetReview answers the derived coaching review.
func (i *interviews) GetReview(ctx context.Context, request prepeetapi.GetReviewRequestObject) (prepeetapi.GetReviewResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	review, err := i.flows.Review(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	sessionID, err := uuid.Parse(review.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the review's session id is not a uuid: %w", err)
	}

	body := prepeetapi.ReviewView{
		SessionID:         sessionID,
		CoachingVersion:   review.CoachingVersion,
		CoachingAvailable: review.CoachingAvailable,
		Answers:           make([]prepeetapi.AnswerCoachingView, 0, len(review.Answers)),
	}
	if review.Note != "" {
		note := review.Note
		body.Note = &note
	}
	points := func(from []CoachingPointView) []prepeetapi.CoachingPointView {
		out := make([]prepeetapi.CoachingPointView, 0, len(from))
		for _, point := range from {
			out = append(out, prepeetapi.CoachingPointView{Statement: point.Statement, Quote: point.Quote})
		}
		return out
	}
	for _, answer := range review.Answers {
		source := answer.RewriteSource
		if source == "" {
			// An adapter that predates the field arranged nothing by model.
			source = "floor"
		}
		encoded := prepeetapi.AnswerCoachingView{
			Sequence:      answer.Sequence,
			Strengths:     points(answer.Strengths),
			Gaps:          points(answer.Gaps),
			RewriteSource: prepeetapi.AnswerCoachingViewRewriteSource(source),
		}
		for _, part := range answer.Rewrite {
			encoded.Rewrite = append(encoded.Rewrite, struct {
				Kind prepeetapi.AnswerCoachingViewRewriteKind `json:"kind"`
				Text string                                   `json:"text"`
			}{Kind: prepeetapi.AnswerCoachingViewRewriteKind(part.Kind), Text: part.Text})
		}
		if encoded.Rewrite == nil {
			encoded.Rewrite = []struct {
				Kind prepeetapi.AnswerCoachingViewRewriteKind `json:"kind"`
				Text string                                   `json:"text"`
			}{}
		}
		body.Answers = append(body.Answers, encoded)
	}
	return prepeetapi.GetReview200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetReview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ListMySessions answers the caller's whole session history.
func (i *interviews) ListMySessions(ctx context.Context, _ prepeetapi.ListMySessionsRequestObject) (prepeetapi.ListMySessionsResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	sessions, err := i.flows.MySessions(ctx, principal.UserID)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	encoded := make([]prepeetapi.InterviewSession, 0, len(sessions))
	for _, session := range sessions {
		body, err := interviewSessionBody(session)
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, body)
	}
	return prepeetapi.ListMySessions200JSONResponse{
		Body: struct {
			Sessions []prepeetapi.InterviewSession `json:"sessions"`
		}{Sessions: encoded},
		Headers: prepeetapi.ListMySessions200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetPracticeConsent answers the current consent text with its version.
func (i *interviews) GetPracticeConsent(ctx context.Context, _ prepeetapi.GetPracticeConsentRequestObject) (prepeetapi.GetPracticeConsentResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	if _, err := i.authentication.identity.Lookup(ctx, presented); err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	consent, err := i.flows.PracticeConsent(ctx)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.GetPracticeConsent200JSONResponse{
		Body: prepeetapi.PracticeConsent{
			Version:    consent.Version,
			Title:      consent.Title,
			Statements: consent.Statements,
			Choices: struct {
				AudioAndTranscript prepeetapi.ConsentChoice `json:"audio_and_transcript"`
				TranscriptOnly     prepeetapi.ConsentChoice `json:"transcript_only"`
			}{
				AudioAndTranscript: consentChoiceBody(consent.AudioAndTranscript),
				TranscriptOnly:     consentChoiceBody(consent.TranscriptOnly),
			},
		},
		Headers: prepeetapi.GetPracticeConsent200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func consentChoiceBody(choice ConsentChoiceView) prepeetapi.ConsentChoice {
	body := prepeetapi.ConsentChoice{Label: choice.Label, Explanation: choice.Explanation}
	if len(choice.Forfeits) > 0 {
		forfeits := choice.Forfeits
		body.Forfeits = &forfeits
	}
	return body
}

// The failure type must speak these operations' responses.
var (
	_ prepeetapi.CreateInterviewResponseObject       = failure{}
	_ prepeetapi.GetPracticeConsentResponseObject    = failure{}
	_ prepeetapi.GetInterviewResponseObject          = failure{}
	_ prepeetapi.StartInterviewResponseObject        = failure{}
	_ prepeetapi.IngestControlEventsResponseObject   = failure{}
	_ prepeetapi.ReplayControlEventsResponseObject   = failure{}
	_ prepeetapi.GetTranscriptResponseObject         = failure{}
	_ prepeetapi.GetRecordingResponseObject          = failure{}
	_ prepeetapi.GetResultsResponseObject            = failure{}
	_ prepeetapi.GetReviewResponseObject             = failure{}
	_ prepeetapi.GetDeliveryResponseObject           = failure{}
	_ prepeetapi.GetDeliveryBaselineResponseObject   = failure{}
	_ prepeetapi.CreateRedoResponseObject            = failure{}
	_ prepeetapi.ListMySessionsResponseObject        = failure{}
	_ prepeetapi.IngestServiceEventsResponseObject   = failure{}
	_ prepeetapi.EndInterviewAsServiceResponseObject = failure{}
	_ prepeetapi.GetControllerContextResponseObject  = failure{}
	_ prepeetapi.SubmitActionProposalResponseObject  = failure{}
	_ prepeetapi.ReportDirectiveSpeechResponseObject = failure{}
	_ prepeetapi.GetInterviewBriefResponseObject     = failure{}
	_ prepeetapi.CompleteInterviewResponseObject     = failure{}
)

func (f failure) VisitCreateInterviewResponse(w http.ResponseWriter) error     { return f.write(w) }
func (f failure) VisitGetPracticeConsentResponse(w http.ResponseWriter) error  { return f.write(w) }
func (f failure) VisitGetInterviewResponse(w http.ResponseWriter) error        { return f.write(w) }
func (f failure) VisitStartInterviewResponse(w http.ResponseWriter) error      { return f.write(w) }
func (f failure) VisitResumeInterviewResponse(w http.ResponseWriter) error     { return f.write(w) }
func (f failure) VisitIngestControlEventsResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitReplayControlEventsResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitGetTranscriptResponse(w http.ResponseWriter) error       { return f.write(w) }
func (f failure) VisitGetRecordingResponse(w http.ResponseWriter) error        { return f.write(w) }
func (f failure) VisitGetResultsResponse(w http.ResponseWriter) error          { return f.write(w) }
func (f failure) VisitGetReviewResponse(w http.ResponseWriter) error           { return f.write(w) }
func (f failure) VisitGetDeliveryResponse(w http.ResponseWriter) error         { return f.write(w) }
func (f failure) VisitStartOAuthResponse(w http.ResponseWriter) error          { return f.write(w) }

// A refused callback clears the transaction cookie as well.
//
// The state it belonged to has already been spent, so leaving the secret in the
// jar would only make it available to whatever tried next. Clearing on both
// paths is what makes an interfered-with sign-in cost one click rather than
// leaving something usable behind.
func (f failure) VisitCompleteOAuthResponse(w http.ResponseWriter) error {
	ClearOAuthTransactionCookie(w, f.environment)
	return f.write(w)
}
func (f failure) VisitListOAuthProvidersResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitRecordInsightFeedbackResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f failure) VisitGetDeliveryBaselineResponse(w http.ResponseWriter) error   { return f.write(w) }
func (f failure) VisitCreateRedoResponse(w http.ResponseWriter) error            { return f.write(w) }
func (f failure) VisitListMySessionsResponse(w http.ResponseWriter) error        { return f.write(w) }
func (f failure) VisitIngestServiceEventsResponse(w http.ResponseWriter) error   { return f.write(w) }
func (f failure) VisitEndInterviewAsServiceResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitGetControllerContextResponse(w http.ResponseWriter) error  { return f.write(w) }
func (f failure) VisitSubmitActionProposalResponse(w http.ResponseWriter) error  { return f.write(w) }
func (f failure) VisitReportDirectiveSpeechResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitGetInterviewBriefResponse(w http.ResponseWriter) error     { return f.write(w) }
func (f failure) VisitCompleteInterviewResponse(w http.ResponseWriter) error     { return f.write(w) }

// jobDescriptionFrom reads the optional advert off a create request.
//
// Whitespace-only is absence rather than a description of nothing: a paste box
// somebody clicked into and left would otherwise ground an interview in a
// blank string and record that it had been grounded.
func jobDescriptionFrom(supplied *string) string {
	if supplied == nil {
		return ""
	}
	return strings.TrimSpace(*supplied)
}

// GetRequirementOutcomes answers what a practice session showed about the
// personal requirements it pinned.
func (i *interviews) GetRequirementOutcomes(ctx context.Context, request prepeetapi.GetRequirementOutcomesRequestObject) (prepeetapi.GetRequirementOutcomesResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	outcomes, err := i.flows.RequirementOutcomes(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.RequirementOutcomeList{
		Outcomes: make([]prepeetapi.SessionRequirementOutcome, 0, len(outcomes)),
	}
	for _, outcome := range outcomes {
		id, err := uuid.Parse(outcome.RequirementID)
		if err != nil {
			return nil, err
		}
		encoded := prepeetapi.SessionRequirementOutcome{
			RequirementID: id, Version: outcome.Version, Intent: outcome.Intent,
			Judged:       outcome.Judged,
			Criteria:     make([]prepeetapi.RequirementCriterion, 0, len(outcome.Criteria)),
			Demonstrated: emptyIfNil(outcome.Demonstrated),
			Missing:      emptyIfNil(outcome.Missing),
			Evidence:     emptyIfNil(outcome.Evidence),
			NextActions:  emptyIfNil(outcome.NextActions),
		}
		for _, criterion := range outcome.Criteria {
			encoded.Criteria = append(encoded.Criteria, prepeetapi.RequirementCriterion{
				ID: criterion.ID, Statement: criterion.Statement, Observable: criterion.Observable,
			})
		}
		// Present only once judged, so an unjudged entry cannot render as
		// a result, and a reason only where the outcome needs one.
		if outcome.Judged && outcome.Outcome != "" {
			value := prepeetapi.SessionRequirementOutcomeOutcome(outcome.Outcome)
			encoded.Outcome = &value
		}
		if outcome.Reason != "" {
			reason := prepeetapi.SessionRequirementOutcomeReason(outcome.Reason)
			encoded.Reason = &reason
		}
		body.Outcomes = append(body.Outcomes, encoded)
	}
	return prepeetapi.GetRequirementOutcomes200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetRequirementOutcomes200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// emptyIfNil answers an empty list for a nil one, so the wire never says
// "absent" where it means "none".
func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func (f failure) VisitGetRequirementOutcomesResponse(w http.ResponseWriter) error { return f.write(w) }
