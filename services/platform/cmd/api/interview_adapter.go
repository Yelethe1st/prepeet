package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
	"github.com/Yelethe1st/prepeet/services/platform/platform/realtime"
)

// interviewAdapter presents session creation as the port the API declared.
// It is the enforcement point CAT-03 left open: the one place that sees both
// the catalogue and the interview context, so the selection is validated
// against the former before the latter ever hears about it.
type interviewAdapter struct {
	// profile is the deployment's operating profile (ADR-0025). Under
	// practice no screening session is started, whatever reaches here.
	profile config.Profile
	// drill is the local refusal drill, off unless the local stack set it.
	// Never nil, so SubmitProposal applies it without asking.
	drill     *refusalDrill
	catalogue *catalog.Service
	sessions  *interview.Store
	registry  *content.Store
	starter   *interview.Starter
	resumer   *interview.Resumer
	events    *interview.Events
	completer *interview.Completer
	results   *evaluation.Store
	documents *objectstore.S3Store
	// accommodations answers what was actually applied to a session, which
	// is where extended thinking time comes from. Read rather than held, so
	// it survives a reconnection and a restart by construction.
	accommodations *recruiting.Store
	// candidates answers what a person's own documents said about them, which
	// grounds a practice interview in the work they have actually done. Nil
	// where grounding is not wired, and a nil reader leaves a session
	// ungrounded rather than failing it.
	candidates candidateFacts
	// consents records the prepare screen's optional improvement consent
	// (SEC-04). Nil where it is not wired, and a start that asks to record
	// one is then refused rather than started with the yes dropped.
	consents improvementRecorder
	// history is the candidate's own prior observations, which decide which
	// competency a practice session reaches first (PRC-06). Read rather than
	// held, so a session composed today sees what yesterday's measured.
	history *progression.Store
	// study is the engine comparison's record (ICT-21, DEC-41), which puts an
	// enrolled person's practice session on an arm the first time its brief
	// is read. Nil where it is not wired, and every brief is then composed.
	study studyArms
	// rollout is how far the controller is switched on for this deployment.
	//
	// The zero value decides off for every session, which is the only safe
	// reading: a deployment must not acquire the controller by upgrading, and
	// an adapter built without saying what stage it runs at has nobody's
	// decision behind it.
	rollout interview.RolloutPolicy
	// speechAbandonedAfter bounds how long a directive may sit 'speaking'
	// before the projection records the worker speaking it as gone. Zero is
	// the domain's own bound; a test sets it to the past so the release can
	// be observed without waiting two minutes.
	speechAbandonedAfter time.Duration
}

// abandonBound answers the bound in force.
func (a interviewAdapter) abandonBound() time.Duration {
	if a.speechAbandonedAfter == 0 {
		return interview.SpeechAbandonedAfter
	}
	return a.speechAbandonedAfter
}

// rolloutFor answers what the controller may do for one session.
func (a interviewAdapter) rolloutFor(session interview.Session) interview.RolloutDecision {
	return interview.DecideRollout(a.rollout, interview.SessionFacts{
		Mode: session.Mode, TenantID: session.TenantID, CampaignID: session.CampaignID,
	})
}

// ledgerPort narrows billing to the port interview declares, translating
// the sentinels so interview never imports billing.
type ledgerPort struct {
	ledger *billing.Ledger
}

func (l ledgerPort) ReserveStart(ctx context.Context, tenantID, sessionID, mode string) error {
	err := l.ledger.ReserveStart(ctx, tenantID, sessionID, mode)
	switch {
	case errors.Is(err, billing.ErrQuotaExhausted):
		return interview.ErrStartQuotaExhausted
	case errors.Is(err, billing.ErrAlreadyMetered):
		return interview.ErrLedgerAlreadyMetered
	}
	return err
}

// interviewerAgent is the name the voice worker registers under, and so the
// name a room has to ask for by. The two spellings are one string in two
// repositories, which is why a mismatch shows up as a silent empty room
// rather than an error: the SFU has no opinion about a name nobody claims.
const interviewerAgent = "interviewer"

// grantsPort narrows the realtime signer to the port interview declares.
//
// Asking for the interviewer lives here rather than in the interview package
// because which worker serves a room is a property of the realtime plane, not
// of the session: the domain decides that an interview happens, and this
// decides who the SFU sends to conduct it.
type grantsPort struct {
	grants *realtime.Grants
}

func (g grantsPort) MintJoin(room, identity string, ttl time.Duration) (interview.RoomGrant, error) {
	grant, err := g.grants.MintJoin(realtime.JoinRequest{
		Room: room, Identity: identity, TTL: ttl, Agent: interviewerAgent,
	})
	if err != nil {
		return interview.RoomGrant{}, err
	}
	return interview.RoomGrant{
		URL: grant.URL, Room: grant.Room, Token: grant.Token, ExpiresAt: grant.ExpiresAt,
	}, nil
}

// practiceOwned proves the session is the caller's own practice session.
//
// The owner scope the practice routes read under admits a candidate's
// screening sessions as well as their practice ones (migration 0059), so a
// read alone would let a practice route start, write into or seal a
// screening interview under the candidate's own authority, and reserve the
// employer's quota through the practice door. IAM-06 says each practice
// route refuses the mode; this is that refusal, answered as not found so
// the practice surface learns nothing about screening.
func (a interviewAdapter) practiceOwned(ctx context.Context, userID, sessionID string) error {
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.ErrSessionMissing
	}
	if err != nil {
		return err
	}
	if session.Mode != "practice" {
		return api.ErrSessionMissing
	}
	return nil
}

// screeningOwned proves the session is the caller's own screening session
// and answers it, so the caller can act under the tenant it names. The read
// is the owner-scoped one: the tenant-scoped commands that follow do not
// check the candidate themselves, so this read is their authorization.
func (a interviewAdapter) screeningOwned(ctx context.Context, userID, sessionID string) (interview.Session, error) {
	session, err := a.sessions.GetScreeningForCandidate(ctx, sessionID, userID)
	if errors.Is(err, interview.ErrNotFound) {
		return interview.Session{}, api.ErrSessionMissing
	}
	return session, err
}

// DeletePractice deletes one of the caller's own practice sessions, its
// retakes and everything derived from them (DEC-37). The practice check
// comes first, so a screening session reads as missing here exactly as it
// does on every other practice route; the function underneath refuses one
// again on its own.
func (a interviewAdapter) DeletePractice(ctx context.Context, userID, sessionID string) (api.PracticeErasedView, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.PracticeErasedView{}, err
	}
	erased, err := a.sessions.ErasePractice(ctx, userID, sessionID, interview.Actor{ID: userID, Type: "user"})
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.PracticeErasedView{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrEraseBusy):
		return api.PracticeErasedView{}, api.ErrPracticeSessionBusy
	case err != nil:
		return api.PracticeErasedView{}, err
	}
	return api.PracticeErasedView{SessionIDs: erased.SessionIDs, Removed: erased.Removed}, nil
}

// startRefusal translates each distinct start refusal onto the wire's
// stable codes, the same for practice and screening.
func startRefusal(err error) error {
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ErrSessionMissing
	case errors.Is(err, interview.ErrStartExpired):
		return &api.StartRefusedError{Code: "SESSION_EXPIRED",
			Message: "This session has expired. Set up a fresh interview; nothing you configured is lost."}
	case errors.Is(err, interview.ErrStartAlreadyStarted):
		return &api.StartRefusedError{Code: "SESSION_ALREADY_STARTED",
			Message: "This session has already started."}
	case errors.Is(err, interview.ErrStartNotReady):
		return &api.StartRefusedError{Code: "SESSION_NOT_READY",
			Message: "This session is not ready to start yet."}
	case errors.Is(err, interview.ErrStartQuotaExhausted):
		return &api.StartRefusedError{Code: "QUOTA_EXHAUSTED",
			Message: "This workspace is at capacity right now. The hiring team has been told; nothing you did caused this."}
	}
	return err
}

func startedView(started interview.Started) api.StartedInterview {
	return api.StartedInterview{
		Timing: api.TimingPolicyView{
			PolicyVersion:         started.Timing.Version,
			ReconnectGraceSeconds: started.Timing.ReconnectGraceSeconds,
			MaxOverrunSeconds:     started.Timing.MaxOverrunSeconds,
		},
		Realtime: api.RoomGrantView{
			URL: started.Grant.URL, Room: started.Grant.Room,
			Token: started.Grant.Token, ExpiresAt: started.Grant.ExpiresAt,
		},
	}
}

// StartPractice runs the start command for the owner's practice session and
// translates each distinct refusal onto the wire's stable codes.
func (a interviewAdapter) StartPractice(ctx context.Context, userID, sessionID string, adjustments *api.SessionAdjustments, improvement bool) (api.StartedInterview, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.StartedInterview{}, err
	}
	if err := a.recordAdjustments(ctx, userID, sessionID, adjustments); err != nil {
		return api.StartedInterview{}, err
	}
	if improvement {
		if err := a.recordImprovementConsent(ctx, userID, sessionID); err != nil {
			return api.StartedInterview{}, err
		}
	}
	started, err := a.starter.Start(ctx, sessionID, "practice", userID, "")
	if err != nil {
		return api.StartedInterview{}, startRefusal(err)
	}
	session, err := a.GetPractice(ctx, userID, sessionID)
	if err != nil {
		return api.StartedInterview{}, err
	}
	view := startedView(started)
	view.Session = session
	return view, nil
}

// recordAdjustments writes the prepare screen's choices onto the session
// before start reads it, so the first pacing decision already honours them.
//
// A session past ready keeps what it had and the start command below gives
// the refusal that names why, because "already started" is the true answer
// and "your choices could not be saved" would only be a symptom of it. A
// failed start leaves the choices on a session that is still ready, which
// is harmless: the next press records its own.
func (a interviewAdapter) recordAdjustments(ctx context.Context, userID, sessionID string, adjustments *api.SessionAdjustments) error {
	if adjustments == nil {
		return nil
	}
	err := a.sessions.RecordAdjustments(ctx,
		interview.Session{ID: sessionID, Mode: "practice", CandidateID: userID},
		interview.Adjustments{
			Captions: adjustments.Captions, PushToTalk: adjustments.PushToTalk,
			ExtraTime: adjustments.ExtraTime,
		})
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ErrSessionMissing
	case errors.Is(err, interview.ErrAdjustmentsClosed):
		return nil
	}
	return err
}

// studyArms is the engine comparison's arm assignment, as the brief needs it.
type studyArms interface {
	AssignStudyArm(ctx context.Context, userID, sessionID string) (arm string, inStudy bool, err error)
}

// improvementRecorder is the consent record the start path writes a yes to.
type improvementRecorder interface {
	GiveImprovementConsent(ctx context.Context, userID, sessionID, consentVersion string) error
}

// recordImprovementConsent records the optional improvement consent before
// the session starts, against the consent text version the prepare screen
// showed. A start that fails afterwards leaves a consent for a session that
// never ran, which the candidate can see and withdraw like any other.
func (a interviewAdapter) recordImprovementConsent(ctx context.Context, userID, sessionID string) error {
	if a.consents == nil {
		return errors.New("interview: an improvement consent was given but nothing records it")
	}
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.ErrSessionMissing
	}
	if err != nil {
		return err
	}
	version := session.ConsentVersion
	if version == "" {
		// A session from before consent texts were versioned. Said as such
		// rather than given a version nobody showed the candidate.
		version = "unrecorded"
	}
	return a.consents.GiveImprovementConsent(ctx, userID, sessionID, version)
}

// StartScreening runs the start command for the caller's own screening
// session under the employer's tenant, where the quota it reserves lives.
func (a interviewAdapter) StartScreening(ctx context.Context, userID, sessionID string) (api.StartedInterview, error) {
	if !a.profile.OffersScreening() {
		return api.StartedInterview{}, api.ErrScreeningNotOffered
	}
	session, err := a.screeningOwned(ctx, userID, sessionID)
	if err != nil {
		return api.StartedInterview{}, err
	}
	started, err := a.starter.Start(ctx, sessionID, "screening", userID, session.TenantID)
	if err != nil {
		return api.StartedInterview{}, startRefusal(err)
	}
	return startedView(started), nil
}

// resumeRefusal translates each distinct resume refusal.
func resumeRefusal(err error) error {
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ErrSessionMissing
	case errors.Is(err, interview.ErrResumeNotResumable):
		return &api.StartRefusedError{Code: "SESSION_NOT_RESUMABLE",
			Message: "No interview is in flight to resume. Start the session, or review what it already holds."}
	case errors.Is(err, interview.ErrResumeGraceExpired):
		return &api.StartRefusedError{Code: "GRACE_EXPIRED",
			Message: "The reconnection window has passed. What you said was kept and is being finalized; nothing you did caused this."}
	case errors.Is(err, interview.ErrEpochStale):
		return &api.StartRefusedError{Code: "EPOCH_STALE",
			Message: "Another connection resumed this session first. That connection owns it now."}
	}
	return err
}

func resumedView(resumed interview.Resumed) api.ResumedInterview {
	view := api.ResumedInterview{
		Realtime: api.RoomGrantView{
			URL: resumed.Grant.URL, Room: resumed.Grant.Room,
			Token: resumed.Grant.Token, ExpiresAt: resumed.Grant.ExpiresAt,
		},
		Timing: api.TimingPolicyView{
			PolicyVersion:         resumed.Timing.Version,
			ReconnectGraceSeconds: resumed.Timing.ReconnectGraceSeconds,
			MaxOverrunSeconds:     resumed.Timing.MaxOverrunSeconds,
		},
		Recovery: api.RecoveryView{
			PreviousEpoch:    resumed.PreviousEpoch,
			AcceptedSequence: resumed.AcceptedSequence,
			Missing:          make([][2]int, 0, len(resumed.Missing)),
		},
	}
	for _, gap := range resumed.Missing {
		view.Recovery.Missing = append(view.Recovery.Missing, [2]int{gap.From, gap.To})
	}
	return view
}

// ResumePractice opens the next connection attempt for the owner's practice
// session, translating each refusal onto the wire's stable codes.
func (a interviewAdapter) ResumePractice(ctx context.Context, userID, sessionID string) (api.ResumedInterview, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.ResumedInterview{}, err
	}
	resumed, err := a.resumer.Resume(ctx, sessionID, "practice", userID, "")
	if err != nil {
		return api.ResumedInterview{}, resumeRefusal(err)
	}
	session, err := a.GetPractice(ctx, userID, sessionID)
	if err != nil {
		return api.ResumedInterview{}, err
	}
	view := resumedView(resumed)
	view.Session = session
	return view, nil
}

// ResumeScreening opens the next connection attempt for the caller's own
// screening session, under the employer's tenant.
func (a interviewAdapter) ResumeScreening(ctx context.Context, userID, sessionID string) (api.ResumedInterview, error) {
	session, err := a.screeningOwned(ctx, userID, sessionID)
	if err != nil {
		return api.ResumedInterview{}, err
	}
	resumed, err := a.resumer.Resume(ctx, sessionID, "screening", userID, session.TenantID)
	if err != nil {
		return api.ResumedInterview{}, resumeRefusal(err)
	}
	view := resumedView(resumed)
	view.Session.ConnectionEpoch = resumed.Session.ConnectionEpoch
	return view, nil
}

// PracticeConsent answers the currently published consent text.
func (a interviewAdapter) PracticeConsent(ctx context.Context) (api.PracticeConsent, error) {
	document, version, err := a.currentConsent(ctx)
	if err != nil {
		return api.PracticeConsent{}, err
	}
	return api.PracticeConsent{
		Version:    version,
		Title:      document.Title,
		Statements: document.Statements,
		AudioAndTranscript: api.ConsentChoiceView{
			Label:       document.Choices.AudioAndTranscript.Label,
			Explanation: document.Choices.AudioAndTranscript.Explanation,
			Forfeits:    document.Choices.AudioAndTranscript.Forfeits,
		},
		TranscriptOnly: api.ConsentChoiceView{
			Label:       document.Choices.TranscriptOnly.Label,
			Explanation: document.Choices.TranscriptOnly.Explanation,
			Forfeits:    document.Choices.TranscriptOnly.Forfeits,
		},
	}, nil
}

// currentConsent resolves and parses the published consent text. Platform
// content: practice has no tenant, so no tenant override applies.
func (a interviewAdapter) currentConsent(ctx context.Context) (interview.ConsentDocument, string, error) {
	artifact, err := a.registry.Resolve(ctx, interview.ConsentReference, "")
	if err != nil {
		return interview.ConsentDocument{}, "", fmt.Errorf("resolving the consent text: %w", err)
	}
	document, err := interview.ParseConsent(artifact.Body)
	if err != nil {
		return interview.ConsentDocument{}, "", err
	}
	return document, artifact.Version, nil
}

func (a interviewAdapter) CreatePractice(ctx context.Context, userID string, selection api.InterviewSelection) (api.InterviewSession, error) {
	// Practice reads the platform catalogue: a practice session has no
	// tenant, by the schema's own CHECK, so no tenant override applies.
	catalogue, err := a.catalogue.Catalogue(ctx, "")
	if err != nil {
		return api.InterviewSession{}, err
	}
	if refused := selectionErrors(catalogue, selection); refused != nil {
		return api.InterviewSession{}, refused
	}

	// The consent version must be the one currently published: a session may
	// only record a version whose exact words the person was actually shown,
	// and a stale one means the text changed under them - the wizard
	// refetches and shows the new words rather than silently upgrading the
	// agreement.
	_, currentVersion, err := a.currentConsent(ctx)
	if err != nil {
		return api.InterviewSession{}, err
	}
	if selection.Recording.ConsentVersion != currentVersion {
		return api.InterviewSession{}, api.Invalid("recording.consent_version", "CONSENT_STALE",
			"The consent text has changed since it was shown. Review the current text and choose again.")
	}

	// The advert rides the session config, which is what composition pins and
	// what a replay resolves. Stored rather than looked up later because a
	// person may edit or delete the description afterwards, and a rehearsal
	// has to stay explicable: a reviewer asking why a question was asked needs
	// the words the interview was actually prepared against.
	settings := map[string]any{
		"discipline": selection.Discipline,
		"role":       selection.Role,
		"shape":      selection.Shape,
		"minutes":    selection.Minutes,
		"persona":    selection.Persona,
	}
	if selection.JobDescription != "" {
		settings["job_description"] = selection.JobDescription
	}
	// Personal requirements are pinned into the config for the same
	// reason: the config is what composition pins into the bundle, and a
	// requirement edited after this moment is a new version for the next
	// session rather than a change to what this one looks for.
	pinned, err := a.chosenRequirements(ctx, userID, selection.RequirementIDs)
	if err != nil {
		return api.InterviewSession{}, err
	}
	if len(pinned) > 0 {
		settings["requirements"] = pinned
	}
	config, err := json.Marshal(settings)
	if err != nil {
		return api.InterviewSession{}, fmt.Errorf("encoding the selection: %w", err)
	}

	session := interview.Session{
		ID:          id.New().String(),
		Mode:        "practice",
		CandidateID: userID,
		// The blueprint is the shape's plan artifact: what composition will
		// resolve and pin. The full selection rides the bundle through the
		// session's own config.
		BlueprintID:         "plan/" + selection.Shape,
		Config:              config,
		RecordingPreference: selection.Recording.Preference,
		ConsentVersion:      selection.Recording.ConsentVersion,
	}
	actor := interview.Actor{ID: userID, Type: "user"}
	if err := a.sessions.Create(ctx, session, actor); err != nil {
		return api.InterviewSession{}, err
	}

	// Straight into composing: creation IS the request to compose, and a
	// draft that waited for a second command would be a state the wizard
	// has no button for. The workflow itself starts from the created event
	// in the worker, so a crash between here and there retries from the
	// outbox rather than losing the composition.
	created, err := a.sessions.Get(ctx, session.ID, session.Mode, session.CandidateID, "")
	if err != nil {
		return api.InterviewSession{}, err
	}
	composing, err := a.sessions.Transition(ctx, created, interview.StateComposing, interview.Effects{}, actor)
	if err != nil {
		return api.InterviewSession{}, err
	}

	return api.InterviewSession{
		ID: composing.ID, Mode: composing.Mode, State: string(composing.State),
		Config:              selection,
		Requirements:        pinnedRequirementsOf(composing.Config),
		RecordingPreference: composing.RecordingPreference,
		ConsentVersion:      composing.ConsentVersion,
		CreatedAt:           composing.CreatedAt,
	}, nil
}

// GetPractice reads one practice session under its owner's scope. Absence
// and somebody else's session answer identically, because the store's own
// scoping makes the row not exist for anyone but the owner.
func (a interviewAdapter) GetPractice(ctx context.Context, userID, sessionID string) (api.InterviewSession, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.InterviewSession{}, err
	}
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.InterviewSession{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.InterviewSession{}, err
	}

	var selection api.InterviewSelection
	var config struct {
		Discipline string `json:"discipline"`
		Role       string `json:"role"`
		Shape      string `json:"shape"`
		Minutes    int    `json:"minutes"`
		Persona    string `json:"persona"`
	}
	if err := json.Unmarshal(session.Config, &config); err == nil {
		selection = api.InterviewSelection{
			Discipline: config.Discipline, Role: config.Role,
			Shape: config.Shape, Minutes: config.Minutes, Persona: config.Persona,
		}
	}

	view := api.InterviewSession{
		ID: session.ID, Mode: session.Mode, State: string(session.State),
		Config:              selection,
		RecordingPreference: session.RecordingPreference,
		ConsentVersion:      session.ConsentVersion,
		FailureCode:         session.FailureCode,
		ConnectionEpoch:     session.ConnectionEpoch,
		AcceptedSequence:    session.AcceptedSequence,
		RedoOf:              redoOfView(session.Config),
		Requirements:        pinnedRequirementsOf(session.Config),
		Adjustments: &api.SessionAdjustments{
			Captions: session.Adjustments.Captions, PushToTalk: session.Adjustments.PushToTalk,
			ExtraTime: session.Adjustments.ExtraTime,
		},
		CreatedAt: session.CreatedAt,
	}
	// The durable receipt rides the session once sealed, so the complete
	// screen survives navigation: the same GET answers it forever.
	switch session.State {
	case interview.StateFinalizing, interview.StateEvaluating,
		interview.StateReviewReady, interview.StateEvaluationFailed, interview.StateArchived:
		receipt, err := a.completer.SealOf(ctx, sessionID, "practice", userID, "")
		if err == nil {
			view.Seal = &api.SealView{
				SealedAt:    receipt.SealedAt,
				MediaStatus: receipt.MediaStatus,
				Warnings:    receipt.Warnings,
				SealedBy:    string(receipt.SealedBy),
			}
		}
	}
	return view, nil
}

// CreateRedo creates the retake session for one of the owner's answers,
// translating each refusal onto the wire's stable codes.
func (a interviewAdapter) CreateRedo(ctx context.Context, userID, sessionID string, sequence int) (api.InterviewSession, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.InterviewSession{}, err
	}
	parent, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.InterviewSession{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.InterviewSession{}, err
	}
	created, err := a.sessions.CreateRedo(ctx, a.events, parent, sequence, interview.Actor{ID: userID, Type: "user"})
	switch {
	case errors.Is(err, interview.ErrRedoNotAllowed):
		return api.InterviewSession{}, &api.StartRefusedError{Code: "REDO_NOT_ALLOWED",
			Message: "This session does not offer a redo: only a practice session with results does."}
	case errors.Is(err, interview.ErrRedoExists):
		return api.InterviewSession{}, &api.StartRefusedError{Code: "REDO_EXISTS",
			Message: "This answer has already been redone; one retake per question."}
	case errors.Is(err, interview.ErrRedoTurnUnknown):
		return api.InterviewSession{}, &api.StartRefusedError{Code: "REDO_TURN_UNKNOWN",
			Message: "That turn is not one of your answers in this session."}
	case err != nil:
		return api.InterviewSession{}, err
	}
	return a.GetPractice(ctx, userID, created.ID)
}

// redoOfView reads a session config's retake origin, nil when none.
func redoOfView(config json.RawMessage) *api.RedoOfView {
	var parsed struct {
		RedoOf *interview.RedoOf `json:"redo_of"`
	}
	if err := json.Unmarshal(config, &parsed); err != nil || parsed.RedoOf == nil {
		return nil
	}
	return &api.RedoOfView{SessionID: parsed.RedoOf.SessionID, Sequence: parsed.RedoOf.Sequence, Question: parsed.RedoOf.Question}
}

// MySessions answers the owner's whole practice history, newest first.
func (a interviewAdapter) MySessions(ctx context.Context, userID string) ([]api.InterviewSession, error) {
	sessions, err := a.sessions.ListMine(ctx, "practice", userID, "")
	if err != nil {
		return nil, err
	}
	views := make([]api.InterviewSession, 0, len(sessions))
	for _, session := range sessions {
		// The owner scope lists the candidate's screening sessions as well,
		// and a practice history that showed them would link each to
		// practice pages that refuse it (IAM-06). Screening is the
		// invitation surface's to show.
		if session.Mode != "practice" {
			continue
		}
		var config struct {
			Discipline string `json:"discipline"`
			Role       string `json:"role"`
			Shape      string `json:"shape"`
			Minutes    int    `json:"minutes"`
			Persona    string `json:"persona"`
		}
		_ = json.Unmarshal(session.Config, &config)
		views = append(views, api.InterviewSession{
			ID: session.ID, Mode: session.Mode, State: string(session.State),
			Config: api.InterviewSelection{
				Discipline: config.Discipline, Role: config.Role,
				Shape: config.Shape, Minutes: config.Minutes, Persona: config.Persona,
			},
			RecordingPreference: session.RecordingPreference,
			ConsentVersion:      session.ConsentVersion,
			FailureCode:         session.FailureCode,
			ConnectionEpoch:     session.ConnectionEpoch,
			AcceptedSequence:    session.AcceptedSequence,
			CreatedAt:           session.CreatedAt,
		})
	}
	return views, nil
}

// selectionErrors maps the catalogue's refusals onto the API's validation
// error, every field at once.
func selectionErrors(catalogue catalog.Catalogue, selection api.InterviewSelection) *api.ValidationError {
	refusals := catalogue.Validate(catalog.Selection{
		Discipline: selection.Discipline,
		Role:       selection.Role,
		Shape:      selection.Shape,
		Minutes:    selection.Minutes,
		Persona:    selection.Persona,
	})
	if len(refusals) == 0 {
		return nil
	}
	fields := make([]api.FieldError, 0, len(refusals))
	for _, refusal := range refusals {
		fields = append(fields, api.FieldError{
			Field: refusal.Field, Code: refusal.Code, Message: refusal.Message,
		})
	}
	return &api.ValidationError{Fields: fields}
}
