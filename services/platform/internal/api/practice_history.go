package api

// The candidate's practice history as something they can act on: PRG-05's
// recommendation and PRG-06's last box.
//
// Three operations, and they are three because they are three different
// rights. Suggestions are the history used for the candidate. The switch is
// the candidate stopping that use without losing anything. The export is the
// candidate seeing everything held, in the one shape that also serves
// inspecting it, so a screen and a download cannot disagree about what
// exists. Erasure is DELETE /me/requirements/{id}, which already cascades.
//
// Each lives on the PersonalRequirements port rather than a fourth required
// dependency, because all of it is the same private, owner-scoped history
// and one adapter answers for all of it.

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// PracticeSuggestionsView is what the next session could focus on.
//
// Competencies is nil when there is nothing to base one on, or when the
// candidate turned personalisation off; a nil is sent as an absent field
// rather than an empty object, so a screen cannot render a recommendation
// with no role.
type PracticeSuggestionsView struct {
	PersonalisationEnabled bool
	Competencies           *CompetencySuggestionView
	Requirements           []RequirementSuggestionView
}

// CompetencySuggestionView is PRG-05's recommendation for one role.
type CompetencySuggestionView struct {
	Discipline string
	Role       string
	RoleTitle  string
	Covers     []string
	Targeted   []CompetencyTargetView
	Cautious   bool
	Caution    string
}

// CompetencyTargetView is one targeted competency. ObservedBand and
// ObservedAt are zero for a competency never asked about, and stay absent on
// the wire, so a blank can never be drawn as a weak reading.
type CompetencyTargetView struct {
	CompetencyID string
	Reason       string
	ObservedBand string
	ObservedAt   time.Time
	Standing     string
	Because      string
}

// RequirementSuggestionView is one requirement worth choosing again.
type RequirementSuggestionView struct {
	RequirementID  string
	Intent         string
	Version        int
	Reason         string
	Because        string
	Drills         []string
	LastSessionID  string
	LastObservedAt time.Time
	Sessions       int
}

// PracticeHistoryView is everything held about the candidate's practice.
type PracticeHistoryView struct {
	ExportedAt             time.Time
	PersonalisationEnabled bool
	Requirements           []PersonalRequirementView
	CriteriaVersions       []RequirementCriteriaVersionView
	Outcomes               []RecordedRequirementOutcomeView
	SelfReports            []ConfidenceSelfReportView
	Observations           []HistoryObservationView
}

// RequirementCriteriaVersionView is the criteria one version resolved to.
type RequirementCriteriaVersionView struct {
	RequirementID string
	Version       int
	Criteria      []RequirementCriterionView
}

// RecordedRequirementOutcomeView is one stored result, with its basis.
type RecordedRequirementOutcomeView struct {
	RequirementID    string
	CriterionVersion int
	SessionID        string
	RoleID           string
	ShapeID          string
	Outcome          string
	Reason           string
	Demonstrated     []string
	Missing          []string
	Evidence         []string
	NextActions      []string
	ObservedAt       time.Time
}

// ConfidenceSelfReportView is one self-rating.
type ConfidenceSelfReportView struct {
	SessionID  string
	Phase      string
	Rating     int
	ReportedAt time.Time
}

// HistoryObservationView is one competency reading.
type HistoryObservationView struct {
	ID              string
	SessionID       string
	CompetencyID    string
	Status          string
	Band            string
	RubricReference string
	RubricVersion   string
	Supersedes      string
	ObservedAt      time.Time
}

// GetPracticeSuggestions answers what the next session could focus on.
func (p *personalRequirements) GetPracticeSuggestions(ctx context.Context, _ prepeetapi.GetPracticeSuggestionsRequestObject) (prepeetapi.GetPracticeSuggestionsResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	view, err := p.requirements.PracticeSuggestions(ctx, userID)
	if err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	body, err := practiceSuggestionsBody(view)
	if err != nil {
		return nil, err
	}
	return prepeetapi.GetPracticeSuggestions200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetPracticeSuggestions200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// SetPracticePersonalisation turns the use of history on or off.
func (p *personalRequirements) SetPracticePersonalisation(ctx context.Context, request prepeetapi.SetPracticePersonalisationRequestObject) (prepeetapi.SetPracticePersonalisationResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	if request.Body == nil {
		return p.authentication.failed(ctx, ErrRequirementRequestEmpty), nil
	}
	if err := p.requirements.SetPersonalisation(ctx, userID, request.Body.Enabled); err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	return prepeetapi.SetPracticePersonalisation200JSONResponse{
		Body:    prepeetapi.PracticePersonalisation{Enabled: request.Body.Enabled},
		Headers: prepeetapi.SetPracticePersonalisation200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ExportPracticeHistory answers everything held, as one moment.
func (p *personalRequirements) ExportPracticeHistory(ctx context.Context, _ prepeetapi.ExportPracticeHistoryRequestObject) (prepeetapi.ExportPracticeHistoryResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	view, err := p.requirements.PracticeHistory(ctx, userID)
	if err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	body, err := practiceHistoryBody(view)
	if err != nil {
		return nil, err
	}
	return prepeetapi.ExportPracticeHistory200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ExportPracticeHistory200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// practiceSuggestionsBody encodes the suggestions. Optional fields are set
// only where they exist, for the reason CompetencyTargetView gives.
func practiceSuggestionsBody(view PracticeSuggestionsView) (prepeetapi.PracticeSuggestions, error) {
	body := prepeetapi.PracticeSuggestions{
		PersonalisationEnabled: view.PersonalisationEnabled,
		Requirements:           make([]prepeetapi.RequirementSuggestion, 0, len(view.Requirements)),
	}
	if competencies := view.Competencies; competencies != nil {
		encoded := prepeetapi.CompetencySuggestion{
			Discipline: competencies.Discipline, Role: competencies.Role,
			RoleTitle: competencies.RoleTitle, Covers: emptyIfNil(competencies.Covers),
			Targeted: make([]prepeetapi.CompetencyTarget, 0, len(competencies.Targeted)),
			Cautious: competencies.Cautious, Caution: optionalString(competencies.Caution),
		}
		for _, target := range competencies.Targeted {
			encoded.Targeted = append(encoded.Targeted, prepeetapi.CompetencyTarget{
				CompetencyID: target.CompetencyID,
				Reason:       prepeetapi.CompetencyTargetReason(target.Reason),
				ObservedBand: optionalString(target.ObservedBand),
				ObservedAt:   optionalTime(target.ObservedAt),
				Standing:     prepeetapi.EvidenceStanding(target.Standing),
				Because:      target.Because,
			})
		}
		body.Competencies = &encoded
	}
	for _, suggestion := range view.Requirements {
		requirementID, err := uuid.Parse(suggestion.RequirementID)
		if err != nil {
			return prepeetapi.PracticeSuggestions{}, err
		}
		encoded := prepeetapi.RequirementSuggestion{
			RequirementID: requirementID, Intent: suggestion.Intent, Version: suggestion.Version,
			Reason:   prepeetapi.RequirementSuggestionReason(suggestion.Reason),
			Because:  suggestion.Because,
			Drills:   emptyIfNil(suggestion.Drills),
			Sessions: suggestion.Sessions,
		}
		if suggestion.LastSessionID != "" {
			sessionID, err := uuid.Parse(suggestion.LastSessionID)
			if err != nil {
				return prepeetapi.PracticeSuggestions{}, err
			}
			encoded.LastSessionID = &sessionID
			encoded.LastObservedAt = optionalTime(suggestion.LastObservedAt)
		}
		body.Requirements = append(body.Requirements, encoded)
	}
	return body, nil
}

// practiceHistoryBody encodes the export. Every list is a list, empty or
// not, because an export with nulls in it reads as data that went missing.
func practiceHistoryBody(view PracticeHistoryView) (prepeetapi.PracticeHistory, error) {
	body := prepeetapi.PracticeHistory{
		ExportedAt:             view.ExportedAt,
		PersonalisationEnabled: view.PersonalisationEnabled,
		Requirements:           make([]prepeetapi.PersonalRequirement, 0, len(view.Requirements)),
		CriteriaVersions:       make([]prepeetapi.RequirementCriteriaVersion, 0, len(view.CriteriaVersions)),
		Outcomes:               make([]prepeetapi.RecordedRequirementOutcome, 0, len(view.Outcomes)),
		SelfReports:            make([]prepeetapi.ConfidenceSelfReport, 0, len(view.SelfReports)),
		Observations:           make([]prepeetapi.HistoryObservation, 0, len(view.Observations)),
	}
	for _, requirement := range view.Requirements {
		encoded, err := personalRequirementBody(requirement)
		if err != nil {
			return prepeetapi.PracticeHistory{}, err
		}
		body.Requirements = append(body.Requirements, encoded)
	}
	for _, version := range view.CriteriaVersions {
		requirementID, err := uuid.Parse(version.RequirementID)
		if err != nil {
			return prepeetapi.PracticeHistory{}, err
		}
		encoded := prepeetapi.RequirementCriteriaVersion{
			RequirementID: requirementID, Version: version.Version,
			Criteria: make([]prepeetapi.RequirementCriterion, 0, len(version.Criteria)),
		}
		for _, criterion := range version.Criteria {
			encoded.Criteria = append(encoded.Criteria, prepeetapi.RequirementCriterion{
				ID: criterion.ID, Statement: criterion.Statement, Observable: criterion.Observable,
			})
		}
		body.CriteriaVersions = append(body.CriteriaVersions, encoded)
	}
	for _, outcome := range view.Outcomes {
		requirementID, err := uuid.Parse(outcome.RequirementID)
		if err != nil {
			return prepeetapi.PracticeHistory{}, err
		}
		sessionID, err := uuid.Parse(outcome.SessionID)
		if err != nil {
			return prepeetapi.PracticeHistory{}, err
		}
		encoded := prepeetapi.RecordedRequirementOutcome{
			RequirementID: requirementID, CriterionVersion: outcome.CriterionVersion,
			SessionID: sessionID, RoleID: outcome.RoleID, ShapeID: outcome.ShapeID,
			Outcome:      prepeetapi.RecordedRequirementOutcomeOutcome(outcome.Outcome),
			Demonstrated: emptyIfNil(outcome.Demonstrated), Missing: emptyIfNil(outcome.Missing),
			Evidence: emptyIfNil(outcome.Evidence), NextActions: emptyIfNil(outcome.NextActions),
			ObservedAt: outcome.ObservedAt,
		}
		if outcome.Reason != "" {
			reason := prepeetapi.RecordedRequirementOutcomeReason(outcome.Reason)
			encoded.Reason = &reason
		}
		body.Outcomes = append(body.Outcomes, encoded)
	}
	for _, report := range view.SelfReports {
		sessionID, err := uuid.Parse(report.SessionID)
		if err != nil {
			return prepeetapi.PracticeHistory{}, err
		}
		body.SelfReports = append(body.SelfReports, prepeetapi.ConfidenceSelfReport{
			SessionID: sessionID, Phase: report.Phase, Rating: report.Rating, ReportedAt: report.ReportedAt,
		})
	}
	for _, observation := range view.Observations {
		sessionID, err := uuid.Parse(observation.SessionID)
		if err != nil {
			return prepeetapi.PracticeHistory{}, err
		}
		body.Observations = append(body.Observations, prepeetapi.HistoryObservation{
			ID: observation.ID, SessionID: sessionID, CompetencyID: observation.CompetencyID,
			Status: observation.Status, Band: optionalString(observation.Band),
			RubricReference: observation.RubricReference, RubricVersion: observation.RubricVersion,
			Supersedes: optionalString(observation.Supersedes), ObservedAt: observation.ObservedAt,
		})
	}
	return body, nil
}

// optionalTime answers nil for a zero moment, which here always means "no
// reading", so it is never sent as the first of January, year one.
func optionalTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

// optionalString answers nil for an empty string, so an absent band or
// caution stays absent rather than arriving as "".
func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// failure answers each practice-history operation.
func (f failure) VisitGetPracticeSuggestionsResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f failure) VisitSetPracticePersonalisationResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f failure) VisitExportPracticeHistoryResponse(w http.ResponseWriter) error { return f.write(w) }
