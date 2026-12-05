package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	platformconfig "github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

// The interview creation surface: CAT-04's server half. The wizard's
// filtering is a courtesy; what these tests hold is that the session's user
// is the only possible owner, the selection reaches the port whole, a
// catalogue refusal comes back field by field, and screening cannot be
// asked for at all - the contract's enum is the refusal.

type fakeInterviews struct {
	// briefEngine is the engine-comparison arm the fake brief carries.
	briefEngine    string
	verdicts       []api.InsightFeedbackInput
	givenFeedback  []api.InsightVerdictView
	created        api.InterviewSession
	started        api.StartedInterview
	resumed        api.ResumedInterview
	ack            api.ControlAck
	ingested       []api.ControlEventIn
	epoch          int
	replayed       []api.ControlEventOut
	transcript     api.TranscriptView
	result         api.EvaluationResultView
	review         api.ReviewView
	receipt        api.CompletionReceiptView
	outcome        api.ProposalOutcomeView
	proposed       api.ProposalIn
	directiveState api.DirectiveStateView
	heard          string
	consent        api.PracticeConsent
	err            error
	selection      *api.InterviewSelection
	users          []string
	recording      api.RecordingView
	outcomes       []api.SessionRequirementOutcomeView
	erased         api.PracticeErasedView
	confidence     api.ConfidenceView
	adjustments    *api.SessionAdjustments
	improvement    bool
	rated          []string
}

func (f *fakeInterviews) RequirementOutcomes(_ context.Context, userID, _ string) ([]api.SessionRequirementOutcomeView, error) {
	f.users = append(f.users, userID)
	return f.outcomes, f.err
}

func (f *fakeInterviews) CreatePractice(_ context.Context, userID string, selection api.InterviewSelection) (api.InterviewSession, error) {
	f.users = append(f.users, userID)
	f.selection = &selection
	return f.created, f.err
}

func (f *fakeInterviews) PracticeConsent(_ context.Context) (api.PracticeConsent, error) {
	return f.consent, f.err
}

func (f *fakeInterviews) GetPractice(_ context.Context, userID, sessionID string) (api.InterviewSession, error) {
	f.users = append(f.users, userID+":"+sessionID)
	return f.created, f.err
}

func (f *fakeInterviews) StartPractice(_ context.Context, userID, sessionID string, adjustments *api.SessionAdjustments, improvement bool) (api.StartedInterview, error) {
	f.users = append(f.users, "start:"+userID+":"+sessionID)
	f.adjustments = adjustments
	f.improvement = improvement
	return f.started, f.err
}

func (f *fakeInterviews) ResumePractice(_ context.Context, userID, sessionID string) (api.ResumedInterview, error) {
	f.users = append(f.users, "resume:"+userID+":"+sessionID)
	return f.resumed, f.err
}

func (f *fakeInterviews) IngestEvents(_ context.Context, userID, sessionID string, epoch int, events []api.ControlEventIn) (api.ControlAck, error) {
	f.users = append(f.users, "ingest:"+userID+":"+sessionID)
	f.ingested = events
	f.epoch = epoch
	return f.ack, f.err
}

func (f *fakeInterviews) ReplayEvents(_ context.Context, userID, sessionID string, afterEpoch, afterSequence int) ([]api.ControlEventOut, error) {
	f.users = append(f.users, "replay:"+userID+":"+sessionID)
	return f.replayed, f.err
}

func (f *fakeInterviews) DeletePractice(_ context.Context, userID, sessionID string) (api.PracticeErasedView, error) {
	f.users = append(f.users, "erase:"+userID+":"+sessionID)
	return f.erased, f.err
}

func (f *fakeInterviews) StartScreening(_ context.Context, userID, sessionID string) (api.StartedInterview, error) {
	f.users = append(f.users, "screening-start:"+userID+":"+sessionID)
	return f.started, f.err
}

func (f *fakeInterviews) ResumeScreening(_ context.Context, userID, sessionID string) (api.ResumedInterview, error) {
	f.users = append(f.users, "screening-resume:"+userID+":"+sessionID)
	return f.resumed, f.err
}

func (f *fakeInterviews) IngestScreeningEvents(_ context.Context, userID, sessionID string, epoch int, events []api.ControlEventIn) (api.ControlAck, error) {
	f.users = append(f.users, "screening-ingest:"+userID+":"+sessionID)
	f.ingested = events
	f.epoch = epoch
	return f.ack, f.err
}

func (f *fakeInterviews) ReplayScreeningEvents(_ context.Context, userID, sessionID string, afterEpoch, afterSequence int) ([]api.ControlEventOut, error) {
	f.users = append(f.users, fmt.Sprintf("screening-replay:%s:%s:%d:%d", userID, sessionID, afterEpoch, afterSequence))
	return f.replayed, f.err
}

func (f *fakeInterviews) CompleteScreening(_ context.Context, userID, sessionID string, epoch, finalSequence int) (api.CompletionReceiptView, error) {
	f.users = append(f.users, fmt.Sprintf("screening-complete:%s:%s:%d:%d", userID, sessionID, epoch, finalSequence))
	return f.receipt, f.err
}

func (f *fakeInterviews) Transcript(_ context.Context, userID, sessionID string) (api.TranscriptView, error) {
	f.users = append(f.users, "transcript:"+userID+":"+sessionID)
	return f.transcript, f.err
}

func (f *fakeInterviews) Recording(_ context.Context, userID, sessionID string) (api.RecordingView, error) {
	f.users = append(f.users, "recording:"+userID+":"+sessionID)
	return f.recording, f.err
}

func (f *fakeInterviews) Results(_ context.Context, userID, sessionID string) (api.EvaluationResultView, error) {
	f.users = append(f.users, "results:"+userID+":"+sessionID)
	return f.result, f.err
}

func (f *fakeInterviews) Brief(_ context.Context, sessionID, candidateID string) (api.BriefView, error) {
	f.users = append(f.users, "brief:"+candidateID+":"+sessionID)
	if f.err != nil {
		return api.BriefView{}, f.err
	}
	return api.BriefView{
		SessionID: sessionID, Minutes: 25,
		PersonaName: "Ama", PersonaStyle: "Warm and structured", PersonaAbout: "Gentle.",
		RoleTitle: "Senior Backend Engineer", Competencies: []string{"Systems design"},
		Plan:   json.RawMessage(`{"stages":["intro","core","close"]}`),
		Engine: f.briefEngine,
	}, nil
}

func (f *fakeInterviews) IngestServiceEvents(_ context.Context, sessionID, candidateID string, events []api.ControlEventIn) (api.ControlAck, error) {
	f.users = append(f.users, "service:"+candidateID+":"+sessionID)
	f.ingested = events
	return f.ack, f.err
}

func (f *fakeInterviews) EndAsService(_ context.Context, sessionID, candidateID, reason string) (api.CompletionReceiptView, error) {
	f.users = append(f.users, "end:"+candidateID+":"+sessionID+":"+reason)
	if f.err != nil {
		return api.CompletionReceiptView{}, f.err
	}
	return f.receipt, nil
}

func (f *fakeInterviews) ControllerContext(_ context.Context, sessionID, candidateID string) (map[string]any, error) {
	f.users = append(f.users, "context:"+candidateID+":"+sessionID)
	if f.err != nil {
		return nil, f.err
	}
	return map[string]any{"schema_version": "controller-context-1", "stage_id": "competencies"}, nil
}

func (f *fakeInterviews) SubmitProposal(_ context.Context, sessionID, candidateID string, proposal api.ProposalIn) (api.ProposalOutcomeView, error) {
	f.users = append(f.users, "proposal:"+candidateID+":"+sessionID+":"+proposal.Action)
	f.proposed = proposal
	if f.err != nil {
		return api.ProposalOutcomeView{}, f.err
	}
	return f.outcome, nil
}

func (f *fakeInterviews) ReportSpeech(_ context.Context, sessionID, candidateID, directiveID, event, heardText string) (api.DirectiveStateView, error) {
	f.users = append(f.users, "speech:"+candidateID+":"+sessionID+":"+directiveID+":"+event)
	f.heard = heardText
	if f.err != nil {
		return api.DirectiveStateView{}, f.err
	}
	return f.directiveState, nil
}

func (f *fakeInterviews) MySessions(_ context.Context, userID string) ([]api.InterviewSession, error) {
	f.users = append(f.users, "list:"+userID)
	if f.err != nil {
		return nil, f.err
	}
	return []api.InterviewSession{f.created}, nil
}

func (f *fakeInterviews) CreateRedo(_ context.Context, userID, sessionID string, sequence int) (api.InterviewSession, error) {
	f.users = append(f.users, fmt.Sprintf("redo:%s:%s:%d", userID, sessionID, sequence))
	if f.err != nil {
		return api.InterviewSession{}, f.err
	}
	created := f.created
	created.RedoOf = &api.RedoOfView{SessionID: sessionID, Sequence: sequence, Question: "Tell me about it"}
	return created, nil
}

func (f *fakeInterviews) DeliveryBaseline(_ context.Context, userID string) (api.BaselineView, error) {
	f.users = append(f.users, "baseline:"+userID)
	return api.BaselineView{
		BaselineVersion: "baseline-1", SessionsMeasured: 6, MinimumSessions: 5, Ready: true,
		Ranges: map[string][2]float64{"words_per_minute": {130, 170}},
		Note:   "These ranges are guidance about you, not a target: there is no correct speaking rate.",
	}, nil
}

func (f *fakeInterviews) Delivery(_ context.Context, userID, sessionID string) (api.DeliveryAnalysisView, error) {
	f.users = append(f.users, "delivery:"+userID+":"+sessionID)
	if f.err != nil {
		return api.DeliveryAnalysisView{}, f.err
	}
	return api.DeliveryAnalysisView{
		Feedback:  f.givenFeedback,
		SessionID: sessionID, Status: "not_assessable", Warnings: []string{"AUDIO_CLIPPED"},
		CalculationVersion: "articulation-features-v1", PolicyVersion: "articulation-practice-v1",
		Analysis:  json.RawMessage(`{"profile":{"dimensions":{"pace":{"level":"solid"}}}}`),
		CreatedAt: time.Date(2026, 8, 27, 16, 0, 0, 0, time.UTC),
	}, nil
}

func (f *fakeInterviews) Review(_ context.Context, userID, sessionID string) (api.ReviewView, error) {
	f.users = append(f.users, "review:"+userID+":"+sessionID)
	return f.review, f.err
}

func (f *fakeInterviews) RecordInsightFeedback(_ context.Context, userID, sessionID string, verdict api.InsightFeedbackInput) error {
	f.users = append(f.users, fmt.Sprintf("feedback:%s:%s:%s:%s:%t",
		userID, sessionID, verdict.Kind, verdict.Key, verdict.Helpful))
	f.verdicts = append(f.verdicts, verdict)
	return f.err
}

func (f *fakeInterviews) CompleteInterview(_ context.Context, userID, sessionID string, epoch, finalSequence int) (api.CompletionReceiptView, error) {
	f.users = append(f.users, fmt.Sprintf("complete:%s:%s:%d:%d", userID, sessionID, epoch, finalSequence))
	return f.receipt, f.err
}

func serveInterviews(t *testing.T, interviews *fakeInterviews, adjust ...func(*api.ServerConfig)) http.Handler {
	t.Helper()
	config := api.ServerConfig{
		AgentToken: "agent-secret-agent-secret",
		Identity:   &fakeIdentity{principal: api.Principal{UserID: "00000000-0000-7000-8000-0000000000f9"}},
		Candidates: &fakeCandidates{},
		Documents:  &fakeDocuments{},
		Catalog:    &fakeCatalog{},
		Interviews: interviews,
		Members:    &fakeMembers{},
		Billing:    &fakeBilling{},
		Settings:   &stubSettings{}, DataRequests: &stubDataRequests{},
		Invitations: defaultStubInvitations(), ScreeningInvitations: defaultStubScreening(), CandidateAccommodations: defaultStubScreening(), ReInvitations: defaultStubInvitations(), Requirements: defaultStubRequirements(), RecruiterAccommodations: defaultStubInvitations(), Recruiting: &stubRecruiting{},
		SensitiveReads: &recordingAuditor{},
		Progression:    &stubProgression{}, Goals: &stubGoals{}, PersonalRequirements: &stubPersonalRequirements{}, EvidenceBank: &stubEvidenceBank{}, ImprovementConsents: &stubImprovementConsents{},
		Environment: platformconfig.EnvironmentLocal,
	}
	for _, one := range adjust {
		one(&config)
	}
	handler, err := api.NewServer(config)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	return handler
}

const validCreate = `{"mode":"practice","discipline":"software-engineering","role":"rl_swe","shape":"shape_technical","minutes":40,"persona":"per_ravi",` +
	`"recording":{"preference":"transcript_only","consent_version":"1.0.0"}}`

func TestCreatingAnInterviewNeedsASession(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{})

	response := post(t, handler, "/api/v1/interviews", validCreate)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("no session got %d, want 401", response.Code)
	}
}

func TestTheSelectionReachesThePortUnderTheSessionsOwnUser(t *testing.T) {
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "composing",
		Config: api.InterviewSelection{
			Discipline: "software-engineering", Role: "rl_swe",
			Shape: "shape_technical", Minutes: 40, Persona: "per_ravi",
			Recording: api.RecordingConsent{Preference: "transcript_only", ConsentVersion: "1.0.0"},
		},
		RecordingPreference: "transcript_only", ConsentVersion: "1.0.0",
		CreatedAt: time.Date(2026, 8, 25, 10, 0, 0, 0, time.UTC),
	}}
	handler := serveInterviews(t, interviews)

	response := post(t, handler, "/api/v1/interviews", validCreate, sessionCookie())
	if response.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	if interviews.selection == nil || interviews.selection.Persona != "per_ravi" || interviews.selection.Minutes != 40 {
		t.Fatalf("the selection arrived as %+v", interviews.selection)
	}
	if interviews.selection.Recording.Preference != "transcript_only" ||
		interviews.selection.Recording.ConsentVersion != "1.0.0" {
		t.Fatalf("the recording choice arrived as %+v", interviews.selection.Recording)
	}
	if interviews.users[0] != "00000000-0000-7000-8000-0000000000f9" {
		t.Fatalf("the port saw user %s", interviews.users[0])
	}

	var body struct {
		State  string `json:"state"`
		Config struct {
			Shape string `json:"shape"`
		} `json:"config"`
		RecordingPreference string `json:"recording_preference"`
		ConsentVersion      string `json:"consent_version"`
	}
	decodeInto(t, response, &body)
	if body.State != "composing" || body.Config.Shape != "shape_technical" {
		t.Fatalf("body = %+v", body)
	}
	if body.RecordingPreference != "transcript_only" || body.ConsentVersion != "1.0.0" {
		t.Fatalf("the session does not answer what it keeps: %+v", body)
	}
}

func TestScreeningCannotBeAskedForAtAll(t *testing.T) {
	// The third box, at its strongest: the contract has no screening value to
	// send. The refusal is the enum, before any handler runs.
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)

	response := post(t, handler, "/api/v1/interviews",
		`{"mode":"screening","discipline":"software-engineering","role":"rl_swe","shape":"shape_technical","minutes":40,"persona":"per_ravi",`+
			`"recording":{"preference":"transcript_only","consent_version":"1.0.0"}}`,
		sessionCookie())

	if response.Code != http.StatusBadRequest {
		t.Fatalf("screening got %d, want 400", response.Code)
	}
	if interviews.selection != nil {
		t.Fatal("the screening request reached the port")
	}
}

func TestACatalogueRefusalComesBackFieldByField(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{err: &api.ValidationError{Fields: []api.FieldError{
		{Field: "shape", Code: "SHAPE_NOT_OFFERED", Message: "The chosen role does not offer that interview shape."},
		{Field: "minutes", Code: "DURATION_NOT_OFFERED", Message: "That interview shape does not run at that length."},
	}}})

	response := post(t, handler, "/api/v1/interviews", validCreate, sessionCookie())
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Error struct {
			FieldErrors []struct {
				Field string `json:"field"`
				Code  string `json:"code"`
			} `json:"field_errors"`
		} `json:"error"`
	}
	decodeInto(t, response, &body)
	if len(body.Error.FieldErrors) != 2 || body.Error.FieldErrors[0].Field != "shape" || body.Error.FieldErrors[1].Code != "DURATION_NOT_OFFERED" {
		t.Fatalf("field errors = %+v", body.Error.FieldErrors)
	}
}

func TestTheConsentTextIsServedWithItsVersion(t *testing.T) {
	interviews := &fakeInterviews{consent: api.PracticeConsent{
		Version: "1.0.0", Title: "What we keep from this session",
		Statements: []string{"practice only"},
		AudioAndTranscript: api.ConsentChoiceView{
			Label: "The audio and the transcript", Explanation: "replay and delivery",
		},
		TranscriptOnly: api.ConsentChoiceView{
			Label: "The transcript only", Explanation: "audio discarded",
			Forfeits: []string{"Replay of this session", "Delivery measurement for this session"},
		},
	}}
	handler := serveInterviews(t, interviews)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/interviews/practice-consent", nil)
	request.AddCookie(sessionCookie())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	var body struct {
		Version string `json:"version"`
		Choices struct {
			TranscriptOnly struct {
				Forfeits []string `json:"forfeits"`
			} `json:"transcript_only"`
		} `json:"choices"`
	}
	decodeInto(t, response, &body)
	if body.Version != "1.0.0" {
		t.Fatalf("version = %q", body.Version)
	}
	// The second criterion at the wire: the forfeits travel by name.
	if len(body.Choices.TranscriptOnly.Forfeits) != 2 {
		t.Fatalf("forfeits = %v", body.Choices.TranscriptOnly.Forfeits)
	}
}

func TestARecordingPreferenceOutsideTheEnumIsRefused(t *testing.T) {
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)

	response := post(t, handler, "/api/v1/interviews",
		`{"mode":"practice","discipline":"software-engineering","role":"rl_swe","shape":"shape_technical","minutes":40,"persona":"per_ravi",`+
			`"recording":{"preference":"everything_forever","consent_version":"1.0.0"}}`,
		sessionCookie())

	if response.Code != http.StatusBadRequest {
		t.Fatalf("an unknown preference got %d, want 400", response.Code)
	}
	if interviews.selection != nil {
		t.Fatal("the unknown preference reached the port")
	}
}

func TestASessionIsReadableByItsOwnerAlone(t *testing.T) {
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "ready",
		Config: api.InterviewSelection{
			Discipline: "software-engineering", Role: "rl_swe",
			Shape: "shape_technical", Minutes: 40, Persona: "per_ravi",
		},
		RecordingPreference: "audio_and_transcript", ConsentVersion: "1.0.0",
		CreatedAt: time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC),
	}}
	handler := serveInterviews(t, interviews)

	request := httptest.NewRequest(http.MethodGet,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1", nil)
	request.AddCookie(sessionCookie())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	// The session's owner reached the port beside the id: the port decides
	// visibility from both, so somebody else's session is a 404, not a leak.
	if interviews.users[0] != "00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1" {
		t.Fatalf("the port saw %s", interviews.users[0])
	}

	var body struct {
		State  string `json:"state"`
		Config struct {
			Persona string `json:"persona"`
		} `json:"config"`
		RecordingPreference string `json:"recording_preference"`
	}
	decodeInto(t, response, &body)
	if body.State != "ready" || body.Config.Persona != "per_ravi" || body.RecordingPreference != "audio_and_transcript" {
		t.Fatalf("body = %+v", body)
	}
}

func TestSomebodyElsesSessionIsNotFound(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{err: api.ErrSessionMissing})

	request := httptest.NewRequest(http.MethodGet,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1", nil)
	request.AddCookie(sessionCookie())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404: %s", response.Code, response.Body)
	}
}

func TestStartAnswersWithTheScopedGrant(t *testing.T) {
	expires := time.Date(2026, 8, 26, 12, 2, 0, 0, time.UTC)
	interviews := &fakeInterviews{started: api.StartedInterview{
		Session: api.InterviewSession{
			ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "connecting",
			Config:              api.InterviewSelection{Discipline: "d", Role: "r", Shape: "s", Minutes: 40, Persona: "p"},
			RecordingPreference: "audio_and_transcript", ConsentVersion: "1.0.0",
			CreatedAt: time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC),
		},
		Realtime: api.RoomGrantView{
			URL: "wss://rtc.local", Room: "00000000-0000-7000-8000-0000000000e1",
			Token: "tok-1", ExpiresAt: expires,
		},
		Timing: api.TimingPolicyView{
			PolicyVersion: 1, ReconnectGraceSeconds: 120, MaxOverrunSeconds: 300,
		},
	}}
	handler := serveInterviews(t, interviews)

	response := doJSON(t, handler, http.MethodPost,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/start", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	var body struct {
		Session struct {
			State string `json:"state"`
		} `json:"session"`
		Realtime struct {
			URL   string `json:"url"`
			Room  string `json:"room"`
			Token string `json:"token"`
		} `json:"realtime"`
		Timing struct {
			PolicyVersion         int `json:"policy_version"`
			ReconnectGraceSeconds int `json:"reconnect_grace_seconds"`
			MaxOverrunSeconds     int `json:"max_overrun_seconds"`
		} `json:"timing"`
	}
	decodeInto(t, response, &body)
	if body.Session.State != "connecting" || body.Realtime.Token != "tok-1" ||
		body.Realtime.Room != "00000000-0000-7000-8000-0000000000e1" {
		t.Fatalf("body = %+v", body)
	}
	// SES-05: the grace window arrives from the server's versioned policy,
	// never from a constant compiled into the client.
	if body.Timing.PolicyVersion != 1 || body.Timing.ReconnectGraceSeconds != 120 || body.Timing.MaxOverrunSeconds != 300 {
		t.Fatalf("timing = %+v", body.Timing)
	}
	if interviews.users[0] != "start:00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1" {
		t.Fatalf("the port saw %v", interviews.users)
	}
}

func TestStartCarriesThePrepareScreensChoicesToThePort(t *testing.T) {
	// PRO-01: what the candidate chose on the prepare screen reaches the
	// session, and the session answers with what it will run with.
	interviews := &fakeInterviews{started: api.StartedInterview{
		Session: api.InterviewSession{
			ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "connecting",
			RecordingPreference: "transcript_only", ConsentVersion: "1.0.0",
			Adjustments: &api.SessionAdjustments{Captions: true, ExtraTime: true},
		},
	}}
	handler := serveInterviews(t, interviews)

	response := doJSON(t, handler, http.MethodPost,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/start",
		`{"adjustments":{"captions":true,"push_to_talk":false,"extra_time":true},"improvement_consent":true}`, sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	want := api.SessionAdjustments{Captions: true, ExtraTime: true}
	if interviews.adjustments == nil || *interviews.adjustments != want {
		t.Fatalf("the port saw %+v, want %+v", interviews.adjustments, want)
	}
	if !interviews.improvement {
		t.Fatal("the improvement consent the candidate gave did not reach the port")
	}
	var body struct {
		Session struct {
			Adjustments *struct {
				Captions   bool `json:"captions"`
				PushToTalk bool `json:"push_to_talk"`
				ExtraTime  bool `json:"extra_time"`
			} `json:"adjustments"`
		} `json:"session"`
	}
	decodeInto(t, response, &body)
	if body.Session.Adjustments == nil || !body.Session.Adjustments.Captions ||
		body.Session.Adjustments.PushToTalk || !body.Session.Adjustments.ExtraTime {
		t.Fatalf("adjustments on the wire = %+v", body.Session.Adjustments)
	}
}

func TestAStartWithoutChoicesRecordsNone(t *testing.T) {
	// A start with no body is the unadjusted interview, and the port is
	// told nothing was chosen rather than handed a zero it would record.
	interviews := &fakeInterviews{started: api.StartedInterview{
		Session: api.InterviewSession{
			ID: "00000000-0000-7000-8000-0000000000e1", Mode: "screening", State: "connecting",
			RecordingPreference: "transcript_only", ConsentVersion: "1.0.0",
		},
	}}
	handler := serveInterviews(t, interviews)

	response := doJSON(t, handler, http.MethodPost,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/start", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if interviews.adjustments != nil {
		t.Fatalf("the port saw %+v, want nil", interviews.adjustments)
	}
	if interviews.improvement {
		t.Fatal("a start without a body consented to improvement use")
	}
	if strings.Contains(response.Body.String(), `"adjustments"`) {
		t.Fatalf("a session with no adjustments named some: %s", response.Body)
	}
}

func TestEachStartRefusalKeepsItsCodeOnTheWire(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&api.StartRefusedError{Code: "SESSION_EXPIRED", Message: "m"}, "SESSION_EXPIRED"},
		{&api.StartRefusedError{Code: "SESSION_ALREADY_STARTED", Message: "m"}, "SESSION_ALREADY_STARTED"},
		{&api.StartRefusedError{Code: "SESSION_NOT_READY", Message: "m"}, "SESSION_NOT_READY"},
		{&api.StartRefusedError{Code: "QUOTA_EXHAUSTED", Message: "m"}, "QUOTA_EXHAUSTED"},
	}
	for _, test := range cases {
		handler := serveInterviews(t, &fakeInterviews{err: test.err})

		response := doJSON(t, handler, http.MethodPost,
			"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/start", "", sessionCookie())
		if response.Code != http.StatusConflict {
			t.Errorf("%s answered %d, want 409", test.want, response.Code)
			continue
		}
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		decodeInto(t, response, &body)
		if body.Error.Code != test.want {
			t.Errorf("code = %q, want %q", body.Error.Code, test.want)
		}
	}
}

func TestResumeAnswersWithTheRecoveryCursor(t *testing.T) {
	expires := time.Date(2026, 8, 26, 12, 8, 0, 0, time.UTC)
	interviews := &fakeInterviews{resumed: api.ResumedInterview{
		Session: api.InterviewSession{
			ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "reconnecting",
			ConnectionEpoch: 2, AcceptedSequence: 0,
			CreatedAt: time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC),
		},
		Realtime: api.RoomGrantView{
			URL: "wss://rtc.local", Room: "00000000-0000-7000-8000-0000000000e1",
			Token: "tok-2", ExpiresAt: expires,
		},
		Timing: api.TimingPolicyView{
			PolicyVersion: 1, ReconnectGraceSeconds: 120, MaxOverrunSeconds: 300,
		},
		Recovery: api.RecoveryView{
			PreviousEpoch: 1, AcceptedSequence: 2, Missing: [][2]int{{3, 3}},
		},
	}}
	handler := serveInterviews(t, interviews)

	response := doJSON(t, handler, http.MethodPost,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/resume", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	var body struct {
		Session struct {
			State string `json:"state"`
		} `json:"session"`
		Realtime struct {
			Token string `json:"token"`
			Room  string `json:"room"`
		} `json:"realtime"`
		Timing struct {
			ReconnectGraceSeconds int `json:"reconnect_grace_seconds"`
		} `json:"timing"`
		Recovery struct {
			PreviousEpoch    int `json:"previous_epoch"`
			AcceptedSequence int `json:"accepted_sequence"`
			Missing          []struct {
				From int `json:"from"`
				To   int `json:"to"`
			} `json:"missing"`
		} `json:"recovery"`
	}
	decodeInto(t, response, &body)
	// The recovery cursor is the answer's whole point: the epoch the tab
	// must speak now, what the last one durably holds, and the exact gaps
	// still owed for resend.
	if body.Recovery.PreviousEpoch != 1 || body.Recovery.AcceptedSequence != 2 {
		t.Fatalf("recovery = %+v", body.Recovery)
	}
	if len(body.Recovery.Missing) != 1 || body.Recovery.Missing[0].From != 3 || body.Recovery.Missing[0].To != 3 {
		t.Fatalf("missing = %+v", body.Recovery.Missing)
	}
	if body.Realtime.Token != "tok-2" || body.Timing.ReconnectGraceSeconds != 120 {
		t.Fatalf("body = %+v: the fresh grant and the stamped policy ride the answer", body)
	}
	if interviews.users[0] != "resume:00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1" {
		t.Fatalf("the port saw %v", interviews.users)
	}
}

func TestEachResumeRefusalKeepsItsCodeOnTheWire(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&api.StartRefusedError{Code: "SESSION_NOT_RESUMABLE", Message: "m"}, "SESSION_NOT_RESUMABLE"},
		{&api.StartRefusedError{Code: "GRACE_EXPIRED", Message: "m"}, "GRACE_EXPIRED"},
		{&api.StartRefusedError{Code: "EPOCH_STALE", Message: "m"}, "EPOCH_STALE"},
	}
	for _, test := range cases {
		handler := serveInterviews(t, &fakeInterviews{err: test.err})

		response := doJSON(t, handler, http.MethodPost,
			"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/resume", "", sessionCookie())
		if response.Code != http.StatusConflict {
			t.Errorf("%s answered %d, want 409", test.want, response.Code)
			continue
		}
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		decodeInto(t, response, &body)
		if body.Error.Code != test.want {
			t.Errorf("code = %q, want %q", body.Error.Code, test.want)
		}
	}
}

func TestControlEventsRoundTripThroughTheWire(t *testing.T) {
	interviews := &fakeInterviews{ack: api.ControlAck{
		Epoch: 1, Accepted: 2,
		Missing:  [][2]int{{3, 3}},
		Outcomes: []api.ControlOutcome{{EventID: "00000000-0000-7000-8000-0000000000ee", Status: "accepted"}},
	}}
	handler := serveInterviews(t, interviews)

	response := doJSON(t, handler, http.MethodPost,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/events",
		`{"connection_epoch":1,"events":[{"event_id":"00000000-0000-7000-8000-0000000000ee","sequence":4,"type":"transcript.segment.final","payload":{"text":"hi"},"occurred_at":"2026-08-26T12:00:00Z"}]}`,
		sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if interviews.epoch != 1 || len(interviews.ingested) != 1 || interviews.ingested[0].Sequence != 4 {
		t.Fatalf("the port saw epoch %d events %+v", interviews.epoch, interviews.ingested)
	}

	var body struct {
		AcceptedSequence int `json:"accepted_sequence"`
		Missing          []struct {
			From int `json:"from"`
			To   int `json:"to"`
		} `json:"missing"`
	}
	decodeInto(t, response, &body)
	if body.AcceptedSequence != 2 || len(body.Missing) != 1 || body.Missing[0].From != 3 {
		t.Fatalf("ack = %+v", body)
	}
}

func TestAStaleEpochAnswers409WithItsName(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{
		err: &api.StartRefusedError{Code: "EPOCH_STALE", Message: "superseded"},
	})

	response := doJSON(t, handler, http.MethodPost,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/events",
		`{"connection_epoch":1,"events":[]}`, sessionCookie())
	if response.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409", response.Code)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	decodeInto(t, response, &body)
	if body.Error.Code != "EPOCH_STALE" {
		t.Fatalf("code = %q", body.Error.Code)
	}
}

func TestTheTranscriptCarriesProvenanceAcrossTheWire(t *testing.T) {
	interviews := &fakeInterviews{transcript: api.TranscriptView{
		Segments: []api.TranscriptSegmentView{
			{
				Epoch: 1, Sequence: 2, Type: "transcript.segment.final",
				Speaker: "candidate", Text: "I lead the migration",
				StartMs: 5000, EndMs: 8000, Confidence: 0.81,
				Words:      []api.TranscriptWordView{{Word: "lead", StartMs: 5500, EndMs: 5900, Confidence: 0.7}},
				Superseded: true, CorrectedBySequence: 3,
			},
			{
				Epoch: 1, Sequence: 3, Type: "transcript.segment.corrected",
				Speaker: "candidate", Text: "I led the migration",
				StartMs: 5000, EndMs: 8000, Confidence: 0.95, Supersedes: 2,
			},
		},
		OrphanCorrections: []int{9},
	}}
	handler := serveInterviews(t, interviews)

	response := doJSON(t, handler, http.MethodGet,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/transcript", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	var body struct {
		Segments []struct {
			Text                string `json:"text"`
			Superseded          bool   `json:"superseded"`
			CorrectedBySequence *int   `json:"corrected_by_sequence"`
			Supersedes          *int   `json:"supersedes"`
			Words               []struct {
				W       string `json:"w"`
				StartMs int    `json:"start_ms"`
			} `json:"words"`
		} `json:"segments"`
		OrphanCorrections []int `json:"orphan_corrections"`
	}
	decodeInto(t, response, &body)
	if len(body.Segments) != 2 {
		t.Fatalf("segments = %+v", body.Segments)
	}
	original, corrected := body.Segments[0], body.Segments[1]
	if !original.Superseded || original.CorrectedBySequence == nil || *original.CorrectedBySequence != 3 {
		t.Fatalf("original = %+v", original)
	}
	if corrected.Supersedes == nil || *corrected.Supersedes != 2 {
		t.Fatalf("corrected = %+v", corrected)
	}
	if len(original.Words) != 1 || original.Words[0].StartMs != 5500 {
		t.Fatalf("word timing = %+v", original.Words)
	}
	if len(body.OrphanCorrections) != 1 || body.OrphanCorrections[0] != 9 {
		t.Fatalf("orphans = %v", body.OrphanCorrections)
	}
}

func TestCompletionAnswersTheReceipt(t *testing.T) {
	interviews := &fakeInterviews{receipt: api.CompletionReceiptView{
		SessionID: "00000000-0000-7000-8000-0000000000e1", State: "evaluating",
		SealedEpoch: 1, SealedSequence: 5,
		Gaps:             [][2]int{{4, 4}},
		TranscriptDigest: "sha256:abc", BundleDigest: "sha256:def",
		MediaStatus: "missing", Warnings: []string{"MEDIA_MISSING", "SEQUENCE_GAPS_RECORDED"},
		SealedAt: time.Date(2026, 8, 26, 14, 0, 0, 0, time.UTC),
	}}
	handler := serveInterviews(t, interviews)

	response := doJSON(t, handler, http.MethodPost,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/complete",
		`{"connection_epoch":1,"final_sequence":5}`, sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if interviews.users[0] != "complete:00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1:1:5" {
		t.Fatalf("the port saw %v", interviews.users)
	}

	var body struct {
		State    string   `json:"state"`
		Warnings []string `json:"warnings"`
		Gaps     []struct {
			From int `json:"from"`
		} `json:"gaps"`
		MediaStatus string `json:"media_status"`
	}
	decodeInto(t, response, &body)
	if body.State != "evaluating" || body.MediaStatus != "missing" ||
		len(body.Warnings) != 2 || len(body.Gaps) != 1 || body.Gaps[0].From != 4 {
		t.Fatalf("receipt = %+v", body)
	}
}

// EVL-03's API surface: the insufficient-evidence outcome distinct on the
// wire, coverage named both ways, and nothing anywhere for silence to
// drag toward zero.

func resultFixture() api.EvaluationResultView {
	return api.EvaluationResultView{
		SessionID: "00000000-0000-7000-8000-0000000000e1",
		Rubric: api.RubricPinView{
			Reference: "rubric/practice-default", Version: "1.0.0", Digest: "sha256:abc",
		},
		AggregationVersion: "aggregate-1", ExtractionVersion: "evidence-1",
		ModelVersion: "none", PolicyVersion: "none",
		Competencies: []api.CompetencyResultView{
			{
				CompetencyID: "clinical-reasoning", Status: "unassessed", Confidence: "not_assessable",
				EvidenceCount: 1, Supporting: 1,
				EvidenceIDs: []string{"sp-1"},
				ReasonCodes: []string{"INSUFFICIENT_EVIDENCE"},
			},
			{
				CompetencyID: "never-raised", Status: "unassessed", Confidence: "not_assessable",
				ReasonCodes: []string{"NOT_DISCUSSED"},
			},
			{
				CompetencyID: "systems-design", Status: "assessed", Confidence: "high", Band: "strong",
				EvidenceCount: 4, Supporting: 4,
				EvidenceIDs: []string{"sp-2", "sp-3", "sp-4", "sp-5"},
				ReasonCodes: []string{}, BandSource: "aggregate-1",
			},
		},
		Evidence: []api.EvidenceSpanView{{
			ID: "sp-2", CompetencyID: "systems-design", Kind: "supporting",
			Quote: "we cut latency by 40 percent", SegmentSequence: 3,
			StartMs: 61_000, EndMs: 64_000,
		}},
		Contradictions: []api.ContradictionView{{
			Topic: []string{"migration", "payments", "team"},
			SideA: api.ContradictionSideView{
				SegmentSequence: 3, Quote: "I led the payments migration team of 5 engineers.",
				StartMs: 5000, EndMs: 9000,
			},
			SideB: api.ContradictionSideView{
				SegmentSequence: 5, Quote: "The payments migration team I led was 12 people.",
				StartMs: 15000, EndMs: 19000,
			},
		}},
		Delivery: api.DeliveryView{Status: "not_assessable", Warnings: []string{"AUDIO_CLIPPED"}},
		Omissions: []api.OmissionView{
			{Stage: "articulation", Reason: "BUDGET_EXHAUSTED", Retryable: false},
			{Stage: "coaching", Reason: "FAILURE_CODE_PROVIDER_TIMEOUT", Retryable: true},
		},
		CoverageReached:     []string{"clinical-reasoning", "systems-design"},
		CoverageNotReached:  []string{"never-raised"},
		CoveredCompetencies: 2, TotalCompetencies: 3,
		ResultDigest: "sha256:def", Warnings: []string{},
		CreatedAt: time.Date(2026, 8, 26, 15, 0, 0, 0, time.UTC),
	}
}

func TestResultsNeedASession(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{})

	response := get(t, handler, "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("no session got %d, want 401", response.Code)
	}
}

func TestResultsKeepUnassessedApartFromPoorOnTheWire(t *testing.T) {
	interviews := &fakeInterviews{result: resultFixture()}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	var body struct {
		Rubric struct {
			Reference string `json:"reference"`
			Version   string `json:"version"`
			Digest    string `json:"digest"`
		} `json:"rubric"`
		ModelVersion string `json:"model_version"`
		Competencies []struct {
			CompetencyID string   `json:"competency_id"`
			Status       string   `json:"status"`
			Confidence   string   `json:"confidence"`
			Band         *string  `json:"band"`
			EvidenceIDs  []string `json:"evidence_ids"`
			ReasonCodes  []string `json:"reason_codes"`
		} `json:"competencies"`
		Coverage struct {
			Reached    []string `json:"reached"`
			NotReached []string `json:"not_reached"`
		} `json:"coverage"`
		Evidence []struct {
			Quote   string `json:"quote"`
			StartMs int    `json:"start_ms"`
		} `json:"evidence"`
	}
	decodeInto(t, response, &body)

	if body.Rubric.Reference != "rubric/practice-default" || body.Rubric.Digest != "sha256:abc" {
		t.Fatalf("the pin is not echoed: %+v", body.Rubric)
	}
	if body.ModelVersion != "none" {
		t.Fatalf("model_version = %q, want the honest none", body.ModelVersion)
	}
	byID := map[string]struct {
		CompetencyID string   `json:"competency_id"`
		Status       string   `json:"status"`
		Confidence   string   `json:"confidence"`
		Band         *string  `json:"band"`
		EvidenceIDs  []string `json:"evidence_ids"`
		ReasonCodes  []string `json:"reason_codes"`
	}{}
	for _, c := range body.Competencies {
		byID[c.CompetencyID] = c
	}
	thin := byID["clinical-reasoning"]
	if thin.Status != "unassessed" || thin.Band != nil {
		t.Fatalf("insufficient evidence must be its own state with no band: %+v", thin)
	}
	if thin.Confidence != "not_assessable" {
		t.Fatalf("unassessed confidence = %q, want not_assessable, never low", thin.Confidence)
	}
	if len(thin.ReasonCodes) != 1 || thin.ReasonCodes[0] != "INSUFFICIENT_EVIDENCE" {
		t.Fatalf("reasons = %v", thin.ReasonCodes)
	}
	silent := byID["never-raised"]
	if len(silent.ReasonCodes) != 1 || silent.ReasonCodes[0] != "NOT_DISCUSSED" {
		t.Fatalf("an unreached competency must say NOT_DISCUSSED: %+v", silent)
	}
	assessed := byID["systems-design"]
	if assessed.Status != "assessed" || assessed.Band == nil || *assessed.Band != "strong" {
		t.Fatalf("assessed = %+v", assessed)
	}
	if assessed.Confidence != "high" || len(assessed.EvidenceIDs) != 4 {
		t.Fatalf("confidence/evidence = %q/%v", assessed.Confidence, assessed.EvidenceIDs)
	}
	if !reflect.DeepEqual(body.Coverage.Reached, []string{"clinical-reasoning", "systems-design"}) ||
		!reflect.DeepEqual(body.Coverage.NotReached, []string{"never-raised"}) {
		t.Fatalf("coverage = %+v", body.Coverage)
	}
	if len(body.Evidence) != 1 || body.Evidence[0].Quote != "we cut latency by 40 percent" ||
		body.Evidence[0].StartMs != 61_000 {
		t.Fatalf("evidence = %+v", body.Evidence)
	}

	// The third box on the wire: no overall or averaged number exists for
	// unassessed to be zero in.
	var raw map[string]any
	decodeInto(t, response, &raw)
	for _, forbidden := range []string{"overall", "overall_band", "score", "overall_score"} {
		if _, present := raw[forbidden]; present {
			t.Fatalf("the result carries %q; any overall number would need a rule for unassessed", forbidden)
		}
	}
}

func TestResultsBeforeEvaluationSayNotReadyByName(t *testing.T) {
	interviews := &fakeInterviews{err: api.ErrResultNotReady}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	if response.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409", response.Code)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	decodeInto(t, response, &body)
	if body.Error.Code != "RESULT_NOT_READY" {
		t.Fatalf("code = %q", body.Error.Code)
	}
}

func TestSomeoneElsesResultsDoNotExist(t *testing.T) {
	interviews := &fakeInterviews{err: api.ErrSessionMissing}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	if response.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", response.Code)
	}
}

func TestContradictionsArriveWithBothSidesAndTheFraming(t *testing.T) {
	// EVL-04's surface: both sides quoted with timestamps, and the neutral
	// copy shipped by the server so no consumer can drop it.
	interviews := &fakeInterviews{result: resultFixture()}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	var body struct {
		Contradictions []struct {
			Topic []string `json:"topic"`
			SideA struct {
				SegmentSequence int    `json:"segment_sequence"`
				Quote           string `json:"quote"`
				StartMs         int    `json:"start_ms"`
				EndMs           int    `json:"end_ms"`
			} `json:"side_a"`
			SideB struct {
				SegmentSequence int    `json:"segment_sequence"`
				Quote           string `json:"quote"`
				StartMs         int    `json:"start_ms"`
				EndMs           int    `json:"end_ms"`
			} `json:"side_b"`
		} `json:"contradictions"`
		Framing struct {
			Unverified     string `json:"unverified"`
			Contradictions string `json:"contradictions"`
		} `json:"framing"`
	}
	decodeInto(t, response, &body)

	if len(body.Contradictions) != 1 {
		t.Fatalf("contradictions = %+v", body.Contradictions)
	}
	pair := body.Contradictions[0]
	if pair.SideA.Quote == "" || pair.SideB.Quote == "" {
		t.Fatalf("a side arrived unquoted: %+v", pair)
	}
	if pair.SideA.StartMs != 5000 || pair.SideB.EndMs != 19000 {
		t.Fatalf("timestamps did not survive: %+v", pair)
	}
	if !strings.Contains(body.Framing.Unverified, "does not mean") {
		t.Fatalf("the unverified framing does not disclaim: %q", body.Framing.Unverified)
	}
	if body.Framing.Contradictions == "" {
		t.Fatal("the contradiction framing is missing")
	}
	// Neutral on the wire: the whole response carries no judgment words.
	serialized := strings.ToLower(response.Body.String())
	for _, forbidden := range []string{"honest", "integrity", "credib", "lying", "deceit", "decept"} {
		if strings.Contains(serialized, forbidden) {
			t.Fatalf("the response contains %q", forbidden)
		}
	}
}

// PRC-02's surface: the rewrite arrives as typed parts so a placeholder
// can never render as a fact, and a coaching failure is a stated absence
// with the evaluation intact, not an error.

func TestTheReviewArrivesWithTypedRewriteParts(t *testing.T) {
	interviews := &fakeInterviews{review: api.ReviewView{
		SessionID:         "00000000-0000-7000-8000-0000000000e1",
		CoachingVersion:   "coaching-1",
		CoachingAvailable: true,
		Answers: []api.AnswerCoachingView{{
			Sequence:  5,
			Strengths: []api.CoachingPointView{},
			Gaps: []api.CoachingPointView{{
				Statement: "This is a claim about yourself with nothing a listener could check.",
				Quote:     "I am usually good at tradeoffs.",
			}},
			Rewrite: []api.RewritePartView{
				{Kind: "quote", Text: "I am usually good at tradeoffs."},
				{Kind: "placeholder", Text: "[Which project or moment shows this? Name it, and what happened.]"},
			},
		}},
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/review", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}

	var body struct {
		CoachingAvailable bool `json:"coaching_available"`
		Answers           []struct {
			Sequence int `json:"sequence"`
			Gaps     []struct {
				Statement string `json:"statement"`
				Quote     string `json:"quote"`
			} `json:"gaps"`
			Rewrite []struct {
				Kind string `json:"kind"`
				Text string `json:"text"`
			} `json:"rewrite"`
		} `json:"answers"`
	}
	decodeInto(t, response, &body)
	if !body.CoachingAvailable || len(body.Answers) != 1 {
		t.Fatalf("body = %+v", body)
	}
	answer := body.Answers[0]
	if answer.Gaps[0].Quote != "I am usually good at tradeoffs." {
		t.Fatalf("the gap lost its quote: %+v", answer.Gaps)
	}
	if answer.Rewrite[0].Kind != "quote" || answer.Rewrite[1].Kind != "placeholder" {
		t.Fatalf("rewrite kinds = %+v", answer.Rewrite)
	}
}

// Who arranged each rewrite is on the wire, and an adapter that says nothing
// is read as the floor: a model's arrangement is never claimed by default.
func TestEachRewriteSaysWhoArrangedIt(t *testing.T) {
	interviews := &fakeInterviews{review: api.ReviewView{
		SessionID: "00000000-0000-7000-8000-0000000000e1", CoachingVersion: "coaching-2",
		CoachingAvailable: true,
		Answers: []api.AnswerCoachingView{
			{Sequence: 3, RewriteSource: "model", Rewrite: []api.RewritePartView{{Kind: "quote", Text: "x"}}},
			{Sequence: 5},
		},
	}}
	response := get(t, serveInterviews(t, interviews),
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/review", sessionCookie())
	var body struct {
		Answers []struct {
			RewriteSource string `json:"rewrite_source"`
		} `json:"answers"`
	}
	decodeInto(t, response, &body)
	if body.Answers[0].RewriteSource != "model" || body.Answers[1].RewriteSource != "floor" {
		t.Fatalf("sources = %+v", body.Answers)
	}
}

func TestACoachingFailureIsAStatedAbsenceNotAnError(t *testing.T) {
	interviews := &fakeInterviews{review: api.ReviewView{
		SessionID:         "00000000-0000-7000-8000-0000000000e1",
		CoachingVersion:   "coaching-1",
		CoachingAvailable: false,
		Note:              "Coaching could not be derived for this session. Your evaluation is complete and unaffected.",
		Answers:           []api.AnswerCoachingView{},
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/review", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("a coaching failure must not fail the request: %d", response.Code)
	}
	var body struct {
		CoachingAvailable bool    `json:"coaching_available"`
		Note              *string `json:"note"`
	}
	decodeInto(t, response, &body)
	if body.CoachingAvailable || body.Note == nil || *body.Note == "" {
		t.Fatalf("the absence is not stated: %+v", body)
	}
}

func TestReviewBeforeEvaluationSaysNotReady(t *testing.T) {
	interviews := &fakeInterviews{err: api.ErrResultNotReady}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/review", sessionCookie())
	if response.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409", response.Code)
	}
}

func TestTheSessionListAnswersUnderTheCallersOwnUser(t *testing.T) {
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "expired",
		Config:              api.InterviewSelection{Discipline: "d", Role: "r", Shape: "s", Minutes: 40, Persona: "p"},
		RecordingPreference: "transcript_only", ConsentVersion: "1.0.0",
		CreatedAt: time.Date(2026, 8, 27, 10, 0, 0, 0, time.UTC),
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler, "/api/v1/me/sessions", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Sessions []struct {
			State string `json:"state"`
		} `json:"sessions"`
	}
	decodeInto(t, response, &body)
	// An expired session is history, not a hidden row.
	if len(body.Sessions) != 1 || body.Sessions[0].State != "expired" {
		t.Fatalf("sessions = %+v", body.Sessions)
	}
	if interviews.users[0] != "list:00000000-0000-7000-8000-0000000000f9" {
		t.Fatalf("the port saw %v", interviews.users)
	}
}

// The agent's internal ingest (ADR-0019): a service credential, never a
// person's session; sequences are the server's to assign.

const serviceBatch = `{"candidate_id":"00000000-0000-7000-8000-0000000000f9",` +
	`"events":[{"event_id":"00000000-0000-7000-8000-0000000000a1","type":"turn.boundary",` +
	`"occurred_at":"2026-08-27T12:00:00Z"}]}`

func serviceRequest(t *testing.T, handler http.Handler, token string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost,
		"/api/v1/internal/interviews/00000000-0000-7000-8000-0000000000e1/events",
		strings.NewReader(serviceBatch))
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestTheInternalIngestRefusesWithoutTheServiceToken(t *testing.T) {
	interviews := &fakeInterviews{ack: api.ControlAck{Epoch: 1, Accepted: 1}}
	handler := serveInterviews(t, interviews)

	if response := serviceRequest(t, handler, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("no token got %d, want 401", response.Code)
	}
	if response := serviceRequest(t, handler, "wrong-secret-wrong-secret"); response.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token got %d, want 401", response.Code)
	}
	if len(interviews.users) != 0 {
		t.Fatalf("the port was reached without a credential: %v", interviews.users)
	}
}

func TestASessionCookieIsNotAServiceCredential(t *testing.T) {
	// A person's session must never open the internal surface, however
	// valid: the two credentials are different kinds of authority.
	interviews := &fakeInterviews{ack: api.ControlAck{Epoch: 1, Accepted: 1}}
	handler := serveInterviews(t, interviews)

	request := httptest.NewRequest(http.MethodPost,
		"/api/v1/internal/interviews/00000000-0000-7000-8000-0000000000e1/events",
		strings.NewReader(serviceBatch))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(sessionCookie())
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("a session cookie opened the internal surface: %d", recorder.Code)
	}
}

func TestTheInternalIngestLandsUnderTheCandidateTheAgentHeard(t *testing.T) {
	interviews := &fakeInterviews{ack: api.ControlAck{
		Epoch: 2, Accepted: 4,
		Outcomes: []api.ControlOutcome{{EventID: "00000000-0000-7000-8000-0000000000a1", Status: "accepted"}},
	}}
	handler := serveInterviews(t, interviews)

	response := serviceRequest(t, handler, "agent-secret-agent-secret")
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		ConnectionEpoch  int `json:"connection_epoch"`
		AcceptedSequence int `json:"accepted_sequence"`
	}
	decodeInto(t, response, &body)
	if body.ConnectionEpoch != 2 || body.AcceptedSequence != 4 {
		t.Fatalf("ack = %+v", body)
	}
	if interviews.users[0] != "service:00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1" {
		t.Fatalf("the port saw %v", interviews.users)
	}
	// No sequence travels from the agent: the server's to assign.
	if len(interviews.ingested) != 1 || interviews.ingested[0].Sequence != 0 {
		t.Fatalf("ingested = %+v", interviews.ingested)
	}
}

// ICT-10: the interviewer's own ending, with no browser involved.
const serviceEnd = `{"candidate_id":"00000000-0000-7000-8000-0000000000f9","reason":"interviewer"}`

func endRequest(t *testing.T, handler http.Handler, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost,
		"/api/v1/internal/interviews/00000000-0000-7000-8000-0000000000e1/end",
		strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestTheInterviewerCanEndAnInterviewWithoutTheBrowser(t *testing.T) {
	// The point of the endpoint. An interview that could only be ended by
	// the browser could not be ended once the browser had gone, which is
	// exactly the session that most needs ending.
	interviews := &fakeInterviews{receipt: api.CompletionReceiptView{
		SessionID: "00000000-0000-7000-8000-0000000000e1", State: "evaluating",
		SealedEpoch: 1, SealedSequence: 7, TranscriptDigest: "sha256:abc",
		MediaStatus: "none_by_choice",
	}}
	handler := serveInterviews(t, interviews)

	response := endRequest(t, handler, "agent-secret-agent-secret", serviceEnd)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		SealedSequence   int    `json:"sealed_sequence"`
		TranscriptDigest string `json:"transcript_digest"`
	}
	decodeInto(t, response, &body)
	if body.SealedSequence != 7 || body.TranscriptDigest != "sha256:abc" {
		t.Fatalf("receipt = %+v", body)
	}
	// The reason travels, because which ending it was is what the record
	// cannot reconstruct afterwards.
	if interviews.users[0] != "end:00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1:interviewer" {
		t.Fatalf("the port saw %v", interviews.users)
	}
}

func TestTheEndingSurfaceIsClosedWithoutTheServiceToken(t *testing.T) {
	// A surface that can end anybody's interview, so a wrong token and a
	// missing one answer the same 401 and reveal nothing about which.
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)

	for name, token := range map[string]string{
		"no token":    "",
		"wrong token": "not-the-agent-token-at-all",
	} {
		t.Run(name, func(t *testing.T) {
			if response := endRequest(t, handler, token, serviceEnd); response.Code != http.StatusUnauthorized {
				t.Fatalf("status %d", response.Code)
			}
			if len(interviews.users) != 0 {
				t.Fatalf("the port was reached anyway: %v", interviews.users)
			}
		})
	}
}

func TestAnEndingWithNoReasonIsRefusedBeforeTheHandler(t *testing.T) {
	// The reason is required by the contract, so the generated validation
	// refuses it: an ending nobody can attribute is one the record cannot
	// explain later.
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)

	response := endRequest(t, handler, "agent-secret-agent-secret",
		`{"candidate_id":"00000000-0000-7000-8000-0000000000f9"}`)
	if response.Code == http.StatusOK {
		t.Fatalf("an ending with no reason was accepted: %s", response.Body)
	}
}

func TestTheBriefIsServedOnlyToTheServiceToken(t *testing.T) {
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)
	path := "/api/v1/internal/interviews/00000000-0000-7000-8000-0000000000e1/brief" +
		"?candidate_id=00000000-0000-7000-8000-0000000000f9"

	unauthenticated := get(t, handler, path)
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("no token got %d", unauthenticated.Code)
	}

	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("Authorization", "Bearer agent-secret-agent-secret")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	var body struct {
		Minutes int `json:"minutes"`
		Persona struct {
			Name string `json:"name"`
		} `json:"persona"`
		Role struct {
			Competencies []string `json:"competencies"`
		} `json:"role"`
		Plan map[string]any `json:"plan"`
	}
	decodeInto(t, recorder, &body)
	if body.Minutes != 25 || body.Persona.Name != "Ama" || len(body.Role.Competencies) != 1 || body.Plan["stages"] == nil {
		t.Fatalf("brief = %+v", body)
	}
	if interviews.users[len(interviews.users)-1] != "brief:00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1" {
		t.Fatalf("the port saw %v", interviews.users)
	}
}

func TestANotAssessableDeliverySaysItIsNotALowResult(t *testing.T) {
	interviews := &fakeInterviews{result: resultFixture()}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Delivery struct {
			Status   string   `json:"status"`
			Warnings []string `json:"warnings"`
			Note     string   `json:"note"`
		} `json:"delivery"`
		Competencies []struct {
			Band *string `json:"band"`
		} `json:"competencies"`
	}
	decodeInto(t, response, &body)
	if body.Delivery.Status != "not_assessable" || body.Delivery.Warnings[0] != "AUDIO_CLIPPED" {
		t.Fatalf("delivery = %+v", body.Delivery)
	}
	if !strings.Contains(body.Delivery.Note, "not a low result") ||
		!strings.Contains(body.Delivery.Note, "not affected any score") {
		t.Fatalf("the note does not say the one thing it must: %q", body.Delivery.Note)
	}
	// And the content evaluation on the same response is untouched by it.
	assessed := 0
	for _, competency := range body.Competencies {
		if competency.Band != nil {
			assessed++
		}
	}
	if assessed != 1 {
		t.Fatalf("delivery status altered the content bands: %d assessed", assessed)
	}
}

func TestTheDeliveryBlockCarriesNoAggregateScore(t *testing.T) {
	// ART-03's second box on the wire: the delivery block is status,
	// warnings and the note - no field a total could live in.
	interviews := &fakeInterviews{result: resultFixture()}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	var body struct {
		Delivery map[string]any `json:"delivery"`
	}
	decodeInto(t, response, &body)
	for key := range body.Delivery {
		switch key {
		case "status", "warnings", "note":
		default:
			t.Fatalf("delivery carries %q; a delivery score is forbidden anywhere", key)
		}
	}
}

func TestTheDeliveryEndpointServesTheAnalysisAndTheStatement(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{})

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/delivery", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Status   string         `json:"status"`
		Note     string         `json:"note"`
		Analysis map[string]any `json:"analysis"`
	}
	decodeInto(t, response, &body)
	if body.Status != "not_assessable" || !strings.Contains(body.Note, "not a low result") {
		t.Fatalf("body = %+v", body)
	}
	if body.Analysis["profile"] == nil {
		t.Fatal("the analysis document did not arrive")
	}

	notReady := serveInterviews(t, &fakeInterviews{err: api.ErrDeliveryNotReady})
	if response := get(t, notReady,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/delivery", sessionCookie()); response.Code != http.StatusConflict {
		t.Fatalf("not ready = %d, want 409", response.Code)
	}
}

func TestTheBaselineIsTheCallersOwnWithItsGuidanceNote(t *testing.T) {
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)

	response := get(t, handler, "/api/v1/me/delivery-baseline", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Ready  bool `json:"ready"`
		Ranges map[string]struct {
			Low  float64 `json:"low"`
			High float64 `json:"high"`
		} `json:"ranges"`
		Note string `json:"note"`
	}
	decodeInto(t, response, &body)
	if !body.Ready || body.Ranges["words_per_minute"].Low != 130 || !strings.Contains(body.Note, "no correct speaking rate") {
		t.Fatalf("body = %+v", body)
	}
	if interviews.users[0] != "baseline:00000000-0000-7000-8000-0000000000f9" {
		t.Fatalf("the port saw %v", interviews.users)
	}
}

func TestARedoIsANewSessionNamingItsOrigin(t *testing.T) {
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e2", Mode: "practice", State: "draft",
		Config:              api.InterviewSelection{Discipline: "d", Role: "r", Shape: "s", Minutes: 5, Persona: "p"},
		RecordingPreference: "transcript_only", ConsentVersion: "1.0.0",
		CreatedAt: time.Date(2026, 8, 27, 18, 0, 0, 0, time.UTC),
	}}
	handler := serveInterviews(t, interviews)

	response := post(t, handler, "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/turns/3/redos", "", sessionCookie())
	if response.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		ID     string `json:"id"`
		RedoOf struct {
			SessionID string `json:"session_id"`
			Sequence  int    `json:"sequence"`
			Question  string `json:"question"`
		} `json:"redo_of"`
	}
	decodeInto(t, response, &body)
	if body.ID != "00000000-0000-7000-8000-0000000000e2" || body.RedoOf.SessionID != "00000000-0000-7000-8000-0000000000e1" || body.RedoOf.Sequence != 3 {
		t.Fatalf("body = %+v", body)
	}
	if interviews.users[0] != "redo:00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1:3" {
		t.Fatalf("the port saw %v", interviews.users)
	}

	refused := serveInterviews(t, &fakeInterviews{err: &api.StartRefusedError{Code: "REDO_EXISTS", Message: "once"}})
	response = post(t, refused, "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/turns/3/redos", "", sessionCookie())
	if response.Code != http.StatusConflict {
		t.Fatalf("a second redo answered %d, want 409", response.Code)
	}
}

func TestReplayAnswersTheTimelineAfterACursor(t *testing.T) {
	// The recovery read: a client that lost its place asks for everything
	// after the cursor it holds, and the cursor it asks with reaches the
	// port unchanged. Replaying from the same cursor must answer the same
	// events, which is what a client rebuilds itself on.
	interviews := &fakeInterviews{replayed: []api.ControlEventOut{
		{
			EventID: "00000000-0000-7000-8000-0000000000b1", Epoch: 1, Sequence: 4,
			Type: "turn.boundary", Payload: json.RawMessage(`{"speaker":"candidate"}`),
			OccurredAt: time.Date(2026, 8, 27, 13, 0, 0, 0, time.UTC),
		},
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/events?after_epoch=1&after_sequence=3",
		sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Events []struct {
			EventID  string         `json:"event_id"`
			Sequence int            `json:"sequence"`
			Type     string         `json:"type"`
			Payload  map[string]any `json:"payload"`
		} `json:"events"`
	}
	decodeInto(t, response, &body)
	if len(body.Events) != 1 || body.Events[0].Sequence != 4 || body.Events[0].Type != "turn.boundary" {
		t.Fatalf("events = %+v", body.Events)
	}
	if body.Events[0].Payload["speaker"] != "candidate" {
		t.Fatalf("the payload did not survive: %+v", body.Events[0].Payload)
	}
	if interviews.users[0] != "replay:00000000-0000-7000-8000-0000000000f9:00000000-0000-7000-8000-0000000000e1" {
		t.Fatalf("the port saw %v", interviews.users)
	}
}

func TestReplayNeedsASessionAndSurfacesARefusal(t *testing.T) {
	path := "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/events"
	if response := get(t, serveInterviews(t, &fakeInterviews{}), path); response.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", response.Code)
	}
	missing := serveInterviews(t, &fakeInterviews{err: api.ErrSessionMissing})
	if response := get(t, missing, path, sessionCookie()); response.Code != http.StatusNotFound {
		t.Fatalf("someone else's session = %d, want 404", response.Code)
	}
}

func TestTheSessionResponseCarriesItsCursorSealAndOrigin(t *testing.T) {
	// One read answers everything a screen needs about where a session
	// stands: the cursor completion would seal at, the durable receipt
	// once it has, and the answer it retakes when it is a redo. Each is
	// absent rather than zeroed when it does not apply.
	sealed := time.Date(2026, 8, 27, 14, 0, 0, 0, time.UTC)
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "review_ready",
		Config:              api.InterviewSelection{Discipline: "d", Role: "r", Shape: "s", Minutes: 5, Persona: "p"},
		RecordingPreference: "audio_and_transcript", ConsentVersion: "1.0.0",
		ConnectionEpoch:  2,
		AcceptedSequence: 9,
		Seal: &api.SealView{
			SealedAt: sealed, MediaStatus: "finalized", Warnings: []string{},
			SealedBy: "provider_failure",
		},
		RedoOf: &api.RedoOfView{
			SessionID: "00000000-0000-7000-8000-0000000000e0", Sequence: 3, Question: "Again please.",
		},
		CreatedAt: sealed,
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler, "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Cursor *struct {
			ConnectionEpoch  int `json:"connection_epoch"`
			AcceptedSequence int `json:"accepted_sequence"`
		} `json:"cursor"`
		Seal *struct {
			MediaStatus string   `json:"media_status"`
			Warnings    []string `json:"warnings"`
			SealedBy    string   `json:"sealed_by"`
		} `json:"seal"`
		RedoOf *struct {
			SessionID string `json:"session_id"`
			Sequence  int    `json:"sequence"`
		} `json:"redo_of"`
	}
	decodeInto(t, response, &body)
	if body.Cursor == nil || body.Cursor.ConnectionEpoch != 2 || body.Cursor.AcceptedSequence != 9 {
		t.Fatalf("cursor = %+v", body.Cursor)
	}
	if body.Seal == nil || body.Seal.MediaStatus != "finalized" || body.Seal.Warnings == nil {
		t.Fatalf("seal = %+v", body.Seal)
	}
	// How it ended, so the screen can tell a candidate whose interview broke
	// that it broke, rather than presenting it as one that finished.
	if body.Seal.SealedBy != "provider_failure" {
		t.Fatalf("sealed_by = %q", body.Seal.SealedBy)
	}
	if body.RedoOf == nil || body.RedoOf.Sequence != 3 {
		t.Fatalf("redo_of = %+v", body.RedoOf)
	}
}

func TestASessionThatHasNotStartedCarriesNoCursorOrSeal(t *testing.T) {
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "ready",
		Config:              api.InterviewSelection{Discipline: "d", Role: "r", Shape: "s", Minutes: 40, Persona: "p"},
		RecordingPreference: "transcript_only", ConsentVersion: "1.0.0",
		CreatedAt: time.Date(2026, 8, 27, 14, 0, 0, 0, time.UTC),
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler, "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1", sessionCookie())
	var body map[string]any
	decodeInto(t, response, &body)
	for _, absent := range []string{"cursor", "seal", "redo_of", "failure_code"} {
		if _, present := body[absent]; present {
			t.Fatalf("a session that has not started carries %q", absent)
		}
	}
}

func TestAnOmissionIsNamedWithWordsThatFitItsCause(t *testing.T) {
	// EVL-07 on the wire: a candidate is told what is missing, and the
	// two causes are told apart, because one is worth waiting for and the
	// other never will be.
	interviews := &fakeInterviews{result: resultFixture()}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Omissions []struct {
			Stage     string `json:"stage"`
			Reason    string `json:"reason"`
			Retryable bool   `json:"retryable"`
			Note      string `json:"note"`
		} `json:"omissions"`
		Competencies []struct {
			Band *string `json:"band"`
		} `json:"competencies"`
	}
	decodeInto(t, response, &body)

	if len(body.Omissions) != 2 {
		t.Fatalf("omissions = %+v", body.Omissions)
	}
	byStage := map[string]string{}
	retryable := map[string]bool{}
	for _, omission := range body.Omissions {
		byStage[omission.Stage] = omission.Note
		retryable[omission.Stage] = omission.Retryable
	}
	// The exhausted budget is final, and says so without promising a retry.
	if retryable["articulation"] || strings.Contains(byStage["articulation"], "retried") {
		t.Fatalf("an exhausted budget promised a retry: %q", byStage["articulation"])
	}
	if !strings.Contains(byStage["articulation"], "Delivery measurement") {
		t.Fatalf("the omission does not name what is missing: %q", byStage["articulation"])
	}
	// The retryable failure says to expect it, and neither blames the person.
	if !retryable["coaching"] || !strings.Contains(byStage["coaching"], "being retried") {
		t.Fatalf("a retryable omission did not say so: %q", byStage["coaching"])
	}
	for stage, note := range byStage {
		if !strings.Contains(note, "complete and unaffected") {
			t.Fatalf("%s does not say the results stand: %q", stage, note)
		}
	}

	// And the result above it is untouched by either.
	assessed := 0
	for _, competency := range body.Competencies {
		if competency.Band != nil {
			assessed++
		}
	}
	if assessed != 1 {
		t.Fatalf("an omission changed the competency results: %d assessed", assessed)
	}
}

// ART-09 at the edge: a verdict goes in, nothing comes back, and a screening
// session cannot carry one.

const feedbackPath = "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/delivery/feedback"

func TestAVerdictIsRecordedAndNothingIsReturned(t *testing.T) {
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)

	response := put(t, handler, feedbackPath,
		`{"insight_kind":"strength","insight_key":"precision","dimension":"precision","helpful":false}`,
		sessionCookie())

	// 204: the verdict is a report about the coaching, not a way to edit it,
	// and returning the coaching again would suggest otherwise.
	if response.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if body := response.Body.String(); body != "" {
		t.Fatalf("want an empty body, got %q", body)
	}
	if len(interviews.verdicts) != 1 {
		t.Fatalf("want one verdict recorded, got %d", len(interviews.verdicts))
	}
	got := interviews.verdicts[0]
	if got.Kind != "strength" || got.Key != "precision" || got.Helpful {
		t.Fatalf("the verdict did not arrive intact: %+v", got)
	}
}

func TestAScreeningSessionRefusesAVerdict(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{err: api.ErrFeedbackPracticeOnly})

	response := put(t, handler, feedbackPath,
		`{"insight_kind":"strength","insight_key":"precision","helpful":true}`, sessionCookie())

	if response.Code != http.StatusConflict {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if !strings.Contains(response.Body.String(), "FEEDBACK_PRACTICE_ONLY") {
		t.Fatalf("want the refusal named, got %s", response.Body)
	}
}

func TestAVerdictNeedsASession(t *testing.T) {
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews)

	response := put(t, handler, feedbackPath,
		`{"insight_kind":"strength","insight_key":"precision","helpful":true}`)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if len(interviews.verdicts) != 0 {
		t.Fatal("an unauthenticated request reached the flows")
	}
}

func TestTheDeliveryViewCarriesWhatTheCandidateAlreadySaid(t *testing.T) {
	interviews := &fakeInterviews{}
	interviews.givenFeedback = []api.InsightVerdictView{
		{Kind: "strength", Key: "precision", Dimension: "precision", Helpful: false},
	}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/delivery", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		InsightFeedback []struct {
			InsightKind string `json:"insight_kind"`
			InsightKey  string `json:"insight_key"`
			Helpful     bool   `json:"helpful"`
		} `json:"insight_feedback"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.InsightFeedback) != 1 || body.InsightFeedback[0].InsightKey != "precision" {
		t.Fatalf("the screen cannot tell which thumb is pressed: %+v", body.InsightFeedback)
	}
}

// A candidate who has answered nothing must read as an empty list rather than
// null, or the screen crashes on the person who has never pressed anything,
// which is most of them.
func TestNoVerdictsSerialiseAsAnEmptyList(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{})

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/delivery", sessionCookie())

	if !strings.Contains(response.Body.String(), `"insight_feedback":[]`) {
		t.Fatalf("want an empty list, got %s", response.Body)
	}
}

// Regression from the ART review: a delivery that will never arrive was
// answered as DELIVERY_NOT_READY, so the screen said measurement was still
// running forever and polled every five seconds for as long as it was open.
// The reason had been recorded and the candidate was never shown it.
func TestATerminalDeliveryOutcomeIsNotReportedAsPending(t *testing.T) {
	for _, outcome := range []struct {
		name string
		err  error
		code string
	}{
		{"omitted", api.ErrDeliveryOmitted, "DELIVERY_OMITTED"},
		{"failed", api.ErrDeliveryFailed, "DELIVERY_FAILED"},
	} {
		t.Run(outcome.name, func(t *testing.T) {
			handler := serveInterviews(t, &fakeInterviews{err: outcome.err})

			response := get(t, handler,
				"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/delivery", sessionCookie())

			if response.Code != http.StatusConflict {
				t.Fatalf("status %d: %s", response.Code, response.Body)
			}
			body := response.Body.String()
			if !strings.Contains(body, outcome.code) {
				t.Fatalf("want %s, got %s", outcome.code, body)
			}
			// Distinct from pending, or the screen cannot tell them apart and
			// polls a state that can never change its own answer.
			if strings.Contains(body, "DELIVERY_NOT_READY") {
				t.Fatalf("a terminal outcome answered as pending: %s", body)
			}
		})
	}
}

// The two terminal outcomes stay distinct, because they mean different things
// to a person: one is a decision about the session and the other is something
// that went wrong.
func TestAnOmissionAndAFailureAreDifferentAnswers(t *testing.T) {
	omitted := get(t, serveInterviews(t, &fakeInterviews{err: api.ErrDeliveryOmitted}),
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/delivery", sessionCookie())
	failed := get(t, serveInterviews(t, &fakeInterviews{err: api.ErrDeliveryFailed}),
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/delivery", sessionCookie())

	if omitted.Body.String() == failed.Body.String() {
		t.Fatal("an omission and a failure read the same to a candidate")
	}
	// Neither may read as a result about the candidate.
	for _, body := range []string{omitted.Body.String(), failed.Body.String()} {
		for _, forbidden := range []string{"score", "low", "poor"} {
			if strings.Contains(strings.ToLower(body), forbidden) {
				t.Fatalf("the message says %q, which reads as a result: %s", forbidden, body)
			}
		}
	}
}

// assessedResultFixture is the same result with an assessor's reasoning on
// it: the band placed against anchors, the per-criterion findings kept,
// and the questions the evidence could not settle.
func assessedResultFixture() api.EvaluationResultView {
	result := resultFixture()
	for i := range result.Competencies {
		if result.Competencies[i].CompetencyID != "systems-design" {
			continue
		}
		result.Competencies[i].BandSource = "assessor-model-1"
		result.Competencies[i].BandBasis = "Meets the strong anchor on two independent examples."
		result.Competencies[i].UnresolvedQuestions = []string{"How was the failover tested?"}
		result.Competencies[i].Criteria = []api.CriterionFindingView{
			{
				CriterionID: "tradeoffs", Status: "demonstrated", Band: "strong",
				SupportingEvidenceIDs: []string{"sp-2", "sp-3"},
				LimitingEvidenceIDs:   []string{},
				Basis:                 "Compared two designs against latency and cost.",
				HigherAnchorGap:       "No higher anchor exists.",
			},
			{
				CriterionID: "failure-modes", Status: "partially_demonstrated", Band: "solid",
				SupportingEvidenceIDs: []string{"sp-4"},
				LimitingEvidenceIDs:   []string{"sp-5"},
				Basis:                 "Named failover but not how it was verified.",
				HigherAnchorGap:       "Recovery testing was not evidenced.",
			},
		}
	}
	result.ModelVersion = "anthropic:claude-sonnet-5@rev"
	return result
}

type wireCompetency struct {
	CompetencyID string    `json:"competency_id"`
	Band         *string   `json:"band"`
	BandSource   *string   `json:"band_source"`
	BandBasis    *string   `json:"band_basis"`
	Questions    *[]string `json:"unresolved_questions"`
	Criteria     *[]struct {
		CriterionID           string   `json:"criterion_id"`
		Status                string   `json:"status"`
		Band                  *string  `json:"band"`
		SupportingEvidenceIDs []string `json:"supporting_evidence_ids"`
		LimitingEvidenceIDs   []string `json:"limiting_evidence_ids"`
		Basis                 string   `json:"basis"`
		HigherAnchorGap       string   `json:"higher_anchor_gap"`
	} `json:"criteria"`
}

func wireCompetencies(t *testing.T, response *httptest.ResponseRecorder) map[string]wireCompetency {
	t.Helper()
	var body struct {
		Competencies []wireCompetency `json:"competencies"`
	}
	decodeInto(t, response, &body)
	byID := map[string]wireCompetency{}
	for _, competency := range body.Competencies {
		byID[competency.CompetencyID] = competency
	}
	return byID
}

func TestAnAssessedBandCarriesItsReasoningAndSaysWhatPlacedIt(t *testing.T) {
	// ADR-0022: the band is a judgement against published anchors, and
	// what a practice candidate acts on is the gap to the next one.
	handler := serveInterviews(t, &fakeInterviews{result: assessedResultFixture()})

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	assessed := wireCompetencies(t, response)["systems-design"]

	if assessed.BandSource == nil || *assessed.BandSource != "assessor-model-1" {
		t.Fatalf("band_source = %v; a band that cannot say what placed it is not auditable", assessed.BandSource)
	}
	if assessed.BandBasis == nil || *assessed.BandBasis == "" {
		t.Fatal("an assessed band arrived with no reason for it")
	}
	if assessed.Criteria == nil || len(*assessed.Criteria) != 2 {
		t.Fatalf("criteria = %v", assessed.Criteria)
	}
	partial := (*assessed.Criteria)[1]
	if partial.Status != "partially_demonstrated" || partial.HigherAnchorGap == "" {
		t.Fatalf("the gap to the next anchor is missing: %+v", partial)
	}
	if len(partial.LimitingEvidenceIDs) != 1 {
		t.Fatalf("limiting evidence = %v", partial.LimitingEvidenceIDs)
	}
	if assessed.Questions == nil || len(*assessed.Questions) != 1 {
		t.Fatalf("unresolved questions = %v", assessed.Questions)
	}
}

func TestTheDeterministicFloorSaysSoAndOffersNoReasoningItDoesNotHave(t *testing.T) {
	// A result the arithmetic produced must never read as an assessed
	// one. It says what placed the band and carries no findings, rather
	// than carrying empty ones that would look like an assessor found
	// nothing.
	handler := serveInterviews(t, &fakeInterviews{result: resultFixture()})

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	assessed := wireCompetencies(t, response)["systems-design"]

	if assessed.BandSource == nil || *assessed.BandSource != "aggregate-1" {
		t.Fatalf("band_source = %v", assessed.BandSource)
	}
	if assessed.Criteria != nil || assessed.BandBasis != nil || assessed.Questions != nil {
		t.Fatalf("the floor offered reasoning it does not have: %+v", assessed)
	}
}

func TestAnUnassessedCompetencyKeepsTheFindingsThatSayWhatWouldResolveIt(t *testing.T) {
	// The law lowers a band and keeps the reasoning: a candidate whose
	// competency came out unassessed needs the findings most of all,
	// because they name the answer that was missing.
	result := assessedResultFixture()
	for i := range result.Competencies {
		if result.Competencies[i].CompetencyID != "systems-design" {
			continue
		}
		result.Competencies[i].Status = "unassessed"
		result.Competencies[i].Band = ""
		result.Competencies[i].BandSource = ""
		result.Competencies[i].Confidence = "not_assessable"
		result.Competencies[i].ReasonCodes = []string{"SUFFICIENCY_NOT_MET"}
	}
	handler := serveInterviews(t, &fakeInterviews{result: result})

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/results", sessionCookie())
	lowered := wireCompetencies(t, response)["systems-design"]

	if lowered.Band != nil || lowered.BandSource != nil {
		t.Fatalf("a lowered competency kept a band: %+v", lowered)
	}
	if lowered.Criteria == nil || len(*lowered.Criteria) != 2 {
		t.Fatal("the findings were dropped with the band")
	}
}

func TestARecordingIsServedAsLinksThatExpireAndNeverProxiedAudio(t *testing.T) {
	// ADR-0013: replay is a presigned GET of the artifact, two tracks
	// rather than a mix, and the server never carries the bytes.
	expires := time.Now().Add(30 * time.Minute).UTC().Truncate(time.Second)
	interviews := &fakeInterviews{recording: api.RecordingView{
		SessionID: "00000000-0000-7000-8000-0000000000e1",
		Status:    api.RecordingAvailable,
		Tracks: []api.RecordingTrackView{
			{Track: "candidate", URL: "https://store.example/c?sig=1", ExpiresAt: expires,
				MediaType: "audio/webm", SizeBytes: 240_000},
			{Track: "interviewer", URL: "https://store.example/i?sig=1", ExpiresAt: expires,
				MediaType: "audio/webm", SizeBytes: 180_000},
		},
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/recording", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
		Tracks []struct {
			Track     string `json:"track"`
			URL       string `json:"url"`
			MediaType string `json:"media_type"`
			SizeBytes *int   `json:"size_bytes"`
		} `json:"tracks"`
	}
	decodeInto(t, response, &body)

	if body.Status != "available" || len(body.Tracks) != 2 {
		t.Fatalf("body = %+v", body)
	}
	if body.Tracks[0].Track != "candidate" || body.Tracks[1].Track != "interviewer" {
		t.Fatalf("tracks = %+v", body.Tracks)
	}
	if body.Tracks[0].URL == "" || body.Tracks[0].MediaType != "audio/webm" {
		t.Fatalf("track = %+v", body.Tracks[0])
	}
	if body.Note == "" {
		t.Fatal("a recording arrived with no words about what it is")
	}
	// Not cached: a link that expires must not be stored by anything in
	// front of the browser.
	if response.Header().Get("Cache-Control") != api.NoStore {
		t.Fatalf("cache-control = %q", response.Header().Get("Cache-Control"))
	}
}

func TestTranscriptOnlySessionsSayNothingWasRecordedRatherThanUnavailable(t *testing.T) {
	// The consent text promised audio would never exist. "Unavailable"
	// would report keeping that promise as a fault.
	interviews := &fakeInterviews{recording: api.RecordingView{
		SessionID: "00000000-0000-7000-8000-0000000000e1",
		Status:    api.RecordingNotRecorded,
		Tracks:    []api.RecordingTrackView{},
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/recording", sessionCookie())
	var body struct {
		Status string     `json:"status"`
		Note   string     `json:"note"`
		Tracks []struct{} `json:"tracks"`
	}
	decodeInto(t, response, &body)

	if body.Status != "not_recorded" || len(body.Tracks) != 0 {
		t.Fatalf("body = %+v", body)
	}
	if !strings.Contains(body.Note, "no audio was ever recorded") {
		t.Fatalf("note = %q", body.Note)
	}
	if strings.Contains(strings.ToLower(body.Note), "unavailable") {
		t.Fatalf("a kept promise was reported as a fault: %q", body.Note)
	}
}

func TestAMissingTrackSaysTheResultsAreUnaffected(t *testing.T) {
	interviews := &fakeInterviews{recording: api.RecordingView{
		SessionID: "00000000-0000-7000-8000-0000000000e1",
		Status:    api.RecordingMissing,
		Tracks:    []api.RecordingTrackView{},
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler,
		"/api/v1/interviews/00000000-0000-7000-8000-0000000000e1/recording", sessionCookie())
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	decodeInto(t, response, &body)

	if body.Status != "missing" || !strings.Contains(body.Note, "complete and unaffected") {
		t.Fatalf("body = %+v", body)
	}
}

func TestReadingARecordingIsAnAuditedEvent(t *testing.T) {
	// authorization-model.md: reading transcript or audio is independently
	// authorized and audited. The contract declares it, and the middleware
	// reads that declaration, so this is one line in the document rather
	// than a call somebody has to remember to add.
	sensitive, err := api.SensitiveOperationsForTest()
	if err != nil {
		t.Fatalf("reading the contract: %v", err)
	}
	// The embedded contract carries the generated operation ids, which are
	// the Go method names rather than the document's camelCase spelling.
	if !sensitive["GetRecording"] {
		t.Fatal("reading a candidate's own voice is not declared an audited read")
	}
	if !sensitive["GetTranscript"] {
		t.Fatal("the transcript read stopped being audited")
	}
}

func TestASealFromBeforeOriginsWereRecordedSaysNothingAboutHowItEnded(t *testing.T) {
	// "unrecorded" is the database admitting it does not know. Passed to the
	// browser it would be a value every screen had to handle as though it
	// meant something, so it is left out.
	interviews := &fakeInterviews{created: api.InterviewSession{
		ID: "00000000-0000-7000-8000-0000000000e1", Mode: "practice", State: "review_ready",
		Config:              api.InterviewSelection{Discipline: "d", Role: "r", Shape: "s", Minutes: 5, Persona: "p"},
		RecordingPreference: "audio_and_transcript", ConsentVersion: "1.0.0",
		Seal: &api.SealView{
			SealedAt: time.Date(2026, 8, 27, 14, 0, 0, 0, time.UTC), MediaStatus: "finalized",
			Warnings: []string{}, SealedBy: "unrecorded",
		},
	}}
	handler := serveInterviews(t, interviews)

	response := get(t, handler, "/api/v1/interviews/00000000-0000-7000-8000-0000000000e1", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Seal map[string]any `json:"seal"`
	}
	decodeInto(t, response, &body)
	if _, present := body.Seal["sealed_by"]; present {
		t.Fatalf("an unrecorded origin reached the browser: %v", body.Seal)
	}
}

// ICT-21: the agent learns its arm from the brief, and only the server may
// decide it. Composed is said by absence, so every agent written before the
// comparison reads every ordinary brief exactly as it did.
func TestTheBriefCarriesTheStudyArmOnlyWhenOneWasAssigned(t *testing.T) {
	for _, c := range []struct {
		engine string
		want   any
	}{{"", nil}, {"composed", nil}, {"native", "native"}} {
		interviews := &fakeInterviews{briefEngine: c.engine}
		handler := serveInterviews(t, interviews)
		request := httptest.NewRequest(http.MethodGet,
			"/api/v1/internal/interviews/00000000-0000-7000-8000-0000000000e1/brief"+
				"?candidate_id=00000000-0000-7000-8000-0000000000f9", nil)
		request.Header.Set("Authorization", "Bearer agent-secret-agent-secret")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%q: status %d: %s", c.engine, recorder.Code, recorder.Body)
		}
		var body map[string]any
		decodeInto(t, recorder, &body)
		if body["engine"] != c.want {
			t.Fatalf("arm %q put engine = %v on the wire, want %v", c.engine, body["engine"], c.want)
		}
	}
}
