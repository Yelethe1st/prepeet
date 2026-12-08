# ADR-0023: The voice loop keeps Go's approval and hides its cost, rather than removing it

**Status:** Accepted. Decision 4 (speculative generation and the compatible-advance rule) was accepted on its own on 2026-12-08, when the owner directed ICT-19 to be built  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-05  
**Review date:** 2027-06-05  
**Supersedes:** None  
**Superseded by:** None

Refines [ADR-0012](0012-livekit-carries-live-voice.md)'s latency budget into a plan that can meet it,
and amends one rule in the
[structured interview controller](../structured-interview-controller.md). Implemented by ICT-16 to
ICT-20 in [the controller epic](../../delivery/tickets/23-interview-controller.md).

## Context

ADR-0012 sets the budget: from the candidate's end of speech to the interviewer's first audible
response, p50 at or under 900ms and p95 at or under 1.5s. The loop as built cannot meet it. After the
candidate stops talking, these steps run one after another:

| Step | Where | Rough cost |
|---|---|---|
| 1. Silence window closes the answer | `silence_tolerance_ms = 2_000` in `agent/turns.py` | 2,000ms in automatic mode |
| 2. Post the turn boundary | `Conversation._boundary`, HTTP POST | one round trip |
| 3. Re-read the projection | `Conversation._refresh_context`, HTTP GET | one round trip |
| 4. Generate the next question | `agent/model.py`, `messages.create`, not streamed | the whole completion |
| 5. Propose it | `PlatformTimeline.propose`, HTTP POST, Go validates and commits | one round trip plus a write |
| 6. Claim the directive | `report_speech("started")`, HTTP POST | one round trip plus a write |
| 7. Synthesize and play | Cartesia | time to first audio |

Steps 2, 3, 5 and 6 are calls to Go. Each opens a new connection, because `PlatformTimeline._send`
uses `urllib` without reuse. Inside one VPC they are likely tens of milliseconds each. Steps 1 and 4
dominate: the silence window alone is more than twice the p50 budget.

The rule that no model output is spoken before `proposal.accepted` commits is the guarantee the
product rests on: the transcript the evaluation quotes is exactly what the interviewer was authorized
to say. Because Go validates the whole question, streaming the model's tokens into speech cannot start
audio before approval. Latency has to be won elsewhere.

## Decision

**1. The approval stays.** No model output is spoken before Go has validated it and committed the
directive. Nothing in this ADR weakens that.

**2. Two calls to Go per turn, not four.** Both changes are additive and optional in the contract, so
older agents keep working (ADR-0004).

- `ingestServiceEvents` accepts `return_context: true` and answers the projection as it stands after
  the batch folds, in the same response. The separate `getControllerContext` call after a boundary
  goes away.
- `submitActionProposal` accepts `claim_for_speech: true`. When the proposal is accepted, Go accepts
  and claims the directive in one transaction and answers it already `speaking`, with `claimed`
  saying whether this caller won. The duplicate-speech guarantee from ICT-08 is unchanged because
  the claim is still Go's, still single-winner, and still recorded. The proposal does not also
  answer the projection: the agent's next read comes from the boundary that closes the next answer,
  and a projection taken at acceptance would be stale by the time the reply had been spoken.
- The agent's client to Go keeps connections alive through one pooled async session.

**3. A semantic end-of-turn signal, alongside silence, in automatic mode only.** A classifier reads
the transcript of the open answer and says how likely it is to be finished. It may only **shorten**
the wait:

- when the classifier is confident the answer is complete, the turn closes after
  `semantic_close_floor_ms` of silence instead of `silence_tolerance_ms`;
- otherwise silence closes it at `silence_tolerance_ms`, exactly as today;
- explicit turn mode (done button, push to talk) is untouched, and silence never closes a turn there;
- accommodations scale the floor the same way they scale the tolerance;
- the classifier reads text only, never audio or prosody, so it cannot score accent or manner, which
  [responsible-hiring.md](../../security/responsible-hiring.md) forbids;
- every turn records which rule closed it: `semantic`, `silence` or `explicit`.

`semantic_close_floor_ms` and the confidence threshold are versioned policy fields pinned in the
session bundle beside `silence_tolerance_ms`, never constants.

**4. Speculative generation, admitted by a compatible-advance rule.** At the first pause in an answer,
the agent may start generating the next question from the transcript so far. If the candidate speaks
again, the generation is cancelled and discarded. If the answer closes with no new words, the question
is already there.

That question was computed before the turn boundary folded, so today Go refuses it as stale. The
controller spec gains one narrow rule:

> A proposal computed at cursor N is admitted at the session's current cursor M, where M > N, only
> when every event in (N, M] belongs to the candidate turn the proposal answers, the epoch is
> unchanged, and the finalized turn's text digest equals the `answers_turn_digest` the proposal
> declares. All other validation (lifecycle, plan, time, coverage, obligations, policy) still runs
> against the state at M. Anything else remains `refused_stale_recompute`.

The outcome records `admitted_by: compatible_advance` so the audit trail shows which rule applied. The
allowlist of event types that count as "belonging to the candidate turn" is explicit, enumerated in
code, and tested; an unknown type disqualifies.

Speculation is bounded: at most one generation in flight per turn, and a pinned per-turn cap on
speculative attempts, so cost cannot grow with how often a candidate pauses.

**5. A faster model call.** The interviewer prompt is ordered with the pinned bundle content first and
the per-turn state last, and the stable prefix is cached with provider prompt caching where the route
supports it. A faster route for live question wording may be chosen through ADR-0019's per-stage
routing, decided by the measurements in ICT-16 and the QUA evaluation suite, not by assumption.

**6. Measure before and after.** Each turn records per-step timings as durations only: close to
boundary, boundary to context, model, propose, claim, and time to first audio. `MeasureLoop` reports
medians and p95 per step.

## Alternatives considered

**Speak optimistically and retract on refusal.** Rejected. Spoken words cannot be unsaid, and the
transcript would hold words nobody authorized, which breaks evidence integrity.

**Port validation into Python so the agent approves itself.** Rejected. Two validators drift, and Go
owning trusted state is a core invariant of the architecture brief.

**Lower `silence_tolerance_ms` for everyone.** Rejected. It cuts off people who think in pauses, and
pacing is an accommodation, not a tuning knob.

**A bidirectional gRPC stream between agent and Go.** Deferred, not rejected. It would save more than
connection pooling, but is a larger change. Revisit if ICT-16 shows transport still above 30ms per turn
after ICT-17.

**Speech-to-speech models.** Unchanged from ADR-0012: the transcript must be exactly what the
interviewer acted on, and turn-taking must stay ours for accommodations.

**An agent orchestration framework such as LangGraph.** Rejected. The controller is a fold over
durable events in Go, and Temporal holds durable work. A Python graph runtime with its own checkpoints
would be a second holder of conversation state, which the architecture forbids, and it adds latency
to the loop this ADR is trying to shorten. The LiveKit agents framework already supplies the media
plumbing.

## Consequences

- Positive: the budget becomes reachable without touching the approval guarantee.
- Positive: every closing rule and every compatible-advance admission is recorded, so a reviewer can
  see why a turn ended and why a question was allowed.
- Negative: the compatible-advance rule is new logic on the most sensitive path in the controller. It
  must be proven by property tests, not examples alone.
- Cost: speculative generations that are thrown away are paid for. The per-turn cap bounds this, and
  ICT-16's metrics show the discard rate.
- Operational: the end-of-turn classifier is a new model dependency in the agent process.

## Risks and mitigations

| Risk | Mitigation |
|---|---|
| The classifier closes a turn while the candidate is still thinking | It can only shorten to the floor, never below; a candidate who speaks after an early close goes through the barge-in path (ICT-11) and the early close is recorded and counted |
| The classifier behaves worse for some accents or languages | Text only; run against the DEC-13 language and accent matrix before enabling; the closing-rule split is reported per boundary in `MeasureLoop` |
| Compatible advance admits a proposal it should not | Explicit event allowlist, digest equality, full revalidation at M, property tests over generated event sequences |
| Merged responses grow large | `return_context` is opt-in; the browser path is unchanged |

## Reversibility and migration

Cheap. Every new contract field is optional and additive. The semantic close and speculation are each
policy-gated and can be turned off by publishing a policy without them. Compatible advance can be
disabled by refusing any proposal whose cursor is behind, which is today's behaviour. No data
migration is needed beyond new nullable columns for timings and the closing rule.

## Validation

- The browser harness from RTC-01 measures end of speech to first audio at p50 at or under 900ms and
  p95 at or under 1.5s in automatic mode, on the real stack.
- `MeasureLoop` shows per-step medians and p95, the closing-rule split, the early-close-then-resumed
  rate, and the speculative discard rate.
- The early-close-then-resumed rate stays under a threshold set in ICT-18 from the shadow run.

## Implementation notes

**Decision 4 (ICT-19).** Built as decided; speculation is off until a pacing policy sets a cap.

- The rule is in `internal/interview/compatible_advance.go`, applied in the staleness branch of
  `checkIdentity`, and quoted word for word in the controller spec's "Compatible advance" section. A
  property test generates 3,000 event sequences between N and M and checks validation against an
  oracle written from the rule's words; a test through the real handler and database proves the
  agent's digest and the server's assembled turn agree.
- The allowlist is what the agent posts during an answer: candidate `transcript.segment.final` and
  `turn.boundary`. The browser's explicit closes (`candidate.push_to_talk_released`,
  `candidate.done_answering`) are deliberately outside it, so the agent does not speculate in
  explicit mode, where nothing it generated could be admitted. Widening this is a decision for when
  explicit-mode latency is measured to need it.
- Speculation is a capability, `Anticipates`, rather than part of the `Interviewer` port: the model
  interviewer has it, scripted interviewers decide instantly and do not. `anticipate` records nothing
  and calls the primary route only, with no fallback route or template, so a miss costs the call and
  nothing else; `answered` records the answer only once a speculative question is admitted.
- The agent reads the projection for speculation rather than refreshing its own, so a speculative
  read landing after the loop's refresh cannot roll the conversation's state back. The open answer
  is handed to the model as the answer it may cite.
- Only `ask_question` and `follow_up` are proposed speculatively. Anything else falls back.
- The per-answer cap is `speculative_attempts_per_turn` on the pacing policy, absent or zero meaning
  off, pinned beside ICT-18's semantic-close fields. Like those, no published policy sets it yet.
- `MeasureLoop` reports `speculation` per session (started, hits, discards, refusals and their
  rates), stored in `interview.loop_metrics.speculation`; `admitted_by` is stored per outcome.
  Migration 0098 adds both.
- Not yet measured: the hit and discard rates on real sessions, which decide the cap worth
  publishing, and the latency saved, which needs RTC-01's browser harness.
