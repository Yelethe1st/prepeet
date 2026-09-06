package interview_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Reviewing a plan, at the moment somebody is authoring one.
//
// ParsePlan decides whether a plan is runnable. This decides whether it is a
// plan anybody should sit, and that question only has an answer once the roles
// it will serve are known: a stage taking three competencies is fine for a
// role holding three and leaves a gap in every interview for a role holding
// four.
//
// It runs in the authoring path because a defect found at publication review
// is one somebody has to be told about, and a defect found while they are
// typing is one they fix without anybody else being involved.

func reviewableBody(overrides func(map[string]any)) json.RawMessage {
	body := map[string]any{
		"schema_version": "2.0",
		"shape":          "shape_tenant",
		"time": map[string]any{
			"target_minutes": 25, "close_reserve_seconds": 120, "max_overrun_seconds": 300,
		},
		"stages": []any{
			map[string]any{"id": "intro", "kind": "opening", "min_questions": 1, "max_questions": 1},
			map[string]any{
				"id": "depth", "kind": "coverage",
				"min_questions": 2, "max_questions": 8,
				"max_follow_ups_per_topic": 3,
				"coverage_from_role": map[string]any{
					"required": true, "minimum_opportunities_each": 1, "max_items": 4,
					"exploration_dimensions": []string{"specific_example", "reasoning"},
				},
			},
			map[string]any{
				"id": "their_questions", "kind": "candidate_questions",
				"min_questions": 0, "max_questions": 1,
			},
			map[string]any{"id": "close", "kind": "closing", "min_questions": 0, "max_questions": 0},
		},
		"fallback_templates": map[string]any{
			"opening":          "Tell me about a piece of work you led.",
			"specific_example": "Could you ground that in one example?",
			"reasoning":        "What led you to that decision?",
			"close":            "Thank you, your interview is complete.",
		},
	}
	if overrides != nil {
		overrides(body)
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return encoded
}

func reviewablePlan(t *testing.T, overrides func(map[string]any)) interview.Plan {
	t.Helper()
	plan, err := interview.ParsePlan(reviewableBody(overrides))
	if err != nil {
		t.Fatalf("the fixture does not parse: %v", err)
	}
	return plan
}

func fourCompetencyRoles() []interview.CatalogueRole {
	return []interview.CatalogueRole{
		{ID: "rl_a", Competencies: []string{"One", "Two", "Three", "Four"}},
		{ID: "rl_b", Competencies: []string{"Alpha", "Beta", "Gamma", "Delta"}},
	}
}

func codesOf(review interview.PlanReview) map[string]interview.PlanFindingSeverity {
	out := map[string]interview.PlanFindingSeverity{}
	for _, finding := range review.Findings {
		out[finding.Code] = finding.Severity
	}
	return out
}

func TestAPlanReachingEveryCompetencyPublishesWithNothingToSay(t *testing.T) {
	review := interview.ReviewPlan(reviewablePlan(t, nil), fourCompetencyRoles())

	if review.Blocked() {
		t.Fatalf("a clean plan was refused: %+v", review.Findings)
	}
	if len(review.Findings) != 0 {
		t.Fatalf("findings = %+v", review.Findings)
	}
	if review.Version != interview.PlanReviewVersion {
		t.Fatalf("version = %q", review.Version)
	}
}

func TestAPlanServingRolesUnequallyIsRefused(t *testing.T) {
	// The property an administrator is most likely to break by accident, and
	// the one no per-campaign report would ever catch: every campaign would be
	// internally consistent while candidates for different roles sat
	// materially different interviews under one plan's name.
	uneven := []interview.CatalogueRole{
		{ID: "rl_small", Competencies: []string{"One", "Two"}},
		{ID: "rl_large", Competencies: []string{"One", "Two", "Three", "Four"}},
	}

	review := interview.ReviewPlan(reviewablePlan(t, nil), uneven)

	if !review.Blocked() {
		t.Fatalf("an unequal plan was allowed: %+v", review.Findings)
	}
	if codesOf(review)[interview.PlanUnequalAcrossRoles] != interview.PlanViolation {
		t.Fatalf("findings = %+v", review.Findings)
	}
	// Both roles are named, because "unequal" without saying between whom is
	// not something an author can fix.
	detail := review.Findings[0].Detail
	if !strings.Contains(detail, "rl_small") || !strings.Contains(detail, "rl_large") {
		t.Fatalf("detail = %q", detail)
	}
}

func TestABoundThatLevelsEveryRoleIsAllowed(t *testing.T) {
	// Fewer competencies each and the same number each. Incomplete is a
	// choice; unequal is the defect.
	uneven := []interview.CatalogueRole{
		{ID: "rl_small", Competencies: []string{"One", "Two"}},
		{ID: "rl_large", Competencies: []string{"One", "Two", "Three", "Four"}},
	}
	capped := reviewablePlan(t, func(body map[string]any) {
		stages := body["stages"].([]any)
		stage := stages[1].(map[string]any)
		stage["coverage_from_role"].(map[string]any)["max_items"] = 2
	})

	review := interview.ReviewPlan(capped, uneven)

	if review.Blocked() {
		t.Fatalf("a levelled plan was refused: %+v", review.Findings)
	}
}

func TestACompetencyTheClockCannotReachIsShownAndNotBlocked(t *testing.T) {
	// The author's own trade-off. A plan is time-bounded and covering
	// everything may not fit; deciding that for somebody would be deciding how
	// their interview goes from a distance. What must not happen is silence:
	// the plan would look complete and the fourth competency would be quietly
	// missing from every interview.
	narrower := reviewablePlan(t, func(body map[string]any) {
		stages := body["stages"].([]any)
		stage := stages[1].(map[string]any)
		stage["coverage_from_role"].(map[string]any)["max_items"] = 3
	})

	review := interview.ReviewPlan(narrower, fourCompetencyRoles())

	if review.Blocked() {
		t.Fatalf("a trade-off was refused: %+v", review.Findings)
	}
	if codesOf(review)[interview.PlanCompetencyUnreached] != interview.PlanObservation {
		t.Fatalf("findings = %+v", review.Findings)
	}
	// The competency is named, so the author knows what they are giving up.
	if !strings.Contains(review.Findings[0].Detail, "Four") {
		t.Fatalf("detail = %q", review.Findings[0].Detail)
	}
}

func TestARoleThatWouldBeAskedNothingIsRefused(t *testing.T) {
	// The line between a trade-off and a defect: some coverage against a clock
	// is a choice, none is a candidate assessed on nothing they were asked.
	empty := reviewablePlan(t, func(body map[string]any) {
		stages := body["stages"].([]any)
		stage := stages[1].(map[string]any)
		stage["coverage_from_role"].(map[string]any)["max_items"] = 1
	})

	review := interview.ReviewPlan(empty, []interview.CatalogueRole{
		{ID: "rl_none", Competencies: nil},
		{ID: "rl_one", Competencies: []string{"One"}},
	})

	if !review.Blocked() {
		t.Fatalf("a role asked nothing was allowed: %+v", review.Findings)
	}
	if codesOf(review)[interview.PlanRoleUncovered] != interview.PlanViolation {
		t.Fatalf("findings = %+v", review.Findings)
	}
}

func TestTwoObligationsSharingOneFallbackIsRefused(t *testing.T) {
	// A degraded interview would ask the same words for two different
	// obligations, the candidate would hear one question twice, and the
	// coverage ledger would record both dimensions as explored.
	duplicated := reviewablePlan(t, func(body map[string]any) {
		templates := body["fallback_templates"].(map[string]any)
		templates["reasoning"] = templates["specific_example"]
	})

	review := interview.ReviewPlan(duplicated, fourCompetencyRoles())

	if !review.Blocked() {
		t.Fatalf("a duplicated fallback was allowed: %+v", review.Findings)
	}
	if codesOf(review)[interview.PlanFallbackDuplicated] != interview.PlanViolation {
		t.Fatalf("findings = %+v", review.Findings)
	}
}

func TestAPlanWithNoRoomToFollowUpIsShownAndNotBlocked(t *testing.T) {
	// An interview that only just fits is still an interview. What it loses is
	// the follow-up that turns an answer into evidence, and that loss is
	// invisible in any single transcript.
	tight := reviewablePlan(t, func(body map[string]any) {
		body["time"].(map[string]any)["target_minutes"] = 10
	})

	review := interview.ReviewPlan(tight, fourCompetencyRoles())

	if review.Blocked() {
		t.Fatalf("a tight plan was refused: %+v", review.Findings)
	}
	if codesOf(review)[interview.PlanLittleRoomToProbe] != interview.PlanObservation {
		t.Fatalf("findings = %+v (fraction %.2f)", review.Findings, review.BudgetFraction)
	}
}

func TestTheReviewRecordsWhatItWasComputedAgainst(t *testing.T) {
	// The same plan reviewed against a different catalogue is a different
	// answer, so a review that does not say which roles it bound cannot be
	// checked afterwards.
	review := interview.ReviewPlan(reviewablePlan(t, nil), fourCompetencyRoles())

	if len(review.RolesBound) != 2 {
		t.Fatalf("roles = %v", review.RolesBound)
	}
	if review.ReachablePerRole["rl_a"] != 4 {
		t.Fatalf("reachable = %v", review.ReachablePerRole)
	}
	if review.BudgetFraction <= 0 || review.BudgetFraction >= 1 {
		t.Fatalf("fraction = %v", review.BudgetFraction)
	}
}

func TestTheReviewIsDeterministic(t *testing.T) {
	// An author who changes nothing and sees a different answer stops trusting
	// the answer.
	plan := reviewablePlan(t, func(body map[string]any) {
		stages := body["stages"].([]any)
		stage := stages[1].(map[string]any)
		stage["coverage_from_role"].(map[string]any)["max_items"] = 3
	})
	roles := fourCompetencyRoles()

	first := interview.ReviewPlan(plan, roles)
	second := interview.ReviewPlan(plan, roles)

	if len(first.Findings) != len(second.Findings) {
		t.Fatalf("%d then %d findings", len(first.Findings), len(second.Findings))
	}
	for index := range first.Findings {
		if first.Findings[index] != second.Findings[index] {
			t.Fatalf("finding %d differs between runs", index)
		}
	}
}

func TestAPlanNamingItsOwnCoverageIsNotJudgedAgainstRoles(t *testing.T) {
	// A campaign plan that names competencies literally does not serve the
	// catalogue's roles, and role findings for it would be noise in a review
	// somebody has to read.
	literal := reviewablePlan(t, func(body map[string]any) {
		stages := body["stages"].([]any)
		stage := stages[1].(map[string]any)
		delete(stage, "coverage_from_role")
		stage["coverage_items"] = []any{
			map[string]any{
				"id": "systems-design", "required": true, "priority": 1,
				"minimum_opportunities":  1,
				"exploration_dimensions": []string{"specific_example", "reasoning"},
			},
		}
	})

	review := interview.ReviewPlan(literal, fourCompetencyRoles())

	if review.Blocked() {
		t.Fatalf("a literal plan was refused against roles it does not serve: %+v",
			review.Findings)
	}
	if len(review.ReachablePerRole) != 0 {
		t.Fatalf("reachable = %v", review.ReachablePerRole)
	}
}
