package progression

import (
	"strings"
	"testing"
	"time"
)

// suggestAt is a fixed moment, so an ordering by date is checked against
// dates the test chose rather than against the clock.
var suggestAt = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

func activeRequirement(id string, version int) PersonalRequirement {
	return PersonalRequirement{
		ID: id, Intent: "Open with a headline answer", Status: RequirementActive,
		Version: version,
		Criteria: []Criterion{
			{ID: "answer-structure", Statement: "Lead each answer with a one-sentence headline."},
			{ID: "conciseness", Statement: "Keep each answer under two minutes."},
		},
	}
}

func outcomeOf(requirementID string, version int, session, kind string, daysAgo int) RequirementOutcome {
	outcome := RequirementOutcome{
		RequirementID: requirementID, CriterionVersion: version, SessionID: session,
		Outcome: kind, ObservedAt: suggestAt.AddDate(0, 0, -daysAgo),
	}
	switch kind {
	case RequirementNotDemonstrated:
		outcome.Missing = []string{"answer-structure", "conciseness"}
		outcome.NextActions = []string{
			"Next time: Lead each answer with a one-sentence headline.",
			"Next time: Keep each answer under two minutes.",
		}
	case RequirementPartiallyAchieved:
		outcome.Demonstrated = []string{"conciseness"}
		outcome.Missing = []string{"answer-structure"}
		outcome.NextActions = []string{"Next time: Lead each answer with a one-sentence headline."}
	case RequirementNotAssessable:
		outcome.Reason = NoFairOpportunity
		outcome.NextActions = []string{"Try a shape or a duration that makes room for it."}
	}
	return outcome
}

func TestASuggestionComesFromTheLatestReadingAndCarriesItsNextActions(t *testing.T) {
	requirement := activeRequirement("r1", 1)
	suggestions := SuggestFromRequirements([]PersonalRequirement{requirement}, []RequirementOutcome{
		outcomeOf("r1", 1, "s-old", RequirementAchieved, 20),
		outcomeOf("r1", 1, "s-new", RequirementPartiallyAchieved, 2),
	})
	if len(suggestions) != 1 {
		t.Fatalf("want one suggestion, got %+v", suggestions)
	}
	got := suggestions[0]
	if got.Reason != SuggestPartlyShown || got.LastSessionID != "s-new" {
		t.Fatalf("the newest reading should decide, got %+v", got)
	}
	if len(got.Drills) != 1 || !strings.Contains(got.Drills[0], "headline") {
		t.Fatalf("the drill should be the missing criterion's next action, got %v", got.Drills)
	}
	if got.Sessions != 2 {
		t.Fatalf("both comparable readings count, got %d", got.Sessions)
	}
	if !strings.Contains(got.Because, "1 of 2") {
		t.Fatalf("the sentence should say how much was shown, got %q", got.Because)
	}
}

func TestARequirementLastShownInFullIsNotSuggested(t *testing.T) {
	suggestions := SuggestFromRequirements([]PersonalRequirement{activeRequirement("r1", 1)},
		[]RequirementOutcome{
			outcomeOf("r1", 1, "s-old", RequirementNotDemonstrated, 20),
			outcomeOf("r1", 1, "s-new", RequirementAchieved, 1),
		})
	if len(suggestions) != 0 {
		t.Fatalf("a requirement just shown is not a gap, got %+v", suggestions)
	}
}

func TestNotShownSaysNothingWasShownAndKeepsAtMostTwoDrills(t *testing.T) {
	outcome := outcomeOf("r1", 1, "s1", RequirementNotDemonstrated, 3)
	outcome.NextActions = append(outcome.NextActions, "a third", "a fourth")
	suggestions := SuggestFromRequirements([]PersonalRequirement{activeRequirement("r1", 1)},
		[]RequirementOutcome{outcome})
	got := suggestions[0]
	if got.Reason != SuggestNotShown {
		t.Fatalf("want not shown, got %q", got.Reason)
	}
	if len(got.Drills) != 2 {
		t.Fatalf("one or two concrete things, never a list, got %v", got.Drills)
	}
	if !strings.Contains(got.Because, "one session") {
		t.Fatalf("a single reading should say it is a single reading, got %q", got.Because)
	}
}

// The protection the ticket exists for, carried into suggestions: a session
// that never made room is a fact about the session, so the sentence must not
// read as the candidate having missed it.
func TestUnassessedIsSuggestedAsUnmeasuredNeverAsMissed(t *testing.T) {
	suggestions := SuggestFromRequirements([]PersonalRequirement{activeRequirement("r1", 1)},
		[]RequirementOutcome{outcomeOf("r1", 1, "s1", RequirementNotAssessable, 1)})
	got := suggestions[0]
	if got.Reason != SuggestUnmeasured {
		t.Fatalf("want unmeasured, got %q", got.Reason)
	}
	lowered := strings.ToLower(got.Because)
	for _, blame := range []string{"missed", "did not show", "not shown", "failed"} {
		if strings.Contains(lowered, blame) {
			t.Fatalf("an unassessed session must not read as a miss: %q", got.Because)
		}
	}
	if got.Sessions != 0 {
		t.Fatalf("an unassessed session is not a reading, got %d", got.Sessions)
	}
	if len(got.Drills) != 1 {
		t.Fatalf("the session's own advice about making room should carry, got %v", got.Drills)
	}
}

// A revision measures something else, so results against the old criteria
// say nothing about the new ones.
func TestOutcomesAgainstAnEarlierVersionDoNotCount(t *testing.T) {
	suggestions := SuggestFromRequirements([]PersonalRequirement{activeRequirement("r1", 2)},
		[]RequirementOutcome{outcomeOf("r1", 1, "s1", RequirementAchieved, 1)})
	if len(suggestions) != 1 || suggestions[0].Reason != SuggestUntried {
		t.Fatalf("a revised requirement is untried at its new version, got %+v", suggestions)
	}
	if !strings.Contains(suggestions[0].Because, "since you last changed it") {
		t.Fatalf("the sentence should say why the old results do not count, got %q",
			suggestions[0].Because)
	}
	if suggestions[0].LastSessionID != "" {
		t.Fatalf("an untried requirement names no session, got %q", suggestions[0].LastSessionID)
	}
}

func TestAnActiveRequirementNeverChosenIsSuggestedAsUntried(t *testing.T) {
	suggestions := SuggestFromRequirements([]PersonalRequirement{activeRequirement("r1", 1)}, nil)
	if len(suggestions) != 1 || suggestions[0].Reason != SuggestUntried {
		t.Fatalf("want untried, got %+v", suggestions)
	}
	if !strings.Contains(suggestions[0].Because, "not chosen it for a session yet") {
		t.Fatalf("got %q", suggestions[0].Because)
	}
}

// Paused, retired and draft requirements are the candidate's own decision
// not to be measured on them right now; suggesting one would overrule it.
func TestOnlyActiveRequirementsAreSuggested(t *testing.T) {
	var requirements []PersonalRequirement
	for _, status := range []string{RequirementDraft, RequirementPaused, RequirementRetired} {
		requirement := activeRequirement(status, 1)
		requirement.Status = status
		requirements = append(requirements, requirement)
	}
	if suggestions := SuggestFromRequirements(requirements, nil); len(suggestions) != 0 {
		t.Fatalf("only active requirements are suggested, got %+v", suggestions)
	}
}

// Unknown first, as PRG-05 orders competencies: the purpose is to reduce
// what is not known before drilling what is.
func TestSuggestionsAreOrderedUntriedUnmeasuredNotShownPartlyAndCappedAtThree(t *testing.T) {
	requirements := []PersonalRequirement{
		activeRequirement("partly", 1), activeRequirement("missing", 1),
		activeRequirement("unmeasured", 1), activeRequirement("untried", 1),
	}
	outcomes := []RequirementOutcome{
		outcomeOf("partly", 1, "s1", RequirementPartiallyAchieved, 1),
		outcomeOf("missing", 1, "s1", RequirementNotDemonstrated, 1),
		outcomeOf("unmeasured", 1, "s1", RequirementNotAssessable, 1),
	}
	suggestions := SuggestFromRequirements(requirements, outcomes)
	if len(suggestions) != maxSuggestedRequirements {
		t.Fatalf("no more than a session can take, got %d", len(suggestions))
	}
	want := []string{"untried", "unmeasured", "missing"}
	for index, id := range want {
		if suggestions[index].RequirementID != id {
			t.Fatalf("position %d: want %s, got %s", index, id, suggestions[index].RequirementID)
		}
	}
}

// Two readings on one day: the later session id decides, so the answer does
// not depend on the order rows came back in.
func TestATieOnTheMomentIsBrokenBySessionSoTheAnswerIsStable(t *testing.T) {
	first := outcomeOf("r1", 1, "s-a", RequirementAchieved, 1)
	second := outcomeOf("r1", 1, "s-b", RequirementNotDemonstrated, 1)
	for _, order := range [][]RequirementOutcome{{first, second}, {second, first}} {
		suggestions := SuggestFromRequirements([]PersonalRequirement{activeRequirement("r1", 1)}, order)
		if len(suggestions) != 1 || suggestions[0].LastSessionID != "s-b" {
			t.Fatalf("want s-b to decide whatever the order, got %+v", suggestions)
		}
	}
}

func TestOutcomesForAnotherRequirementAreIgnored(t *testing.T) {
	suggestions := SuggestFromRequirements([]PersonalRequirement{activeRequirement("r1", 1)},
		[]RequirementOutcome{outcomeOf("r2", 1, "s1", RequirementAchieved, 1)})
	if len(suggestions) != 1 || suggestions[0].Reason != SuggestUntried {
		t.Fatalf("another requirement's result is not this one's, got %+v", suggestions)
	}
}
