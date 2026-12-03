package api

// The candidate's personal requirements: PRG-06's surface.
//
// What a practice session will look for, in the candidate's own words and
// in the criteria those words resolved to. Every capability here is
// owner-scoped and no tenant authority satisfies one, as with goals, and
// the storage below has no tenant column for one to reach.
//
// A write answers what the request resolved to, so the criteria are
// readable before any session uses them; a requirement is created as a
// draft and activated by the candidate, and only an active one can be
// selected for a session.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// PersonalRequirements is what this package needs of the candidate's
// requirements.
type PersonalRequirements interface {
	// MyRequirements answers every requirement at its current version.
	MyRequirements(ctx context.Context, userID string) ([]PersonalRequirementView, error)
	// CreateRequirement resolves an intent into a draft. Refusals arrive
	// as errors wrapping ErrRequirementProhibited or ErrRequirementUnclear.
	CreateRequirement(ctx context.Context, userID, intent string) (PersonalRequirementView, error)
	// ReviseRequirement writes the next version from a new intent.
	ReviseRequirement(ctx context.Context, userID, requirementID, intent string) (PersonalRequirementView, error)
	// SetRequirementStatus activates, pauses or retires.
	SetRequirementStatus(ctx context.Context, userID, requirementID, status string) error
	// EraseRequirement removes a requirement and everything recorded
	// against it.
	EraseRequirement(ctx context.Context, userID, requirementID string) error

	// PracticeSuggestions answers what the next session could focus on,
	// from the history, or nothing from it when the candidate turned
	// personalisation off.
	PracticeSuggestions(ctx context.Context, userID string) (PracticeSuggestionsView, error)
	// SetPersonalisation turns the use of history on or off.
	SetPersonalisation(ctx context.Context, userID string, enabled bool) error
	// PracticeHistory answers everything held, as one moment.
	PracticeHistory(ctx context.Context, userID string) (PracticeHistoryView, error)
	// RequirementMetrics answers progress on each requirement, one series
	// per requirement, criterion version, role and shape.
	RequirementMetrics(ctx context.Context, userID string) ([]RequirementMetricView, error)
}

// PersonalRequirementView is one requirement at its current version.
type PersonalRequirementView struct {
	ID         string
	Intent     string
	Status     string
	Version    int
	Criteria   []RequirementCriterionView
	Reframing  string
	Prohibited string
	CreatedAt  time.Time
}

// RequirementCriterionView is one criterion, as the candidate reads it and
// as an evaluator looks for it.
type RequirementCriterionView struct {
	ID         string
	Statement  string
	Observable string
}

// ErrPersonalRequirementMissing says the requirement is not the caller's.
// Absence and "not yours" share one answer, as goals do.
var ErrPersonalRequirementMissing = errors.New("api: no such requirement")

// ErrRequirementProhibited refuses a request for an inference the system
// will not make, with no observable substitute.
var ErrRequirementProhibited = errors.New("api: REQUIREMENT_PROHIBITED")

// ErrRequirementUnclear refuses a request that resolves to nothing
// observable.
var ErrRequirementUnclear = errors.New("api: REQUIREMENT_UNCLEAR")

// ErrRequirementIncoherent refuses a change the requirement's lifecycle
// does not allow, such as reactivating a retired one.
var ErrRequirementIncoherent = errors.New("api: REQUIREMENT_INCOHERENT")

// ErrRequirementRequestEmpty says the request carried nothing to act on.
var ErrRequirementRequestEmpty = errors.New("api: REQUIREMENT_REQUEST_EMPTY")

// requirementRefusal carries the domain's own sentence beside the code, so
// the candidate reads the rule as it was written.
type requirementRefusal struct {
	kind        error
	explanation string
}

func (r requirementRefusal) Error() string { return fmt.Sprintf("%v: %s", r.kind, r.explanation) }
func (r requirementRefusal) Unwrap() error { return r.kind }

// RequirementRefused builds a refusal of the given kind with the sentence
// the candidate should read.
func RequirementRefused(kind error, explanation string) error {
	return requirementRefusal{kind: kind, explanation: explanation}
}

// requirementExplanation answers the sentence a refusal carries, or a
// fallback when it carries none.
func requirementExplanation(err error, fallback string) string {
	var refusal requirementRefusal
	if errors.As(err, &refusal) && refusal.explanation != "" {
		return refusal.explanation
	}
	return fallback
}

// personalRequirements handles the /me/requirements operations.
type personalRequirements struct {
	authentication *authentication
	requirements   PersonalRequirements
}

// ListMyRequirements answers the caller's requirements.
func (p *personalRequirements) ListMyRequirements(ctx context.Context, _ prepeetapi.ListMyRequirementsRequestObject) (prepeetapi.ListMyRequirementsResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	listed, err := p.requirements.MyRequirements(ctx, userID)
	if err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.PersonalRequirementList{Requirements: make([]prepeetapi.PersonalRequirement, 0, len(listed))}
	for _, requirement := range listed {
		encoded, err := personalRequirementBody(requirement)
		if err != nil {
			return nil, err
		}
		body.Requirements = append(body.Requirements, encoded)
	}
	return prepeetapi.ListMyRequirements200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ListMyRequirements200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// CreateRequirement resolves a new requirement.
func (p *personalRequirements) CreateRequirement(ctx context.Context, request prepeetapi.CreateRequirementRequestObject) (prepeetapi.CreateRequirementResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	if request.Body == nil {
		return p.authentication.failed(ctx, ErrRequirementRequestEmpty), nil
	}
	created, err := p.requirements.CreateRequirement(ctx, userID, request.Body.Intent)
	if err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	encoded, err := personalRequirementBody(created)
	if err != nil {
		return nil, err
	}
	return prepeetapi.CreateRequirement201JSONResponse{
		Body:    encoded,
		Headers: prepeetapi.CreateRequirement201ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ReviseRequirement writes a requirement's next version.
func (p *personalRequirements) ReviseRequirement(ctx context.Context, request prepeetapi.ReviseRequirementRequestObject) (prepeetapi.ReviseRequirementResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	if request.Body == nil {
		return p.authentication.failed(ctx, ErrRequirementRequestEmpty), nil
	}
	revised, err := p.requirements.ReviseRequirement(ctx, userID, request.RequirementID.String(), request.Body.Intent)
	if err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	encoded, err := personalRequirementBody(revised)
	if err != nil {
		return nil, err
	}
	return prepeetapi.ReviseRequirement200JSONResponse{
		Body:    encoded,
		Headers: prepeetapi.ReviseRequirement200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// SetRequirementStatus activates, pauses or retires a requirement.
func (p *personalRequirements) SetRequirementStatus(ctx context.Context, request prepeetapi.SetRequirementStatusRequestObject) (prepeetapi.SetRequirementStatusResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	if request.Body == nil {
		return p.authentication.failed(ctx, ErrRequirementRequestEmpty), nil
	}
	if err := p.requirements.SetRequirementStatus(ctx, userID,
		request.RequirementID.String(), string(request.Body.Status)); err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	return prepeetapi.SetRequirementStatus204Response{
		Headers: prepeetapi.SetRequirementStatus204ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// EraseRequirement removes a requirement and its history.
func (p *personalRequirements) EraseRequirement(ctx context.Context, request prepeetapi.EraseRequirementRequestObject) (prepeetapi.EraseRequirementResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	if err := p.requirements.EraseRequirement(ctx, userID, request.RequirementID.String()); err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	return prepeetapi.EraseRequirement204Response{
		Headers: prepeetapi.EraseRequirement204ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// caller answers the signed-in user, or the failure to send instead.
func (p *personalRequirements) caller(ctx context.Context) (string, failure, bool) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return "", p.authentication.rejectedSession(ctx), false
	}
	principal, err := p.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return "", p.authentication.failed(ctx, err), false
	}
	return principal.UserID, failure{}, true
}

// personalRequirementBody encodes one requirement. A reframing is present
// only when there was one, so an empty one cannot render as a substitution.
func personalRequirementBody(requirement PersonalRequirementView) (prepeetapi.PersonalRequirement, error) {
	id, err := uuid.Parse(requirement.ID)
	if err != nil {
		return prepeetapi.PersonalRequirement{}, err
	}
	body := prepeetapi.PersonalRequirement{
		ID: id, Intent: requirement.Intent,
		Status:    prepeetapi.PersonalRequirementStatus(requirement.Status),
		Version:   requirement.Version,
		Criteria:  make([]prepeetapi.RequirementCriterion, 0, len(requirement.Criteria)),
		CreatedAt: requirement.CreatedAt,
	}
	for _, criterion := range requirement.Criteria {
		body.Criteria = append(body.Criteria, prepeetapi.RequirementCriterion{
			ID: criterion.ID, Statement: criterion.Statement, Observable: criterion.Observable,
		})
	}
	if requirement.Reframing != "" {
		reframing := requirement.Reframing
		body.Reframing = &reframing
	}
	if requirement.Prohibited != "" {
		prohibited := requirement.Prohibited
		body.Prohibited = &prohibited
	}
	return body, nil
}

// failure answers each requirement operation, so every handler above can
// return the one envelope the rest of the API uses.
func (f failure) VisitListMyRequirementsResponse(w http.ResponseWriter) error   { return f.write(w) }
func (f failure) VisitCreateRequirementResponse(w http.ResponseWriter) error    { return f.write(w) }
func (f failure) VisitReviseRequirementResponse(w http.ResponseWriter) error    { return f.write(w) }
func (f failure) VisitSetRequirementStatusResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitEraseRequirementResponse(w http.ResponseWriter) error     { return f.write(w) }

// RequirementMetricView is one requirement's progress over comparable
// sessions, carrying everything needed to read it (PRG-06).
type RequirementMetricView struct {
	RequirementID    string
	CriterionVersion int
	RoleID           string
	RoleTitle        string
	ShapeID          string
	ShapeTitle       string
	Definition       string
	ComparisonBasis  string

	Assessed          int
	NotAssessable     int
	Achieved          int
	PartiallyAchieved int
	NotDemonstrated   int

	Sufficiency string
	// Rate is nil when no session produced a reading, so silence is never
	// sent as a zero.
	Rate *float64

	FirstObservedAt  time.Time
	LastObservedAt   time.Time
	EvidenceStanding string
}

// ListMyRequirementMetrics answers the caller's requirement metrics, one
// series per comparable set of sessions.
func (p *personalRequirements) ListMyRequirementMetrics(ctx context.Context, _ prepeetapi.ListMyRequirementMetricsRequestObject) (prepeetapi.ListMyRequirementMetricsResponseObject, error) {
	userID, rejected, ok := p.caller(ctx)
	if !ok {
		return rejected, nil
	}
	metrics, err := p.requirements.RequirementMetrics(ctx, userID)
	if err != nil {
		return p.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.RequirementMetricList{Metrics: make([]prepeetapi.RequirementMetric, 0, len(metrics))}
	for _, metric := range metrics {
		id, err := uuid.Parse(metric.RequirementID)
		if err != nil {
			return nil, err
		}
		encoded := prepeetapi.RequirementMetric{
			RequirementID: id, CriterionVersion: metric.CriterionVersion,
			RoleID: metric.RoleID, RoleTitle: metric.RoleTitle,
			ShapeID: metric.ShapeID, ShapeTitle: metric.ShapeTitle,
			Definition: metric.Definition, ComparisonBasis: metric.ComparisonBasis,
			Assessed: metric.Assessed, NotAssessable: metric.NotAssessable,
			Achieved: metric.Achieved, PartiallyAchieved: metric.PartiallyAchieved,
			NotDemonstrated:  metric.NotDemonstrated,
			Sufficiency:      prepeetapi.RequirementMetricSufficiency(metric.Sufficiency),
			Rate:             metric.Rate,
			EvidenceStanding: prepeetapi.EvidenceStanding(metric.EvidenceStanding),
		}
		if !metric.FirstObservedAt.IsZero() {
			first := metric.FirstObservedAt
			encoded.FirstObservedAt = &first
		}
		if !metric.LastObservedAt.IsZero() {
			last := metric.LastObservedAt
			encoded.LastObservedAt = &last
		}
		body.Metrics = append(body.Metrics, encoded)
	}
	return prepeetapi.ListMyRequirementMetrics200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ListMyRequirementMetrics200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func (f failure) VisitListMyRequirementMetricsResponse(w http.ResponseWriter) error {
	return f.write(w)
}

var _ prepeetapi.ListMyRequirementMetricsResponseObject = failure{}
