package main

import (
	"sync"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The local refusal drill: a way to watch ADR-0030's recovery happen on the
// real stack on the first try.
//
// A recovery follows only when the model's proposal and its reconsideration
// are both refused, and a model told why it was refused rarely is twice. The
// live evidence the ADR asks for was therefore a matter of luck at seven
// minutes a run. With PREPEET_LOCAL_REFUSAL_DRILL=N, each session's first N
// model questions are judged as normal, and the two after them are refused
// whatever the validator said, so the agent reconsiders, is refused again and
// proposes the plan's question. Once per session; after that the interview
// carries on.
//
// Local only: config.Load refuses to start any other environment with it set,
// because it refuses real questions on purpose.

// reasonRefusalDrill is the drill's own code, not one of the validator's, so
// the record never passes a drill off as a judgement.
const reasonRefusalDrill = "LOCAL_REFUSAL_DRILL"

// drilledRefusals is how many proposals in a row the drill refuses: the
// model's and its reconsideration's.
const drilledRefusals = 2

// drillable are the model's own speaking turns. Disclosures are pinned words
// owed to the candidate, and waiting, ending and acknowledging a reconnection
// are not what a recovery replaces; refusing them would exercise a different
// path.
var drillable = map[interview.ActionKind]bool{
	interview.ActionAskQuestion: true, interview.ActionFollowUp: true,
	interview.ActionClarifyTranscript: true, interview.ActionTransitionTopic: true,
	interview.ActionInviteCandidateQuestion: true, interview.ActionWrapUp: true,
}

// refusalDrill counts each session's admitted model questions. Held in the
// API process, which is all a local stack has: a restart starts the count
// again, which for a drill is harmless.
type refusalDrill struct {
	after int
	mu    sync.Mutex
	seen  map[string]int
}

// newRefusalDrill answers a drill that admits `after` questions per session
// and refuses the two after them. Zero is a drill that is off. Never nil, so
// the adapter needs no guard.
func newRefusalDrill(after int) *refusalDrill {
	return &refusalDrill{after: after, seen: map[string]int{}}
}

// Enabled says whether the drill will refuse anything. Nil is off, because
// the adapters built for review and equivalence never propose and are not
// handed one.
func (d *refusalDrill) Enabled() bool { return d != nil && d.after > 0 }

// apply answers the outcome to record and return: the validator's own, unless
// this is one of the session's drilled proposals. Only proposals the
// validator admitted are counted or refused, so a real refusal is never
// overruled and never mistaken for one the drill made.
func (d *refusalDrill) apply(sessionID string, proposal interview.ActionProposal, outcome interview.ProposalOutcome) interview.ProposalOutcome {
	if !d.Enabled() || !drillable[proposal.Action] || proposal.Provenance.Route == interview.RouteRecovery {
		return outcome
	}
	if outcome.Result != interview.ProposalAccepted && outcome.Result != interview.ProposalNormalized {
		return outcome
	}
	d.mu.Lock()
	d.seen[sessionID]++
	count := d.seen[sessionID]
	d.mu.Unlock()
	if count <= d.after || count > d.after+drilledRefusals {
		return outcome
	}
	return interview.ProposalOutcome{
		Result:     interview.ProposalTerminal,
		ReasonCode: reasonRefusalDrill,
		Detail:     "the local refusal drill refused this proposal; the validator had admitted it",
	}
}
