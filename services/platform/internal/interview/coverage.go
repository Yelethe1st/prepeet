package interview

import (
	"fmt"
	"sort"
)

// The coverage ledger: what the interview offered, reached and explored, and
// why anything was not (ICT-12).
//
// The controller needs somewhere to look when it decides what to ask next, and
// the tempting thing to keep there is a running sense of how the candidate is
// doing. That is exactly what this must not hold. A live judgement would reach
// the evaluation pipeline through a side door, would be computed from partial
// evidence by a component that has never read a rubric, and would decide which
// questions the candidate was asked next on the basis of an assessment nobody
// reviewed.
//
// So every entry here is a fact about the interview rather than about the
// person. An item was offered or it was not. The candidate answered or they
// did not. A dimension was addressed in what they said, or it was unclear, or
// nothing about it was said. An item nobody reached carries the reason, and
// the reason is always something that happened to the interview: the clock,
// the connection, the plan, or the candidate's own choice to move on.
//
// A test in coverage_test.go reads this whole file and refuses any vocabulary
// that could be read as a judgement. That is deliberate: the boundary is a
// property of the words as much as of the code, and it sits one short step
// from a pipeline where those words mean something else entirely.

// CoverageStatus is where one item has reached.
type CoverageStatus string

const (
	// CoverageNotStarted has been neither offered nor reached.
	CoverageNotStarted CoverageStatus = "not_started"
	// CoverageOpportunityOffered means the interview asked. Whether the
	// candidate took it up is the next status, deliberately separate: asking
	// is the interview's doing and answering is the candidate's, and
	// collapsing the two would let an unanswered question count as coverage.
	CoverageOpportunityOffered CoverageStatus = "opportunity_offered"
	// CoverageResponseReceived means the candidate answered.
	CoverageResponseReceived CoverageStatus = "response_received"
	// CoverageUnreached means the interview never got here, and
	// UnreachedReason says what stopped it.
	CoverageUnreached CoverageStatus = "unreached"
)

// ExplorationStatus is what one dimension of an item has in the conversation.
//
// It says whether the conversation contains material addressing a question
// type. It does not say the material was any particular way, which is the
// distinction the whole ledger exists to hold.
type ExplorationStatus string

const (
	// ExplorationAddressed means the candidate said something about this
	// dimension.
	ExplorationAddressed ExplorationStatus = "addressed"
	// ExplorationUnclear means what they said may bear on it and the model
	// could not tell. Recorded rather than resolved: an assumption here
	// would be an assumption about a person.
	ExplorationUnclear ExplorationStatus = "unclear"
	// ExplorationNotAddressed means nothing in the conversation speaks to it.
	ExplorationNotAddressed ExplorationStatus = "not_addressed"
)

var explorationStatuses = map[ExplorationStatus]bool{
	ExplorationAddressed: true, ExplorationUnclear: true, ExplorationNotAddressed: true,
}

// UnreachedReason is why an item never got its opportunity.
//
// Always something that happened to the interview. There is no reason here
// that reads as the candidate having come up short, because there is no such
// reason: an item the interview never reached says nothing whatever about the
// person sitting in it.
type UnreachedReason string

const (
	// UnreachedTimeExpired means the interview ran out of clock.
	UnreachedTimeExpired UnreachedReason = "time_expired"
	// UnreachedInterruption means a connection or device failure took the
	// opportunity away.
	UnreachedInterruption UnreachedReason = "interruption"
	// UnreachedDeclined means the candidate chose to move on, which is
	// theirs to decide and is recorded as their choice.
	UnreachedDeclined UnreachedReason = "declined"
	// UnreachedNotScheduled means the plan did not get here.
	UnreachedNotScheduled UnreachedReason = "not_scheduled"
)

// Explain renders a reason for a reviewer, in words about the interview.
//
// The wording is a product obligation and not a note for implementers. A
// reviewer handed "explored three of five topics" with no explanation reads it
// as a statement about the candidate, and has then been given a judgement by
// accident. Every one of these sentences names the process instead.
func (r UnreachedReason) Explain() string {
	switch r {
	case UnreachedTimeExpired:
		return "The interview reached its time limit before this topic came up."
	case UnreachedInterruption:
		return "An interruption to the connection took this opportunity away."
	case UnreachedDeclined:
		return "The candidate chose to move on from this topic."
	case UnreachedNotScheduled:
		return "The interview plan did not schedule this topic."
	default:
		return "This topic was not reached, and the reason was not recorded."
	}
}

// CoverageItem's ledger entry: what happened to one obligation.
type CoverageEntry struct {
	ID       string         `json:"id"`
	Required bool           `json:"required"`
	Priority int            `json:"priority"`
	Status   CoverageStatus `json:"status"`
	// OfferedAtCursor and RespondedAtCursor point at the events, so an entry
	// can be checked against the timeline rather than believed.
	OfferedAtCursor   int `json:"offered_at_cursor,omitempty"`
	RespondedAtCursor int `json:"responded_at_cursor,omitempty"`

	UnreachedReason UnreachedReason `json:"unreached_reason,omitempty"`
	// Explanation renders alongside the reason, so a surface cannot show the
	// state without the process fact that produced it.
	Explanation string `json:"explanation,omitempty"`

	Explorations map[string]ExplorationStatus `json:"explorations,omitempty"`

	// FollowUps is how many times the interviewer has probed this item after
	// its first opportunity, and Declines how many times the candidate has
	// chosen to move on from it. Both are what the scheduler bounds: the
	// first so one interesting item cannot monopolize the interview, the
	// second so a declined question is asked again at most once, as the one
	// respectful alternative policy permits.
	FollowUps int `json:"follow_ups,omitempty"`
	Declines  int `json:"declines,omitempty"`
}

// CoverageUpdate is one exploration claim the model proposes.
type CoverageUpdate struct {
	ItemID    string            `json:"coverage_item_id"`
	Dimension string            `json:"dimension"`
	Status    ExplorationStatus `json:"status"`
	// EvidenceSegmentIDs must be the candidate's own words. An exploration
	// grounded in the interviewer's question would say a dimension was
	// covered because it was asked about.
	EvidenceSegmentIDs []string `json:"evidence_segment_ids"`
}

// CoverageEvent is one durable coverage fact, as it lands in the timeline.
//
// The kinds mirror the ledger's own transitions so a fold can replay them
// without interpretation. Anything the fold has to interpret is somewhere the
// record and the replay can disagree.
type CoverageEvent struct {
	ItemID string `json:"item_id"`
	// Kind is offered, responded, explored, unreached, followed_up,
	// declined, or proposed.
	Kind      string            `json:"kind"`
	Dimension string            `json:"dimension,omitempty"`
	Status    ExplorationStatus `json:"status,omitempty"`
	Reason    UnreachedReason   `json:"reason,omitempty"`
	Cursor    int               `json:"cursor,omitempty"`
	// DirectiveID names the utterance an offer or follow-up was spoken as.
	// It is what ties an opportunity to the speech that delivered it, and
	// what makes a delivery reported twice one opportunity.
	DirectiveID string `json:"directive_id,omitempty"`
	// Becomes is set on a proposed fact: the kind it turns into once the
	// directive it rides on is heard in full.
	Becomes string `json:"becomes,omitempty"`
}

// CoverageProposed is an opportunity authorized and not yet delivered.
//
// Accepting a question is the authorization to speak, not proof anybody
// heard it. The opportunity used to be recorded at acceptance, so a voice
// that failed or a question cut off mid-sentence left the ledger saying the
// candidate had a chance they never had, and the scheduler stopped owing it.
// The proposed fact keeps the decision the validator made, against the ledger
// as it stood, and changes nothing until the directive is spoken.
const CoverageProposed = "proposed"

// Apply folds one durable coverage fact into the ledger.
//
// Errors are the caller's to log and not to act on: these events were already
// validated when they were accepted, so a refusal here means the ledger and
// the timeline disagree, and the timeline wins. Replaying a fact the ledger
// cannot take is a bug in the fold rather than a reason to fail a live
// interview.
func (c *Coverage) Apply(event CoverageEvent) error {
	switch event.Kind {
	case "offered":
		return c.Offered(event.ItemID, event.Cursor)
	case "responded":
		return c.Responded(event.ItemID, event.Cursor)
	case "unreached":
		return c.Unreached(event.ItemID, event.Reason)
	case "followed_up":
		return c.FollowedUp(event.ItemID)
	case "declined":
		return c.Declined(event.ItemID)
	case CoverageProposed:
		// Waiting on delivery; see CoverageProposed.
		return nil
	case "explored":
		entry, known := c.entries[event.ItemID]
		if !known {
			return fmt.Errorf("interview: the plan owes no coverage of %q", event.ItemID)
		}
		if entry.Explorations == nil {
			entry.Explorations = map[string]ExplorationStatus{}
		}
		entry.Explorations[event.Dimension] = event.Status
		return nil
	}
	return fmt.Errorf("interview: %q is not a coverage fact", event.Kind)
}

// Coverage is one session's ledger.
type Coverage struct {
	plan    Plan
	entries map[string]*CoverageEntry
	// dimensions is what each item may be explored along, from the plan, so
	// an update naming something else is refused rather than recorded.
	dimensions map[string]map[string]bool
}

// NewCoverage opens a ledger against a bound plan.
//
// Every obligation the plan names starts present and not started. An item that
// only appeared once it was reached would make an unreached one invisible,
// which is the state that most needs to be visible.
func NewCoverage(plan Plan) *Coverage {
	ledger := &Coverage{
		plan:       plan,
		entries:    map[string]*CoverageEntry{},
		dimensions: map[string]map[string]bool{},
	}
	for _, stage := range plan.Stages {
		for _, item := range stage.CoverageItems {
			ledger.entries[item.ID] = &CoverageEntry{
				ID: item.ID, Required: item.Required, Priority: item.Priority,
				Status: CoverageNotStarted,
			}
			allowed := map[string]bool{}
			for _, dimension := range item.ExplorationDimensions {
				allowed[dimension] = true
			}
			ledger.dimensions[item.ID] = allowed
		}
	}
	return ledger
}

// Items answers the ledger in a stable order: required first, then by the
// priority the plan gave them, then by id.
//
// Stable because two reads of one interview must agree, and because a surface
// that reordered between refreshes would look like the interview had changed.
func (c *Coverage) Items() []CoverageEntry {
	items := make([]CoverageEntry, 0, len(c.entries))
	for _, entry := range c.entries {
		items = append(items, *entry)
	}
	sort.Slice(items, func(a, b int) bool {
		if items[a].Required != items[b].Required {
			return items[a].Required
		}
		if items[a].Priority != items[b].Priority {
			return items[a].Priority < items[b].Priority
		}
		return items[a].ID < items[b].ID
	})
	return items
}

// Owed answers the required items that have not yet had their opportunity.
func (c *Coverage) Owed() []string {
	var owed []string
	for _, entry := range c.Items() {
		if entry.Required && entry.Status == CoverageNotStarted {
			owed = append(owed, entry.ID)
		}
	}
	return owed
}

// NextRequired is the fair-opportunity scheduler, as arithmetic.
//
// An item still owed its first chance outranks a deeper probe of one already
// covered, whatever the conversation happens to be doing. Stating it here
// rather than in a prompt is what makes it a guarantee: two candidates on one
// campaign are owed the same opportunities, and a model persuaded by an
// interesting tangent must not be able to spend one candidate's required
// coverage on it.
func (c *Coverage) NextRequired() string {
	owed := c.Owed()
	if len(owed) == 0 {
		return ""
	}
	return owed[0]
}

// Offered records that the interview asked about an item.
func (c *Coverage) Offered(itemID string, cursor int) error {
	entry, known := c.entries[itemID]
	if !known {
		return fmt.Errorf("interview: the plan owes no coverage of %q", itemID)
	}
	if entry.Status != CoverageNotStarted {
		return fmt.Errorf("interview: %q is already %s", itemID, entry.Status)
	}
	entry.Status = CoverageOpportunityOffered
	entry.OfferedAtCursor = cursor
	return nil
}

// Responded records that the candidate answered.
func (c *Coverage) Responded(itemID string, cursor int) error {
	entry, known := c.entries[itemID]
	if !known {
		return fmt.Errorf("interview: the plan owes no coverage of %q", itemID)
	}
	if entry.Status != CoverageOpportunityOffered {
		// Never reordered into place. Filling in the missing opportunity
		// would put one in the record that the candidate was never given.
		return fmt.Errorf(
			"interview: %q is %s, and an answer cannot arrive before the question",
			itemID, entry.Status)
	}
	entry.Status = CoverageResponseReceived
	entry.RespondedAtCursor = cursor
	return nil
}

// FollowedUp records one more probe of an item already offered.
func (c *Coverage) FollowedUp(itemID string) error {
	entry, known := c.entries[itemID]
	if !known {
		return fmt.Errorf("interview: the plan owes no coverage of %q", itemID)
	}
	if entry.Status == CoverageNotStarted {
		return fmt.Errorf("interview: %q has not been offered, so nothing can follow it up", itemID)
	}
	entry.FollowUps++
	return nil
}

// Declined records the candidate choosing to move on from an item.
//
// The first decline leaves the item open, because policy permits one
// respectful alternative. The second closes it as unreached with the
// candidate's own reason, which is theirs to give and is recorded as their
// choice rather than as a gap.
func (c *Coverage) Declined(itemID string) error {
	entry, known := c.entries[itemID]
	if !known {
		return fmt.Errorf("interview: the plan owes no coverage of %q", itemID)
	}
	if entry.Status == CoverageResponseReceived || entry.Status == CoverageUnreached {
		return fmt.Errorf("interview: %q is already %s and cannot be declined", itemID, entry.Status)
	}
	entry.Declines++
	if entry.Declines >= DeclinesBeforeUnreached {
		return c.Unreached(itemID, UnreachedDeclined)
	}
	return nil
}

// DeclinesBeforeUnreached is how many times a candidate may decline an item
// before it is closed as their choice. Two: the first decline earns one
// respectful alternative, the second is an answer.
const DeclinesBeforeUnreached = 2

// followUpsOn answers how many probes an item has taken.
func (c *Coverage) followUpsOn(itemID string) int {
	if entry, known := c.entries[itemID]; known {
		return entry.FollowUps
	}
	return 0
}

// LastOffered answers the item most recently offered and still open, which
// is the item a decline in the candidate's next answer is about.
func (c *Coverage) LastOffered() (string, bool) {
	var latest *CoverageEntry
	for _, entry := range c.entries {
		if entry.Status != CoverageOpportunityOffered {
			continue
		}
		if latest == nil || entry.OfferedAtCursor > latest.OfferedAtCursor {
			latest = entry
		}
	}
	if latest == nil {
		return "", false
	}
	return latest.ID, true
}

// Unreached closes an item the interview never got to, with the reason.
func (c *Coverage) Unreached(itemID string, reason UnreachedReason) error {
	entry, known := c.entries[itemID]
	if !known {
		return fmt.Errorf("interview: the plan owes no coverage of %q", itemID)
	}
	if entry.Status == CoverageResponseReceived {
		return fmt.Errorf("interview: %q was answered and cannot be recorded as unreached", itemID)
	}
	entry.Status = CoverageUnreached
	entry.UnreachedReason = reason
	// Stored beside the reason so a surface cannot render the state without
	// the process fact that produced it.
	entry.Explanation = reason.Explain()
	return nil
}

// Explored records one dimension's exploration, or refuses the claim.
//
// candidateSegments is the set of segments the candidate authored. Everything
// an update cites must be in it: an exploration grounded in the interviewer's
// own question would record a dimension as covered because it was asked about,
// which is the model marking its own homework.
//
// A refusal leaves the dimension exactly as it was. Recording a doubtful claim
// "just in case" would put an opportunity in the ledger that nothing supports.
func (c *Coverage) Explored(update CoverageUpdate, candidateSegments map[string]bool) error {
	entry, known := c.entries[update.ItemID]
	if !known {
		return fmt.Errorf("interview: the plan owes no coverage of %q", update.ItemID)
	}
	if !c.dimensions[update.ItemID][update.Dimension] {
		return fmt.Errorf("interview: %q is not a dimension %q explores",
			update.Dimension, update.ItemID)
	}
	if !explorationStatuses[update.Status] {
		return fmt.Errorf("interview: %q is not an exploration status", update.Status)
	}
	if entry.Status != CoverageResponseReceived {
		return fmt.Errorf(
			"interview: %q is %s, and nothing can be explored in an answer that was never given",
			update.ItemID, entry.Status)
	}
	if update.Status == ExplorationAddressed && len(update.EvidenceSegmentIDs) == 0 {
		return fmt.Errorf(
			"interview: %q claims %q was addressed and cites nothing the candidate said",
			update.ItemID, update.Dimension)
	}
	for _, segment := range update.EvidenceSegmentIDs {
		if !candidateSegments[segment] {
			return fmt.Errorf(
				"interview: %s is not something the candidate said, so it cannot show %q was explored",
				segment, update.Dimension)
		}
	}

	if entry.Explorations == nil {
		entry.Explorations = map[string]ExplorationStatus{}
	}
	entry.Explorations[update.Dimension] = update.Status
	return nil
}

// Explorations answers one item's dimensions as they stand.
func (c *Coverage) Explorations(itemID string) map[string]ExplorationStatus {
	entry, known := c.entries[itemID]
	if !known || entry.Explorations == nil {
		return map[string]ExplorationStatus{}
	}
	copied := make(map[string]ExplorationStatus, len(entry.Explorations))
	for dimension, status := range entry.Explorations {
		copied[dimension] = status
	}
	return copied
}
