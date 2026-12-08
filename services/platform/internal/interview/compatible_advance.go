package interview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// The compatible-advance rule (ICT-19, ADR-0023 decision 4).
//
// The agent may generate the next question during the first pause in an
// answer. That question was computed at cursor N, before the answer's
// boundary folded at M, so the exact-cursor rule refuses it as stale even
// when nothing happened in between except the answer it was written for
// closing with the words it was written from. This admits exactly that case
// and nothing else:
//
//	A proposal computed at cursor N is admitted at the session's current
//	cursor M, where M > N, only when every event in (N, M] belongs to the
//	candidate turn the proposal answers, the epoch is unchanged, and the
//	finalized turn's text digest equals the answers_turn_digest the
//	proposal declares. All other validation (lifecycle, plan, time,
//	coverage, obligations, policy) still runs against the state at M.
//	Anything else remains refused_stale_recompute.

// How a proposal came to be admitted, recorded on the outcome so the audit
// trail shows which rule applied.
const (
	AdmittedByExactCursor       = "exact_cursor"
	AdmittedByCompatibleAdvance = "compatible_advance"
)

// candidateTurnEventTypes are the events that can belong to the turn a
// speculative question answers: what the agent posts while a candidate is
// answering, read from conversation.py's _hear and _boundary. Each must also
// carry speaker "candidate" to count.
//
// Deliberately not here: the browser's explicit closes (push-to-talk
// released, done answering). They do not change the words, but they are not
// what the agent posts, and the agent does not speculate in a mode that
// closes only on them. Corrections are not here because they change the
// words, and the digest would catch them anyway; partials are ephemeral and
// never fall between two cursors.
var candidateTurnEventTypes = []string{"transcript.segment.final", "turn.boundary"}

// outsideACandidateTurn is every other type the timeline accepts, decided. A
// test fails when the timeline gains a type that is in neither list, so a new
// event cannot be silently treated either way.
var outsideACandidateTurn = []string{
	"connection.established", "connection.degraded", "connection.lost", "connection.resumed",
	"device.microphone", "device.input_level",
	"transcript.segment.corrected", "transcript.segment.partial",
	"interruption", "preference.captions", "preference.push_to_talk", "session.leave",
	"interviewer.end_requested", "runtime.coverage.updated", "runtime.stage.changed",
	"runtime.obligation.given", "agent.resumed",
	"candidate.push_to_talk_released", "candidate.done_answering",
}

// CandidateTurnEventTypes answers the allowlist, as a copy.
func CandidateTurnEventTypes() []string {
	return append([]string(nil), candidateTurnEventTypes...)
}

// EventTypesOutsideACandidateTurn answers every type decided against, as a copy.
func EventTypesOutsideACandidateTurn() []string {
	return append([]string(nil), outsideACandidateTurn...)
}

// TurnDigest is the SHA-256, lowercase hex, of a finalized candidate turn's
// text exactly as the turn assembler stores it. Implemented once here and
// once in the agent; both are tested against
// packages/test-fixtures/interaction/turn-digest.json.
func TurnDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// admitsAdvance answers why a proposal behind the cursor may not be admitted
// under the compatible-advance rule, or "" when it may. The epoch has already
// been checked equal by the caller.
func (v Validation) admitsAdvance(proposal ActionProposal) string {
	if proposal.AnswersTurnDigest == "" {
		return "it declares no answered turn"
	}
	between := v.State.FoldedCursor - proposal.BasedOnCursor
	if between < 1 || len(v.Since) != between {
		return fmt.Sprintf("the %d events in between were not all supplied", between)
	}
	for i, event := range v.Since {
		if why := v.inTheTurn(event, proposal, i); why != "" {
			return why
		}
	}
	if TurnDigest(v.ClosedTurnText) != proposal.AnswersTurnDigest {
		return "the answer closed with words the proposal did not answer"
	}
	return ""
}

// inTheTurn answers why one event in (N, M] is not part of the answered
// turn, or "". The last event must be the boundary that closed it, and no
// boundary may come before: a second turn means the candidate spoke again.
func (v Validation) inTheTurn(event ControlEvent, proposal ActionProposal, i int) string {
	last := i == len(v.Since)-1
	if event.Epoch != proposal.ConnectionEpoch || event.Sequence != proposal.BasedOnCursor+1+i {
		return fmt.Sprintf("event %d:%d is not the next event in this epoch", event.Epoch, event.Sequence)
	}
	if !isCandidateTurnEvent(event.Type) {
		return fmt.Sprintf("%s happened in between", event.Type)
	}
	if (event.Type == "turn.boundary") != last {
		return "the answer did not close exactly once, at the end"
	}
	var payload struct {
		Speaker string `json:"speaker"`
	}
	if err := json.Unmarshal(event.Payload, &payload); err != nil || payload.Speaker != "candidate" {
		return fmt.Sprintf("%s %d was not the candidate's", event.Type, event.Sequence)
	}
	return ""
}

func isCandidateTurnEvent(kind string) bool {
	for _, allowed := range candidateTurnEventTypes {
		if kind == allowed {
			return true
		}
	}
	return false
}
