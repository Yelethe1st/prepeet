package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
)

// SEC-05's export, assembled.
//
// This is the one place every module that holds something about a person
// meets, which is why it is in the composition root: no module may read
// another's tables (ADR-0005), and an export is, by definition, all of them.
// Each section is read through the module's own store, as the person, so
// what is exported is exactly what the person could reach through the
// product, and nothing a tenant or an operator scope would add.
//
// Every section is read or the export fails. A copy that quietly lacked the
// sessions because one read failed would be answered as complete, and the
// person would have no way to know it was not. A failure leaves the request
// received, for the privacy team to work by hand (DEC-35).

// exportFormat names the shape, so a reader of a copy made today can tell
// it from one made after the shape changes.
const exportFormat = "prepeet-data-export/1"

type exportAssembler struct {
	identity *identity.Service
	profiles *candidate.Service
	// examples is the evidence bank, the person's own written-up examples.
	examples  *candidate.Store
	documents *candidate.Documents
	history   *progression.Store
	sessions  *interview.Store
	events    *interview.Events
	// practice and screening are the adapters the person's own pages use,
	// so a practice evaluation reads as the results page shows it and a
	// screening evaluation only at the level its campaign permits.
	practice   interviewAdapter
	screening  screeningAdapter
	recruiting *recruiting.Store
	requests   *privacy.Store
	now        func() time.Time
}

// The export's shape. Top-level sections carry stable snake_case names;
// deeper records are each module's own, written as that module keeps them,
// so nothing is summarised away on the way out.
type personExport struct {
	Format       string              `json:"format"`
	GeneratedAt  time.Time           `json:"generated_at"`
	Account      exportAccount       `json:"account"`
	Profile      candidate.Profile   `json:"profile"`
	EvidenceBank []candidate.Example `json:"evidence_bank"`
	// ImprovementConsents are the person's decisions about letting their
	// practice sessions be used to improve Prepeet, with each standing.
	ImprovementConsents []candidate.ImprovementConsent `json:"improvement_consents"`
	// RecordingConsents are what each practice session was consented to
	// keep, including sessions since deleted.
	RecordingConsents []candidate.RecordingConsent `json:"recording_consents"`
	Documents         []exportDocument             `json:"documents"`
	Practice          exportPractice               `json:"practice"`
	Screening         []exportScreening            `json:"screening"`
	DataRequests      []exportedRequest            `json:"data_requests"`
	NotIncluded       []string                     `json:"not_included"`
}

type exportAccount struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	GivenName     string `json:"given_name,omitempty"`
	FamilyName    string `json:"family_name,omitempty"`
}

type exportDocument struct {
	Document candidate.Document `json:"document"`
	Facts    []candidate.Fact   `json:"extracted_facts"`
}

type exportPractice struct {
	Sessions []exportSession            `json:"sessions"`
	History  progression.PrivateHistory `json:"history"`
}

type exportSession struct {
	ID                  string          `json:"id"`
	Mode                string          `json:"mode"`
	State               string          `json:"state"`
	CreatedAt           time.Time       `json:"created_at"`
	Configuration       json.RawMessage `json:"configuration,omitempty"`
	RecordingPreference string          `json:"recording_preference"`
	ConsentVersion      string          `json:"consent_version,omitempty"`
	// AccessibilityChoices are what the session ran with (PRO-01): the
	// person's own choice, so it is theirs to take away with the rest.
	AccessibilityChoices interview.Adjustments `json:"accessibility_choices"`
	Transcript           []exportLine          `json:"transcript"`
	// Evaluation is the practice result as the results page shows it, absent
	// while the session has none.
	Evaluation *api.EvaluationResultView `json:"evaluation,omitempty"`
}

type exportLine struct {
	Speaker    string `json:"speaker"`
	Text       string `json:"text"`
	StartMs    int    `json:"start_ms"`
	EndMs      int    `json:"end_ms"`
	Superseded bool   `json:"superseded,omitempty"`
}

type exportScreening struct {
	Session     exportSession                `json:"session"`
	CampaignID  string                       `json:"campaign_id"`
	Acceptances []recruiting.Acceptance      `json:"disclosures_accepted"`
	Consents    []recruiting.ConsentDecision `json:"consent_decisions"`
	// Result is what the campaign's jurisdiction determination lets the
	// candidate see of their evaluation, through the same code as their
	// result page (ADR-0020); DEC-36 records that the export goes no
	// further until legal says a data request must.
	Result any `json:"result"`
}

type exportedRequest struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Detail     string          `json:"detail,omitempty"`
	State      string          `json:"state"`
	ReceivedAt time.Time       `json:"received_at"`
	DueAt      time.Time       `json:"due_at"`
	Events     []privacy.Event `json:"events"`
}

// notIncluded says what this copy leaves out and where it is, so a gap is
// stated rather than discovered.
var notIncluded = []string{
	"Original uploaded files: each is listed under documents with its digest, and can be downloaded from your profile.",
	"Audio recordings of interviews: the transcripts are included; ask the privacy team for the audio itself.",
	"What an employer wrote or decided about a screening interview: ask that employer, who holds the hiring record.",
}

// Assemble builds the person's copy.
func (e exportAssembler) Assemble(ctx context.Context, userID string) ([]byte, error) {
	out := personExport{
		Format: exportFormat, GeneratedAt: e.now().UTC(), NotIncluded: notIncluded,
		Documents: []exportDocument{}, Screening: []exportScreening{},
		Practice: exportPractice{Sessions: []exportSession{}},
	}

	account, err := e.identity.Describe(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("export: the account: %w", err)
	}
	out.Account = exportAccount{
		ID: account.ID, Email: account.Email, EmailVerified: account.EmailVerified,
		GivenName: account.Name.First, FamilyName: account.Name.Last,
	}

	// A profile never saved is the empty profile, not an error.
	profile, err := e.profiles.GetProfile(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("export: the profile: %w", err)
	}
	out.Profile = profile

	examples, err := e.examples.Examples(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("export: the evidence bank: %w", err)
	}
	out.EvidenceBank = examples

	consents, err := e.examples.ImprovementConsents(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("export: the improvement consents: %w", err)
	}
	out.ImprovementConsents = consents

	recording, err := e.examples.RecordingConsents(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("export: the recording consents: %w", err)
	}
	out.RecordingConsents = recording

	documents, err := e.documents.List(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("export: documents: %w", err)
	}
	for _, document := range documents {
		facts, err := e.documents.ListFacts(ctx, userID, document.ID)
		if err != nil {
			return nil, fmt.Errorf("export: facts for %s: %w", document.ID, err)
		}
		if facts == nil {
			facts = []candidate.Fact{}
		}
		out.Documents = append(out.Documents, exportDocument{Document: document, Facts: facts})
	}

	history, err := e.history.Export(ctx, progression.Owner{Mode: "practice", CandidateID: userID})
	if err != nil {
		return nil, fmt.Errorf("export: practice history: %w", err)
	}
	out.Practice.History = history

	// The owner scope lists the person's practice and screening sessions
	// together; each is exported under its own mode's rules.
	sessions, err := e.sessions.ListMine(ctx, "practice", userID, "")
	if err != nil {
		return nil, fmt.Errorf("export: sessions: %w", err)
	}
	for _, session := range sessions {
		exported, err := e.session(ctx, userID, session)
		if err != nil {
			return nil, err
		}
		if session.Mode != "screening" {
			out.Practice.Sessions = append(out.Practice.Sessions, exported)
			continue
		}
		screening, err := e.screeningSection(ctx, userID, session, exported)
		if err != nil {
			return nil, err
		}
		out.Screening = append(out.Screening, screening)
	}

	requests, err := e.requests.Mine(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("export: data requests: %w", err)
	}
	out.DataRequests = make([]exportedRequest, 0, len(requests))
	for _, request := range requests {
		events := request.Events
		if events == nil {
			events = []privacy.Event{}
		}
		out.DataRequests = append(out.DataRequests, exportedRequest{
			ID: request.ID, Kind: string(request.Kind), Detail: request.Detail,
			State: string(request.State), ReceivedAt: request.ReceivedAt, DueAt: request.DueAt,
			Events: events,
		})
	}

	return json.MarshalIndent(out, "", "  ")
}

// session exports one session's record and transcript, and a practice
// session's evaluation.
func (e exportAssembler) session(ctx context.Context, userID string, session interview.Session) (exportSession, error) {
	exported := exportSession{
		ID: session.ID, Mode: session.Mode, State: string(session.State), CreatedAt: session.CreatedAt,
		RecordingPreference: session.RecordingPreference, ConsentVersion: session.ConsentVersion,
		AccessibilityChoices: session.Adjustments,
		Transcript:           []exportLine{},
	}
	if len(session.Config) > 0 && string(session.Config) != "{}" {
		exported.Configuration = session.Config
	}
	transcript, err := e.events.AssembleTranscript(ctx, session.ID, session.Mode, userID, session.TenantID)
	if err != nil {
		return exportSession{}, fmt.Errorf("export: transcript of %s: %w", session.ID, err)
	}
	for _, segment := range transcript.Segments {
		if segment.Text == "" {
			continue
		}
		exported.Transcript = append(exported.Transcript, exportLine{
			Speaker: segment.Speaker, Text: segment.Text,
			StartMs: segment.StartMs, EndMs: segment.EndMs, Superseded: segment.Superseded,
		})
	}
	if session.Mode == "screening" {
		return exported, nil
	}
	result, err := e.practice.Results(ctx, userID, session.ID)
	switch {
	case err == nil:
		exported.Evaluation = &result
	case errors.Is(err, api.ErrResultNotReady), errors.Is(err, api.ErrSessionMissing):
		// Not evaluated, or not evaluable: nothing to export, and not a fault.
	default:
		return exportSession{}, fmt.Errorf("export: evaluation of %s: %w", session.ID, err)
	}
	return exported, nil
}

// screeningSection adds what a screening session carries beyond its record:
// the disclosures accepted and consents given for its campaign, and the
// result at the level the campaign permits.
func (e exportAssembler) screeningSection(ctx context.Context, userID string, session interview.Session, exported exportSession) (exportScreening, error) {
	section := exportScreening{Session: exported, CampaignID: session.CampaignID}
	acceptances, err := e.recruiting.AcceptancesFor(ctx, session.TenantID, session.CampaignID, userID)
	if err != nil {
		return exportScreening{}, fmt.Errorf("export: disclosures for %s: %w", session.ID, err)
	}
	consents, err := e.recruiting.StandingConsent(ctx, session.TenantID, session.CampaignID, userID)
	if err != nil {
		return exportScreening{}, fmt.Errorf("export: consents for %s: %w", session.ID, err)
	}
	section.Acceptances, section.Consents = acceptances, consents
	if section.Acceptances == nil {
		section.Acceptances = []recruiting.Acceptance{}
	}
	if section.Consents == nil {
		section.Consents = []recruiting.ConsentDecision{}
	}
	outcome, err := e.screening.Result(ctx, userID, session.ID)
	if err != nil {
		return exportScreening{}, fmt.Errorf("export: result of %s: %w", session.ID, err)
	}
	section.Result = api.DiscloseScreening(outcome)
	return section, nil
}
