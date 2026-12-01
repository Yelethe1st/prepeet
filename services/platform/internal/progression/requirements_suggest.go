package progression

import (
	"fmt"
	"sort"
	"time"
)

// Suggestions from a candidate's own requirement results: the first half of
// PRG-06's last box.
//
// A requirement the candidate wrote is something they asked to be measured
// on, so the suggestion is not "practise this competency" but "choose this
// again, and here is what to try". The drills are the next actions the judge
// already wrote for the missing criteria, carried rather than restated, so
// the results screen and the suggestion cannot give two different pieces of
// advice about one session.
//
// The rules PRG-05 applies to competencies hold here too. What is unknown is
// suggested before what is weak. A session that made no room is a fact about
// the session and is never worded as a miss. And a reading against an earlier
// version of the criteria measured something else, so it does not count.

// Why a requirement is suggested for the next session.
const (
	// SuggestUntried is an active requirement with no reading at its
	// current version: never chosen, or changed since it last was.
	SuggestUntried = "untried"
	// SuggestUnmeasured is one whose latest session made no room for it.
	SuggestUnmeasured = "unmeasured"
	// SuggestNotShown is one whose latest session had room and none of its
	// criteria were shown.
	SuggestNotShown = "not_shown"
	// SuggestPartlyShown is one whose latest session showed some criteria.
	SuggestPartlyShown = "partly_shown"
)

// maxSuggestedRequirements is how many a single practice session can be
// asked to look for, so suggesting more would be suggesting something the
// next step cannot take.
const maxSuggestedRequirements = 3

// maxDrills keeps the advice to one or two concrete things, which is what the
// product requirement asks for and what a person will actually try.
const maxDrills = 2

// RequirementSuggestion is one requirement worth choosing for the next
// session, and why.
type RequirementSuggestion struct {
	RequirementID string
	Intent        string
	Version       int
	Reason        string

	// Because is the sentence the candidate reads, held beside Reason so two
	// screens cannot explain one suggestion two ways.
	Because string

	// Drills are the concrete things to try, from the latest reading.
	Drills []string

	// LastSessionID and LastObservedAt name the reading that decided, and
	// are empty for an untried requirement, which has none.
	LastSessionID  string
	LastObservedAt time.Time

	// Sessions counts the real readings at this version behind the
	// suggestion. A session that made no room is not one of them.
	Sessions int
}

// SuggestFromRequirements answers which of the candidate's active
// requirements the next session should look for, and what to try.
//
// Pure: the store reads, this decides. A requirement whose latest reading was
// achieved is not suggested, because suggesting something just shown in full
// would turn practice into repetition.
func SuggestFromRequirements(requirements []PersonalRequirement,
	outcomes []RequirementOutcome) []RequirementSuggestion {

	suggestions := make([]RequirementSuggestion, 0, len(requirements))
	for _, requirement := range requirements {
		if requirement.Status != RequirementActive {
			continue
		}
		if suggestion, wanted := suggestOne(requirement, outcomes); wanted {
			suggestions = append(suggestions, suggestion)
		}
	}
	sort.SliceStable(suggestions, func(i, j int) bool {
		return suggestionPriority[suggestions[i].Reason] < suggestionPriority[suggestions[j].Reason]
	})
	if len(suggestions) > maxSuggestedRequirements {
		suggestions = suggestions[:maxSuggestedRequirements]
	}
	return suggestions
}

// suggestionPriority puts what is unknown before what is weak, the order
// PRG-05 uses for competencies and for the same reason.
var suggestionPriority = map[string]int{
	SuggestUntried:     0,
	SuggestUnmeasured:  1,
	SuggestNotShown:    2,
	SuggestPartlyShown: 3,
}

// suggestOne decides about one requirement from its readings at the current
// version.
func suggestOne(requirement PersonalRequirement, outcomes []RequirementOutcome) (RequirementSuggestion, bool) {
	suggestion := RequirementSuggestion{
		RequirementID: requirement.ID, Intent: requirement.Intent, Version: requirement.Version,
	}
	var latest RequirementOutcome
	earlierVersion := false
	for _, outcome := range outcomes {
		if outcome.RequirementID != requirement.ID {
			continue
		}
		if outcome.CriterionVersion != requirement.Version {
			earlierVersion = true
			continue
		}
		if outcome.Outcome != RequirementNotAssessable {
			suggestion.Sessions++
		}
		if latest.SessionID == "" || later(outcome, latest) {
			latest = outcome
		}
	}

	if latest.SessionID == "" {
		suggestion.Reason = SuggestUntried
		suggestion.Because = "You have not chosen it for a session yet, so nothing has looked for it."
		if earlierVersion {
			suggestion.Because = "No session has looked for it since you last changed it, " +
				"and results against the earlier wording measured something else."
		}
		return suggestion, true
	}

	suggestion.LastSessionID = latest.SessionID
	suggestion.LastObservedAt = latest.ObservedAt
	suggestion.Drills = latest.NextActions
	if len(suggestion.Drills) > maxDrills {
		suggestion.Drills = suggestion.Drills[:maxDrills]
	}
	criteria := len(latest.Demonstrated) + len(latest.Missing)

	switch latest.Outcome {
	case RequirementAchieved:
		return RequirementSuggestion{}, false
	case RequirementNotAssessable:
		suggestion.Reason = SuggestUnmeasured
		suggestion.Because = "The last session that looked for it never made room for it, " +
			"so it is still unmeasured. That says nothing about you either way."
	case RequirementNotDemonstrated:
		suggestion.Reason = SuggestNotShown
		suggestion.Because = fmt.Sprintf(
			"The last session that looked for it had room for it, and none of its %d criteria came through. %s",
			criteria, readingsSentence(suggestion.Sessions))
	default:
		suggestion.Reason = SuggestPartlyShown
		suggestion.Because = fmt.Sprintf(
			"The last session that looked for it showed %d of %d criteria. %s",
			len(latest.Demonstrated), criteria, readingsSentence(suggestion.Sessions))
	}
	return suggestion, true
}

// later says whether a reading is newer than another, breaking a tie on the
// moment by session so the answer never depends on row order.
func later(candidate, held RequirementOutcome) bool {
	if !candidate.ObservedAt.Equal(held.ObservedAt) {
		return candidate.ObservedAt.After(held.ObservedAt)
	}
	return candidate.SessionID > held.SessionID
}

// readingsSentence says how much the suggestion rests on, so one session is
// never presented as a pattern.
func readingsSentence(sessions int) string {
	if sessions == 1 {
		return "That is one session, which is a place to start rather than a pattern."
	}
	return fmt.Sprintf("That is the latest of %d sessions that read it.", sessions)
}
