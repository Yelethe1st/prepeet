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

---

## Voice loop latency (ADR-0023)

ICT-16 to ICT-20 implement
[ADR-0023](../../architecture/decisions/0023-voice-loop-keeps-approval-and-hides-its-cost.md): meet
ADR-0012's budget (end of speech to first audio, p50 at or under 900ms, p95 at or under 1.5s) without
weakening the rule that nothing is spoken before Go commits the directive.

### How an agent should work these tickets

1. **Read first:** ADR-0023 in full, then the "Control-loop sequence" and "Structured action proposal"
   sections of [structured-interview-controller.md](../../architecture/structured-interview-controller.md).
   The code to read is `services/intelligence/src/prepeet_ai/agent/conversation.py` (`_converse`,
   `_authorize`, `_say`, `_refresh_context`), `agent/timeline.py`, `agent/turns.py`, and in Go
   `internal/interview/proposal.go` (staleness checks near `case proposal.BasedOnCursor`),
   `internal/interview/directive.go` (`AcceptDirective`, `ClaimForSpeech`), `internal/interview/metrics.go`
   and the handlers in `internal/api/interviews.go`.
2. **Order:** ICT-16, then ICT-17 and ICT-20 in either order, then ICT-18, then ICT-19. Do not start
   ICT-19 until ADR-0023 is Accepted.
3. **Test first, one test at a time.** Go: `make watch-go RUN=TestName`, then
   `go test -tags integration -run TestName ./internal/interview/`. Python:
   `cd services/intelligence && uv run pytest -k name`. Write the failing test, watch it fail for the
   right reason, then implement.
4. **Contract changes** go in `packages/contracts/api/openapi.yaml` first, then `make generate`, then
   `make check-api` and `make check-generated`. New fields are optional; nothing existing changes shape.
5. **Before calling a ticket done:** `make lint`, `make check-boundaries`, `make check-docs`, `make cover`,
   and `make test-integration` across every Go package, not only the ones touched. Update the
   controller spec where a ticket changes behaviour it describes.
6. **Rules that do not bend:** no model output is spoken before the directive commits; timings are
   durations and counts only, never transcript text; the end-of-turn classifier never reads audio;
   explicit turn mode is never changed by any of this work.
7. **Commit** each ticket separately with a message that says what was wrong or missing. Do not push.

---

### ICT-16 · Break decision latency down by step

**Depends on** ICT-03 · **Blocks** ICT-17, ICT-18, ICT-19, ICT-20

`MeasureLoop` reports one decision latency. To know where the time goes, each turn needs the time each
step took, from the moment the answer closed to the first audio frame played.

**Done when**
- [x] The boundary event for each interviewer turn carries `answer_closed_to_boundary_ms`,
      `context_ms`, `model_ms`, `propose_ms`, `claim_ms` and `first_audio_ms`, measured on the agent's
      clock, plus `closed_by` (`silence` or `explicit` today).
- [x] `MeasureLoop` writes median and p95 for each step and for end-of-speech to first audio, under
      the same boundary (mode, shape, plan digest, model version) as the existing metrics.
- [x] A test encodes the derived document and proves it holds no transcript text.
- [ ] A short note in this ticket records the baseline numbers from at least ten local practice
      sessions, so ICT-17 to ICT-20 have something to beat.

**Built; the baseline numbers remain.** The agent times each step on the room clock and puts
`timings` and `closed_by` on the reply's boundary. It also records two things the ticket did not ask
for, both because the candidate's turn already carries `end_ms`, when they stopped speaking:
`silence_wait_ms` (end of speech to the answer closing, the step ADR-0023's semantic close
shortens) and `end_to_first_audio_ms` (ADR-0012's own measure, agent-side). A speaker that cannot
report first audio leaves both unknown rather than zero. `MeasureLoop` summarises each step as
median and p95 by nearest rank in `TurnSteps`, splits end-to-first-audio by how the answer closed,
and ignores unknown or negative timings. Migration 0094 stores the summary as
`interview.loop_metrics.turn_steps`; null means the agent recorded none. The metric writes moved out
of `Completer.measure` into `loop_metrics_store.go`, which took `measure` under ADR-0027's limit.

The fourth box stays open: it needs ten real practice sessions through LiveKit, Deepgram and
Cartesia, run by a person, not a fixture.

**Implementation notes.** Time each `await` in `_converse` and `_say` with the conversation's injected
clock so tests can drive it with a fake. "First audio" is when `tts.speak` reports its first frame
played, not when it was called; if the TTS port cannot report that, add it to the port and its fake.

**Spec** [ADR-0023](../../architecture/decisions/0023-voice-loop-keeps-approval-and-hides-its-cost.md)

---

### ICT-17 · Halve the calls to Go on every turn

**Depends on** ICT-08, ICT-16 · **Blocks** ICT-19

Four sequential calls per turn become two, over kept-alive connections. The approval and the
single-winner claim are unchanged.

**Done when**
- [x] `ingestServiceEvents` with `return_context: true` answers the projection after the batch folds,
      identical to what `getControllerContext` would answer at that moment. Without the flag the
      response is byte-for-byte what it is today.
- [x] `submitActionProposal` with `claim_for_speech: true` accepts and claims in one transaction and
      answers the directive as `speaking`, with `claimed`. Four concurrent
      submissions of the same proposal still produce exactly one claim.
- [x] A crash between accept and the first audio leaves a `speaking` directive that the existing
      `AbandonStaleSpeech` and resume paths handle, proven by a test.
- [x] The agent uses both flags, no longer calls `context()` after a boundary or
      `report_speech("started")` after an accepted proposal, and its Go client reuses connections
      through one pooled async session closed when the conversation ends.
- [ ] ICT-16's `context_ms` is gone from the critical path and `claim_ms` is zero on the
      happy path.

**Built; the last box waits on real sessions.** `Store.AcceptAndClaim` shares one write with
`AcceptDirective` and claims in the same transaction; four racing deliveries claim once, a
redelivery is told it did not win, and `AbandonStaleSpeech` recovers a claim nobody spoke. The
proposal does not also answer the projection, a deviation recorded in ADR-0023: the next read comes
from the next answer's boundary, and a projection taken at acceptance is stale by the time the
reply is spoken. The agent falls back to the separate calls whenever the platform answers neither
way, which is also what every older test fake does, so the old path stays covered. Both handler
changes moved code out of functions the ratchet held (`proposalFrom` from `SubmitActionProposal`,
`acceptDirective` from the adapter's `SubmitProposal`). The fifth box is a measurement: in the test
fakes the context and claim steps are absent from the reply's timings, and the same has to be seen
in ICT-16's real-session numbers.

**Implementation notes.** Add an `AcceptAndClaim` method on `Store` in `directive.go` that runs the
existing accept and claim inside one transaction, rather than changing `AcceptDirective`, so the
non-claiming path stays as it is. `aiohttp` already arrives with livekit-agents; use it rather than
adding a dependency. Keep `PlatformTimeline`'s public methods, change only its transport.

**Spec** [ADR-0023](../../architecture/decisions/0023-voice-loop-keeps-approval-and-hides-its-cost.md) ·
[realtime-protocol.md](../../architecture/realtime-protocol.md)

---

### ICT-18 · Close finished answers early, never unfinished ones late

**Depends on** ICT-04, ICT-16 · **Blocks** ICT-19

In automatic mode, a confident end-of-turn reading lets a finished answer close after a short floor
instead of the full silence window. Silence alone still closes everything else exactly as today.

**Done when**
- [x] An `EndOfTurn` port in `agent/ports.py` takes the open answer's text and returns a probability
      that it is complete. Tests use a fake; the real adapter is built only from deployment
      configuration.
- [x] `TurnPolicy` gains `semantic_close_floor_ms` and `semantic_close_threshold`, read from the pinned
      bundle like `silence_tolerance_ms`, scaled by accommodations the same way, and absent means the
      feature is off.
- [x] The turn closes at the floor only when the probability meets the threshold, at the tolerance
      otherwise, and never by this rule in explicit mode. Each rule has its own test, including a
      threshold met in explicit mode that must not close.
- [x] Every closed turn records `closed_by`: `semantic`, `silence` or `explicit`, carried to Go and
      reported by `MeasureLoop` as a split, along with the rate of answers that resumed after a
      semantic close.
- [x] The adapter reads text only. A test asserts the port's signature takes no audio.
- [ ] The DEC-13 language and accent matrix is run in shadow (classifier reports, does not close)
      before the policy is enabled for anyone, and the resumed-after-close threshold for enabling is
      recorded here.

**Built; the shadow run remains.** The pacing policy is `PacingPolicy` in both languages (the
ticket's `TurnPolicy`), and the three fields, including `semantic_close_shadow`, come through the
projection beside `silence_tolerance_ms`. They are unset by default in `interactionPolicies`, so
the feature is off for every session until a reviewed change sets them. The rule lives in both
assemblers and is pinned by five new cases in `turn-assembly.json`. The classifier's reading
reaches the assembler as an `end_of_turn_estimate` signal naming the last segment it read, so a
reading of words that have since grown is ignored. The agent asks for a reading in the background
after each final and times its wait for quiet to the floor once one is confident. The server
replays a `semantic_close` boundary as a full-confidence reading plus silence at the floor;
before this, any unknown kind was read as an explicit done. `MeasureLoop` already split
end-to-first-audio by `closed_by`. It now also stores `semantic_close` (migration 0096): closed,
resumed before the reply ended, and the shadow equivalents, null when the classifier never acted.

The real adapter is `agent/end_of_turn.py`, a short model prompt on its own route
(`PREPEET_END_OF_TURN_*`), not LiveKit's detector. livekit-agents 1.9 ships an audio detector,
which this ticket forbids, and the older text plugin runs only inside LiveKit's job inference
process, which this loop does not use. Any reply that is not a probability reads as 0, so a
failure costs only the early close. Which model serves that route is for ADR-0019's measurement.

The sixth box needs people: the DEC-13 matrix run in shadow, then the enabling threshold
recorded here.

**Implementation notes.** Evaluate `livekit-plugins-turn-detector` first. The conversation loop does
not use LiveKit's `AgentSession`, so if the plugin's model cannot be called standalone, wrap another
text classifier behind the same port. The close decision belongs in `TurnAssembler` in `turns.py`, next
to the existing `BY_SILENCE` rule; add `BY_SEMANTIC` beside it.

**Spec** [ADR-0023](../../architecture/decisions/0023-voice-loop-keeps-approval-and-hides-its-cost.md) ·
[responsible-hiring.md](../../security/responsible-hiring.md)

---

### ICT-19 · Generate during the pause, and admit it only if nothing changed

**Depends on** ICT-17, ICT-18, ADR-0023 accepted · **Blocks** nothing

Start the next question at the first pause in an answer. If the candidate speaks again, cancel it. If
the answer closes with exactly the words the model saw, Go admits the question under the
compatible-advance rule instead of refusing it as stale.

**Done when**
- [x] The controller spec carries ADR-0023's compatible-advance rule word for word, in the section on
      proposal validation.
- [x] `ActionProposal` gains `answers_turn_digest`; the outcome gains `admitted_by`
      (`exact_cursor` or `compatible_advance`). Both are optional in the contract.
- [x] Go admits a proposal behind the current cursor only when every event in between is on an
      explicit allowlist of candidate-turn event types, the epoch matches, and the finalized turn's
      digest equals `answers_turn_digest`. All other validation runs against the current state.
- [x] Property tests generate event sequences between N and M and prove that any non-allowlisted
      event, any epoch change, or any digest mismatch refuses as `refused_stale_recompute`.
- [x] The turn digest is the SHA-256 of the finalized turn text exactly as Go stores it, implemented
      once in Go and once in Python, both checked against one shared test vector in
      `packages/test-fixtures`.
- [x] The agent starts at most one speculative generation per turn, cancels it when new speech
      arrives, respects a pinned per-turn cap, and falls back to today's path when speculation was
      cancelled or refused.
- [x] `MeasureLoop` reports the speculative hit, discard and refusal rates.

**Built; off until a pacing policy sets `speculative_attempts_per_turn`.** Go judges a proposal
behind the cursor that declares `answers_turn_digest` by the compatible-advance rule in
`internal/interview/compatible_advance.go`: the events in between must be contiguous in the
proposal's epoch, each a candidate `transcript.segment.final` or `turn.boundary`, ending with the one
boundary that closed the answer, and the closed turn's digest must match. The allowlist is a
documented list with its complement, and a test fails when the timeline accepts a type in neither.
The outcome carries `admitted_by`, stored on `interview.proposal_outcome` (migration 0098). The agent
starts a speculation when a recognition leaves the answer open, cancels it on new speech, proposes it
only when the answer closed with the same words and it is a plain question, and otherwise decides
after the answer as before. Each reply's boundary carries a `speculation` line, and `MeasureLoop`
stores the session's hits, discards, refusals and their rates in `interview.loop_metrics.speculation`.
The browser's explicit closes are outside the allowlist, so there is no speculation in explicit mode;
ADR-0023's implementation notes say why. What remains is measurement on real sessions, to choose the
cap worth publishing.

**Implementation notes.** Build the allowlist from what the agent actually posts during a candidate
turn: read `_hear` and `_boundary` in `conversation.py` and list the event types, then make the Go list
an exported, documented constant with a test that fails if a new agent event type appears without a
decision. The relaxation belongs in the staleness branch of `Validation` in `proposal.go`; every check
after it stays as it is.

**Spec** [ADR-0023](../../architecture/decisions/0023-voice-loop-keeps-approval-and-hides-its-cost.md) ·
[structured-interview-controller.md](../../architecture/structured-interview-controller.md)

---

### ICT-20 · Make the interviewer's model call cheaper and faster

**Depends on** ICT-16 · **Blocks** nothing

The interviewer's prompt repeats the pinned bundle on every turn. Cache it, and choose the live
question route by measurement.

**Done when**
- [x] The interviewer prompt is assembled with pinned bundle content first and per-turn state last,
      and a test proves the prefix is byte-identical across turns of one session.
- [x] On Anthropic routes the stable prefix is marked for prompt caching, and the cache read and write
      token counts are recorded as counts in the turn's metrics. On OpenAI-compatible routes the same
      prefix ordering is kept so automatic prefix caching can apply.
- [ ] ICT-16's `model_ms` median and p95 are compared before and after on the same plan and route,
      and the result recorded here.
- [ ] Any change of route for live question wording goes through ADR-0019's per-stage routing and
      passes the QUA evaluation suite before it is enabled.

**Built; the measurement remains, and no route has changed.** `system_prompt` answers a
`SystemPrompt`, a string that knows its two parts: persona, rules, grounding and the reply format
first, then the controller's state and the citable segments. A test holds the first part
byte-identical across turns. The Anthropic completer sends it as its own system block with one
`cache_control` breakpoint, and the state as a second block. The OpenAI-compatible completer sends
the same string, stable part first, and reports `cached_tokens`. The counts ride on the turn, then
on the reply's boundary as `prompt_cache` beside ICT-16's timings, and `MeasureLoop` stores the
session's totals as `interview.loop_metrics.prompt_cache` (migration 0097). That is null when no
reply reported a count. The reply format used to say "the allowed actions above"; the actions are
now below it and the wording says so.

Whether the prefix is long enough to cache depends on the model. The minimum cacheable prefix is
512 tokens on the current Claude models, and 1,024 to 4,096 on older ones. A prefix under the
minimum is simply not cached, and `prompt_cache.write_tokens` staying at zero is how that shows.
The third box needs real sessions on one plan and route, before and after. The fourth is a rule
for any future route change, and none has been made.

**Implementation notes.** The calls are in `_anthropic_completer` in `agent/model.py` and
`AnthropicAdapter` in `gateway/adapters.py`. Check the current Anthropic documentation (or load the
`claude-api` skill) for the cache-control syntax and the minimum cacheable prompt length for the
configured model before writing the test, rather than relying on remembered values.

**Spec** [ADR-0023](../../architecture/decisions/0023-voice-loop-keeps-approval-and-hides-its-cost.md) ·
[ADR-0019](../../architecture/decisions/0019-model-providers-routing-and-budgets.md)

---

### ICT-21 · Compare the composed loop with a native speech-to-speech engine, before arguing about it

**Depends on** ICT-16, DEC-41 · **Blocks** nothing

ADR-0012 rejected a vendor's native realtime API (OpenAI Realtime, Gemini Live) as the foundation,
and kept it as an engine that can join the same LiveKit room if measurement ever says the composed
loop does not feel right. Nobody has measured it. This ticket runs both engines on the same plan,
persona and participants, and records what each costs in feel, control, evidence and money, so the
next argument about engines starts from numbers.

It is an experiment, not a product path. The composed loop stays the default and the only engine a
student meets outside the study. Nothing here weakens the rule that no model output is spoken
before Go commits the directive; the native arm cannot keep that rule, which is exactly what it is
there to measure.

**The two arms**

| | Composed (today) | Native |
|---|---|---|
| Hears and speaks | Deepgram, the configured model, Cartesia, behind the agent's ports | One vendor realtime model, through its livekit-agents plugin |
| Who approves speech | Go, before any audio | Nobody; the model speaks directly |
| Plan, time, coverage | Enforced by the controller | Given to the model as instructions, with tool calls to report coverage and request the end; Go records what it is told and enforces the hard deadline by ending the session |
| Room, grants, recording | Ours | Ours, unchanged |

**Done when**
- [ ] `PREPEET_INTERVIEW_ENGINE` names which native engine a deployment can run, or `composed`
      (the default) for none, and the server assigns each session its arm on the brief's
      `engine` field. A session assigned to the native arm runs natively or is refused at start,
      by name, exactly as ADR-0019 refuses an incomplete model choice; it never runs the composed
      loop instead, because the comparison would then count it under the wrong arm. A session's
      engine is recorded on every turn's `model_version` and on `interview.loop_metrics`, so no
      native turn can be mistaken for a controller turn.
- [ ] The native arm runs only for sessions DEC-41 admits to the study, and its sessions are
      treated as DEC-41 says, proven by tests at the seal and at the progression boundary.
- [ ] One measurement is taken the same way for both arms: end of the candidate's speech to the
      first audible interviewer frame, measured in the browser harness ADR-0012 names, from the
      local microphone track and the remote audio track. ICT-16's agent-side steps are reported for
      the composed arm alongside, not instead.
- [ ] Each arm records, per session and as counts and durations only: median and p95 response
      latency; interviewer talk-over and false barge-in counts; required disclosures delivered in
      their pinned words; coverage obligations given an opportunity; follow-up limits and the time
      limit respected; and cost per interview minute from provider usage. A test encodes the
      derived document and proves it holds no transcript text.
- [ ] Transcript fidelity is compared: for the native arm, the vendor's transcript against a
      Deepgram transcript of the same egress recording, with word-level disagreement counted and
      a sample read by a person.
- [ ] Each participant answers the same short questionnaire after every session: how natural it
      felt, whether they felt heard, whether the pacing suited them, and which they would practise
      with again. Questions and answers are stored with the study, not with the candidate's record.
- [ ] At least ten sessions per arm, same plan, persona role and duration, with each participant
      taking both arms in counterbalanced order. The voices differ between arms and cannot be
      matched; that is recorded as a limit of the study, not hidden.
- [ ] A findings note in this ticket gives the numbers per arm and a recommendation. If it
      recommends a native engine for any persona or shape, the recommendation is a proposed ADR
      that names which ADR-0012 lock-in it accepts (turn-taking, voice, transcript authority,
      tuning, the loss of a local path). If it does not, ADR-0012's escape-hatch paragraph is
      amended with the measured result and a date.

**Out of scope.** A hybrid that uses a native model in text-out mode behind our own TTS keeps the
approval rule but gives back most of the latency it was chosen for; it is worth a ticket only if the
findings say understanding, rather than speed, is where the composed loop loses.

**Implementation notes.** The native engine is a second implementation of the conversation's entry
point in `agent/worker.py`, selected at start, not a branch inside `Conversation`: the composed path
must not grow conditions for an experiment. Use LiveKit's `AgentSession` with the vendor plugin for
the native arm, and give it the pinned plan's stages, disclosures and limits as instructions plus two
tools, `record_coverage` and `request_end`, that post the same events the composed arm would. Check
each vendor's current documentation for its plugin, session limits, turn detection settings and EU
processing options before writing the adapter, rather than relying on remembered values. The browser
latency probe belongs beside `lib/rtc/health.ts` and runs only in the harness.

**Arm selection, 2026-12-05.** The agent is mode-blind by design (it never knows whether a session
is practice or screening), so it cannot be the one that admits a session to the study. The brief
now carries an optional `engine` arm, absent meaning `composed`, and `agent/startup.py` reads it
before anything else: `native` with a complete `PREPEET_INTERVIEW_ENGINE`,
`PREPEET_NATIVE_MODEL` and `PREPEET_NATIVE_API_KEY` is `NativeReady`; `native` without them, an
arm the worker does not know, a native retake, or an unreadable projection is a named startup
failure. The native arm does not need the composed loop's speech keys. The worker seals a
`NativeReady` session as `provider_failure` until the native runner exists, and Go assigns no
session the native arm yet, so nothing reaches it. Still open: the runner and its turn provenance,
Go's study enrolment and arm assignment under DEC-41, the progression exclusion, the browser
probe, and the measurements.

**Enrolment and arms, 2026-12-05.** Migration 0095 keeps two append-only, owner-scoped records in
the candidate context: each enrolment or withdrawal, with where the written consent is kept and
the operator who recorded it, and the arm each study session ran on. An operator enrols with
`opsctl study enrol <user> <composed|native> <consent>`; there is no self-service path. The
first brief read for an enrolled person's practice session assigns its arm, alternating from the
enrolled first arm, serialised per person and kept on every later read; screening and retakes are
never assigned. `outsideStudy` in the worker keeps every study session, on either arm, out of the
competency history and personal requirements, and a failed read retries rather than counting the
session. Still open: the native runner, the browser probe, and the measurements.

**Native runner, 2026-12-05.** `agent/native.py` holds the parts that can be tested without a room
or a vendor, and `_run_native` in `agent/worker.py` is the LiveKit glue. The vendor's realtime
model runs in an `AgentSession` through its plugin, which installs from the new optional `native`
extra. The model is given the pinned plan as instructions: its stages and limits, the projection's
coverage items by id, the owed disclosures in their pinned words, and the time. It is also given
two tools:
- `record_coverage` posts the same `runtime.coverage.updated` opportunity the composed arm records,
  after checking the id against the plan, and an unknown id is refused back to the model.
- `request_end` seals as the interviewer once the closing words have played.

Each finished utterance lands as a final segment and a turn boundary, in order, by one writer:
- Interviewer boundaries carry `model_version` `native:<engine>:<model>`, route `native`, and the
  SDK's end-to-end latency, or no latency rather than zero.
- Candidate boundaries carry the vendor's turn ending as `silence_timeout`, with the engine on
  `pacing_version`.
- Word timing is spread across each span and marked `estimated`, because neither vendor aligns
  words.
- A disclosure counts as one only when its words match the pinned text exactly.

The plan's hard deadline is held locally as well as by Go. A vendor failure seals as
`provider_failure`. Startup now also refuses a native session that is already under way, because
the vendor model cannot take up a conversation it did not hear.

From current documentation:
- Gemini Live cuts audio sessions at about 15 minutes and connections at about 10 unless context
  compression and session resumption are on, so both are on.
- OpenAI Realtime allows 60 minutes, and the plugin renews the session at 20.
- `PREPEET_NATIVE_BASE_URL` lets an EU-residency OpenAI project use `eu.api.openai.com`. Whether
  that endpoint serves Realtime models today is not confirmed, and Gemini's EU processing needs
  Vertex AI, which is not wired.
- `livekit-plugins-google` 1.9 imports `httpx` without declaring it, so the extra pins `httpx`
  until it does.

Nothing here has run against a live vendor yet. Still open: a first live session per vendor; usage
and cost per session; the browser probe; the measurements and transcript-fidelity comparison; and
the questionnaire.

**Browser latency probe, 2026-12-05.** `lib/rtc/latency-probe.ts` sits beside `health.ts` and is
started and stopped with the health watcher, only in a build made with
`NEXT_PUBLIC_LATENCY_PROBE=true`. An ordinary build never runs it, which is proven at the screen.
It reads the RMS level of two tracks every 10ms through Web Audio analysers: the local microphone
and the interviewer's subscribed audio. From those it records each reply's latency, from the last
microphone sound to the first interviewer onset (two consecutive audible samples). The harness reads
the report from `window.__prepeetLatency.report()`; it holds the count, each latency, p50 and p95
(nearest rank), talk-overs and the sampling interval, and nothing else.

Rules the tests pin:
- The opening, and the interviewer resuming its own turn, are not replies.
- A gap shorter than 250ms does not split one utterance.
- While the interviewer is audible, the microphone is not read as the candidate, so the reply's
  echo neither opens an answer nor reads as talk-over.
- A reply that starts within 50ms of the candidate's last sound is talk-over, not a fast answer.

Limits:
- The interviewer's level is read before the output device, so the device's playback buffer is
  not counted. That holds equally for both arms.
- Resolution is about 20ms: one sample interval plus one 512-sample analyser window.
- A cough after the answer ends shortens that reply's latency.

The probe is the instrument, not the run. The real-stack harness that drives it (RTC-01's first
box: Playwright with a fake microphone file against LiveKit, the agent and the platform) is not
built, so no number has been taken yet.

**Real-stack latency harness, 2026-12-07.** `apps/web/e2e-latency/` is a Playwright run with its
own config (`make latency-harness`). It is never part of CI, because it spends vendor minutes and
lasts as long as an interview. It works as follows:
- It signs in a prepared account and creates a practice session through the API.
- It passes the real prepare screen's microphone check and presses start.
- It plays a scripted candidate into the room, then writes one JSON file per session: the session
  id, what was sat, turn counts and the probe's report.
- The probe's global is now `window.__prepeetLatency` with `report()` and `interviewerAudible()`.

Decisions:
- **Scripted microphone, not Chromium's fake capture file.** The file loops on a fixed clock and
  would talk over long questions. Only `getUserMedia` is replaced; the device check, LiveKit and
  everything after them are the product's own path. Each answer clip starts after two seconds of
  interviewer quiet. The run stops after two unanswered answers in a row, because more clips would
  only spend minutes confirming the interviewer is not listening.
- **It drives the stack's own web.** The API refuses an unsafe request whose Origin is not the
  configured web, so the harness cannot serve a build of its own. The stack is started as
  `NEXT_PUBLIC_LATENCY_PROBE=true make dev`, and the spec says so by name if it was not.
- **The arm is not in the result.** The server assigns it and the study records it, so the
  findings join on the session id. Set the selection variables so both arms sit the same
  interview.
- **Synthetic voice.** The clips come from macOS `say` (`make latency-clips`), so no recording of a
  person is kept, and both arms hear the same candidate. Any folder of WAV files also works.

What is proven:
- The selection, the turn-taking and the result document are tested in
  `lib/rtc/latency-harness.ts`, at 100%. A test shows the document holds no speech.
- A stack-free spec shows, in real Chromium, that a clip reaches the stream above both the
  device check's and the probe's thresholds, and that the stream is silent between clips.
- A dry run without the agent went through sign-in, creation, composition, the device check,
  start, the room join and `connection.established`. The probe started and the candidate stopped
  on silence.

The first live attempt with the composed interviewer, on 2026-12-07, produced no numbers:
- The machine's load average was 20 with almost no free memory, mostly from unrelated containers
  on the same Docker VM.
- The browser's join to LiveKit timed out repeatedly.
- The agent accepted the job, but each job process overran its 10-second start window and was
  killed.

A latency measured on a machine in that state describes the machine, not the interviewer, so a
study run needs one that is otherwise idle. The harness now reports the room's own failure notice
rather than blaming the probe flag.

**First live measurement, 2026-12-08.** Three more runs of the composed arm on the local stack,
after the unrelated containers were stopped. The interviewer was the local `.env` route,
`openai:gpt-5.5`; this is one machine and one model choice, not the study.

The first run exposed a harness fault rather than an interviewer fault. The opening is two
utterances: the pinned disclosure, then about five seconds while the model writes the greeting,
then the greeting. A two-second settle answered into that pause. The agent does not listen until
the greeting ends, so that answer was never heard, and every later turn ran one step out of phase.
Four replies were counted as talk-over. The opening now has its own 12-second settle.

The second run gave one clean reply:

| Measure | Value |
|---|---|
| Browser: end of answer to first audible frame | 16,550 ms |
| Agent (ICT-16): end of answer to first audio | 16,430 ms |
| Model step | 13,538 ms |
| Silence wait | 2,582 ms |
| Context | 394 ms |
| First audio from speech synthesis | 225 ms |
| Proposal | 42 ms |

- The two instruments agree to 120 ms, which is the network back plus playout: the share the
  probe exists to add. That validates the probe against the agent's own clock.
- Nearly all of the latency is the model step. A reasoning model as the interviewer misses the
  loop's 900 ms median target by itself, whatever the architecture.
- The second reply took 43 s of model time. The harness had given up at 30 s and played its next
  answer into a turn still being decided, so that turn measured the harness. The reply timeout is
  now 120 s.

The third run got no interviewer. The agent worker's LiveKit pings kept timing out while its event
loop stalled, so the worker re-registered every couple of minutes, and the session was dispatched
during a gap. This laptop, under its other work, is not a fit place for the study's runs. They need
an otherwise idle machine, and an interviewer route the comparison actually means to test.

Still open: the study's runs, on a quiet machine with the intended model route. Two problems in
the local stack were found on the way, and neither is from this work:
- `make publish-content` refuses the legacy `plan/shape_technical@1.0.0`, whose stages are bare
  strings.
- The local worker's composition took from three and a half minutes to never, because its
  workflow polls timed out against a long-running Temporal.

**The stall in the first live run, 2026-12-08.** After the third answer, both the model's
proposal and its reconsideration were refused, and the interviewer said nothing again. Two changes
followed. The reconsideration now carries the platform's explanation and the actions the moment
would accept. And under
[ADR-0030](../../architecture/decisions/0030-a-second-refusal-is-answered-by-the-plan-not-by-silence.md)
a second refusal is answered by the plan's fallback question, once, on the route
`interviewer-recovery`, counted in `interview.loop_metrics.refusal_recovery`. A harness run that
shows a recovery in place of the stall is owed with the study's runs.

**Spec** [ADR-0012](../../architecture/decisions/0012-livekit-carries-live-voice.md) ·
[ADR-0019](../../architecture/decisions/0019-model-providers-routing-and-budgets.md) ·
[ADR-0023](../../architecture/decisions/0023-voice-loop-keeps-approval-and-hides-its-cost.md)
