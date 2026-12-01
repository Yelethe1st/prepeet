# Epic PRC — Practice results, review and coaching

**Phase 3** · **Workstream** Web, Python

What the candidate actually gets back. Results answers what happened and what evidence supports it;
review answers what to improve; delivery answers how it landed. The split is a hypothesis — PRC-06
exists to test it rather than defend it.

---

### PRC-01 · Build the outcome and evidence screen

**Depends on** EVL-05, WEB-04 · **Blocks** PRC-02

Overall evidence summary, competency results with sufficiency, the evidence behind each score, coverage
and gaps, transcript and synchronised audio replay.

**Done when**
- [x] Every score can be expanded to the exact sentences that produced it.
- [x] Insufficient competencies read as insufficient, never as zero or as a low band.
- [x] Audio replay jumps to the evidence timestamp and works by keyboard.

**Built at /session/[id]/results, ported from candidate-session-results with two recorded
deviations.** First, no score ring: the prototype shows 74/100, and ADR-0015 forbids numeric
display until QUA-03 calibrates, so the outcome is per-competency bands and confidence labels
with the server's framing sentence, and a test fails if anything numeric-looking appears.
Second, no audio player at the time: replay was an honest absence rather than the prototype's
simulated playhead, which is why the third box stayed open. The jump mechanism that box
describes was built and keyboard-proven - every evidence timestamp and both sides of each
contradiction move focus to the exact transcript segment - and the same jump now drives the
recording, which is how the box closed.

The server now serves the evidence spans on the results response, so each competency expands to
its exact quoted sentences with kind labels, joined by evidence_ids. Insufficient renders
through the WEB-04 InsufficientEvidenceState with the two reasons kept distinct: "this never
came up" (the plan's problem) versus "insufficient evidence" (thin answers), never band
styling. RESULT_NOT_READY renders as the processing state and polls; failures render the
ErrorState with the request reference. The transcript shows effective text with evidence-carrying
turns marked; the prototype's search, PDF export and share dialog are deferred to their own
tickets rather than shipped as decoration.

**The third box closed with RTC-05's recording served.** `GET
/interviews/{id}/recording` answers time-bound presigned links to the two
tracks ADR-0013 stores separately, and the server never carries the audio. The
player mixes them at playback: one set of controls on the candidate's own
voice, the interviewer's following its clock, so the two cannot drift apart
while somebody is listening. The jump mechanism the box described was already
built and keyboard-proven; it now moves the playhead as well as the focus.
Reading a recording is an audited event, declared in the contract beside the
transcript read. A session that chose transcript only says no audio was ever
recorded rather than that replay is unavailable, because reporting a kept
promise as a fault is the failure that copy exists to avoid.

**Spec** [practice-mode.md](../../product/practice-mode.md)

---

### PRC-02 · Build the coaching review screen

**Depends on** PRC-01 · **Blocks** PRC-03

Per-answer strengths, gaps, rationale and next action, a fact-preserving model rewrite of each answer,
patterns across sessions, and the drills that follow from them.

**Done when**
- [x] Every coaching statement traces to something the candidate said.
- [x] A rewrite never adds a fact; missing information appears as a placeholder or question.
- [x] Coaching failure leaves the evaluation intact and says so.

**Done at the coaching-1 floor, where fact preservation is structural.** Coaching is derived,
never stored: a pure function (coaching-1) of the sealed input and the stored evidence spans,
served by GET /interviews/{id}/review, so it re-derives identically forever and a model coach
replaces it behind the same shape. Every statement carries the exact quote it is about;
strengths come from supporting spans, gaps from unverified claims, acknowledged limits and
contradictions, each with its own neutral wording. The rewrite is typed parts on the wire -
quote or placeholder - assembled ONLY from the candidate's own sentences plus bracketed
questions, and a strong answer earns silence, never filler.

**coaching-2 replaced it on 2026-11-30.** coaching-1's wording was not neutral after all: every
supporting span was told it was "a concrete, measured outcome" and every gap that it was named
"honestly", whatever the words, and the span's kind is only the extractor's reading. Each statement
now names the competency the span was read against, says "was read as" rather than asserting, and
mentions a figure only when the quote contains one. A supporting span with no figure no longer
excuses the outcome question in the rewrite. Coaching is derived rather than stored, so earlier
sessions show coaching-2 on their next read, under its own version name.

ValidateCoaching is the gate that outlives the floor: every quote must be an exact substring of
its own candidate turn, and a placeholder must be a bracketed question containing no digits,
because a number inside brackets is a fact wearing them. Attacked three ways (invented sentence,
smuggled fact, foreign quote), each refused wholesale. A gate refusal or a missing input serves
coaching_available false with the note that the evaluation is complete and unaffected - a 200,
never an error - and the screen renders that as its own state linking back to results. The
screen marks placeholders in the DOM (data-part), not just by styling, so a placeholder can
never render as a fact; per-session patterns and drills are PRC-04's with progression.

**A model may arrange the rewrite, 2026-12-01, behind the same gate.** `rewrite-model-1`
(`services/intelligence/src/prepeet_ai/coaching/rewrite.py`) chooses which of the candidate's
sentences belong in a stronger answer, orders them, and writes the bracketed questions where
something is missing. It writes nothing else, which DEC-30 records. It answers
`GeneratePracticeCoaching`, refuses anything but practice, and drops an answer containing a part
that is not exact words from that answer or an honest question; the other answers survive. Go asks
once per session from `CoachingWorkflow`, started when the evaluation completes, and keeps the
answer and its provenance in `evaluation.coaching_rewrite` (migration 0084, practice only,
immutable). The review lays it over coaching-2 answer by answer through `ApplyRewrite`, which runs
`ValidateCoaching` on every read, and each answer says `rewrite_source` floor or model; the screen
says when a model arranged the parts and that they were checked. The gate now also refuses an empty
quote, which passed a substring test while saying nothing, and a rewrite with none of the
candidate's words. The policy floor for coaching had kept the name coaching-1 and refused the first
policy that routed the stage; it now names `CoachingVersion`.

Nothing runs yet. No published or proposed policy routes coaching; the routed policy is a test
fixture, and DEC-30 says why proposing it is an approval decision rather than a code change. Every
session today pins a policy with no coaching route, the activity returns before calling anything,
and the review shows coaching-2 as it did.

**Spec** [practice-mode.md](../../product/practice-mode.md)

---

### PRC-03 · Implement answer redo with preserved history

**Depends on** PRC-02, SES-01 · **Blocks** ART-06

One retake per question. The redone answer is scored; both versions stay in the transcript with their
provenance.

**Done when**
- [x] The original answer, its evidence and its timing all survive.
- [x] Redo is available only in practice and only where the session configuration allowed it.
- [x] The transcript makes clear which version was scored.

**Done, with the redo modelled as a linked session rather than an edit.** POST
/interviews/{id}/turns/{turn}/redos creates a NEW practice session composed from the parent's
own selection plus the one question that answer was given (config.redo_of: origin session,
sequence, question; five minutes), entering the lifecycle at draft like any other session. The
original is read and never written, so "the original survives" is structural: the integration
proof creates a redo and reads the parent's transcript, seal, state and config back
DeepEqual-identical. One retake per question is the redos table's primary key (a second is
REDO_EXISTS by name); practice-only is its mode CHECK and the command's own refusal; a redo
needs results (review_ready or archived), a config that did not set redo_allowed false, and one
of the candidate's own turns, each refusal distinct. A redo of a redo is refused so history has
one root.

The agent's brief carries redo_of, and both interviewers ask exactly the original question once
and then end, the model never consulted for the question. Which version was scored is
unambiguous: each session is scored in its own right, and the parent's transcript marks the
retaken answer with redo_session_id so the screen can say "redone in another session" beside
words that stay exactly as said and scored here. The review screen's redo button and the
original-versus-redo comparison are ART-06's.

**Under the structured controller, 2026-12-01.** The controller had never been told a session was a
retake. A retake pins its parent's bundle, so composition bound it to the parent's whole plan. The
controller then opened with the plan's first question rather than the retaken one, and closing the
retake recorded every competency the parent owed as unreached. `RetakePlan`
(`internal/interview/retake.go`) derives the plan a retake runs from the parent's own. That plan has
one opening question, the parent's disclosures in the parent's words, the closing stage, no
coverage, the redo's five minutes, and the question itself as the opening fallback. `boundPlan`
returns it for any session whose config carries `redo_of`, before role binding. The validator
refuses a question that does not carry the original words with `RETAKE_QUESTION_NOT_VERBATIM`.
Probing needs no rule of its own: the phase refuses one before the question, and the spent budget
refuses one after it.

Driving it end to end showed a defect in the agent that was not specific to retakes. Sealing is not
a proposal, so the validator's refusal to end while a disclosure is owed never saw it. Whenever the
interviewer simply finished, the agent sealed without the completion explanation. Only a deadline
ending gave it. `_end_once` now gives every owed disclosure before any ending except a broken
interview, where the voice that would say it is what failed. Evidence:
`retake_controller_integration_test.go` drives reminder, question, answer, explanation and seal
through the adapter against PostgreSQL. Each of its two guards was removed in turn and the test
failed. The agent's side is `test_agent_retake_controller.py`, and `retake_test.go` covers the
derivation.

**Spec** [practice-mode.md](../../product/practice-mode.md)

---

### PRC-04 · Implement drills and drill-to-goal linkage

**Depends on** PRC-02, PRG-03 · **Blocks** nothing

Content drills from the coaching review and delivery drills from ART-04, each short, spoken, and able to
become a goal.

**Done when**
- [x] Drills selected for a session are traceable to the observation that produced them.
- [x] Adding a drill to goals creates a real goal rather than a label.
- [x] The drill catalogue is server-provided data, not a hardcoded list.

**Done, and the second box needed a change to what a goal can measure.** The
eight drills were a constant inside the web application, which made adding one
a deployment and left the coaching free to name a key nobody had written. They
are catalogue content now, served from `GET /catalog/drills`, validated where
the catalogue is validated, and a test holds every key the delivery coaching
can select to a drill somebody actually wrote.

A selected drill says why it was selected: the dimension the observation was
about, with the timestamps that show it, each jumping to that moment in the
transcript and the recording. A drill at the top of a list with no stated
reason is a recommendation somebody has to take on trust; the observation
behind it is a fact they can go and listen to. An unselected drill says
nothing, because it is a menu item rather than something generated about them.

The goal a drill creates measures the delivery dimension the drill exercises.
That needed a subject kind on the goal (migration 0077), because until now a
goal could only name a competency and a drill-origin goal would have had to
borrow one it does not measure, which is the label this box refuses wearing a
row. Subject is its own column rather than an inference from the origin:
origin is where a goal came from and subject is what the tracking reads, and a
goal chosen outright can target either. Delivery readings come from the
candidate's own articulation history, handed to the tracking by cmd because
they live in the evaluation context and progression may not import it; a
milestone's evidence follows the same boundary, and a check refuses a
milestone that names neither kind.

PRG-03's missing surface arrived with it: `/goals` lists what somebody
decided to work on and what their own sessions say about it, with the four
silences right. A subject nobody has measured says so rather than showing the
lowest band, a thin reading says it is not a low result, a moved scale says
the readings cannot be compared rather than quietly restarting, and paused and
retired keep everything they earned. Nothing on the screen counts a week
somebody did not practise, which a test enforces by name.

**Spec** [practice-mode.md](../../product/practice-mode.md)

---

### PRC-05 · Implement practice notifications for ready results

**Depends on** PRC-01, INT-01 · **Blocks** nothing

The candidate is told when results and review are ready, honouring their notification preferences and
quiet hours.

**Done when**
- [x] Notification fires once per session, even across workflow retries.
- [x] Preferences and quiet hours from PRO-01 are respected.
- [x] Screening sessions never trigger a results notification to the candidate.

**Done, with each property structural rather than remembered.** Once per
session is a dedupe key with a unique index (migration 0078), so a retried
workflow and a redelivered event both enqueue nothing; the handler answers
whether this call was the one that stored it. Quiet hours are a send-after
time rather than a decision to drop, because the news is still wanted and just
not at three in the morning, and the queue already drained by
`next_attempt_at` so honouring a window needed no new holding place. The
window is read in the candidate's own zone: one expressed in local time and
applied in UTC would wake somebody at the wrong hour from a setting that
looked right where they set it, and a wrapping window is the normal case
rather than the exception. A screening session returns on the purpose before
reading anything at all, because an employer having your assessment is a
different message with a different decision behind it and SCR owns it.

Quiet hours did not exist in PRO-01's profile and now do, with a zone
validated when it is saved rather than trusted. Being told your own results
are ready is its own preference: nudging somebody to practise and telling them
an outcome they are waiting for are different questions, and plenty of people
want the second and not the first. Both are on the profile screen, which says
plainly that a quiet hour defers a message rather than losing it, so nobody
sets a window expecting to lose messages and then wonders where they went.

The email says nothing about how the interview went, on purpose. That belongs
behind the sign-in rather than in a message anybody could read over a
shoulder, and the template has no field a result could go in.

**Spec** [observability.md](../../operations/observability.md) · [practice-mode.md](../../product/practice-mode.md)

---

### PRC-06 · Validate the results, review and delivery split with candidates

**Depends on** PRC-01, PRC-02, ART-05 · **Blocks** nothing

The three-way split is proposed, not proven. Research whether candidates can predict what is on each
screen, and consolidate if they cannot.

**Done when**
- [ ] Research is run with candidates who did not build the product.
- [ ] The finding is recorded in [information-architecture.md](../../product/information-architecture.md) either way.
- [ ] If the split confuses people, consolidation is scheduled rather than argued about.

**Spec** [user-journeys.md](../../product/user-journeys.md)
