package main

// Coverage: which competencies an interview reached, why the rest were not,
// and the speech signals that decide it. Split from interview_adapter.go by
// concern (T-08); moved, not changed.
import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// CampaignEquivalence answers whether a campaign gave its candidates the same
// chance (criterion 17).
//
// Built from what each interview actually did rather than from anything held
// alongside it: the plan comes from each session's own pinned bundle, and the
// coverage is folded from that session's own durable events. A stored
// equivalence number would be a second record of the interview, and the first
// time it disagreed with the timeline nobody would know which to believe.
//
// A session that cannot be read is skipped rather than fatal. One malformed
// bundle among forty interviews must not take away the answer for the other
// thirty-nine, and the report says how many it compared so a shrinking count
// is visible rather than silent.
func (a interviewAdapter) CampaignEquivalence(
	ctx context.Context, tenantID, campaignID string,
) (interview.EquivalenceReport, error) {
	sessions, err := a.sessions.CampaignSessions(ctx, tenantID, campaignID)
	if err != nil {
		return interview.EquivalenceReport{}, err
	}

	records := make([]interview.SessionOpportunity, 0, len(sessions))
	for _, listed := range sessions {
		record, ok := a.opportunityOf(ctx, tenantID, listed)
		if !ok {
			continue
		}
		records = append(records, record)
	}
	return interview.CompareOpportunity(campaignID, records), nil
}

// opportunityOf builds one interview's record of what it offered.
//
// Nothing here reads how the candidate answered, and there is nowhere in
// SessionOpportunity to put it if it did. The comparison this feeds is read by
// the same people who decide on candidates, and a number about opportunity
// sitting beside a number about quality would be read as one number.
func (a interviewAdapter) opportunityOf(
	ctx context.Context, tenantID string, listed interview.CampaignSession,
) (interview.SessionOpportunity, bool) {
	session, err := a.sessions.SessionForAgent(ctx, listed.ID, listed.CandidateID)
	if err != nil {
		return interview.SessionOpportunity{}, false
	}
	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		// A session whose plan cannot be resolved offered an interview nobody
		// can describe, so it is not comparable to one that can. Counting it
		// as an empty interview would report every candidate on it as having
		// been denied everything.
		return interview.SessionOpportunity{}, false
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode,
		listed.CandidateID, tenantID, 0, 0)
	if err != nil {
		return interview.SessionOpportunity{}, false
	}

	ledger := interview.CoverageFrom(plan, events)
	record := interview.SessionOpportunity{
		SessionID: session.ID, CandidateID: session.CandidateID,
		// From the session's own state rather than from whether it recorded
		// anything. An interview that connected and then produced nothing has
		// still happened to somebody, and it is exactly the interview a
		// fairness report most needs to see: reading it as not-started would
		// hide the worst case behind the same silence as a candidate who has
		// not sat down yet.
		Started:       hasBegun(listed.State),
		PlanDigest:    planDigestOf(ctx, a, session),
		PlanReference: plan.Shape,
		Offered:       map[string]int{},
		Unreached:     map[string]interview.UnreachedReason{},
	}
	for _, item := range ledger.Items() {
		if item.Required {
			record.RequiredItems = append(record.RequiredItems, item.ID)
		}
		if item.Status != interview.CoverageNotStarted {
			record.Offered[item.ID] = 1
		}
		if item.UnreachedReason != "" {
			record.Unreached[item.ID] = item.UnreachedReason
		}
	}
	sort.Strings(record.RequiredItems)

	record.FollowUpLimit, record.FollowUpsByItem = interview.FollowUpsFrom(plan, events)
	return record, true
}

// hasBegun says whether an interview ever reached the candidate.
//
// Everything from connecting onwards, including the states an interview ends
// badly in. A session that failed to finalize was still sat, and leaving it
// out would quietly drop the candidates whose interviews went worst from the
// count of who was treated equally.
func hasBegun(state interview.State) bool {
	switch state {
	case interview.StateDraft, interview.StateComposing,
		interview.StateCompositionFailed, interview.StateReady, interview.StateExpired:
		return false
	default:
		return true
	}
}

// planDigestOf reads the plan digest the session pinned.
//
// The digest rather than the reference decides comparability: two candidates
// on plan/shape_screen at different versions sat different interviews, and a
// report that compared them would be comparing two things by the name they
// happen to share.
func planDigestOf(ctx context.Context, a interviewAdapter, session interview.Session) string {
	bundle, err := a.sessions.Bundle(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID)
	if err != nil {
		return ""
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return ""
	}
	for _, pin := range pinned.PinnedInputs {
		if pin.ArtifactType == "plan" {
			return pin.Digest
		}
	}
	return ""
}

// roleCompetencies reads the session's role out of its pinned catalogue.
func (a interviewAdapter) roleCompetencies(ctx context.Context, session interview.Session, catalogueDigest string) ([]string, error) {
	if catalogueDigest == "" {
		return nil, api.ErrBriefUnpinned
	}
	var config struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(session.Config, &config); err != nil {
		return nil, fmt.Errorf("decoding the session config: %w", err)
	}
	catalogue, err := a.catalogue.ByDigest(ctx, catalogueDigest, session.TenantID)
	if err != nil {
		return nil, err
	}
	for _, role := range catalogue.Roles {
		if role.ID != config.Role {
			continue
		}
		ids := make([]string, 0, len(role.Competencies))
		for _, name := range role.Competencies {
			ids = append(ids, catalog.CompetencyID(name))
		}
		return ids, nil
	}
	return nil, fmt.Errorf("the pinned catalogue has no role %q", config.Role)
}

// closeCoverage records why anything the plan owed was never reached.
//
// The obligation this shares with evaluation's NOT_DISCUSSED: an unreached
// item is the plan's gap, or the clock's, or the network's, and never the
// candidate's silence. Leaving it as "not started" would put a bare fraction
// in front of a reviewer, who would read it as a statement about the person.
//
// The reason comes from what actually ended the interview, which is the only
// honest source: a grace expiry took the opportunity away, a deadline ran out
// of time, and an interviewer or candidate ending simply never got there.
//
// Written after the seal, deliberately. Coverage is a process fact rather than
// conversation, so a sealed transcript still takes it, and writing it first
// would push events past the cursor the browser asserted and turn an ordinary
// completion into a seal conflict.
func (a interviewAdapter) closeCoverage(ctx context.Context, session interview.Session, origin interview.SealOrigin) {
	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		return
	}

	reason := interview.UnreachedNotScheduled
	switch origin {
	case interview.SealByGraceExpiry, interview.SealByProviderFailure:
		// Either way the interview stopped before it could reach them, and
		// neither is the plan deciding not to ask.
		reason = interview.UnreachedInterruption
	case interview.SealByDeadline:
		reason = interview.UnreachedTimeExpired
	}

	ledger := interview.CoverageFrom(plan, events)
	var facts []interview.CoverageEvent
	for _, entry := range ledger.Items() {
		if entry.Status != interview.CoverageNotStarted {
			continue
		}
		facts = append(facts, interview.CoverageEvent{
			ItemID: entry.ID, Kind: "unreached", Reason: reason,
		})
	}
	if len(facts) > 0 {
		a.recordCoverage(ctx, session, facts)
	}
}

// recordCoverage lands the ledger's changes in the timeline.
//
// Not fatal. A directive has already been authorized and the candidate is
// waiting; losing a coverage fact costs the reviewer a line of provenance,
// and refusing the utterance costs them the interview. The imbalance is not
// close, and the fact can be re-derived from the transcript afterwards.
func (a interviewAdapter) recordCoverage(ctx context.Context, session interview.Session, facts []interview.CoverageEvent) {
	batch := make([]interview.ControlEvent, 0, len(facts))
	for _, fact := range facts {
		payload, err := json.Marshal(fact)
		if err != nil {
			continue
		}
		batch = append(batch, interview.ControlEvent{
			EventID: id.New().String(), Type: "runtime.coverage.updated",
			Payload: payload, OccurredAt: time.Now().UTC(),
		})
	}
	if len(batch) == 0 {
		return
	}
	_, err := a.events.IngestAsService(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, batch)
	bestEffort(ctx, "recording coverage", err)
}

// awaitingDelivery holds the opportunities in a proposal's facts until the
// directive they ride on is heard.
//
// Offers and follow-ups depend on the question reaching the candidate, so
// they are written as proposed facts naming the directive. Explorations and
// declines are readings of the answer already given, which happened whether
// or not the next question is ever spoken, and stand as they are.
func awaitingDelivery(facts []interview.CoverageEvent, directiveID string) []interview.CoverageEvent {
	held := make([]interview.CoverageEvent, 0, len(facts))
	for _, fact := range facts {
		if fact.Kind == "offered" || fact.Kind == "followed_up" {
			fact = interview.CoverageEvent{
				ItemID: fact.ItemID, Kind: interview.CoverageProposed, Becomes: fact.Kind,
				Cursor: fact.Cursor, DirectiveID: directiveID,
			}
		}
		held = append(held, fact)
	}
	return held
}

// deliverCoverage turns a spoken directive's proposed opportunities into
// recorded ones.
//
// Only a directive spoken in full. A question cut off by the candidate is
// not the opportunity the plan owes, so the item stays owed and the
// scheduler asks for it again; a question never spoken at all is closed as
// unreached when the interview ends. Erring this way costs a candidate a
// repeated question at worst, and erring the other way costs them a chance
// the record says they had.
//
// Not fatal, for recordCoverage's reason. Idempotent, because a worker may
// report the same delivery twice, and a second offer would read as a
// follow-up nobody asked.
func (a interviewAdapter) deliverCoverage(ctx context.Context, session interview.Session, directiveID string) {
	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		return
	}
	var proposed []interview.CoverageEvent
	for _, event := range events {
		if event.Type != "runtime.coverage.updated" {
			continue
		}
		var fact interview.CoverageEvent
		if err := json.Unmarshal(event.Payload, &fact); err != nil || fact.DirectiveID != directiveID {
			continue
		}
		if fact.Kind != interview.CoverageProposed {
			// Already delivered.
			return
		}
		proposed = append(proposed, fact)
	}
	if len(proposed) == 0 {
		return
	}

	ledger := interview.CoverageFrom(plan, events)
	var delivered []interview.CoverageEvent
	for _, fact := range proposed {
		real := interview.CoverageEvent{
			ItemID: fact.ItemID, Kind: fact.Becomes, Cursor: fact.Cursor, DirectiveID: directiveID,
		}
		// Through the ledger, so a fact it can no longer take is not
		// written: the item was offered by another directive in between.
		if err := ledger.Apply(real); err != nil {
			continue
		}
		delivered = append(delivered, real)
	}
	if len(delivered) > 0 {
		a.recordCoverage(ctx, session, delivered)
	}
}

// coverageLedger answers what happened to each competency, and why.
//
// The same read for practice and for screening. It lived on the review adapter
// with "screening" written into it, so a practice candidate was shown a list of
// competencies that never came up and no reason for any of them - which is the
// bare-fraction problem one step along. A list headed "these never came up"
// invites the reader to supply the missing half themselves, and the half
// somebody supplies about their own interview is not a kind one.
//
// Nil where the session's plan cannot be read or the events cannot be
// replayed, which is a session with no ledger rather than a session whose
// ledger is empty: the surfaces say the reason is unavailable rather than
// inventing one.
func (a interviewAdapter) coverageLedger(
	ctx context.Context, session interview.Session,
) []api.ReviewCoverageItemView {
	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return nil
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		return nil
	}

	var items []api.ReviewCoverageItemView
	for _, entry := range interview.CoverageFrom(plan, events).Items() {
		items = append(items, api.ReviewCoverageItemView{
			CompetencyID: entry.ID,
			Status:       string(entry.Status),
			Reason:       string(entry.UnreachedReason),
			Explanation:  entry.Explanation,
		})
	}
	return items
}

// foldedState answers the session's events and its folded runtime state,
// resuming from the last snapshot where there is one it can trust.
//
// The snapshot was written after every accepted directive and read by
// nothing, so the verified-resume path - the one criterion 4 is about - never
// ran outside a test. It runs here for both live entry points. The events are
// still replayed in full, because the coverage ledger, the recent questions
// and the turn assembly are derived from the whole stream and a snapshot of
// the fold does not carry them; what the snapshot saves is the fold, and what
// it proves is that the fold and the stream agree.
//
// A refused snapshot is not an error. Resume refuses one it cannot trust - a
// digest that does not match, another bundle's, a schema this fold does not
// speak - and the durable stream is always available and always correct, so
// the fall-back is a full fold rather than a failed turn. The refusal is
// still worth having: it is the only signal that a snapshot writer and a
// fold reader have come apart.
func (a interviewAdapter) foldedState(
	ctx context.Context, session interview.Session, runtime interview.RuntimeInputs, candidateID string,
) ([]interview.ControlEvent, interview.RuntimeState, error) {
	events, err := a.events.Replay(ctx, session.ID, session.Mode, candidateID, session.TenantID, 0, 0)
	if err != nil {
		return nil, interview.RuntimeState{}, err
	}

	snapshot, found, err := a.sessions.RuntimeSnapshot(ctx, session)
	if err == nil && found {
		// Sequences restart per connection epoch and the replay is ordered by
		// the pair, so the tail is everything after the snapshot's (epoch,
		// cursor) and not everything with a larger sequence: a fact recorded
		// early in a later epoch has a small sequence and is still new.
		tail := events[:0:0]
		for _, event := range events {
			after := event.Epoch > snapshot.ConnectionEpoch ||
				(event.Epoch == snapshot.ConnectionEpoch && event.Sequence > snapshot.FoldedCursor)
			if after {
				tail = append(tail, event)
			}
		}
		if state, err := interview.Resume(runtime, snapshot, tail); err == nil {
			return events, state, nil
		}
	}

	state, err := interview.Fold(runtime, events)
	if err != nil {
		return nil, interview.RuntimeState{}, err
	}
	return events, state, nil
}

// criterionFindings translates the evaluation context's per-criterion
// findings into the port's shape.
//
// Here in cmd rather than shared, for ADR-0005's reason: internal/api may
// not import internal/evaluation, and this composition root is the one
// place allowed to see both.
func criterionFindings(findings []evaluation.CriterionFinding) []api.CriterionFindingView {
	if len(findings) == 0 {
		return nil
	}
	views := make([]api.CriterionFindingView, 0, len(findings))
	for _, finding := range findings {
		views = append(views, api.CriterionFindingView{
			CriterionID:           finding.CriterionID,
			Status:                finding.Status,
			Band:                  finding.Band,
			SupportingEvidenceIDs: finding.SupportingEvidenceIDs,
			LimitingEvidenceIDs:   finding.LimitingEvidenceIDs,
			Basis:                 finding.Basis,
			HigherAnchorGap:       finding.HigherAnchorGap,
		})
	}
	return views
}
