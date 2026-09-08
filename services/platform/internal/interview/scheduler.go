package interview

import "fmt"

// The fair-opportunity scheduler, as named rules rather than a sort key.
//
// NextRequired used to be Owed()[0]: the first required item in plan order.
// That is one of the eight constraints the specification lists for the
// scheduler, and the other seven were either enforced somewhere else, held by
// convention, or absent. What follows states each as a rule with a name, so a
// decision can say which rule produced it and a test can check each one
// alone. The names are durable: they are what the projection reports and what
// a reviewer months later reads to find out why the interview went where it
// went.
//
// Nothing here reads anything about the candidate. Order comes from the plan's
// priorities, room comes from the clock, and the only thing the candidate
// contributes is a decline, which is theirs to give and is honoured rather
// than argued with.

// ScheduleRule names why the scheduler decided what it decided.
type ScheduleRule string

const (
	// RuleRequiredFirst: every required item receives its minimum
	// opportunity before any optional deep dive.
	RuleRequiredFirst ScheduleRule = "required_first"
	// RuleOptionalByPriority: with nothing required outstanding, optional
	// items are offered in pinned priority order and never by a model's
	// impression of the candidate.
	RuleOptionalByPriority ScheduleRule = "optional_by_priority"
	// RuleDeclinedOnceAlternative: an item the candidate declined once is
	// offered again exactly once, as the one respectful alternative policy
	// permits. A second decline closes it.
	RuleDeclinedOnceAlternative ScheduleRule = "declined_once_alternative"
	// RuleReserveProtected: inside the closing reserve nothing new is
	// scheduled, whatever is still owed. The reserve is for closing.
	RuleReserveProtected ScheduleRule = "reserve_protected"
	// RuleNoTimeForOpportunity: too little asking time remains for a fresh
	// opportunity to be a real one, so none is scheduled and what remains
	// will be recorded as closed by time.
	RuleNoTimeForOpportunity ScheduleRule = "no_time_for_opportunity"
	// RuleNothingOwed: everything the plan owes has had its opportunity.
	RuleNothingOwed ScheduleRule = "nothing_owed"
)

// MinimumOpportunityMS is the least asking time in which a new opportunity
// can be a real one: a question asked, and an answer given without being
// truncated by the reserve. Below it the scheduler stops opening items,
// because an opportunity that cannot be taken is not an opportunity and would
// be recorded as one.
const MinimumOpportunityMS = 45_000

// ScheduleInputs is what the scheduler decides from.
type ScheduleInputs struct {
	Ledger *Coverage
	// Stage is the stage a next question would enter, which is what bounds
	// follow-ups. Zero when no stage can take another question.
	Stage    Stage
	Standing TimeStanding
}

// Schedule is the scheduler's answer.
type Schedule struct {
	// NextRequired is the required item to reach next, or empty.
	NextRequired string `json:"next_required,omitempty"`
	// NextOptional is the optional item to reach next when nothing required
	// is outstanding, or empty.
	NextOptional string `json:"next_optional,omitempty"`
	// Rule is why, in the scheduler's own vocabulary.
	Rule ScheduleRule `json:"rule"`
	// Reason is Rule for a person.
	Reason string `json:"reason"`
	// FollowUpsRemaining is how many more probes each offered item may
	// take, so a model can spend them rather than be refused for them.
	FollowUpsRemaining map[string]int `json:"follow_ups_remaining,omitempty"`
}

// Decide answers what to reach next and why.
//
// Deterministic and pure: the same ledger, stage and standing always give the
// same schedule. That is what makes two candidates on one campaign
// comparable, which is criterion 17's whole argument, and what lets
// equivalence be measured rather than hoped for.
func Decide(inputs ScheduleInputs) Schedule {
	schedule := Schedule{FollowUpsRemaining: followUpsRemaining(inputs)}

	switch {
	case !inputs.Standing.CanAsk:
		schedule.Rule = RuleReserveProtected
		schedule.Reason = "the time left is held for closing, and nothing new is opened in it"
		return schedule
	case inputs.Standing.RemainingMS < MinimumOpportunityMS:
		schedule.Rule = RuleNoTimeForOpportunity
		schedule.Reason = fmt.Sprintf(
			"%ds of asking time is not enough for a new opportunity to be a real one",
			inputs.Standing.RemainingMS/1000)
		return schedule
	}

	if inputs.Ledger == nil {
		schedule.Rule = RuleNothingOwed
		schedule.Reason = "the plan names no coverage"
		return schedule
	}

	for _, entry := range inputs.Ledger.Items() {
		if entry.Status != CoverageNotStarted && !openToAlternative(entry) {
			continue
		}
		if !entry.Required {
			// Items() is required first, so reaching an optional one means
			// nothing required is outstanding.
			if schedule.NextOptional == "" {
				schedule.NextOptional = entry.ID
				schedule.Rule = RuleOptionalByPriority
				schedule.Reason = fmt.Sprintf(
					"every required opportunity has been given; %q is next by the plan's priority", entry.ID)
			}
			continue
		}
		schedule.NextRequired = entry.ID
		if openToAlternative(entry) {
			schedule.Rule = RuleDeclinedOnceAlternative
			schedule.Reason = fmt.Sprintf(
				"the candidate declined %q once; policy permits one respectful alternative and no more", entry.ID)
		} else {
			schedule.Rule = RuleRequiredFirst
			schedule.Reason = fmt.Sprintf(
				"%q is still owed its first opportunity, which outranks any deeper probe", entry.ID)
		}
		return schedule
	}
	if schedule.NextOptional == "" {
		schedule.Rule = RuleNothingOwed
		schedule.Reason = "every opportunity the plan names has been given"
	}
	return schedule
}

// openToAlternative is an offered item the candidate declined once: still
// open, and eligible for exactly one more offer.
func openToAlternative(entry CoverageEntry) bool {
	return entry.Status == CoverageOpportunityOffered &&
		entry.Declines == 1 && entry.FollowUps == 0
}

// followUpsRemaining answers each offered item's remaining probes under the
// stage's limit. Items with no limit in force are absent rather than zero,
// because zero would read as exhausted.
func followUpsRemaining(inputs ScheduleInputs) map[string]int {
	if inputs.Ledger == nil || inputs.Stage.MaxFollowUpsPerTopic == nil {
		return nil
	}
	limit := *inputs.Stage.MaxFollowUpsPerTopic
	remaining := map[string]int{}
	for _, entry := range inputs.Ledger.Items() {
		if entry.Status == CoverageNotStarted || entry.Status == CoverageUnreached {
			continue
		}
		left := limit - entry.FollowUps
		if left < 0 {
			left = 0
		}
		remaining[entry.ID] = left
	}
	return remaining
}
