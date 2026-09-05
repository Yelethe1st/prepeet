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
)

// severity orders findings so the report reads worst first. A reviewer reads
// the top of a list, so the finding that invalidates the others has to be
// there.
var divergenceSeverity = map[DivergenceKind]int{
	DivergencePlanDiffers:        0,
	DivergenceRequiredItemMissed: 1,
	DivergenceFollowUpsUnbounded: 2,
	DivergenceExplainedShortfall: 3,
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
}

// Divergence is one way an interview differed from the campaign's others.
type Divergence struct {
	Kind   DivergenceKind `json:"kind"`
	ItemID string         `json:"item_id,omitempty"`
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
	Comparable  bool         `json:"comparable"`
	Equivalent  bool         `json:"equivalent"`
	Divergences []Divergence `json:"divergences,omitempty"`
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
	for _, session := range sessions {
		if session.Started {
			ran = append(ran, session)
		}
	}
	sort.Slice(ran, func(a, b int) bool { return ran[a].SessionID < ran[b].SessionID })
	report.Sessions = len(ran)

	if len(ran) < 2 {
		// Equivalence is a relation between candidates. One candidate is
		// trivially equivalent to themselves, and reporting that as a pass
		// would mean every campaign is fair until its second interview.
		return report
	}

	if divergence, differ := planDivergence(ran); differ {
		report.Divergences = append(report.Divergences, divergence)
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
	return report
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
