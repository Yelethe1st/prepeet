# Practice implementation review — 2026-09-28

## Verdict and scope

The intended product is an adaptive, role-aware voice interview, with deterministic control of
timing, coverage, consent and recovery, followed by evidence-linked evaluation and coaching.
The repository has substantial implementations of those components, but their existence and unit
test results do **not** establish that the complete practice experience conforms to the specification.
Several live integration defects can produce the disconnected interview shown in the reported
session. There are also unfinished product capabilities.

This review traces setup, composition, context, model proposals, controller validation, speech,
completion, results, redo and progression. It includes code inspection and automated tests; it is
not a live microphone/provider quality qualification or an exhaustive proof of every execution path.
The user's session was not replayed against its provider logs. Its exact fallback questions match
the published plan, but that alone does not establish the provider's failure reason.

The working tree already contained changes to the model token budget, SDK adapter, worker,
context propagation, disclosures, connection setup and other files. Those changes were retained.
The fixes described below are additional to that baseline.

## Desired contract

- Configure a role, format, duration, style and accessible interaction; optionally ground practice
  in candidate-confirmed CV material and the job being prepared for.
- Give required disclosures before questions, assemble complete answers, understand candidate
  intent, clarify misunderstandings and ask grounded follow-ups.
- Track actual opportunities and evidence dimensions, while respecting time and follow-up limits.
- Survive reconnects and worker restarts without restarting the interview or inventing history.
- Distinguish provider failure from a successful interview and make degradation visible.
- Seal once, release media, show processing and provide evidence-linked results, coaching and redo.
- Support candidate-selected personal requirements and explainable learning across prior practice.

Sources: [practice contract](../product/practice-mode.md),
[controller architecture](../architecture/structured-interview-controller.md),
[practice delivery tickets](tickets/12-practice-experience.md),
[progression tickets](tickets/13-progression-and-goals.md).

## Confirmed defects fixed in this review

| Finding | Consequence | Change and regression evidence |
| --- | --- | --- |
| Context was refreshed in authorization, after `next_question` had already run. | The model interpreted the new answer against the previous stage and previous citable segment IDs. | Refresh after the candidate boundary, before generation. The live-loop regression observes the stage seen by the interviewer rather than calling the refresh helper alone. |
| Successful HTTP responses reset the failure counter before empty/malformed content was checked. | Empty or invalid replies could produce an entire interview of fallback templates. | Reset only after a usable response; repeated empty, malformed and truncated replies exhaust the failure allowance. |
| Template turns retained `interviewer-primary` as their route. | Stored turn provenance falsely attributed canned questions to the model. | Record `interviewer-template`, with a provider-unavailable reason. Existing resilience tests were updated because they asserted the incorrect attribution. |
| Structured replies with empty text returned `None`, irrespective of action. | A request to wait could terminate the interview. | Preserve wait/end actions; acknowledge silent directives without synthesizing empty speech or creating invalid transcript segments. Accepted end actions request the seal. |
| Topic, coverage targets, coverage observations and requested wait were not carried through the Python port. | The Go coverage/follow-up machinery received no model-selected targets or observations. | Add the fields to the prompt, parser, turn and proposal; include allowed dimensions, exploration and scheduler state in the prompt. Go remains the validator of their meaning. |
| Zero budgets disappeared from prompts through truthiness checks; the latest assembled answer was omitted from state text. | The prompt failed to communicate exhausted limits and the controller's actual answer context. | Render zero explicitly and include the assembled answer and citation IDs. |
| Recording disclosures could be deferred until a question was refused. | The first question could precede the recording reminder. | Give currently due pinned disclosures before generating the opening. Closing disclosures remain deferred. |
| The runtime counted every interviewer final as a question. | A recording reminder consumed the opening budget and put the controller into listening, blocking the actual opening question. | Carry the utterance action in the transcript. Only question actions consume question budgets; disclosures do not hand over the floor. Legacy finals without an action retain their historical question interpretation. |
| A transcript correction counted as another utterance. | Corrections spent question budget and could change the live phase. | Corrections no longer advance conversational counters. |
| Accepting a disclosure marked it delivered before audio was spoken. | A crash or interruption could suppress a disclosure the candidate never heard. | Discharge only on a final containing the full pinned disclosure and its obligation ID. A database-backed test checks acceptance, actual delivery and a fresh projection. Partial words do not discharge it. |
| One stage ID represented both the next question stage and current stage. | Non-question actions could be proposed against the wrong stage at a boundary. | Project `current_stage_id` separately and use it for non-question actions. |
| Interpretation validation returned a normalized reading, but proposal validation discarded it. | An unsupported language could still be treated as a well-supported basis for a follow-up; removed observations could survive into accepted proposals. | Judge actions and persist the validated reading. Tests cover refusal of the unsupported follow-up and preservation of the normalized reading on an allowed clarification. |
| The live browser did not observe server-owned completion. | An agent-ended or timed interview could leave the microphone and connected surface active. | Poll authoritative lifecycle state, release the connection and navigate to the receipt without submitting another completion. |

Primary regression files:

- [Python runtime regressions](../../services/intelligence/tests/test_practice_runtime_regressions.py)
- [Go runtime regressions](../../services/platform/internal/interview/practice_runtime_test.go)
- [Disclosure integration test](../../services/platform/cmd/api/rollout_gate_integration_test.go)
- [Browser lifecycle tests](../../apps/web/src/features/live/LiveScreen.test.tsx)

Runtime schema advances to `interview-runtime-3` so old snapshots are rebuilt using the changed fold.
This does not rewrite historical transcripts or repair already sealed session results. API and voice
worker changes should be deployed together: old workers do not emit the new disclosure metadata.

## Remaining release blockers and gaps

These are open findings, not claims that the patch implements the entire target architecture.

### P1 — Recovery and proposal execution

**A restart with no pending directive starts a new opening.**
`Conversation.run` consults `_resume_owed_speech`, which only recognizes an outstanding directive.
A worker restarting while the candidate is answering has no pending directive and calls `opening`.
The model's local history is empty. The projection contains recent questions and the latest assembled
candidate turn, not an ordered reconstruction of all relevant heard conversation.

Source: [conversation.py](../../services/intelligence/src/prepeet_ai/agent/conversation.py),
[context.go](../../services/platform/internal/interview/context.go).

Required fix: distinguish fresh entry, listening, assembling, deciding and pending speech; restore
accepted conversation and any open turn before generation. Acceptance: kill/restart at each phase;
no duplicate opening, lost answer, or newly invented account of earlier answers.

**Addressed 2026-11-29.** The projection now carries `conversation`, the heard exchange in order with
the unfinished answer marked `open` ([conversation.go](../../services/platform/internal/interview/conversation.go)).
`Conversation._take_up` enters by where it ends, restores the interviewer's history through
`Interviewer.restore`, and reopens an open answer in the assembler with all its segments, marked
interrupted. Evidence: [conversation_test.go](../../services/platform/internal/interview/conversation_test.go),
the push-to-talk case in
[controller_context_integration_test.go](../../services/platform/cmd/api/controller_context_integration_test.go),
and [test_agent_resume.py](../../services/intelligence/tests/test_agent_resume.py), which starts a
conversation against the projection served at each phase. Not yet done: a live kill-and-restart of a
real worker, and the model's history still records its drafts rather than what was heard, which is
the second blocker below.

**A stale proposal is relabelled with fresh state rather than recomputed. Refused proposals can
leave the candidate in silence.** `_authorize` refreshes context then submits the previously
generated words, and repeats this on stale refusal. `_offer` otherwise returns without a bounded
replacement action or visible failure. Meanwhile model history already contains the proposed
assistant words, even when Go refuses them or the candidate only hears part of them.

Source: [conversation.py](../../services/intelligence/src/prepeet_ai/agent/conversation.py),
[model.py](../../services/intelligence/src/prepeet_ai/agent/model.py).

Required fix: bind generation to its original cursor/digest; recompute once against new context,
passing the refusal reason; maintain heard/accepted history separately from model drafts. Acceptance:
change the epoch or stage while generation is in flight, reject a question, interrupt a question,
and verify that future context contains only what was actually heard.

**Addressed 2026-11-29.** A generated turn carries the epoch, cursor and digest it was generated
against (`Turn.binding`) and is proposed against them. A stale refusal, or a terminal one about the
proposal itself, is decided again once through `Interviewer.reconsider` with the reason, against a
re-read projection; a second refusal is answered by the plan's fallback question (ADR-0030). Pinned disclosures keep their single resubmission,
having nothing to decide. The model no longer records its drafts: `Interviewer.heard` adds what the
candidate heard after speech, interrupted questions as far as they got, and only heard questions
spend the cap. Evidence: [test_agent_recompute.py](../../services/intelligence/tests/test_agent_recompute.py).
Closed 2026-12-08: a visible state for the candidate when both proposals are refused. The first
live harness run hit it.
[ADR-0030](../architecture/decisions/0030-a-second-refusal-is-answered-by-the-plan-not-by-silence.md)
answers a second refusal with the plan's fallback question, once, on the route
`interviewer-recovery`, and the reconsideration carries the platform's explanation and the actions
the moment would accept. Recoveries and refused recoveries are counted in
`interview.loop_metrics.refusal_recovery`.

### P1 — Provider failures still resemble ordinary completion

The worker catches brief/model initialization failures and can continue with the scripted interviewer.
A controller-context fetch error can select the uncontrolled path. Missing speech credentials install
silent ports. `Conversation.run` calls its normal ending from `finally`, including after errors or
recognition exhaustion. There is no provider-failure seal origin in the current five-origin vocabulary.
The fallback limit fix stops endless templates but does not give the candidate a complete, distinct
failure-and-retry experience. Empty/malformed primary replies also bypass the alternate model route;
that route is currently attempted for exceptions.

Sources: [worker.py](../../services/intelligence/src/prepeet_ai/agent/worker.py),
[model.py](../../services/intelligence/src/prepeet_ai/agent/model.py),
[complete.go](../../services/platform/internal/interview/complete.go).

Required fix: make scripted operation explicit for development; distinguish an intentionally absent
controller from a failed read; provide bounded recovery and a visible unavailable/partial state.
Exercise timeout, authentication error, malformed JSON, empty output, STT failure and TTS failure
through the real startup path. Evaluation must not interpret missing audio as weak performance.

**Platform and agent addressed 2026-11-29.** `provider_failure` is a seal origin, announced as
`terminated`, and closes unreached coverage as an interruption
([0082_provider_failure_seal.sql](../../services/platform/platform/database/sql/0082_provider_failure_seal.sql)).
Startup is decided by [startup.py](../../services/intelligence/src/prepeet_ai/agent/startup.py):
missing speech, an unreadable controller, an unreadable brief or a model that cannot be built is a
named failure sealed as `provider_failure`; the script runs only under `PREPEET_INTERVIEWER=scripted`,
which `make dev` sets when no route is named. A failed controller read is retried once and raised;
an empty projection is still a deliberately uncontrolled session. The loop seals as
`provider_failure` when recognition dies, speech fails, or the interviewer is past its failure
allowance, which now raises `InterviewerUnavailableError` instead of answering None. Empty, malformed
and cut-off replies climb the same ladder as exceptions, so the approved second route is tried.
Evidence: [test_agent_startup.py](../../services/intelligence/tests/test_agent_startup.py),
[test_agent_provider_failure.py](../../services/intelligence/tests/test_agent_provider_failure.py),
`TestAProviderFailureIsAnnouncedAsTerminatedRatherThanCompleted` and the `provider_failure` case of
`TestAnUnreachedItemIsClosedWithWhatActuallyEndedTheInterview`. The interview view now carries
`seal.sealed_by`, and the complete screen leads with a cut-short notice and a new-interview link when
it is `provider_failure`; the live screen already moves a candidate there when another party seals.
Not yet done: the failures exercised through a real LiveKit job rather than the startup function.

### P1 — Turn completion controls and speech quality

- Push-to-talk release is posted to the browser timeline, but unlike Done answering it is not
  forwarded to the conversation's live queue. The worker recognizes only the `done_answering`
  message on that channel.
- `flush_after_done_ms` is read into pacing but not used to drain delayed recognition before an
  explicit completion closes the answer. Queue order does not account for STT output still in flight.
- The conversation determines silence from final recognition timing/queue timeouts. Interim speech
  does not refresh its live assembler, so a delayed final can arrive after a premature answer closure.
- `words_of` substitutes zero for missing word times; `segment_from_deepgram` can produce zero-width
  words or no words, which the Go transcript validator rejects. Adapter tests need to cross that
  validator, not merely assert that attributes were copied.

Sources: [LiveScreen.tsx](../../apps/web/src/features/live/LiveScreen.tsx),
[worker.py](../../services/intelligence/src/prepeet_ai/agent/worker.py),
[turns.py](../../services/intelligence/src/prepeet_ai/agent/turns.py),
[providers.py](../../services/intelligence/src/prepeet_ai/agent/providers.py),
[transcript.go](../../services/platform/internal/interview/transcript.go).

Acceptance: long pauses, delayed finals, mid-sentence finalization, zero/missing timing, push-to-talk,
explicit-only mode, disconnect during an answer and barge-in all preserve one complete answer and
its truthful quality metadata.

**Addressed 2026-11-30.** Push-to-talk release now goes onto the room's data channel beside done
answering ([LiveScreen.tsx](../../apps/web/src/features/live/LiveScreen.tsx)), and the worker reads
both through `controller_signal` ([worker.py](../../services/intelligence/src/prepeet_ai/agent/worker.py)).
An explicit ending is held in `Conversation._listen` for `flush_after_done_ms`: a final for speech
that began before the press joins the answer, speech begun after it releases the ending at once,
and leaving inside the window still records it. The server's `speechSignals` holds a browser-recorded
ending the same way until the agent's boundary, the interviewer speaking, or the end of the record,
so a late final no longer splits one answer into two in the projection. Interim and start-of-speech
events reach the loop as `SpeechActivity`, which keeps it listening and moves where the assembler
measures silence from. `segment_from_recognition` replaces `segment_from_deepgram`: missing word
timing stays missing in `words_of` and is estimated between aligned neighbours, the alternative's
span, or the arrival time; zero-width words get one millisecond; a final with no words keeps its
text as estimated words. Estimated words carry `estimated: true` through Go's `TranscriptWord` into
evaluation, and articulation leaves gaps beside them out of its pause counts. The payloads cross the
real validator through `packages/contracts/interaction/recognized-segments.json`. Evidence:
[test_agent_turn_completion.py](../../services/intelligence/tests/test_agent_turn_completion.py),
[test_recognized_segments.py](../../services/intelligence/tests/test_recognized_segments.py),
[transcript_recognized_test.go](../../services/platform/internal/interview/transcript_recognized_test.go),
[speech_signals_test.go](../../services/platform/internal/interview/speech_signals_test.go). Not yet done: these
paths exercised against a live Deepgram stream, and disconnect during an answer and barge-in were not
re-tested beyond the existing suites. One gap found and left: under explicit mode, the interviewer
speaking does not close an answer the server's fold has open when no ending was recorded, because it
folds as silence, which explicit mode ignores.

### P1 — Coverage records opportunity before speech is delivered

`SubmitProposal` records coverage targets as opportunities immediately after accepting the directive.
Acceptance is not proof the candidate heard the question. A TTS failure or interruption can therefore
leave coverage looking more complete than the delivered interview. The disclosure fix addresses the
same distinction for disclosures; coverage needs its own corresponding change. Also, sending coverage
fields now enables the mechanism but is not proof that real model routes choose correct targets.

**Addressed 2026-11-30.** An accepted proposal's offers and follow-ups are now written as `proposed`
coverage facts naming their directive, which the ledger does not count. `ReportSpeech` turns them
into `offered` or `followed_up` when the directive is reported spoken in full, through the ledger and
at most once per directive ([interview_adapter.go](../../services/platform/cmd/api/interview_adapter.go),
`awaitingDelivery` and `deliverCoverage`). An interrupted question leaves its item owed, which is
DEC-29, provisional. A question authorized and never delivered is closed as unreached at the end.
Explorations and declines still land at acceptance, because they read the answer already given.
Evidence: `TestAnAcceptedQuestionIsNotAnOpportunityUntilItIsHeard` and
`TestADeliveryReportedTwiceIsOneOpportunity` in
[proposal_path_integration_test.go](../../services/platform/cmd/api/proposal_path_integration_test.go).
Not yet done: whether real model routes choose correct targets, which this does not touch.

Source: [interview_adapter.go](../../services/platform/cmd/api/interview_adapter.go), functions
`SubmitProposal` and `coverageFacts`.

Acceptance: an authorized-but-never-spoken question earns no opportunity; interrupted questions have
an explicit disposition; addressed dimensions require genuine candidate citations; generic clarification
and waiting do not manufacture competency evidence.

### P2 — Setup and personalization do not yet meet the product contract

The wizard supplies catalogue choices, consent and optional job text, and the live practice projection
can supply candidate facts and job requirements. This is real functionality; the older documentation
claiming neither reaches the interview is stale for practice.

However, composition still principally pins the selected plan and catalogue. It does not consume prior
practice recommendations, and personal requirements are not an end-to-end selectable/pinned/evaluated
feature. The progression ticket explicitly records this missing wiring. Separate pressure/seniority
controls and persona-specific patience/interruption behaviour are not fully represented by what the
wizard's copy promises. Candidate facts are read from the current profile on context refresh rather
than frozen as session grounding, so a profile edit can change a running interview's brief.

Sources: [Wizard.tsx](../../apps/web/src/features/interview/Wizard.tsx),
[composer.py](../../services/intelligence/src/prepeet_ai/composition/composer.py),
[groundingFor](../../services/platform/cmd/api/interview_adapter.go),
[PRG-05 and PRG-06](tickets/13-progression-and-goals.md).

Required delivery: candidate-visible criteria and session selection, immutable grounding/criteria pins,
personal-requirement evaluation and observations, then explainable optional history-driven targeting.
Keep role breadth and privacy isolation; do not turn targeted practice into the entire interview.

**Partly addressed 2026-11-30.** Candidate facts are now pinned in `interview.grounding_pin` the first
time a practice interview reads its grounding, and read from the pin after that, so a profile edit
no longer changes a running interview's brief (`pinnedFacts` in
[interview_adapter.go](../../services/platform/cmd/api/interview_adapter.go); evidence
[grounding_pin_integration_test.go](../../services/platform/cmd/api/grounding_pin_integration_test.go)).
The job description was already frozen in the session config. Since then (2026-11-30 and
2026-12-01), personal requirements are selectable, pinned into the session config with their
criteria, and judged after evaluation by `requirements-judge-1`, with not assessable kept apart from
a low result; see PRG-06 in [13-progression-and-goals.md](tickets/13-progression-and-goals.md).
On 2026-12-01 the history-driven part landed too. Composition already ordered a practice
session's competencies from the candidate's own readings (PRC-06), order only and never membership.
It now honours the personalisation switch, and treats a switch it cannot read as off.
`GET /me/practice/suggestions` serves PRG-05's explained recommendation for the role last practised,
beside suggestions from the candidate's own requirement results. The dashboard shows them under
"Recommended next", always naming the breadth the history did not choose. The goals page holds the
switch and the export. Still not done: a model reading of requirements behind the rule floor, and
the wizard pre-selecting what was suggested.

### P2 — Results exist, but coaching depth and live-failure attribution are limited

Results, transcript/audio evidence, sufficient/insufficient states, a linked redo session, articulation,
goals and progression have implemented paths and automated tests. They should not be described as
entirely missing. Content coaching remains Go's deterministic `coaching-1` function; the Python content
coaching package is a placeholder. A generic supporting span always receives wording about a measured
outcome, and a gap is described as an honest admission, neither of which is justified solely by the
span kind. Model-backed evidence extraction makes those generic assumptions especially weak.

Sources: [coaching.go](../../services/platform/internal/evaluation/coaching.go),
[Python coaching](../../services/intelligence/src/prepeet_ai/coaching/__init__.py),
[redo.go](../../services/platform/internal/interview/redo.go),
[evaluation evidence](../../services/intelligence/src/prepeet_ai/evaluation/evidence.py).

Required delivery: neutral coaching grounded in the actual span and criterion, semantic rewrite support
behind fact-preservation validation, and explicit results framing for incomplete/provider-failed practice.
Retakes must be exercised under the structured controller as one question/answer, including the required
closing disclosure and no remaining full-interview coverage obligations falsely blamed on the candidate.

**Partly addressed 2026-11-30.** `coaching-2` replaces `coaching-1`: each statement names the
competency its span was read against, says "was read as" rather than asserting, and mentions a
figure only when the quote contains one; a supporting span without a figure no longer suppresses the
outcome question ([coaching.go](../../services/platform/internal/evaluation/coaching.go)). The
complete screen already frames a provider-failed practice session as cut short. Not yet done:
semantic rewrite support, and a retake exercised under the structured controller end to end.

On 2026-12-01 the semantic rewrite was built behind the gate. A model arranges each answer from the
candidate's exact words and bracketed questions only, `ValidateCoaching` holds every answer on every
read, and a failing answer keeps coaching-2 (PRC-02, DEC-30). It stays off until a policy routing
coaching is proposed and approved. Proposing one regenerates the evaluation report that every
existing approval quotes, and the harness does not grade rewrites yet, so that is a decision for the
approver rather than a change.

Also on 2026-12-01, a retake was exercised under the structured controller end to end. It runs a
plan derived from its parent's: one question held to its original words, the parent's disclosures,
and no coverage left to close as unreached. Driving it found that every controlled interview the
interviewer finished was sealed without its completion explanation. The agent now gives owed
disclosures before any ordinary ending (PRC-03).

### P2 — Documentation and test claims overstate readiness

The controller architecture says both that implementation is complete and that no deployment enables
it. Published 2.0 plans and local structured-practice configuration contradict the latter. Several
delivery checkboxes describe a library/port as if the consuming product path were complete.

The passing original tests missed ordering across the model/agent/Go boundary. They did not qualify a
real model-generated proposal against the actual controller after real recognition. The browser tests
cover screens, not a full provider-backed interview. A release gate needs one composed, grounded
practice session driven through the actual cross-language protocol and a measured provider route.

**Partly addressed 2026-11-30.** The controller architecture no longer describes itself as a proposal
or the pre-controller loop as what runs; its status names the rollout stage, and its acceptance
criteria say what the ticks rest on ([structured-interview-controller.md](../architecture/structured-interview-controller.md)).
Not yet done: a sweep of every delivery checkbox for library-only claims, and the composed,
provider-backed release gate.

**Sweep done 2026-12-01.** Method: `deadcode` over every command in `services/platform/cmd`, which
reports what no production entry point reaches, and a reference scan of every exported function in
`internal/`, which catches methods `deadcode` keeps alive because their type is used through an
interface. Each unreachable capability was traced to the ticket boxes that cite it and checked for a
caller the tools could miss. Python was checked by hand for the capabilities the tickets attribute to
it. A dead-code tool for Python was not run.

Boxes unticked because the capability exists only as a library:

| Ticket | Boxes | What no product path reaches |
| --- | --- | --- |
| PRG-02 | all three | Readiness is never computed or stored; `/me/progression/readiness` is always empty |
| PRG-03 | streaks | `PracticeCadence`; no cadence is served and the goals screen shows none |
| PRG-06 | metrics, self-report | `Measure`, `Score`, `NewSelfReport`, `RecordSelfReport` |
| TEN-03 | dormant access, completion audit | `AccessReviews` is never constructed |
| TEN-04 | all three | `RubricLibrary` is never constructed; no endpoint |
| TEN-08 | usage unit | credits are applied since DEC-31, except a transport fault ending by grace expiry; quotas are set through `opsctl quota set` since OPS-05 |
| IAM-07 | all three | `Elevate`, `ActiveElevations`, `Authz`; no endpoint or console |

Evidence corrected, boxes standing: ICT-11 (barge-in is decided in the Python worker; the Go
`DecideBargeIn` it cited is an unused second copy) and PRG-03's first and third boxes (goals now
have endpoints and a screen, which its "not wired" paragraph predated).

Two findings beyond documentation:

- **Screening consent is recorded and never enforced.** `MayProceed`, `ValidatePurposes` and
  `ValidateDisclosure` have no caller, campaigns carry no purposes, and every decision is stored as
  not required. A candidate who refuses the interview itself still gets a screening session, and no
  disclosure is checked for the required areas. SCR-02 records it; the fix is TEN-06's purpose and
  disclosure policy, and it has to land before screening runs for an employer.
  *Since enforced (SCR-02, DEC-32): a campaign pins a disclosure that covers every area and marks
  its purposes required or optional, and a start that refuses or leaves unanswered a required
  purpose creates no session. No screen asks the candidate yet.*
- **Billing overcounts.** ADR-0014 says the first sixty seconds and any session we interrupted are
  never billable; no path applies that credit (TEN-08). *Since fixed for both cases the platform
  can see (DEC-31); a transport fault that ends by grace expiry is still billed.*

Unused but not claimed by any ticked box, listed so nobody mistakes them for running behaviour:
controller memory (`BuildMemory`, `FitContext`), the knowledge pack (`KnowledgePack`, `RespondTo`),
route qualification and degradations in Go (`QualifyRoute`, `CheckRevision`; criterion 21 is
already open), interpretation abstention (`Abstain`), job-text emphasis (`Emphasis`), and the
coverage ledger's `Owed` and `NextRequired`.

## Recommended implementation order

1. Ship and verify the runtime corrections in this review together, then qualify the selected model
   route using the real prompt and Go validator. Reproduce the reported clarification conversation.
2. Complete proposal retries, accepted/heard history, restart reconstruction and explicit provider
   failure states. These determine whether the interviewer can reliably listen and respond.
3. Close speech assembly/explicit-control gaps and record coverage only when an opportunity is delivered.
4. Finish pinned personal requirements and prior-practice targeting, then deepen content coaching.
5. Update the criterion matrix from cross-component evidence and conduct real voice/accessibility
   sessions. Passing fake-provider tests alone does not establish interview quality.

## Validation record

The review runs the full Python intelligence tests; Go interview, API, evaluation and progression tests;
database-backed interview/API integration tests; practice-related browser component tests; and Python
and TypeScript type checks. Exact final results are recorded in the accompanying change summary.
No production data was changed, no deployment performed, and no live model/audio-provider quality
claim is made by this report.
