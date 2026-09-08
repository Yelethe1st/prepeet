# Proposed artifacts, awaiting a publication decision

Nothing publishes from this directory. `contentctl` reads
[`../artifacts`](../artifacts), and QUA-04's publication gate walks that tree
and only that tree.

## Why it exists

The plans here are ICT-05's migration of the five shipped plans to plan schema
2.0: the same shapes, carrying the stage kinds, question limits, follow-up
limits, coverage obligations, closing reserve and fallback templates the
controller enforces, in place of the list of stage names they carry today.

A plan is a material change type under
[`../evals/publication-policy.json`](../evals/publication-policy.json), because
it decides what a candidate is asked. Publishing one requires an evaluation
report covering exactly its bytes, no more than thirty days old, and a named
person as approver who is not the author. None of that can be produced by
writing the file, and manufacturing a record would name an approver for an
approval that never happened, which is the thing the policy's pre-gate list
exists to refuse.

So the migration is authored, validated and tested here, and lands in
`../artifacts` when a person has approved it. `interview.ParsePlan` accepts
every file in this directory today, which the Go suite asserts, so what waits
is the approval and not the work.

## The rubric and the policy

`rubric/practice-default@2.0.0.json` is the rich rubric an evaluation stage can
read an anchor from (model-backed-evaluation.md, Phase 1a): five generic
criteria with an anchor per band, applied to any competency the catalogue
names, plus scope, prohibited inferences and what it supersedes. The floor
reads the same sufficiency and band thresholds out of it as out of 1.1.0, so
publishing it changes nothing until a route is configured.

`policy/practice-default@2.0.0.json` routes the evidence and assessment stages
to the `deployment-default` route, which reads the interviewer's own
`PREPEET_LLM_*` variables (DEC-23), and falls back to `evidence-1` and
`aggregate-1`. A deployment with no route configured evaluates exactly as it
does under 1.0.0 and spends nothing.

Both are material change types and wait on the same approval as the plans.
Their digests are pinned in `cmd/contentctl/artifacts_test.go` and the
committed evaluation report covers them under `governed_inputs.proposed`, so
the record an approver writes can cite bytes the report vouches for.

## What lands when it lands

Moving these five files into `../artifacts/plan/` and deleting the `@1.0.0`
files beside them, and moving the rubric and the policy into
`../artifacts/rubric/` and `../artifacts/policy/` beside their predecessors
(the 1.x files stay: the floor still reads them and a session may still pin
them). The old versions stay published in the registry, which is
how a session composed before the migration still resolves its pinned plan by
digest: the registry keeps every published version and the files are only the
authoring path.
