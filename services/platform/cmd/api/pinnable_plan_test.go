package main

import (
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
)

// What a recruiter is told about a plan before they pin it.
//
// Every plan published today is schema 1.0 and the controller's reader wants
// 2.0, so pinning one opens the campaign successfully and every interview
// under it then falls back to the loop that runs without a plan. Nothing said
// so. PinnableArtifacts filtered on published status and stopped there, under
// a comment explaining that offering something which would be refused later is
// how you strand somebody at the end of a flow they had already finished -
// which is the same argument, one step further along, and it was not applied.
//
// Marking rather than filtering, because filtering is worse than the problem.
// A workspace whose plans are all unreadable would be offered none, and a
// campaign that cannot be opened at all is a larger failure than one that runs
// the interview it ran last month.

// planBody10 is the shape every published plan actually has today.
const planBody10 = `{
  "schema_version": "1.0",
  "shape": "shape_technical",
  "sections": [{"id": "intro", "minutes": 5}]
}`

// planBody2 is the shape the controller can drive.
const planBody2 = `{
  "schema_version": "2.0",
  "shape": "shape_technical",
  "time": {"target_minutes": 25, "close_reserve_seconds": 120, "max_overrun_seconds": 300},
  "stages": [
    {"id": "intro", "kind": "opening", "min_questions": 1, "max_questions": 1},
    {"id": "depth", "kind": "coverage", "min_questions": 2, "max_questions": 7,
     "max_follow_ups_per_topic": 3,
     "coverage_from_role": {"required": true, "minimum_opportunities_each": 1, "max_items": 2,
       "exploration_dimensions": ["specific_example", "candidate_action", "reasoning", "tradeoffs", "outcome"]}},
    {"id": "their_questions", "kind": "candidate_questions", "min_questions": 0, "max_questions": 1},
    {"id": "close", "kind": "closing", "min_questions": 0, "max_questions": 0}
  ],
  "fallback_templates": {
    "opening": "Welcome. Tell me about a piece of work you led.",
    "specific_example": "Could you ground that in one specific example?",
    "candidate_action": "What part did you personally own?",
    "reasoning": "What led you to that decision?",
    "tradeoffs": "What alternatives did you weigh?",
    "outcome": "What happened as a result?",
    "close": "Thank you. Your interview is complete."
  }
}`

func TestAPlanTheControllerCannotReadSaysSoBeforeItIsPinned(t *testing.T) {
	unreadable := content.Artifact{
		Type: "plan", Reference: "plan/shape_technical", Version: "1.4.0",
		SchemaVersion: "1.0", Body: json.RawMessage(planBody10),
	}

	if runsStructuredInterview(unreadable) {
		t.Fatal("a plan that cannot drive the controller was reported as one that can")
	}
}

func TestAPlanTheControllerCanReadIsReportedAsStructured(t *testing.T) {
	// The other half. A marker that said no to everything would be a way to
	// make the first test pass while telling every recruiter the same wrong
	// thing in the other direction.
	readable := content.Artifact{
		Type: "plan", Reference: "plan/shape_technical", Version: "2.0.0",
		SchemaVersion: "2.0", Body: json.RawMessage(planBody2),
	}

	if !runsStructuredInterview(readable) {
		t.Fatal("a plan the controller reads was reported as one it cannot")
	}
}

func TestTheAnswerIsReadRatherThanTakenFromTheSchemaVersion(t *testing.T) {
	// The case a string comparison gets wrong, and the reason this parses.
	// An artifact declaring the current schema and then failing to parse
	// would be offered as structured and would fall back at the first
	// question, which is precisely the surprise the marker exists to prevent.
	claimsCurrent := content.Artifact{
		Type: "plan", Reference: "plan/shape_technical", Version: "2.1.0",
		SchemaVersion: "2.0",
		Body:          json.RawMessage(`{"schema_version": "2.0", "shape": "shape_technical"}`),
	}

	if runsStructuredInterview(claimsCurrent) {
		t.Fatal("the marker believed the schema version instead of reading the plan")
	}
}

func TestOnlyPlansAreAskedTheQuestion(t *testing.T) {
	// A catalogue is not a plan and has no structured-interview answer. False
	// here means "not applicable", which is what the surface renders as
	// nothing at all.
	catalogue := content.Artifact{
		Type: "catalogue", Reference: "catalogue/roles", Version: "9.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(planBody2),
	}

	if runsStructuredInterview(catalogue) {
		t.Fatal("a catalogue was asked whether it drives an interview")
	}
}
