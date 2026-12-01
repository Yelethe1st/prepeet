package interview

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// The executable interview plan (ICT-05).
//
// A plan used to be a shape and a list of stage names: a label for a
// structure rather than the structure. The controller cannot run that. It
// needs to know how many questions a stage may ask, which coverage it owes,
// how long it has, and what to say when the provider fails, and none of that
// can live in a prompt. A prompt cannot enforce a limit, and a model must not
// be asked to respect a budget it is also allowed to compute.
//
// So the plan is data, and this is the reader that decides whether a plan can
// be run at all. It is wired as the registry's validator for the plan type,
// which means an unrunnable plan is refused at publication rather than
// discovered at the moment a candidate joins a room.
//
// What this file cannot check is anything about other artifacts: whether a
// coverage item exists in the pinned rubric, or an obligation in the pinned
// rule pack. Those are cross-artifact and belong where both are in hand, at
// campaign opening and at composition. This reader owns the plan's own
// coherence and its feasibility against its own clock.

// PlanSchemaVersion is the plan shape this reader implements.
//
// It is checked rather than assumed: a 1.0 body is a stage-name list with no
// limits, no coverage and no fallbacks, and reading one as if it were a v2
// would produce a plan whose every budget was zero, which the controller
// would enforce literally.
const PlanSchemaVersion = "2.0"

// PlanFeasibilityVersion names the arithmetic behind the feasibility
// estimate, recorded on every parsed plan.
//
// The estimate is a judgement about how long an interview takes, and that
// judgement will change. Without a version, "this plan was feasible when it
// was published" is a claim nothing can check later, and a plan published
// under a looser estimate would be indistinguishable from one published
// under a stricter.
const PlanFeasibilityVersion = "plan-feasibility-1"

// StageKind is what a stage is for. Closed, because the controller
// implements each one: an unknown kind is a stage nothing knows how to run.
type StageKind string

const (
	// StageOpening greets, discloses, and asks the first question.
	StageOpening StageKind = "opening"
	// StageCoverage is where competency questions and their follow-ups
	// happen, and the only kind that may carry coverage items.
	StageCoverage StageKind = "coverage"
	// StageCandidateQuestions hands the floor to the candidate.
	StageCandidateQuestions StageKind = "candidate_questions"
	// StageClosing wraps up. Every plan has exactly one, last, because a
	// plan whose ending is unreachable has no ending.
	StageClosing StageKind = "closing"
)

// explorationDimensions are the ways one competency can be explored.
//
// Closed for the same reason stage kinds are: a dimension the controller
// cannot propose and has no fallback template for is a coverage obligation
// nothing can discharge. They are also the vocabulary the coverage ledger
// reports in, so an open set would make two plans' coverage incomparable.
var explorationDimensions = map[string]bool{
	"specific_example": true,
	"candidate_action": true,
	"reasoning":        true,
	"tradeoffs":        true,
	"outcome":          true,
}

// The conservative per-question cost behind the feasibility estimate, in
// seconds. Deliberately a floor rather than an average: the validator's job
// is to block the impossible, and an average would refuse plans that a brisk
// interview would have completed comfortably.
//
// A person's answer is the term nobody can predict, which is why an estimate
// that clears is a warning rather than a promise.
const (
	secondsAskingAQuestion  = 15
	secondsForAShortAnswer  = 60
	secondsDecidingWhatNext = 5
	secondsBetweenQuestions = 5

	secondsPerQuestion = secondsAskingAQuestion + secondsForAShortAnswer +
		secondsDecidingWhatNext + secondsBetweenQuestions

	// tightAtFraction is where a plan stops being comfortable. Above it the
	// plan publishes with a warning: the required questions alone would use
	// most of the budget, leaving the interviewer no room to follow up on
	// anything a candidate says.
	tightAtFraction = 0.75
)

// CoverageItem is one competency a stage owes the candidate an opportunity
// to speak to, and the dimensions along which it may be explored.
type CoverageItem struct {
	ID string `json:"id"`
	// Required items must be scheduled. Optional ones are taken if there
	// is room, which is what makes an unreached optional item ordinary and
	// an unreached required item a process fact worth recording.
	Required bool `json:"required"`
	// Priority orders the required items when there is not room for the
	// optional ones. Lower is sooner.
	Priority int `json:"priority"`
	// MinimumOpportunities is how many distinct chances the candidate is
	// owed, never how many questions must be asked about it.
	MinimumOpportunities  int      `json:"minimum_opportunities"`
	ExplorationDimensions []string `json:"exploration_dimensions"`
}

// RoleCoverage is a coverage stage that owes the role's competencies rather
// than a list the plan could name.
//
// The platform's plans are published per shape and a shape is run for eight
// different roles, so a shape plan cannot name competencies: it does not know
// them. The alternative was a plan per role and shape, which multiplies the
// authored content by the catalogue and makes adding a role a content project
// rather than a data change, which is the thing CAT-03 exists to prevent.
//
// A campaign that knows its role still writes coverage_items literally. A
// stage carries one form or the other, never both, and both bind to the same
// runtime structure.
type RoleCoverage struct {
	Required bool `json:"required"`
	// MinimumOpportunitiesEach is what every bound competency is owed.
	MinimumOpportunitiesEach int `json:"minimum_opportunities_each"`
	// MaxItems bounds how many of the role's competencies this stage takes,
	// and is required: without it the stage's obligations depend on a role
	// the plan has never seen, and feasibility could not be judged at
	// publication at all.
	MaxItems              int      `json:"max_items"`
	ExplorationDimensions []string `json:"exploration_dimensions"`
}

// Stage is one segment of the interview, with the limits the controller
// enforces on it.
type Stage struct {
	ID           string    `json:"id"`
	Kind         StageKind `json:"kind"`
	MinQuestions int       `json:"min_questions"`
	MaxQuestions int       `json:"max_questions"`
	// MaxFollowUpsPerTopic is required on a coverage stage and must be
	// present rather than defaulted: an absent limit reads as zero, and a
	// zero limit silently forbids the follow-up that makes an answer
	// usable as evidence.
	MaxFollowUpsPerTopic *int     `json:"max_follow_ups_per_topic"`
	RequiredObligations  []string `json:"required_obligations"`
	// CoverageItems and CoverageFromRole are the two forms of a coverage
	// stage's obligations. Exactly one is set.
	CoverageItems    []CoverageItem `json:"coverage_items"`
	CoverageFromRole *RoleCoverage  `json:"coverage_from_role"`
}

// PlanTime is the plan's clock, which Go enforces and the model is told
// about but never computes.
type PlanTime struct {
	TargetMinutes int `json:"target_minutes"`
	// CloseReserveSeconds is held back for wrapping up, and no proposal may
	// spend it. An interview that runs out of time mid-answer and stops is
	// a worse experience than one that ends a question early.
	CloseReserveSeconds int `json:"close_reserve_seconds"`
	// MaxOverrunSeconds is how far past target the interview may run before
	// the hard deadline, which is a refusal rather than a suggestion.
	MaxOverrunSeconds int `json:"max_overrun_seconds"`
}

// Plan is one published, runnable interview plan.
type Plan struct {
	SchemaVersion     string            `json:"schema_version"`
	Shape             string            `json:"shape"`
	Time              PlanTime          `json:"time"`
	Stages            []Stage           `json:"stages"`
	FallbackTemplates map[string]string `json:"fallback_templates"`

	// FeasibilityVersion records which arithmetic judged this plan runnable.
	FeasibilityVersion string `json:"-"`
	// Warnings are the things a plan author should look at but which do not
	// make the plan unrunnable. The estimate cannot know how long a person
	// will answer, so a tight plan is flagged rather than refused.
	Warnings []string `json:"-"`
	// RetakeQuestion is set only on a plan RetakePlan derived: the one
	// question the session exists to ask again, in its original words. Never
	// read from a published plan, so no author can make an interview hold a
	// candidate to one sentence.
	RetakeQuestion string `json:"-"`
}

// ObligationText answers the pinned words for one required obligation.
//
// The template is the obligation. "Recording reminder" is an identifier;
// what the candidate must hear is a sentence somebody approved, and the
// validator holds a disclosure proposal to it character for character.
// Empty for an obligation the plan does not name, which validation makes
// impossible for a plan that parsed.
func (p Plan) ObligationText(id string) string { return p.FallbackTemplates[id] }

// Obligations lists what a stage owes, in the plan's own order.
func (p Plan) Obligations(stageID string) []string {
	for _, stage := range p.Stages {
		if stage.ID == stageID {
			return stage.RequiredObligations
		}
	}
	return nil
}

// Closing answers the plan's closing stage, which validation guarantees
// exists and is last.
func (p Plan) Closing() Stage { return p.Stages[len(p.Stages)-1] }

// StageForNextQuestion answers which stage a next question would belong to,
// given where the interview has reached.
//
// The fold names the stage the last question belonged to, which is what "where
// are we" means. Deciding what to ask next is a different question, and it is
// asked at exactly the moment the two disagree: a stage that has spent its
// budget is still where the interview is, and is not where the next question
// goes. Keeping them separate means the fold never has to guess forward and
// this never has to look backward.
//
// Both the validator and the projection handed to the model resolve the stage
// through here, so the stage a model is told it is in is the stage its
// proposal will be judged against. False when no stage can take another
// question, which is a real state and the reason a closing stage exists.
func (p Plan) StageForNextQuestion(current StageState) (Stage, bool) {
	asked := current.QuestionsAsked
	for index := current.Index; index >= 0 && index < len(p.Stages); index++ {
		if p.Stages[index].MaxQuestions > asked {
			return p.Stages[index], true
		}
		// Only the stage the interview is actually in has questions already
		// against it; every stage after it starts empty.
		asked = 0
	}
	return Stage{}, false
}

// RequiredQuestions is the least number of questions this plan can be run
// with: each stage's minimum, raised where required coverage owes more
// opportunities than that minimum would provide.
func (p Plan) RequiredQuestions() int {
	total := 0
	for _, stage := range p.Stages {
		total += requiredIn(stage)
	}
	return total
}

// requiredIn is one stage's least question count.
//
// A role-sourced stage is counted at its worst case, max_items competencies
// each owed their minimum, because publication has to answer whether the plan
// is runnable for every role it might be run for, not for the smallest.
func requiredIn(stage Stage) int {
	owed := 0
	for _, item := range stage.CoverageItems {
		if item.Required {
			owed += item.MinimumOpportunities
		}
	}
	if source := stage.CoverageFromRole; source != nil && source.Required {
		owed += source.MaxItems * source.MinimumOpportunitiesEach
	}
	if owed > stage.MinQuestions {
		return owed
	}
	return stage.MinQuestions
}

// BindRole resolves a role-sourced coverage stage against one role's
// competencies, answering the plan the controller actually runs.
//
// Called at composition, where the role is known: a shape plan is published
// once and bound per session, so the pinned plan and the pinned catalogue
// together determine the obligations, and both are already frozen. A plan
// with no role-sourced stage binds to itself.
//
// Competencies beyond the stage's max_items are dropped in the order given,
// which is the catalogue's order, so two sessions on one role bind
// identically. Fewer competencies than max_items is ordinary and binds them
// all.
func (p Plan) BindRole(competencyIDs []string) (Plan, error) {
	bound := p
	bound.Stages = make([]Stage, len(p.Stages))
	copy(bound.Stages, p.Stages)

	for index, stage := range bound.Stages {
		source := stage.CoverageFromRole
		if source == nil {
			continue
		}
		if len(competencyIDs) == 0 {
			return Plan{}, fmt.Errorf(
				"interview: stage %q covers the role's competencies and the role names none",
				stage.ID)
		}
		take := competencyIDs
		if source.MaxItems < len(take) {
			take = take[:source.MaxItems]
		}
		items := make([]CoverageItem, 0, len(take))
		for order, id := range take {
			items = append(items, CoverageItem{
				ID:       id,
				Required: source.Required,
				// The catalogue's order is the priority order. It is the
				// order a recruiter wrote the competencies in, which is the
				// only stated preference anything has.
				Priority:              order + 1,
				MinimumOpportunities:  source.MinimumOpportunitiesEach,
				ExplorationDimensions: source.ExplorationDimensions,
			})
		}
		stage.CoverageItems = items
		stage.CoverageFromRole = nil
		bound.Stages[index] = stage
	}
	return bound, nil
}

// ParsePlan reads and validates one published plan body.
//
// Every refusal names the field or identifier at fault, because a plan is
// written by a person who has to know what to change, and "invalid plan" is
// not something anyone can act on.
func ParsePlan(body json.RawMessage) (Plan, error) {
	var plan Plan
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return Plan{}, fmt.Errorf("interview: the plan does not decode: %w", err)
	}
	if plan.SchemaVersion != PlanSchemaVersion {
		return Plan{}, fmt.Errorf(
			"interview: the plan declares schema_version %q and this reader implements %q",
			plan.SchemaVersion, PlanSchemaVersion)
	}
	if plan.Shape == "" {
		return Plan{}, fmt.Errorf("interview: the plan names no shape")
	}
	if err := validateStages(plan.Stages); err != nil {
		return Plan{}, err
	}
	if err := validateTime(plan); err != nil {
		return Plan{}, err
	}
	if err := validateFallbacks(plan); err != nil {
		return Plan{}, err
	}
	plan.FeasibilityVersion = PlanFeasibilityVersion
	plan.Warnings = warningsFor(plan)
	return plan, nil
}

// validateStages checks the stages against each other and against the kinds
// the controller implements.
func validateStages(stages []Stage) error {
	if len(stages) == 0 {
		return fmt.Errorf("interview: the plan has no stages")
	}

	seen := map[string]bool{}
	covered := map[string]string{}
	closings := 0
	for index, stage := range stages {
		if stage.ID == "" {
			return fmt.Errorf("interview: stage %d has no id", index)
		}
		if seen[stage.ID] {
			return fmt.Errorf("interview: two stages share the id %q", stage.ID)
		}
		seen[stage.ID] = true

		switch stage.Kind {
		case StageOpening, StageCoverage, StageCandidateQuestions, StageClosing:
		default:
			return fmt.Errorf("interview: stage %q has kind %q, which nothing implements",
				stage.ID, stage.Kind)
		}
		if stage.Kind == StageClosing {
			closings++
			// Last, not merely present. A closing stage with stages after
			// it is a plan whose ending is not an ending, and the
			// controller would have to invent an order to leave it.
			if index != len(stages)-1 {
				return fmt.Errorf("interview: the closing stage %q is not last", stage.ID)
			}
		}

		if stage.MinQuestions < 0 || stage.MaxQuestions < 0 {
			return fmt.Errorf("interview: stage %q has a negative question count", stage.ID)
		}
		if stage.MinQuestions > stage.MaxQuestions {
			return fmt.Errorf("interview: stage %q sets min_questions %d above max_questions %d",
				stage.ID, stage.MinQuestions, stage.MaxQuestions)
		}
		if err := validateCoverage(stage, covered); err != nil {
			return err
		}
	}

	if closings != 1 {
		return fmt.Errorf("interview: the plan has %d closing stages and needs exactly one", closings)
	}
	return nil
}

// validateCoverage checks one stage's coverage items, and records each id in
// covered so a competency required in two stages is caught.
func validateCoverage(stage Stage, covered map[string]string) error {
	if stage.Kind != StageCoverage {
		if len(stage.CoverageItems) > 0 || stage.CoverageFromRole != nil {
			return fmt.Errorf("interview: stage %q is %s and carries coverage_items, which only a coverage stage may",
				stage.ID, stage.Kind)
		}
		if stage.MaxFollowUpsPerTopic != nil {
			return fmt.Errorf("interview: stage %q is %s and sets max_follow_ups_per_topic, which has no meaning outside a coverage stage",
				stage.ID, stage.Kind)
		}
		return nil
	}

	// One form or the other. Both would leave two answers to what the stage
	// owes and no rule for which wins.
	if len(stage.CoverageItems) > 0 && stage.CoverageFromRole != nil {
		return fmt.Errorf("interview: coverage stage %q names coverage_items and also covers the role's competencies; it owes one or the other",
			stage.ID)
	}
	if len(stage.CoverageItems) == 0 && stage.CoverageFromRole == nil {
		return fmt.Errorf("interview: coverage stage %q has no coverage_items, so it owes nothing and would run to no purpose",
			stage.ID)
	}
	if stage.MaxFollowUpsPerTopic == nil {
		return fmt.Errorf("interview: coverage stage %q sets no max_follow_ups_per_topic; an unbounded follow-up limit is how an interview never leaves one topic",
			stage.ID)
	}
	if *stage.MaxFollowUpsPerTopic < 0 {
		return fmt.Errorf("interview: coverage stage %q sets max_follow_ups_per_topic to %d",
			stage.ID, *stage.MaxFollowUpsPerTopic)
	}

	if source := stage.CoverageFromRole; source != nil {
		if source.MaxItems < 1 {
			return fmt.Errorf("interview: coverage stage %q covers the role's competencies and sets max_items to %d; without a bound its obligations depend on a role the plan has not seen, and feasibility cannot be judged at publication",
				stage.ID, source.MaxItems)
		}
		if source.MinimumOpportunitiesEach < 1 {
			return fmt.Errorf("interview: coverage stage %q sets minimum_opportunities_each to %d; an item owed no opportunity is not coverage",
				stage.ID, source.MinimumOpportunitiesEach)
		}
		if err := checkDimensions(stage.ID, source.ExplorationDimensions); err != nil {
			return err
		}
		if owed := source.MaxItems * source.MinimumOpportunitiesEach; source.Required && owed > stage.MaxQuestions {
			return fmt.Errorf("interview: stage %q owes %d required opportunities and may ask at most %d questions",
				stage.ID, owed, stage.MaxQuestions)
		}
		return nil
	}

	owed := 0
	for _, item := range stage.CoverageItems {
		if item.ID == "" {
			return fmt.Errorf("interview: a coverage item in stage %q has no id", stage.ID)
		}
		if where, already := covered[item.ID]; already {
			return fmt.Errorf("interview: %q is covered in both %q and %q; one competency belongs to one stage, or its opportunities cannot be counted",
				item.ID, where, stage.ID)
		}
		covered[item.ID] = stage.ID

		if item.MinimumOpportunities < 1 {
			return fmt.Errorf("interview: %q sets minimum_opportunities to %d; an item owed no opportunity is not coverage",
				item.ID, item.MinimumOpportunities)
		}
		if item.Required && item.Priority < 1 {
			return fmt.Errorf("interview: required item %q has priority %d, so the scheduler cannot order it",
				item.ID, item.Priority)
		}
		if err := checkDimensions(item.ID, item.ExplorationDimensions); err != nil {
			return err
		}
		if item.Required {
			owed += item.MinimumOpportunities
		}
	}

	// The stage's own budget has to hold what it owes, whatever the clock
	// says: a stage that cannot ask enough questions to meet its required
	// coverage is unrunnable arithmetic, not a tight schedule.
	if owed > stage.MaxQuestions {
		return fmt.Errorf("interview: stage %q owes %d required opportunities and may ask at most %d questions",
			stage.ID, owed, stage.MaxQuestions)
	}
	return nil
}

// checkDimensions validates one coverage obligation's exploration
// dimensions. owner names the item or stage, so a refusal points at the
// thing an author has to edit.
func checkDimensions(owner string, dimensions []string) error {
	if len(dimensions) == 0 {
		return fmt.Errorf("interview: %q lists no exploration_dimensions, so nothing can say it was explored",
			owner)
	}
	seen := map[string]bool{}
	for _, dimension := range dimensions {
		if !explorationDimensions[dimension] {
			return fmt.Errorf("interview: %q explores %q, which is not a dimension the controller can propose",
				owner, dimension)
		}
		if seen[dimension] {
			return fmt.Errorf("interview: %q lists %q twice", owner, dimension)
		}
		seen[dimension] = true
	}
	return nil
}

// validateTime checks the clock, including whether the plan's required work
// fits inside it.
func validateTime(plan Plan) error {
	if plan.Time.TargetMinutes < 1 {
		return fmt.Errorf("interview: the plan sets target_minutes to %d", plan.Time.TargetMinutes)
	}
	if plan.Time.MaxOverrunSeconds < 0 {
		return fmt.Errorf("interview: the plan sets a negative max_overrun_seconds")
	}
	if plan.Time.CloseReserveSeconds < 1 {
		return fmt.Errorf("interview: the plan sets close_reserve_seconds to %d; an interview with no reserve ends mid-answer rather than wrapping up",
			plan.Time.CloseReserveSeconds)
	}

	budget := plan.Time.TargetMinutes*60 - plan.Time.CloseReserveSeconds
	if budget <= 0 {
		return fmt.Errorf("interview: close_reserve_seconds (%d) leaves no time inside target_minutes (%d)",
			plan.Time.CloseReserveSeconds, plan.Time.TargetMinutes)
	}
	if needed := plan.RequiredQuestions() * secondsPerQuestion; needed > budget {
		return fmt.Errorf("interview: the plan's %d required questions need about %d minutes and its budget is %d minutes after the closing reserve",
			plan.RequiredQuestions(), needed/60, budget/60)
	}
	return nil
}

// validateFallbacks checks that every action the plan may need to take has
// approved words available when the provider does not answer.
//
// A missing template is not a cosmetic gap. The alternative to a plan-aware
// fallback is a generic question, asked at a moment the plan had a specific
// obligation for, which is how a failed provider quietly costs a candidate
// their coverage.
func validateFallbacks(plan Plan) error {
	needed := map[string]string{}
	for _, stage := range plan.Stages {
		switch stage.Kind {
		case StageOpening:
			needed["opening"] = stage.ID
		case StageClosing:
			needed["close"] = stage.ID
		case StageCoverage:
			for _, item := range stage.CoverageItems {
				for _, dimension := range item.ExplorationDimensions {
					needed[dimension] = item.ID
				}
			}
			if source := stage.CoverageFromRole; source != nil {
				for _, dimension := range source.ExplorationDimensions {
					needed[dimension] = stage.ID
				}
			}
		case StageCandidateQuestions:
			// The candidate asks; the interviewer has nothing scripted to
			// fall back to, because there is no question to generate.
		}
		// An obligation's words are its template. A required disclosure is
		// spoken verbatim and the validator holds the proposal to those
		// words, so a plan that names an obligation without them would be
		// naming something nobody could ever satisfy.
		for _, obligation := range stage.RequiredObligations {
			needed[obligation] = stage.ID
		}
	}

	missing := make([]string, 0, len(needed))
	for template, owner := range needed {
		if strings.TrimSpace(plan.FallbackTemplates[template]) == "" {
			missing = append(missing, fmt.Sprintf("%s (needed by %s)", template, owner))
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return fmt.Errorf("interview: the plan has no fallback template for %s",
			strings.Join(missing, ", "))
	}
	return nil
}

// warningsFor flags what an author should look at in a plan that is
// nonetheless runnable.
func warningsFor(plan Plan) []string {
	var warnings []string
	budget := plan.Time.TargetMinutes*60 - plan.Time.CloseReserveSeconds
	needed := plan.RequiredQuestions() * secondsPerQuestion
	if float64(needed) > float64(budget)*tightAtFraction {
		warnings = append(warnings, fmt.Sprintf(
			"the %d required questions need about %d of the %d available minutes, leaving little room to follow up on anything the candidate says",
			plan.RequiredQuestions(), needed/60, budget/60))
	}
	return warnings
}
