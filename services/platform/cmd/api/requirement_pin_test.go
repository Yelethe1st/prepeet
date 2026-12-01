package main

import (
	"encoding/json"
	"errors"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// Choosing personal requirements for a session, and pinning them.
//
// A session pins the requirement as it stood when the candidate chose it:
// the version and the criteria the session will look for and its result
// will be reported against. Editing the requirement afterwards is a new
// version for the next session, never a change to this one. Only an active
// requirement of the candidate's own can be chosen.

func ownRequirements() []progression.PersonalRequirement {
	return []progression.PersonalRequirement{
		{
			ID: "00000000-0000-7000-8000-0000000000e1", Intent: "greet the interviewer",
			Status: progression.RequirementActive, Version: 2,
			Criteria: []progression.Criterion{{ID: "greeting", Statement: "Open with a greeting.", Observable: "The first turn greets."}},
		},
		{
			ID: "00000000-0000-7000-8000-0000000000e2", Intent: "ask questions",
			Status: progression.RequirementDraft, Version: 1,
			Criteria: []progression.Criterion{{ID: "questions", Statement: "Ask a question.", Observable: "A question is asked."}},
		},
		{
			ID: "00000000-0000-7000-8000-0000000000e3", Intent: "close clearly",
			Status: progression.RequirementPaused, Version: 1,
			Criteria: []progression.Criterion{{ID: "closing", Statement: "Close clearly.", Observable: "The last turn closes."}},
		},
	}
}

func TestAnActiveRequirementIsPinnedAtItsCurrentVersion(t *testing.T) {
	pinned, err := pinRequirements(ownRequirements(), []string{"00000000-0000-7000-8000-0000000000e1"})
	if err != nil {
		t.Fatalf("pinning: %v", err)
	}
	if len(pinned) != 1 || pinned[0].Version != 2 || pinned[0].Criteria[0].ID != "greeting" {
		t.Fatalf("pinned = %+v", pinned)
	}
}

func TestOnlyAnActiveRequirementOfTheCandidatesOwnCanBeChosen(t *testing.T) {
	for name, chosen := range map[string]string{
		"a draft nobody has confirmed": "00000000-0000-7000-8000-0000000000e2",
		"a paused requirement":         "00000000-0000-7000-8000-0000000000e3",
		"somebody else's, or nothing":  "00000000-0000-7000-8000-0000000000ff",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := pinRequirements(ownRequirements(), []string{chosen})
			var invalid *api.ValidationError
			if !errors.As(err, &invalid) {
				t.Fatalf("err = %v, want a field refusal", err)
			}
		})
	}
}

func TestChoosingNothingPinsNothing(t *testing.T) {
	pinned, err := pinRequirements(ownRequirements(), nil)
	if err != nil || pinned != nil {
		t.Fatalf("pinned = %+v, %v", pinned, err)
	}
}

func TestAPinnedRequirementReadsBackFromTheSessionsOwnConfig(t *testing.T) {
	// What the session shows is what the config froze, so an edit to the
	// requirement after creation cannot change it.
	pinned, _ := pinRequirements(ownRequirements(), []string{"00000000-0000-7000-8000-0000000000e1"})
	config, err := json.Marshal(map[string]any{"role": "r", "requirements": pinned})
	if err != nil {
		t.Fatal(err)
	}
	views := pinnedRequirementsOf(config)
	if len(views) != 1 || views[0].RequirementID != "00000000-0000-7000-8000-0000000000e1" ||
		views[0].Version != 2 || views[0].Intent != "greet the interviewer" ||
		views[0].Criteria[0].Statement != "Open with a greeting." {
		t.Fatalf("views = %+v", views)
	}
	if pinnedRequirementsOf([]byte(`{"role":"r"}`)) != nil {
		t.Fatal("a session that pinned nothing shows requirements")
	}
}

func TestASessionsOutcomesFollowItsPinsAndLeaveOutTheErased(t *testing.T) {
	pinned := []api.PinnedRequirementView{
		{RequirementID: "r-judged", Version: 2, Intent: "Greet"},
		{RequirementID: "r-waiting", Version: 1, Intent: "Ask"},
		{RequirementID: "r-erased", Version: 1, Intent: "Close"},
	}
	kept := map[string]bool{"r-judged": true, "r-waiting": true}
	recorded := []progression.RequirementOutcome{
		{RequirementID: "r-judged", SessionID: "ses-1", CriterionVersion: 2, Outcome: progression.RequirementAchieved,
			Demonstrated: []string{"greeting"}, Evidence: []string{"turn:6"}},
		// Another session's outcome for the same requirement is not this one's.
		{RequirementID: "r-waiting", SessionID: "ses-other", Outcome: progression.RequirementNotDemonstrated},
	}

	views := sessionOutcomes("ses-1", pinned, kept, recorded)

	if len(views) != 2 {
		t.Fatalf("an erased requirement must not reappear: %+v", views)
	}
	if !views[0].Judged || views[0].Outcome != "achieved" || views[0].Evidence[0] != "turn:6" || views[0].Version != 2 {
		t.Fatalf("judged = %+v", views[0])
	}
	if views[1].Judged || views[1].Outcome != "" {
		t.Fatalf("another session's outcome was borrowed: %+v", views[1])
	}
}
