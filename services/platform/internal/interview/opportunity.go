package interview

import "sort"

// One interview's record of what it offered, for the campaign equivalence
// report (CompareOpportunity), and the rule that holds an opportunity until
// it is heard. These lived in the api's adapter, which reads the session,
// its plan and its timeline; what those mean for equivalence is decided here.

// OpportunityOf builds one interview's record of what it offered, from the
// plan it ran and its own timeline.
//
// Nothing here reads how the candidate answered, and there is nowhere in
// SessionOpportunity to put it if it did. The comparison this feeds is read by
// the same people who decide on candidates, and a number about opportunity
// sitting beside a number about quality would be read as one number.
func OpportunityOf(listed CampaignSession, planDigest string, plan Plan, events []ControlEvent) SessionOpportunity {
	ledger := CoverageFrom(plan, events)
	record := SessionOpportunity{
		SessionID: listed.ID, CandidateID: listed.CandidateID,
		// From the session's own state rather than from whether it recorded
		// anything. An interview that connected and then produced nothing has
		// still happened to somebody, and it is exactly the interview a
		// fairness report most needs to see: reading it as not-started would
		// hide the worst case behind the same silence as a candidate who has
		// not sat down yet.
		Started:       HasBegun(listed.State),
		PlanDigest:    planDigest,
		PlanReference: plan.Shape,
		Offered:       map[string]int{},
		Unreached:     map[string]UnreachedReason{},
	}
	for _, item := range ledger.Items() {
		if item.Required {
			record.RequiredItems = append(record.RequiredItems, item.ID)
		}
		if receivedOpportunity(item) {
			record.Offered[item.ID] = 1
		}
		if item.UnreachedReason != "" {
			record.Unreached[item.ID] = item.UnreachedReason
		}
	}
	sort.Strings(record.RequiredItems)

	record.FollowUpLimit, record.FollowUpsByItem = FollowUpsFrom(plan, events)
	return record
}

// receivedOpportunity says whether an item's question reached the candidate.
//
// Not "anything happened to it". An item closed as unreached when the
// interview ended was never asked, and counting it as offered made the
// equivalence report read a candidate the clock denied an item as treated
// the same as one who was asked it: the one inequality the report exists to
// find, reported as equivalent. The candidate's own decline is the exception,
// because a decline closes only an item already asked.
func receivedOpportunity(item CoverageEntry) bool {
	switch item.Status {
	case CoverageNotStarted:
		return false
	case CoverageUnreached:
		return item.UnreachedReason == UnreachedDeclined
	default:
		return true
	}
}

// HasBegun says whether an interview ever reached the candidate.
//
// Everything from connecting onwards, including the states an interview ends
// badly in. A session that failed to finalize was still sat, and leaving it
// out would quietly drop the candidates whose interviews went worst from the
// count of who was treated equally.
func HasBegun(state State) bool {
	switch state {
	case StateDraft, StateComposing, StateCompositionFailed, StateReady, StateExpired:
		return false
	default:
		return true
	}
}

// AwaitingDelivery holds the opportunities in a proposal's facts until the
// directive they ride on is heard.
//
// Offers and follow-ups depend on the question reaching the candidate, so
// they are written as proposed facts naming the directive. Explorations and
// declines are readings of the answer already given, which happened whether
// or not the next question is ever spoken, and stand as they are.
func AwaitingDelivery(facts []CoverageEvent, directiveID string) []CoverageEvent {
	held := make([]CoverageEvent, 0, len(facts))
	for _, fact := range facts {
		if fact.Kind == "offered" || fact.Kind == "followed_up" {
			fact = CoverageEvent{
				ItemID: fact.ItemID, Kind: CoverageProposed, Becomes: fact.Kind,
				Cursor: fact.Cursor, DirectiveID: directiveID,
			}
		}
		held = append(held, fact)
	}
	return held
}
