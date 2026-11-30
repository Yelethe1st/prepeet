# Interaction policy

How a session is conducted: when an answer is treated as finished, whether the
candidate may cut the interviewer off, and what a model route has to prove
before it conducts one. Resolved by the platform from the plan, the persona and
any accommodation, and applied by the agent.

## Why anything is pinned here

Most policy is decided in one place and enforced there. Barge-in cannot be.
The decision runs once per audio frame while the interviewer is speaking, and a
round trip to Go per frame is not an interruption, it is a delay. So the rules
are resolved in Go, travel to the agent inside the controller's projection, and
are applied in Python.

That means one behaviour with two implementations, and two implementations
drift. The usual answer is a comment asking people to keep them in step, which
holds until the day somebody moves a threshold and a candidate with an
accommodation is interrupted anyway.

`barge-in-decisions.json` is the other answer.

## barge-in-decisions.json

A table of cases: a policy, an observation of the candidate's audio, and the
decision `interview.DecideBargeIn` makes about them.

- **Generated** from the real Go function by
  [`bargein_table_test.go`](../../../services/platform/internal/interview/bargein_table_test.go).
  Regenerate with
  `go test ./internal/interview/ -run BargeInDecisionTable -update`.
- **Asserted** case by case, reasons included, by
  [`test_barge_in.py`](../../../services/intelligence/tests/test_barge_in.py).

A change on either side turns the other red. The reasons are pinned as well as
the outcomes, because the reason is what a reviewer months later reads to find
out what the system thought it heard, and two interviews whose records explain
the same decision differently are two interviews nobody can compare.

The unaccommodated thresholds are not restated in Python. They are read out of
this file, so `interview.DefaultBargeInPolicy` is the only place they exist.

## turn-assembly.json

The same shape for turn assembly: a pacing policy, a sequence of speech
signals, and the candidate turns `interview.AssembleTurns` folds them into.
Assembly has to happen in the agent, because the model is asked what to say
next and asking it per recognized fragment asks it to answer half a sentence;
the server folds the same turns afterwards for the record. Two folds, one
table.

- **Generated** by
  [`turn_table_test.go`](../../../services/platform/internal/interview/turn_table_test.go).
  Regenerate with
  `go test ./internal/interview/ -run TurnAssemblyTable -update-turns`.
- **Asserted**, as a batch fold and as the streaming fold the live loop uses, by
  [`test_turns.py`](../../../services/intelligence/tests/test_turns.py).

The turn mode is in the table too: under an explicit mode silence never closes
an answer, and both languages agree on that by the same file.

## qualification-checks.json and qualification-sample.json

The names of the ten checks a model route must demonstrate before it runs,
and a record from a compliant route.

- The **checks** are generated from `interview.QualificationChecks` by
  [`qualification_table_test.go`](../../../services/platform/internal/interview/qualification_table_test.go)
  (`-update-qualification`), and the Python suite in
  [`qualify.py`](../../../services/intelligence/src/prepeet_ai/evals/qualify.py)
  asserts it runs exactly them. A check the suite does not run is one no route
  ever demonstrates; a check the verifier does not require is one a route may
  fail and still be approved.
- The **sample** is written by the suite's own tests from a scripted compliant
  route, and a Go test verifies it with `interview.VerifyQualification`. A
  shape the two languages disagreed about fails there rather than on the first
  attempt to qualify a real route.

## recognized-segments.json

Recognitions as the provider hands them over, and the
`transcript.segment.final` payloads the agent posts for them. The direction is
the reverse of the tables above: Python writes the file and Go judges it.

- **Generated** from `segment_from_recognition` by
  [`test_recognized_segments.py`](../../../services/intelligence/tests/test_recognized_segments.py).
  Regenerate with
  `PREPEET_UPDATE_CONTRACTS=1 uv run pytest tests/test_recognized_segments.py`.
- **Validated**, every payload, by `validateTranscriptPayload` in
  [`transcript_recognized_test.go`](../../../services/platform/internal/interview/transcript_recognized_test.go).

The platform refuses a final unless every word sits inside it with a span of
its own, and a recogniser can return a word with no alignment, with no width,
or a final with no words at all. The cases are those shapes. A mapping change
that produces something the platform refuses is a red Go test rather than a
sentence missing from somebody's interview. Words whose timing the agent had to
estimate carry `"estimated": true`, and delivery leaves the gaps beside them
out of its pause counts.

## What is not here

The observation itself. Whether a given second of audio counts as the candidate
speaking is measured in the agent, from sample amplitudes, and only the decision
it produced is worth keeping. The measurement is provider-independent by
construction so that changing recogniser cannot quietly change when candidates
are allowed to interrupt.

Background: [structured-interview-controller.md](../../../docs/architecture/structured-interview-controller.md),
under "Barge-in and interviewer speech".
