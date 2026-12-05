package api

// The interview creation surface: CAT-04's server half. The wizard submits a
// catalogue selection; the server validates it against the catalogue - the
// browser's filtering is a courtesy, never the rule - and only practice can
// be created here at all. A screening interview is a recruiter's act through
// campaign endpoints, and the contract's mode enum refuses anything else
// before a handler runs.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/google/uuid"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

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
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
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
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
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
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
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
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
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
	// Engine is the engine-comparison arm the server assigned (ICT-21,
	// DEC-41): "native" for a study session on the native arm, "composed"
	// or empty otherwise. Only native is put on the wire, so composed is
	// said by absence and no ordinary brief changes shape.
	Engine string
}

// CreateRedo creates the retake session for one of the caller's answers.
func (i *interviews) CreateRedo(ctx context.Context, request prepeetapi.CreateRedoRequestObject) (prepeetapi.CreateRedoResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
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

// ListMySessions answers the caller's whole session history.
func (i *interviews) ListMySessions(ctx context.Context, _ prepeetapi.ListMySessionsRequestObject) (prepeetapi.ListMySessionsResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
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
	if _, refused := i.authentication.signedIn(ctx); refused != nil {
		return *refused, nil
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

func (f failure) VisitCreateInterviewResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetPracticeConsentResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetInterviewResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitStartInterviewResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitResumeInterviewResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitIngestControlEventsResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitReplayControlEventsResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetTranscriptResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetRecordingResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetResultsResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetReviewResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetDeliveryResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitStartOAuthResponse(w http.ResponseWriter) error { return f.write(w) }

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

func (f failure) VisitGetDeliveryBaselineResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitCreateRedoResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitListMySessionsResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitIngestServiceEventsResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitEndInterviewAsServiceResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetControllerContextResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitSubmitActionProposalResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitReportDirectiveSpeechResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitGetInterviewBriefResponse(w http.ResponseWriter) error { return f.write(w) }

func (f failure) VisitCompleteInterviewResponse(w http.ResponseWriter) error { return f.write(w) }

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
