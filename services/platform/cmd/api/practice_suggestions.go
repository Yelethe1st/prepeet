package main

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// Suggestions, the switch and the export, composed (PRG-05, PRG-06).
//
// PRG-05 built a recommendation and a port and said nothing consumed them.
// This is the consumer: the catalogue answers what a role could be asked
// about, the history answers what is worth asking, and progression decides.
// The role is the one the candidate last practised, because the question the
// dashboard answers is "what next", and nothing says more about what somebody
// is preparing for than what they did last.
//
// The switch is read first and governs everything else. With it off nothing
// is read from the history at all, rather than read and then hidden, because
// the candidate asked for their history not to be used and reading it to
// decide what not to show is still using it.

// practiceSessions is what suggestions need of interview: the candidate's
// own sessions, newest first.
type practiceSessions interface {
	ListMine(ctx context.Context, mode, candidateID, tenantID string) ([]interview.Session, error)
}

// practiceCatalogue is what suggestions need of the catalogue: the roles a
// practice session can be for.
type practiceCatalogue interface {
	Catalogue(ctx context.Context, tenantID string) (catalog.Catalogue, error)
}

// PracticeSuggestions answers what the next session could focus on.
//
// A failed read is an error rather than an empty answer: a dashboard that
// silently shows no suggestion is indistinguishable from one that has
// nothing to suggest, and the candidate would believe the second.
func (p personalRequirementsAdapter) PracticeSuggestions(ctx context.Context, userID string) (api.PracticeSuggestionsView, error) {
	owner := practiceOwner(userID)
	enabled, err := p.history.PersonalisationEnabled(ctx, owner)
	if err != nil {
		return api.PracticeSuggestionsView{}, err
	}
	view := api.PracticeSuggestionsView{PersonalisationEnabled: enabled}
	if !enabled {
		return view, nil
	}

	requirements, err := p.history.Requirements(ctx, owner)
	if err != nil {
		return api.PracticeSuggestionsView{}, err
	}
	outcomes, err := p.history.Outcomes(ctx, owner)
	if err != nil {
		return api.PracticeSuggestionsView{}, err
	}
	view.Requirements = requirementSuggestionViews(progression.SuggestFromRequirements(requirements, outcomes))

	// Without a session list or a catalogue there is no role to suggest
	// for. Wired in main; absent only in tests that exercise the rest.
	if p.sessions == nil || p.catalogue == nil {
		return view, nil
	}
	sessions, err := p.sessions.ListMine(ctx, "practice", userID, "")
	if err != nil {
		return api.PracticeSuggestionsView{}, err
	}
	if len(sessions) == 0 {
		return view, nil
	}
	catalogue, err := p.catalogue.Catalogue(ctx, "")
	if err != nil {
		return api.PracticeSuggestionsView{}, err
	}
	observations, err := p.history.History(ctx, owner)
	if err != nil {
		return api.PracticeSuggestionsView{}, err
	}
	view.Competencies, err = competencySuggestionFor(ctx, sessions, catalogue, observations, p.clock())
	if err != nil {
		return api.PracticeSuggestionsView{}, err
	}
	return view, nil
}

// SetPersonalisation turns the use of history on or off.
func (p personalRequirementsAdapter) SetPersonalisation(ctx context.Context, userID string, enabled bool) error {
	return p.history.SetPersonalisation(ctx, practiceOwner(userID), enabled)
}

// PracticeHistory answers everything held, as one moment.
func (p personalRequirementsAdapter) PracticeHistory(ctx context.Context, userID string) (api.PracticeHistoryView, error) {
	history, err := p.history.Export(ctx, practiceOwner(userID))
	if err != nil {
		return api.PracticeHistoryView{}, err
	}
	return practiceHistoryView(history, p.clock()), nil
}

// clock answers now, from the injected clock where a test set one.
func (p personalRequirementsAdapter) clock() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// competencySuggestionFor answers PRG-05's recommendation for the role the
// candidate last practised, or nothing when there is no such role.
//
// Nothing rather than an error for a session with no readable role or a role
// the catalogue no longer has: both are ordinary histories, and a candidate
// whose old role was retired still has requirement suggestions to see.
func competencySuggestionFor(ctx context.Context, sessions []interview.Session,
	catalogue catalog.Catalogue, observations []progression.Observation, at time.Time,
) (*api.CompetencySuggestionView, error) {

	latest := latestRole(sessions)
	if latest == "" {
		return nil, nil
	}
	var role catalog.Role
	for _, candidate := range catalogue.Roles {
		if candidate.ID == latest {
			role = candidate
		}
	}
	if role.ID == "" || len(role.Competencies) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(role.Competencies))
	for _, name := range role.Competencies {
		ids = append(ids, catalog.CompetencyID(name))
	}

	recommendation, err := progression.NewTargeting(oneRole{role.ID: ids}).Recommend(ctx,
		progression.TargetingRequest{
			RoleID: role.ID, RubricReference: practiceRubric, Bands: practiceRubricBands,
			// Every competency the role has: composition reaches all of them
			// and only changes the order, so the suggestion should say the
			// same thing the session will do.
			Slots: len(ids),
		}, observations, at)
	if err != nil {
		return nil, err
	}

	view := &api.CompetencySuggestionView{
		Discipline: role.Discipline, Role: role.ID, RoleTitle: role.Title,
		Covers:   recommendation.Covers,
		Targeted: make([]api.CompetencyTargetView, 0, len(recommendation.Targeted)),
		Cautious: recommendation.Cautious, Caution: recommendation.Caution,
	}
	for _, target := range recommendation.Targeted {
		view.Targeted = append(view.Targeted, api.CompetencyTargetView{
			CompetencyID: target.CompetencyID, Reason: target.Reason,
			ObservedBand: target.ObservedBand, ObservedAt: target.ObservedAt,
			Standing: target.Evidence.Standing, Because: target.Because,
		})
	}
	return view, nil
}

// latestRole answers the role of the newest session that names one. Sorted
// here rather than trusted from the store's order, so the answer does not
// depend on a query nobody reading this can see.
func latestRole(sessions []interview.Session) string {
	ordered := make([]interview.Session, len(sessions))
	copy(ordered, sessions)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].CreatedAt.After(ordered[j].CreatedAt)
	})
	for _, session := range ordered {
		var config struct {
			Role string `json:"role"`
		}
		if json.Unmarshal(session.Config, &config) == nil && config.Role != "" {
			return config.Role
		}
	}
	return ""
}

// oneRole satisfies progression's catalogue port from one role already read.
// roleCompetencySource would read the registry again, and a catalogue
// published between the two reads would leave the suggestion naming one
// role's title over another version's competencies.
type oneRole map[string][]string

func (r oneRole) Competencies(_ context.Context, roleID string) ([]string, error) {
	return r[roleID], nil
}

// requirementSuggestionViews carries progression's suggestions to the API.
func requirementSuggestionViews(suggestions []progression.RequirementSuggestion) []api.RequirementSuggestionView {
	views := make([]api.RequirementSuggestionView, 0, len(suggestions))
	for _, suggestion := range suggestions {
		views = append(views, api.RequirementSuggestionView{
			RequirementID: suggestion.RequirementID, Intent: suggestion.Intent,
			Version: suggestion.Version, Reason: suggestion.Reason, Because: suggestion.Because,
			Drills: suggestion.Drills, LastSessionID: suggestion.LastSessionID,
			LastObservedAt: suggestion.LastObservedAt, Sessions: suggestion.Sessions,
		})
	}
	return views
}

// practiceHistoryView carries the export to the API.
//
// Criteria versions are ordered by requirement then version, because the
// store holds them in a map and an export that came out in a different order
// each time would look like a different history to anyone comparing two.
func practiceHistoryView(history progression.PrivateHistory, at time.Time) api.PracticeHistoryView {
	view := api.PracticeHistoryView{
		ExportedAt:             at,
		PersonalisationEnabled: history.PersonalisationEnabled,
	}
	for _, requirement := range history.Requirements {
		view.Requirements = append(view.Requirements, personalRequirementView(requirement))
	}
	for requirementID, versions := range history.Criteria {
		for version, criteria := range versions {
			entry := api.RequirementCriteriaVersionView{RequirementID: requirementID, Version: version}
			for _, criterion := range criteria {
				entry.Criteria = append(entry.Criteria, api.RequirementCriterionView{
					ID: criterion.ID, Statement: criterion.Statement, Observable: criterion.Observable,
				})
			}
			view.CriteriaVersions = append(view.CriteriaVersions, entry)
		}
	}
	sort.Slice(view.CriteriaVersions, func(i, j int) bool {
		left, right := view.CriteriaVersions[i], view.CriteriaVersions[j]
		if left.RequirementID != right.RequirementID {
			return left.RequirementID < right.RequirementID
		}
		return left.Version < right.Version
	})
	for _, outcome := range history.Outcomes {
		view.Outcomes = append(view.Outcomes, api.RecordedRequirementOutcomeView{
			RequirementID: outcome.RequirementID, CriterionVersion: outcome.CriterionVersion,
			SessionID: outcome.SessionID, RoleID: outcome.RoleID, ShapeID: outcome.ShapeID,
			Outcome: outcome.Outcome, Reason: outcome.Reason,
			Demonstrated: outcome.Demonstrated, Missing: outcome.Missing,
			Evidence: outcome.Evidence, NextActions: outcome.NextActions,
			ObservedAt: outcome.ObservedAt,
		})
	}
	for _, report := range history.SelfReports {
		view.SelfReports = append(view.SelfReports, api.ConfidenceSelfReportView{
			SessionID: report.SessionID, Phase: report.Phase, Rating: report.Rating, ReportedAt: report.ReportedAt,
		})
	}
	for _, observation := range history.Observations {
		view.Observations = append(view.Observations, api.HistoryObservationView{
			ID: observation.ID, SessionID: observation.SessionID, CompetencyID: observation.CompetencyID,
			Status: observation.Status, Band: observation.Band,
			RubricReference: observation.RubricReference, RubricVersion: observation.RubricVersion,
			Supersedes: observation.Supersedes, ObservedAt: observation.ObservedAt,
		})
	}
	return view
}
