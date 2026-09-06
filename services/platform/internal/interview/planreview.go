package interview

import (
	"fmt"
	"sort"
	"strings"
)

// What a plan does to the candidates who sit it.
//
// ParsePlan decides whether a plan is well-formed and runnable. This decides
// whether it is a plan anybody should sit, which is a different question and
// one that only has an answer once the roles it will serve are known: a stage
// taking three competencies is fine for a role that holds three and leaves a
// gap in every interview for a role that holds four.
//
// It exists here rather than only in the evaluation harness because a tenant
// administrator authoring a plan needs the answer while they are authoring it.
// A defect found at publication review is a defect somebody has to be told
// about; a defect found at the moment they typed it is one they fix without
// anybody else being involved.
//
// Two severities, and the line between them is the design. A violation is a
// plan that would harm somebody who sat it, and publication refuses. An
// observation is a choice the author should see: it is shown and never
// blocked, because a plan is time-bounded and covering everything may not fit,
// and deciding that for somebody would be deciding how their interview goes
// from a distance.

// PlanReviewVersion names the rules a plan was judged under.
const PlanReviewVersion = "plan-review-1"

// PlanFindingSeverity separates a refusal from advice.
type PlanFindingSeverity string

const (
	// PlanViolation is a plan that would harm somebody who sat it.
	PlanViolation PlanFindingSeverity = "violation"
	// PlanObservation is a choice the author should see and may keep.
	PlanObservation PlanFindingSeverity = "observation"
)

// Plan review reason codes, stable across rewording of the detail.
const (
	PlanRoleUncovered       = "ROLE_UNCOVERED"
	PlanUnequalAcrossRoles  = "UNEQUAL_ACROSS_ROLES"
	PlanCompetencyUnreached = "COMPETENCY_UNREACHABLE"
	PlanFallbackDuplicated  = "FALLBACK_DUPLICATED"
	PlanLittleRoomToProbe   = "LITTLE_ROOM_TO_FOLLOW_UP"
)

// PlanFinding is one thing worth saying about a plan.
type PlanFinding struct {
	Code     string              `json:"code"`
	Severity PlanFindingSeverity `json:"severity"`
	// Detail is written for the person authoring the plan, in terms of the
	// interview rather than of the data structure.
	Detail string `json:"detail"`
}

// PlanReview is everything worth saying about one plan, worst first.
type PlanReview struct {
	Version string `json:"version"`
	// RolesBound is what the review was computed against, because the same
	// plan reviewed against a different catalogue is a different answer.
	RolesBound []string      `json:"roles_bound"`
	Findings   []PlanFinding `json:"findings,omitempty"`
	// ReachablePerRole is how many of each role's competencies this plan can
	// reach, which is the number an author is usually trying to change.
	ReachablePerRole map[string]int `json:"reachable_per_role,omitempty"`
	// BudgetFraction is how much of the time the required questions consume.
	// A number to watch move rather than a boolean that hides a trend.
	BudgetFraction float64 `json:"budget_fraction"`
}

// Blocked answers whether this review refuses publication.
func (r PlanReview) Blocked() bool {
	for _, finding := range r.Findings {
		if finding.Severity == PlanViolation {
			return true
		}
	}
	return false
}

// CatalogueRole is one role a plan will be run for.
type CatalogueRole struct {
	ID           string
	Competencies []string
}

// ReviewPlan answers what a plan does to the candidates who sit it.
//
// Deterministic in findings and order, so two reviews of one plan say the same
// thing: an author who changes nothing and sees a different answer stops
// trusting the answer.
func ReviewPlan(plan Plan, roles []CatalogueRole) PlanReview {
	review := PlanReview{Version: PlanReviewVersion}
	for _, role := range roles {
		review.RolesBound = append(review.RolesBound, role.ID)
	}
	sort.Strings(review.RolesBound)

	review.ReachablePerRole = reachablePerRole(plan, roles)
	review.Findings = append(review.Findings, roleFindings(plan, roles, review.ReachablePerRole)...)
	review.Findings = append(review.Findings, duplicateFallbacks(plan)...)

	fraction, tight := budgetPressure(plan, review.ReachablePerRole)
	review.BudgetFraction = fraction
	review.Findings = append(review.Findings, tight...)

	order := map[PlanFindingSeverity]int{PlanViolation: 0, PlanObservation: 1}
	sort.SliceStable(review.Findings, func(a, b int) bool {
		left, right := review.Findings[a], review.Findings[b]
		if order[left.Severity] != order[right.Severity] {
			return order[left.Severity] < order[right.Severity]
		}
		if left.Code != right.Code {
			return left.Code < right.Code
		}
		return left.Detail < right.Detail
	})
	return review
}

// reachablePerRole counts what each role's candidates can be asked about.
//
// Empty for a plan whose coverage stages name their items literally: such a
// plan does not serve the catalogue's roles, and role findings for it would be
// noise in a review somebody has to read.
func reachablePerRole(plan Plan, roles []CatalogueRole) map[string]int {
	var sources []*RoleCoverage
	for _, stage := range plan.Stages {
		if stage.CoverageFromRole != nil {
			sources = append(sources, stage.CoverageFromRole)
		}
	}
	if len(sources) == 0 {
		return nil
	}

	reachable := make(map[string]int, len(roles))
	for _, role := range roles {
		total := 0
		for _, source := range sources {
			if source.MaxItems < len(role.Competencies) {
				total += source.MaxItems
				continue
			}
			total += len(role.Competencies)
		}
		if total < 0 {
			total = 0
		}
		reachable[role.ID] = total
	}
	return reachable
}

func roleFindings(plan Plan, roles []CatalogueRole, reachable map[string]int) []PlanFinding {
	if len(reachable) == 0 {
		return nil
	}
	var findings []PlanFinding

	uncovered := make([]string, 0)
	counts := map[int]bool{}
	for id, count := range reachable {
		if count == 0 {
			uncovered = append(uncovered, id)
			continue
		}
		counts[count] = true
	}
	sort.Strings(uncovered)
	for _, id := range uncovered {
		findings = append(findings, PlanFinding{
			Code: PlanRoleUncovered, Severity: PlanViolation,
			Detail: fmt.Sprintf(
				"role %s receives no required opportunity at all, so a candidate for "+
					"it would be assessed on nothing they were asked about", id),
		})
	}

	if len(counts) > 1 {
		spread := make([]string, 0, len(reachable))
		for id, count := range reachable {
			spread = append(spread, fmt.Sprintf("%s: %d", id, count))
		}
		sort.Strings(spread)
		findings = append(findings, PlanFinding{
			Code: PlanUnequalAcrossRoles, Severity: PlanViolation,
			Detail: fmt.Sprintf(
				"this plan reaches a different number of competencies for different "+
					"roles (%s). Candidates who sat the same named interview were not "+
					"offered the same chance, and no per-campaign report would catch it "+
					"because each campaign would be internally consistent",
				strings.Join(spread, ", ")),
		})
	}

	ordered := make([]CatalogueRole, len(roles))
	copy(ordered, roles)
	sort.Slice(ordered, func(a, b int) bool { return ordered[a].ID < ordered[b].ID })
	for _, role := range ordered {
		got := reachable[role.ID]
		held := len(role.Competencies)
		if got <= 0 || got >= held {
			continue
		}
		missed := role.Competencies[got:]
		findings = append(findings, PlanFinding{
			Code: PlanCompetencyUnreached, Severity: PlanObservation,
			Detail: fmt.Sprintf(
				"role %s has %d competencies and this plan reaches %d, so every "+
					"candidate for it is never asked about %s",
				role.ID, held, got, strings.Join(quoted(missed), ", ")),
		})
	}
	return findings
}

// duplicateFallbacks reports two obligations discharged with the same words.
//
// Worse than it looks: the candidate hears one question twice and the coverage
// ledger records two different dimensions as explored. Both halves are wrong,
// and only somebody reading the plan would ever notice.
func duplicateFallbacks(plan Plan) []PlanFinding {
	byText := map[string][]string{}
	for name, text := range plan.FallbackTemplates {
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			continue
		}
		byText[trimmed] = append(byText[trimmed], name)
	}

	texts := make([]string, 0, len(byText))
	for text := range byText {
		texts = append(texts, text)
	}
	sort.Strings(texts)

	var findings []PlanFinding
	for _, text := range texts {
		names := byText[text]
		if len(names) < 2 {
			continue
		}
		sort.Strings(names)
		findings = append(findings, PlanFinding{
			Code: PlanFallbackDuplicated, Severity: PlanViolation,
			Detail: fmt.Sprintf(
				"%s share one fallback, so a degraded interview would ask the same "+
					"words for different obligations and record both as explored",
				strings.Join(names, " and ")),
		})
	}
	return findings
}

// budgetPressure answers how much of the clock the required work consumes.
func budgetPressure(plan Plan, reachable map[string]int) (float64, []PlanFinding) {
	budget := plan.Time.TargetMinutes*60 - plan.Time.CloseReserveSeconds
	if budget <= 0 {
		// ParsePlan refuses this before a review ever runs, so reaching it
		// means the plan was built rather than parsed. Nothing to divide by.
		return 0, nil
	}

	// The smallest role decides, because that is the interview that actually
	// runs: a stage bound to four items against a three-competency role asks
	// three questions.
	smallest := 0
	first := true
	for _, count := range reachable {
		if first || count < smallest {
			smallest, first = count, false
		}
	}

	required := 0
	for _, stage := range plan.Stages {
		owed := 0
		for _, item := range stage.CoverageItems {
			if item.Required {
				owed += item.MinimumOpportunities
			}
		}
		if source := stage.CoverageFromRole; source != nil && source.Required {
			bound := source.MaxItems
			if !first && smallest < bound {
				bound = smallest
			}
			owed += bound * source.MinimumOpportunitiesEach
		}
		if owed < stage.MinQuestions {
			owed = stage.MinQuestions
		}
		required += owed
	}

	needed := required * secondsPerQuestion
	fraction := float64(needed) / float64(budget)
	if fraction <= tightAtFraction {
		return fraction, nil
	}
	return fraction, []PlanFinding{{
		Code: PlanLittleRoomToProbe, Severity: PlanObservation,
		Detail: fmt.Sprintf(
			"required questions use %.0f%% of the budget, leaving little room to "+
				"follow up on what a candidate says. An interview that only just fits "+
				"is still an interview, and what it loses is the follow-up that turns "+
				"an answer into evidence", fraction*100),
	}}
}

func quoted(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, fmt.Sprintf("%q", value))
	}
	return out
}
