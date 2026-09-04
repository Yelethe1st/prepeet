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

## What lands when it lands

Moving these five files into `../artifacts/plan/` and deleting the `@1.0.0`
files beside them. The old versions stay published in the registry, which is
how a session composed before the migration still resolves its pinned plan by
digest: the registry keeps every published version and the files are only the
authoring path.
