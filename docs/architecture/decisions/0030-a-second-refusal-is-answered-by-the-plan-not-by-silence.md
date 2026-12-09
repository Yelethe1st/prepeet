# ADR-0030: A second refusal is answered by the plan's own question, not by silence

**Status:** Accepted  
**Owner:** olabode omoyele  
**Decision date:** 2026-12-08  
**Review date:** 2027-06-08  
**Supersedes:** None  
**Superseded by:** None

Amends rule 3 of [structured-interview-controller.md](../structured-interview-controller.md), and
closes the item the [2026-09-28 implementation review](../../delivery/practice-implementation-review-2026-09-28.md)
left open: "a visible state for the candidate when both proposals are refused".

## Context

Rule 3 of the controller design says a refused proposal is decided again once, and that "a second
refusal is silence rather than a third guess". `Conversation._authorize` does exactly that. When the
reconsidered proposal is also refused, `_offer` returns without speaking and the loop goes back to
listening.

That is safe in the narrow sense: nothing unapproved is spoken. But the moment it happens is almost
always right after the candidate has finished an answer, and the candidate is now waiting for a
question. Nothing breaks the wait:
- The loop only decides again when the candidate speaks.
- Go's hard deadline seals the interview eventually, which for a 15-minute practice session is at
  least 15 minutes after it started.

The first live run of the latency harness (ICT-21, 2026-12-08, session `01a2533e`) hit this. After
the candidate's third answer, the model's proposal was refused with `UNCERTAINTY_FORBIDS_ACTION`,
the reconsideration was refused as well, and the interviewer said nothing again. A person in that
seat would have sat in silence, wondering whether the interview had broken.

Two things made the second refusal likelier than it had to be, and the first is fixed separately
(commit `8fa96de`):
- The reconsideration told the model only the reason code. The platform's explanation, and the
  actions the moment would accept, now go with it.
- Even so, a model can guess wrong twice. Each guess also costs a model call, which on the
  reasoning model used locally took 13 to 43 seconds.

The agent already has words that need no model: `ModelInterviewer._fallback_text` picks an
approved question from the plan's templates for the current stage's exploration dimensions. Today
it is used only when the provider fails. Because a fallback turn is offered through `_offer`, it is
proposed to Go and validated like any other turn.

## Decision

1. **After a second refusal, the agent proposes the plan's fallback question once.** It is the same
   plan-aware question a provider failure uses, on a route of its own (`interviewer-recovery`) and
   with a reason code of its own (`REFUSAL_RECOVERY`). It goes through Go like every other proposal. It is not a third guess: no
   model is asked, and the words were approved when the plan was published.
2. **Only when the moment admits a question.** If the second refusal named its admissible actions
   and `ask_question` is not among them, the agent does not propose the fallback. A phase that
   admits only `wait` is the candidate still speaking or the interviewer still being heard, and
   silence is right there.
3. **At most once per candidate answer, and never as an ending.** The closing template is never a
   fallback, as today. If Go refuses the fallback too, the agent is silent as before, and that
   silence is counted.
4. **It is visible in the record.** The recovery carries the fallback marker in its model version,
   so evaluation and the quality report see that the model did not ask it, and its own route says
   why it was asked. `interview.loop_metrics.refusal_recovery` counts recoveries proposed, asked,
   stale and refused, the last being the silences that followed a refused recovery, so the rate is
   monitored rather than discovered. The counts come from the route stored with each judgement,
   because a refused recovery is never spoken and leaves no boundary to count from.
5. **It does not count as a provider failure.** The allowance that seals an interview after
   repeated provider failures is about a provider that is not answering. A model whose proposals
   were refused did answer.

## Implementation notes

- `Interviewer` gains `recovery() -> Turn | None`: the fallback question for this moment, or None
  when there is none or the question cap is reached. `ModelInterviewer` answers from
  `_fallback_text` without touching `_consecutive_failures`. `ScriptedInterviewer` answers its next
  line.
- The route is `interviewer-recovery` rather than the provider fallback's `interviewer-template`,
  because the two say different things about a route: one is a provider not answering, the other a
  model answering with things it may not say. Counting them together would hide which.
- `_authorize` calls it after the reconsideration's refusal, subject to decisions 2 and 3, and
  never after `PAST_HARD_DEADLINE` (only an ending is admitted, and the agent seals) or
  `OBLIGATION_OWED` (the owed disclosure has its own path), and
  offers the result unbound, as a pinned disclosure is offered: there is no model state for it to
  be bound to.
- The question counts against the plan's question cap, exactly as a provider fallback does.
- The candidate-visible state the review asked for is the question itself. A separate "the
  interviewer is thinking" indicator was considered and is not needed once the silence ends.

## Alternatives considered

- **Keep the silence.** Rejected on the live evidence above: it leaves a person waiting with no
  signal for up to the rest of the interview.
- **A third model call.** Rejected for the reasons rule 3 gives. Each call costs seconds, a model
  that guessed wrong twice has no reason to guess right a third time, and a loop of guesses has no
  natural bound.
- **Re-decide after a period of mutual silence.** Rejected for now. It is another model call, and
  the timer would have to tell a candidate thinking in silence apart from a candidate waiting,
  which the pacing policy deliberately does not try to do.
- **A fixed generic line, such as "Could you tell me a bit more?"** Rejected. The fallback's own
  documentation records why: a generic question at a moment the plan had a specific obligation for
  quietly costs the candidate their coverage.
- **End the interview.** Rejected. It turns the model's mistake into the candidate's lost session.

## Consequences

- The candidate hears a question instead of silence after a double refusal, at no model cost and
  with no added latency beyond one validation.
- Some interviews will contain a plan template where the model would have asked something
  tailored. That is the same trade a provider outage already makes, and the record says so.
- Rule 3 of the controller design changes from "a second refusal is silence" to "a second refusal
  is the plan's fallback question, once, when the moment admits a question".

## Risks and mitigations

- **Fallbacks masking a model that is refused too often.** Mitigated by decision 4: the recovery
  rate is a metric, and a rising rate is a signal about the model route, not something the fallback
  hides.
- **The fallback repeating a question already asked.** Go's `REPEATED_QUESTION` check applies to it
  like any proposal. If it is refused, silence follows and is counted.
- **Coverage drift from templates.** The fallback is drawn from the current stage's exploration
  dimensions, so it stays inside the plan.

## Reversibility and migration

Reversible by removing one call in `_authorize`. No schema change beyond one nullable loop-metrics
column (migration 0099), which is additive. No contract change: the fallback uses the existing
proposal endpoint.

## Validation

- Tests, written first: a second refusal leads to exactly one fallback proposal on the template
  route; a refusal whose admissible actions exclude `ask_question` leads to no fallback; a refused
  fallback leads to silence and a counted silence; a recovery never touches the provider-failure
  allowance; at most one recovery per candidate answer.
- A live harness run (`make latency-harness`) in which a refusal occurs shows a question rather than
  a stall, and the session's loop metrics count the recovery.
  Two refusals in a row are rare once the model is told why it was refused, so the API has a
  local-only drill, `PREPEET_LOCAL_REFUSAL_DRILL`, that refuses two of each session's questions on
  purpose ([the harness README](../../../apps/web/e2e-latency/README.md) says how). Any other
  environment refuses to start with it set.
