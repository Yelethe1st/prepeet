package interview

import (
	"fmt"
	"sort"
	"strings"
)

// Equivalent opportunity within a campaign.
//
// The spec's requirement is that candidates under one campaign receive
// equivalent required opportunities and bounded adaptive follow-ups. The word
// is opportunity, not outcome: two candidates both asked about systems design
// had equivalent opportunity whether or not one of them answered it better,
// and nothing in this file may look at how anybody answered.
//
// The distinction that shapes the whole design is between an inequality the
// system chose and one it recorded. A candidate whose connection dropped
// before the last competency did not get the same chance as everybody else,
// and a reviewer deciding on them has to know that. It is a different fact
// from an interview where nothing went wrong and the item was simply never
// reached. Reporting them alike would either bury the second underneath every
// instance of the first, or accuse the system of a defect each time somebody's
// broadband failed.
//
// So both are findings, and they are different findings. Explained means
// explainable, never acceptable.

// EquivalenceVersion names the rules a report was produced under, because two
// campaigns judged by different rules are not comparable to each other.
const EquivalenceVersion = "campaign-equivalence-1"

// EquivalenceStatus is the report's answer, in three values rather than two.
//
// A boolean cannot carry this. "These candidates were treated differently" and
// "nobody can tell whether they were" lead to opposite actions: the first is a
// finding to act on, the second is a measurement to repair. A reader given
// only a false would treat both as the first, and a campaign whose data cannot
// be read would be reported as a campaign that wronged somebody.
type EquivalenceStatus string

const (
	// EquivalenceEquivalent means every candidate who sat this campaign was
	// offered the same required opportunities within the same bounds.
	EquivalenceEquivalent EquivalenceStatus = "equivalent"
	// EquivalenceNotEquivalent means they were not, and the divergences say
	// who and why.
	EquivalenceNotEquivalent EquivalenceStatus = "not_equivalent"
	// EquivalenceIndeterminate means the question could not be answered:
	// nothing to compare, one candidate, plans that are not comparable, or
	// data that could not be read.
	EquivalenceIndeterminate EquivalenceStatus = "indeterminate"
)

// DivergenceCause is what produced a finding, which is what decides the
// remedy.
//
// The distinction the report is read for. A reviewer needs to know whether the
// system shortchanged somebody, whether their connection failed, or whether
// they chose to stop, because those have three different responses and only
// the first is a defect. Collapsing them either buries defects under bad
// broadband or accuses the system every time somebody declines a question.
type DivergenceCause string

const (
	// CauseControllerOrPlan is the system's own doing: the plan did not
	// schedule it, or the controller never got there, and nothing recorded a
	// reason. The only cause that is a defect.
	CauseControllerOrPlan DivergenceCause = "controller_or_plan"
	// CauseTechnicalIncident is a connection, device or provider failure. Not
	// the candidate's fault and not evidence about them.
	CauseTechnicalIncident DivergenceCause = "technical_incident"
	// CauseCandidateDecision is the candidate declining or stopping early,
	// which is theirs to decide and is recorded as their choice.
	CauseCandidateDecision DivergenceCause = "candidate_decision"
	// CauseIncomparablePlans is candidates who sat different interviews.
	CauseIncomparablePlans DivergenceCause = "incomparable_plans"
	// CauseMissingData is a session whose record could not be read. Reported
	// rather than dropped: dropping it makes the campaign look more equivalent
	// than anybody knows it to be, invisibly.
	CauseMissingData DivergenceCause = "missing_data"
)

// Reason codes, stable across rewording.
//
// The explanation is prose for a person and will be reworded. These are what a
// dashboard groups by and what an alert fires on, so they have to survive it.
const (
	ReasonPlanDiffers        = "CAMPAIGN_PLANS_DIFFER"
	ReasonItemMissed         = "REQUIRED_ITEM_NOT_OFFERED"
	ReasonShortfallExplained = "REQUIRED_ITEM_UNREACHED_WITH_REASON"
	ReasonFollowUpsUnbounded = "FOLLOW_UPS_PAST_PLAN_LIMIT"
	ReasonSessionUnreadable  = "SESSION_RECORD_UNREADABLE"
)

// DivergenceKind is a way one interview differed from its campaign's others.
type DivergenceKind string

const (
	// DivergencePlanDiffers means candidates ran different interviews. The
	// most serious finding, and the one that makes every other number in the
	// report meaningless: opportunity cannot be compared across two different
	// interviews, because there was no one interview to have an opportunity
	// within.
	DivergencePlanDiffers DivergenceKind = "plan_differs"
	// DivergenceRequiredItemMissed means a required item somebody else was
	// asked about was not offered here, and nothing recorded why.
	DivergenceRequiredItemMissed DivergenceKind = "required_item_missed"
	// DivergenceExplainedShortfall means a required item was not reached and
	// the interview recorded a process reason for it.
	DivergenceExplainedShortfall DivergenceKind = "explained_shortfall"
	// DivergenceFollowUpsUnbounded means adaptive probing on one item went
	// past the plan's own limit. Not a harder interview by policy: one the
	// model found interesting, which is what the bound exists to stop.
	DivergenceFollowUpsUnbounded DivergenceKind = "follow_ups_unbounded"
	// DivergenceSessionUnreadable means a session in this campaign could not
	// be read at all, so nothing can be said about what it offered.
	DivergenceSessionUnreadable DivergenceKind = "session_unreadable"
)

// severity orders findings so the report reads worst first. A reviewer reads
// the top of a list, so the finding that invalidates the others has to be
// there.
var divergenceSeverity = map[DivergenceKind]int{
	DivergencePlanDiffers:        0,
	DivergenceRequiredItemMissed: 1,
	DivergenceFollowUpsUnbounded: 2,
	DivergenceExplainedShortfall: 3,
	// Last by severity and first by urgency to whoever runs the platform: it
	// is not a finding about the campaign, it is a hole in the measurement.
	DivergenceSessionUnreadable: 4,
}

// SessionOpportunity is what one interview offered, with nothing about how it
// went.
//
// Every field is about the system's conduct. There is deliberately nowhere to
// put a score, a rating or an impression: this record is read by the same
// people who decide on candidates, and a number about opportunity sitting next
// to a number about quality would be read as one number.
type SessionOpportunity struct {
	SessionID   string
	CandidateID string
	// Started separates a candidate who has not sat down from one who was
	// treated unequally. Counting the first would make every campaign look
	// unfair while it was still being run, and a check that always fails is a
	// check nobody reads.
	Started bool
	// PlanDigest and PlanReference identify the interview that was offered.
	// The digest is what actually decides comparability; the reference is for
	// the person reading the finding.
	PlanDigest    string
	PlanReference string
	// RequiredItems is what this session's plan owed, from the plan itself
	// rather than from what happened, so an item nobody reached is still
	// known to have been owed.
	RequiredItems []string
	// Offered counts the opportunities each item actually received.
	Offered map[string]int
	// Unreached is the recorded process reason for each required item that
	// got none. An item absent from both this and Offered is one nothing
	// explained, which is the finding that matters.
	Unreached map[string]UnreachedReason
	// FollowUpsByItem is adaptive probing per item, and FollowUpLimit the
	// plan's own bound on it.
	FollowUpsByItem map[string]int
	FollowUpLimit   int
	// Unreadable marks a session whose record could not be resolved: a bundle
	// that will not decode, a plan digest nothing resolves, events that cannot
	// be replayed. Carried rather than dropped, because dropping it makes the
	// campaign look more equivalent than anybody knows it to be and the drop
	// itself leaves no trace.
	Unreadable bool
	// UnreadableReason is for the operator who has to fix it, never for the
	// reviewer deciding about a candidate.
	UnreadableReason string
}

// Divergence is one way an interview differed from the campaign's others.
type Divergence struct {
	Kind DivergenceKind `json:"kind"`
	// Cause is what produced it, which is what decides the remedy.
	Cause DivergenceCause `json:"cause"`
	// ReasonCode is stable across rewording of Explanation.
	ReasonCode string `json:"reason_code"`
	ItemID     string `json:"item_id,omitempty"`
	// SessionIDs are the interviews this finding is about, sorted. A report
	// that says a campaign is unfair without saying to whom cannot be acted
	// on.
	SessionIDs []string `json:"session_ids"`
	// Explanation is written for the person deciding what to do about it, in
	// terms of the interview rather than of the data structure. It never
	// characterises the candidate.
	Explanation string `json:"explanation"`
}

// EquivalenceReport is one campaign's answer.
type EquivalenceReport struct {
	Version    string `json:"version"`
	CampaignID string `json:"campaign_id"`
	// Sessions counts only the interviews that actually ran.
	Sessions int `json:"sessions"`
	// Comparable says whether the question could be asked at all. A campaign
	// with nothing in it, one interview, or interviews on different plans has
	// no equivalence to report, and Equivalent is false in all three cases
	// because the alternative is a report that proves nothing reading as a
	// report that everything is fine.
	Comparable bool `json:"comparable"`
	Equivalent bool `json:"equivalent"`
	// Status is the answer callers should read. Comparable and Equivalent are
	// kept because they are what the rules are expressed in, but a surface
	// that reads them separately has to recombine them correctly and the
	// combination that matters is exactly the three Status names.
	Status EquivalenceStatus `json:"status"`
	// Plans are the distinct interviews this campaign actually ran, with the
	// sessions that ran each.
	//
	// Provenance a reviewer cannot get anywhere else: "these candidates were
	// offered the same interview" is a claim about a specific plan at a
	// specific version, and a report that does not name it cannot be checked
	// against anything afterwards. One entry per distinct plan rather than per
	// session, because the question is how many different interviews were run.
	Plans       []PlanProvenance `json:"plans,omitempty"`
	Divergences []Divergence     `json:"divergences,omitempty"`
}

// PlanProvenance is one plan version and the interviews that ran it.
type PlanProvenance struct {
	Reference string `json:"reference"`
	Digest    string `json:"digest"`
	// SessionIDs are the interviews this plan was pinned to, sorted.
	SessionIDs []string `json:"session_ids"`
}

// CompareOpportunity answers whether a campaign gave its candidates the same
// chance.
//
// Deterministic in both findings and their order: the question this answers is
// almost always "has this got better since last week", and a report whose
// findings shuffle between runs cannot be diffed.
func CompareOpportunity(campaignID string, sessions []SessionOpportunity) EquivalenceReport {
	report := EquivalenceReport{Version: EquivalenceVersion, CampaignID: campaignID}

	ran := make([]SessionOpportunity, 0, len(sessions))
	var unreadable []SessionOpportunity
	for _, session := range sessions {
		if !session.Started {
			continue
		}
		if session.Unreadable {
			unreadable = append(unreadable, session)
			continue
		}
		ran = append(ran, session)
	}
	sort.Slice(unreadable, func(a, b int) bool {
		return unreadable[a].SessionID < unreadable[b].SessionID
	})
	sort.Slice(ran, func(a, b int) bool { return ran[a].SessionID < ran[b].SessionID })
	report.Sessions = len(ran)

	report.Divergences = append(report.Divergences, unreadableSessions(unreadable)...)
	// Built from the readable sessions only. An unreadable one ran something
	// and nobody knows what, and inventing an entry for it would put a plan in
	// the provenance that nothing resolved, which a reviewer would take as
	// established. It is reported as its own finding instead.
	report.Plans = planProvenance(ran)

	if len(ran) < 2 {
		// Equivalence is a relation between candidates. One candidate is
		// trivially equivalent to themselves, and reporting that as a pass
		// would mean every campaign is fair until its second interview.
		report.Status = EquivalenceIndeterminate
		return report
	}

	if divergence, differ := planDivergence(ran); differ {
		report.Divergences = append(report.Divergences, divergence)
		report.Status = EquivalenceIndeterminate
		return report
	}
	report.Comparable = true

	report.Divergences = append(report.Divergences, missedItems(ran)...)
	report.Divergences = append(report.Divergences, unboundedFollowUps(ran)...)

	sort.SliceStable(report.Divergences, func(a, b int) bool {
		left, right := report.Divergences[a], report.Divergences[b]
		if divergenceSeverity[left.Kind] != divergenceSeverity[right.Kind] {
			return divergenceSeverity[left.Kind] < divergenceSeverity[right.Kind]
		}
		if left.ItemID != right.ItemID {
			return left.ItemID < right.ItemID
		}
		return strings.Join(left.SessionIDs, ",") < strings.Join(right.SessionIDs, ",")
	})
	report.Equivalent = len(report.Divergences) == 0
	switch {
	case !report.Comparable:
		report.Status = EquivalenceIndeterminate
	case report.Equivalent:
		report.Status = EquivalenceEquivalent
	default:
		report.Status = EquivalenceNotEquivalent
	}
	return report
}

// unreadableSessions reports the sessions nothing could be read from.
//
// One finding per session rather than one for all of them, because each is a
// separate operational fault to chase and grouping them would hide how many
// distinct things are broken behind a single line.
func unreadableSessions(unreadable []SessionOpportunity) []Divergence {
	findings := make([]Divergence, 0, len(unreadable))
	for _, session := range unreadable {
		why := session.UnreadableReason
		if why == "" {
			why = "the record could not be resolved"
		}
		findings = append(findings, Divergence{
			Kind: DivergenceSessionUnreadable, Cause: CauseMissingData,
			ReasonCode: ReasonSessionUnreadable,
			SessionIDs: []string{session.SessionID},
			Explanation: fmt.Sprintf(
				"this interview's record could not be read, so nothing can be said "+
					"about what it offered: %s. The campaign cannot be called "+
					"equivalent while part of it is unmeasured",
				why),
		})
	}
	return findings
}

// planDivergence reports candidates who were given different interviews.
func planDivergence(ran []SessionOpportunity) (Divergence, bool) {
	byDigest := map[string][]string{}
	references := map[string]string{}
	for _, session := range ran {
		byDigest[session.PlanDigest] = append(byDigest[session.PlanDigest], session.SessionID)
		references[session.PlanDigest] = session.PlanReference
	}
	if len(byDigest) < 2 {
		return Divergence{}, false
	}

	digests := make([]string, 0, len(byDigest))
	for digest := range byDigest {
		digests = append(digests, digest)
	}
	sort.Strings(digests)

	named := make([]string, 0, len(digests))
	every := make([]string, 0, len(ran))
	for _, digest := range digests {
		named = append(named, fmt.Sprintf("%s (%s)", references[digest], shortDigest(digest)))
		every = append(every, byDigest[digest]...)
	}
	sort.Strings(every)

	return Divergence{
		Kind:       DivergencePlanDiffers,
		Cause:      CauseIncomparablePlans,
		ReasonCode: ReasonPlanDiffers,
		SessionIDs: every,
		Explanation: fmt.Sprintf(
			"candidates in this campaign sat %d different interviews: %s. "+
				"Opportunity cannot be compared across them, because there was no "+
				"one interview for anybody to have an opportunity within",
			len(digests), strings.Join(named, ", ")),
	}, true
}

// missedItems reports required items somebody was offered and somebody was not.
//
// Only items the campaign actually offered somewhere count. An item no
// interview reached is a plan that does not fit its own time budget, which is
// a real problem and a different one: every candidate had the same experience
// of it, so it is not an equivalence finding.
func missedItems(ran []SessionOpportunity) []Divergence {
	offeredSomewhere := map[string]bool{}
	for _, session := range ran {
		for item, count := range session.Offered {
			if count > 0 {
				offeredSomewhere[item] = true
			}
		}
	}

	items := make([]string, 0, len(offeredSomewhere))
	for item := range offeredSomewhere {
		items = append(items, item)
	}
	sort.Strings(items)

	var findings []Divergence
	for _, item := range items {
		var unexplained []string
		byReason := map[UnreachedReason][]string{}
		for _, session := range ran {
			if session.Offered[item] > 0 {
				continue
			}
			if !requires(session, item) {
				// Their plan did not owe it. That is a plan difference, and
				// planDivergence has already refused to compare them.
				continue
			}
			if reason, recorded := session.Unreached[item]; recorded && reason != "" {
				byReason[reason] = append(byReason[reason], session.SessionID)
				continue
			}
			unexplained = append(unexplained, session.SessionID)
		}

		if len(unexplained) > 0 {
			sort.Strings(unexplained)
			findings = append(findings, Divergence{
				Kind: DivergenceRequiredItemMissed, ItemID: item, SessionIDs: unexplained,
				// The only cause that is a defect: nobody recorded a reason,
				// so the system simply did not get there.
				Cause: CauseControllerOrPlan, ReasonCode: ReasonItemMissed,
				Explanation: fmt.Sprintf(
					"%q was offered to other candidates in this campaign and not to "+
						"these, and the interview recorded no reason why",
					item),
			})
		}

		reasons := make([]UnreachedReason, 0, len(byReason))
		for reason := range byReason {
			reasons = append(reasons, reason)
		}
		sort.Slice(reasons, func(a, b int) bool { return reasons[a] < reasons[b] })
		for _, reason := range reasons {
			sessions := byReason[reason]
			sort.Strings(sessions)
			findings = append(findings, Divergence{
				Kind: DivergenceExplainedShortfall, ItemID: item, SessionIDs: sessions,
				Cause: causeOf(reason), ReasonCode: ReasonShortfallExplained,
				Explanation: fmt.Sprintf(
					"%q was offered to other candidates in this campaign and not to "+
						"these: %s. That is recorded, which makes it explainable and "+
						"not equal",
					item, reason.Explain()),
			})
		}
	}
	return findings
}

// unboundedFollowUps reports adaptive probing past the plan's own limit.
func unboundedFollowUps(ran []SessionOpportunity) []Divergence {
	byItem := map[string][]string{}
	limits := map[string]int{}

	for _, session := range ran {
		if session.FollowUpLimit <= 0 {
			continue
		}
		items := make([]string, 0, len(session.FollowUpsByItem))
		for item := range session.FollowUpsByItem {
			items = append(items, item)
		}
		sort.Strings(items)
		for _, item := range items {
			if session.FollowUpsByItem[item] <= session.FollowUpLimit {
				continue
			}
			byItem[item] = append(byItem[item], session.SessionID)
			limits[item] = session.FollowUpLimit
		}
	}

	items := make([]string, 0, len(byItem))
	for item := range byItem {
		items = append(items, item)
	}
	sort.Strings(items)

	findings := make([]Divergence, 0, len(items))
	for _, item := range items {
		sessions := byItem[item]
		sort.Strings(sessions)
		findings = append(findings, Divergence{
			Kind: DivergenceFollowUpsUnbounded, ItemID: item, SessionIDs: sessions,
			Cause: CauseControllerOrPlan, ReasonCode: ReasonFollowUpsUnbounded,
			Explanation: fmt.Sprintf(
				"adaptive follow-ups on %q went past the plan's limit of %d in these "+
					"interviews, so the time they took came out of what those "+
					"candidates had for everything else",
				item, limits[item]),
		})
	}
	return findings
}

// requires says whether a session's plan owed this item.
func requires(session SessionOpportunity, item string) bool {
	for _, required := range session.RequiredItems {
		if required == item {
			return true
		}
	}
	return false
}

// shortDigest renders a digest for a person rather than for a comparison.
func shortDigest(digest string) string {
	trimmed := strings.TrimPrefix(digest, "sha256:")
	if len(trimmed) <= 12 {
		return trimmed
	}
	return trimmed[:12]
}

// causeOf maps a recorded process reason to who or what produced it.
//
// The map is the whole point of recording the reason. A candidate who declined
// and a candidate whose connection dropped both missed the item, and the
// campaign owes them different things: one chose, the other was failed by the
// system, and neither is evidence about how they would have answered.
//
// An unscheduled item is the plan's own doing even though a reason was
// recorded, because "the plan did not get here" names the system rather than
// the candidate or their network.
func causeOf(reason UnreachedReason) DivergenceCause {
	switch reason {
	case UnreachedInterruption:
		return CauseTechnicalIncident
	case UnreachedDeclined:
		return CauseCandidateDecision
	case UnreachedTimeExpired, UnreachedNotScheduled:
		return CauseControllerOrPlan
	default:
		return CauseControllerOrPlan
	}
}

// planProvenance lists the distinct plans a campaign's interviews ran.
func planProvenance(ran []SessionOpportunity) []PlanProvenance {
	byDigest := map[string]*PlanProvenance{}
	for _, session := range ran {
		if session.PlanDigest == "" {
			continue
		}
		entry, seen := byDigest[session.PlanDigest]
		if !seen {
			entry = &PlanProvenance{
				Reference: session.PlanReference, Digest: session.PlanDigest,
			}
			byDigest[session.PlanDigest] = entry
		}
		entry.SessionIDs = append(entry.SessionIDs, session.SessionID)
	}

	plans := make([]PlanProvenance, 0, len(byDigest))
	for _, entry := range byDigest {
		sort.Strings(entry.SessionIDs)
		plans = append(plans, *entry)
	}
	// Sorted by digest so two runs over one campaign render identically. The
	// reference is not unique: two versions of one shape share it, which is
	// exactly the case this list exists to make visible.
	sort.Slice(plans, func(a, b int) bool { return plans[a].Digest < plans[b].Digest })
	return plans
}
