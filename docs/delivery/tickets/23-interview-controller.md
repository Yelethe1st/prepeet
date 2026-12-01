# Epic ICT — Durable, plan-aware interview controller

**Phase 3–6** · **Workstream** Go interview, Python intelligence, Web realtime, AI quality

The live loop today proves the media, provider, transcript, timeline, recovery, sealing and
evaluation path end to end. It is not yet an interview brain: the model holds conversational
state in process memory, a single speech-to-text final segment is treated as a completed answer,
plan and coverage are prompt text, elapsed time is not enforced, and a model returning `[END]`
stops Python without sealing anything.

This epic builds the controller that
[structured-interview-controller.md](../../architecture/structured-interview-controller.md)
specifies: the model reasons, deterministic code decides, and every action is proposed at an
accepted cursor, validated, persisted, and only then spoken. It shares its intelligence boundary
with [ADR-0022](../../architecture/decisions/0022-band-is-a-rubric-anchored-judgement-under-deterministic-law.md) —
semantic power inside deterministic law — and its provider boundary with
[ADR-0019](../../architecture/decisions/0019-model-providers-routing-and-budgets.md).

**ICT-01 and ICT-02 are not roadmap work.** They fix behaviour that is wrong today on the
screening path, and every later ticket assumes they are already true.

---

### ICT-01 · Carry mode and tenant through the agent path, as one change

**Depends on** nothing · **Blocks** ICT-03, ICT-06, ICT-15

*Live defect.* The agent's timeline target defaults its mode to `practice` and never sets it,
and the internal ingest adapter passes an empty tenant. The two cancel: a tenant's screening
events land through the candidate-owner policy, stored with the right `tenant_id` and written
under the wrong authority. Correcting the mode alone is refused with `a tenant is required`, so
the obvious half of this fix breaks a working path.

**Done when**
- [x] The agent states neither. Mode and tenant are the session's own facts, resolved server-side
      by `SessionForAgent`, and both internal endpoints have dropped the mode the agent asserted.
- [x] A screening session's agent-written events are authorized as the tenant, proven against a
      real database: the write lands, and the tenant scope sees it.
- [x] Every test that exercises an agent write runs for both practice and screening, through
      `eachMode` and `eachAgentMode`, so a practice-only fixture cannot pass for a screening bug
      again.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-02 · Pin persona and role the way the plan is already pinned

**Depends on** nothing · **Blocks** ICT-05, ICT-15

*Live defect.* The interviewer's brief resolves the plan by pinned digest but looks up persona
and role in the current catalogue. Editing a role while a campaign is open briefs later
candidates differently while every session's bundle asserts identical configuration — candidates
on one campaign interviewed to different briefs under one pinned record.

**Done when**
- [x] Composition pins the catalogue beside the plan and the rubric, and the brief reads persona
      and role out of it by that digest. A campaign freezes its own catalogue at open, so
      `requiredArtifacts` now names it and a campaign without one cannot open.
- [x] Changing the catalogue after a session composes cannot change that session's brief, proven
      by publishing a second version that retitles the role and re-briefing, in both modes.
- [x] A bundle that pins no catalogue refuses with `ErrBriefUnpinned` rather than falling back to
      the current one, which would be the same drift done silently.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-03 · Measure the current loop before replacing it

**Depends on** ICT-01 · **Blocks** ICT-14

Speech-to-text finals per candidate answer, model decision latency, fallback use, question count,
interview duration, and model-driven ends that never sealed. Without these the rollout in ICT-14
has nothing to compare against and no way to say the controller is better.

**Done when**
- [x] `MeasureLoop` derives finals per answer, decision latency (median and slowest, not a mean),
      fallback use, question and turn counts, interruptions and active seconds from events the
      session already holds. Written to `interview.loop_metrics` at seal with its boundary — mode,
      shape, plan digest, model version, sealing origin — and indexed for the rollout's query.
- [x] `interviewer.end_requested` is a durable event written before the seal is attempted, so an
      interviewer ending that something else beat is `model_end_did_not_seal` rather than a guess
      from "expired with an interviewer nearby".
- [x] Counts, durations, identifiers and boundaries only. A test encodes the whole derived
      document and searches it for what the candidate said.

Measuring is deliberately not fatal and deliberately after the seal: an interview refused because
its own measurement failed would trade a real interview for a number.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-04 · Assemble candidate turns from speech, not from transcript chunks

**Depends on** ICT-01 · **Blocks** ICT-07, ICT-11

A speech-to-text final segment is a chunk of recognition, not a finished answer. Treating one as
a completed turn is what lets the interviewer answer a candidate mid-sentence, and it poisons
every decision made downstream of it.

**Done when**
- [x] `AssembleTurns` is proven over every two-cut chunking of one spoken answer: same text, same
      span, one turn. Reverting to per-final turns fails it at the first boundary, which is the
      point of writing it that way.
- [x] `PacingPolicy` carries the silence tolerance, maximum answer length, flush window,
      accommodation factor and persona patience scale, versioned as `turn-pacing-1` and recorded
      on every turn. `EffectiveSilenceMS` derives from the plan, persona and accommodation and
      from no trait of the candidate, which is asserted as a fairness property rather than left
      as an implementation detail.
- [x] Push-to-talk release and an explicit "done answering" close at the moment the candidate
      says so rather than waiting out a threshold, and each records its own completion kind. A
      dropped connection suspends instead of closing, silence during a drop is not measured
      against the candidate, and the answer survives the reconnection with `Interrupted` recorded
      on it.

Wiring the assembler into the live agent path arrives with ICT-13, where the assembled turn is
what the model is handed.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-05 · Publish an executable plan artifact

**Depends on** ICT-02 · **Blocks** ICT-06, ICT-12

The pinned plan today is a shape and a list of stage names. The controller needs stages, topics,
coverage obligations, question and follow-up limits, a closing reserve and fallback templates —
validated at publication, so an unrunnable plan cannot be pinned to a campaign.

**Done when**
- [x] `interview.ParsePlan` reads schema 2.0 and refuses eighteen named ways a plan cannot be run,
      including required coverage that fits neither its stage's question budget nor its own clock.
      It is wired as contentctl's `plan` validator, so an unrunnable plan is refused at
      publication rather than at the moment a candidate joins a room.
- [ ] Campaign opening refuses a plan whose coverage the rubric requires and the plan omits.
      Cross-artifact, so it belongs where the plan and the rubric are both in hand; the plan
      reader deliberately does not attempt it.
- [~] The five shipped plans are migrated, validated and tested under
      [`artifacts-proposed/`](../../../services/intelligence/artifacts-proposed/README.md).
      They are not in the published tree: a plan is a material change under QUA-04's publication
      policy and needs a named approver who is not the author, plus a current evaluation report.
      **This needs a person.** Pinned digests stay intact either way, because the registry keeps
      every published version and the files are only the authoring path.

A shape plan cannot name competencies, since one shape runs for every role, so a coverage stage
carries either explicit `coverage_items` or a bounded `coverage_from_role`, bound at composition.
The spec's schema assumed a role-aware plan; the section it gained records why both forms exist.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-06 · Hold runtime state in Go, as a fold over accepted events

**Depends on** ICT-01, ICT-05 · **Blocks** ICT-07, ICT-09, ICT-10

Stage, topic, coverage, obligations, timing and turn state become durable facts Go folds from
accepted events and pinned artifacts, with snapshots as acceleration only. Go owns the fold
because it owns the events, the cursor, the epoch and the seal; Python builds the model's context
as a projection of the snapshot it is handed.

**Done when**
- [x] `interview.Fold` is a pure function of pins and events, and `Resume` from a snapshot at
      every cut point in a stream produces the same digest as a replay from zero. Asserted by
      folding one stream at all twelve cut points and comparing.
- [x] A snapshot survives the process in `interview.runtime_snapshot`, and a second worker resumes
      from it to the same state a replay would give, proven against a real database in both modes.
- [x] The digest is stored rather than recomputed, so an edited row disagrees with it and is
      refused as `SNAPSHOT_MISMATCH`; so is a row written by another fold version, or against
      another bundle. Rebuilding from the events is always available, so nothing needs to accept
      a doubtful snapshot.

Coverage, obligations and the accepted-action id are not yet folded: they arrive with ICT-12 and
ICT-07, which is what they are for. What the fold holds today is phase, stage, cursor, epoch,
question and turn counts, interruptions, and the active clock that excludes disconnected time.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-07 · Make every model output a typed proposal bound to a cursor

**Depends on** ICT-04, ICT-06 · **Blocks** ICT-08, ICT-13

Plain question text and an `[END]` string are control signals a model can emit by accident. A
proposal names its action, its topic, its reason and the exact state it was computed from, and is
refused when the world has moved.

**Done when**
- [x] `interview.ActionProposal` carries its action, stage, topic, reason code, grounding segments
      and the exact cursor, epoch and state digest it was computed from. `Validation.Validate` is
      the only route to an executable action, and returns nothing speakable on any refusal.
- [x] A stale cursor, epoch or state digest each refuse as `refused_stale_recompute` with their
      own code, distinct from terminal refusals, because the answer is to recompute rather than
      to fall back.
- [x] Twenty-two stable refusal codes, enumerable through `RefusalCodes()`, covering the stale,
      prohibited, coaching-in-screening, repeated, compound, over-long, ungrounded, out-of-plan,
      over-budget, unknown-action and phase-invalid cases. Safe normalization is whitespace only
      and is declared in the result rather than applied silently.

`Plan.StageForNextQuestion` separates where the interview is from where the next question goes:
they differ at every stage boundary, and a validator that conflated them would refuse the first
question of every stage. The projection handed to the model resolves the stage through the same
function, so a model is told the stage its proposal will be judged against.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-08 · Persist an accepted directive before anything is spoken

**Depends on** ICT-07 · **Blocks** ICT-11, ICT-14

The single rule that removes most restart and duplicate-speech ambiguity: the record of what the
interviewer was authorized to say commits before the words exist.

**Done when**
- [x] `AcceptDirective` commits to `interview.directive` before anything is spoken, keyed on the
      proposal's own id so a redelivered proposal lands on the row it already wrote.
      `ClaimForSpeech` moves only an `accepted` directive to `speaking`, so four workers racing
      for one directive produce exactly one claim.
- [x] A worker that dies mid-sentence leaves a row a second worker finds as `speaking` rather than
      `accepted`, which is a different decision: resume or supersede, never a second
      unconditional utterance. A partial unique index refuses a second in-flight directive.
- [x] Start, completion and interruption are recorded as they happen, with `spoken_text` carrying
      what the candidate actually heard. A finished directive does not change again, enforced by
      trigger, and a superseded one carries no speech times because there was no speech.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-09 · Enforce interview time outside the model

**Depends on** ICT-06 · **Blocks** ICT-10

A prompt cannot enforce a deadline. Active time, the closing reserve, overrun and the hard
deadline are computed by Go from accepted lifecycle events, and reconnection never spends the
candidate's time.

**Done when**
- [x] The fold's active time excludes every second spent disconnected, and `StandingOf` measures
      it against the pinned plan's budget under the stricter of the plan's and the session's
      stamped overrun ceiling. A plan cannot loosen the policy, only tighten it.
- [x] `CLOSE_RESERVE` refuses any proposal but wrapping up, ending, a pinned disclosure or a
      recovery acknowledgement once the asking time is spent; `PAST_HARD_DEADLINE` refuses
      everything but ending. Both are terminal, because recomputing does not create time.
- [x] `Threshold` names running, close reserve, overrun and hard deadline, with `ThresholdRank`
      so a caller can assert an interview never moves backwards through them.

Persisting a crossing as a durable event lands with ICT-08's directive record, which is where the
controller's own writes go; the standing is already computed from durable facts alone.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md) · [session-lifecycle.md](../../architecture/session-lifecycle.md)

---

### ICT-10 · Converge every ending on one server-owned seal

**Depends on** ICT-06, ICT-09 · **Blocks** ICT-14

The browser owns ordinary completion today, and a model's `[END]` seals nothing. Browser, agent,
timer, retake and grace expiry all become requests; the server performs the one idempotent seal.

**Done when**
- [x] `Completer.Seal` is the one path, and `SealOrigin` names which of the five endings asked.
      All five seal exactly once, and four racing pairs still produce one seal with both callers
      answered — an ending that lost the race was still a legitimate request to end an interview
      that has now ended.
- [x] `POST /internal/interviews/{id}/end` takes the interviewer's own ending under the service
      token, and the agent's loop asks for it in a `finally` block rather than returning into
      silence. An interview that could only be ended by the browser could not be ended once the
      browser had gone, which is the session that most needs ending.
- [x] Every server-side ending seals at what is accepted now rather than at a cursor it asserted,
      so a final segment landing while the ending is in flight is under the seal. Proven by
      ingesting a late segment after the ending was decided and checking it is inside the record.

Only the candidate's own ending is recorded as their act; every other origin is the service
acting for them, because an audit trail that attributes decisions to the wrong person is worse
than none. A browser cursor that disagrees with an existing seal is still `SEAL_CONFLICT`: that
is a claim about a different interview, not a race to converge.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-11 · Let a candidate interrupt, and record only what they heard

**Depends on** ICT-04, ICT-08 · **Blocks** ICT-14

Speech runs to completion today, so interruption is impossible. Barge-in is an accessibility
requirement as much as a naturalness one, and it creates a provenance question: the transcript
must record what the interviewer actually said aloud, not what it was authorized to say.

**Done when**
- [x] `DecideBargeIn` stops or ducks on sustained speech above a versioned threshold, refuses a
      cough, a quiet room and the protected opening of a question, and treats push-to-talk as
      deliberate rather than as another threshold to clear.
- [x] The transcript carries what the candidate heard. `HeardText` cuts at a word, because half a
      word reads as a recognition error rather than an interruption; the turn boundary carries
      `interrupted` and the authorized text, so a reviewer sees the difference rather than
      inferring one from a short question. `Spoken` on the TTS port reports how much played.
- [x] `BargeInPolicy` carries the mode, thresholds and protected opening, versioned as
      `barge-in-1` and recorded on every decision. `ResolveBargeIn` lets an accommodation beat a
      persona and never the reverse: a style that could switch an accommodation off would make it
      optional, which is the same as not having one. Disabling automatic interruption never
      disables push-to-talk, or somebody would have no way to stop the interviewer at all.

The agent's LiveKit TTS adapter still returns a plain duration, so nothing is interrupted in
production yet: the decision, the policy and the provenance are in place and the adapter's
cancellation is the remaining wiring. A speaker that cannot be interrupted runs unchanged.

**Library-only sweep, 2026-12-01.** The boxes stand, and their evidence moves. The paragraph above is out of
date: the live worker resolves the policy with `BargeInPolicy.from_context`, meters the candidate's
audio with `SpeechMeter` and cuts the interviewer's speech through `InterviewerSpeech`
(`services/intelligence/src/prepeet_ai/agent/barge_in.py`, `worker.py`). The Go names the boxes
cite, `DecideBargeIn`, `ResolveBargeIn` and `HeardText`, have no production caller; they are a second
copy of the decision table that nothing runs, and the Python module is the one that decides.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-12 · Keep a coverage ledger that is opportunity, never score

**Depends on** ICT-05, ICT-06 · **Blocks** ICT-13

What was offered, what was reached, what was explored, and why anything was not — as process
facts. Required opportunity is deterministic; semantic exploration is model-proposed and
validated against candidate-authored segments.

**Done when**
- [x] `NextRequired` is the fair-opportunity scheduler as arithmetic: an item still owed its first
      chance outranks a deeper probe of one already covered, whatever the conversation is doing.
      Every unreached item carries an `UnreachedReason` and the sentence that explains it, stored
      together so a surface cannot render the state without the process fact that produced it.
- [x] `Explored` refuses an update citing a segment the candidate did not author, an unknown item
      or dimension, a status outside the vocabulary, an "addressed" claim citing nothing, or an
      exploration of an answer that was never given. A refusal leaves the dimension exactly as it
      was, which is the failure mode a refusal exists to prevent.
- [x] A test reads the whole of `coverage.go` and the serialized ledger and refuses any word that
      could be read as a judgement. It caught two during implementation.

Offering and reaching are separate statuses on purpose: asking is the interview's doing and
answering is the candidate's, and collapsing them would let an unanswered question count as
coverage.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-13 · Give the model authoritative plan, coverage and time context

**Depends on** ICT-07, ICT-12 · **Blocks** ICT-14

The model becomes a plan-aware interview brain: it sees where the interview is, what remains
owed, and how long is left, and reasons about what is worth asking next inside constraints it
cannot change.

**Done when**
- [x] `interview.Project` builds the controller context — stage, allowed actions, coverage owed,
      question and follow-up budgets, remaining time, questions already asked, the mode's rules —
      served at `GET /internal/interviews/{id}/context` and rendered into the prompt as facts. The
      stage resolves through the same `StageForNextQuestion` the validator uses, so a model is
      told the stage its proposal will actually be judged against.
- [x] The fallback draws from the pinned plan's own templates for the dimensions this stage may
      explore, never the closing template mid-interview. Ending an interview because a provider
      blinked is a different outcome, not a fallback.
- [ ] Benchmarking across roles, personas, answer shapes and providers. This is a harness, and it
      belongs beside QUA-03's human benchmark rather than inside the controller: both answer
      "is the model good enough for this boundary", and building two would give two answers.

The projection carries no judgement, asserted by encoding it and searching for the vocabulary; the
`rules` array is excluded from that scan and separately asserted to contain it, because a rule
against scoring has to say "score". A session with no projection still runs on the brief alone,
because the controller rolls out per boundary and the session without one must not fail to start.

**Spec** [structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-14 · Run the controller in practice, beside the loop it replaces

**Depends on** ICT-03, ICT-08, ICT-10, ICT-11, ICT-13 · **Blocks** ICT-15

Shadow first, then opted-in practice by plan and provider boundary, with the metrics from ICT-03
as the comparison and rollback exercised rather than assumed.

**Done when**
- [ ] The controller runs in shadow against the current loop with no candidate-visible effect.
- [ ] Opted-in practice sessions meet latency, coverage, interruption, fallback and completion
      targets sustained over a stated period.
- [ ] Controller, plan, model route and worker rollback are each exercised, not just available.

**Spec** [release-criteria.md](../release-criteria.md)

---

### ICT-15 · Govern the controller for screening

**Depends on** ICT-01, ICT-02, ICT-14 · **Blocks** nothing

Practice success does not authorize screening. Equivalent opportunity within a campaign,
disclosure, reviewer-visible coverage provenance, and fairness monitoring with an owner.

**Done when**
- [ ] Every candidate on one campaign receives equivalent required opportunity, proven across
      sessions rather than asserted per session.
- [ ] Coverage and interruption provenance reach authorized reviewers with the process reason
      that produced each state, never as a bare fraction.
- [ ] Fairness and assessability monitoring runs with a named escalation owner, and an appeal
      against a controller-run interview has been exercised end to end.

**Spec** [responsible-hiring.md](../../security/responsible-hiring.md) · [screen-mode.md](../../product/screen-mode.md)
