# Proposed artifacts, awaiting a publication decision

Nothing publishes from this directory. `contentctl` reads
[`../artifacts`](../artifacts), and QUA-04's publication gate walks that tree
and only that tree.

## Why it exists

A material artifact is authored, validated and tested here, and lands in
`../artifacts` when a named person who is not its author has approved it
against an evaluation report covering exactly its bytes. Writing the file
produces none of that, and manufacturing the record would name an approver for
an approval that never happened, which is the thing the policy's pre-gate list
exists to refuse.

## What is waiting now

`catalogue/catalog@1.1.0.json`, the catalogue gaining the eight practice drills
(PRC-04). The list used to be a constant inside the web application, which made
adding a drill a deployment and made the coaching's drill keys unverifiable
against anything anybody had written down.

It waits for a different reason from everything that has already landed, and
the reason is not a missing signature. The evaluation harness records the
rubric, the policy and every plan by digest, and records no catalogue at all,
so `report_covers` answers false for one. The gate is refusing honestly rather
than obstructing: nothing here is evidence about what a catalogue change does
to a candidate's results. Closing it means teaching the harness to measure
that, and until then a drill list published on an approval nobody could support
would be the gate working exactly as badly as no gate.

`role_standard/*@1.0.0.json`, one role standard per catalogue role (PRG-02,
DEC-39). They are what readiness is measured against, and until one publishes
the worker computes no readiness at all. Every competency targets `solid`, a
provisional choice made to unblock the wiring, not a judgement about any role.

They wait on two things. A person who is not their author has to approve them,
or replace their targets. And the policy has to say what a role standard needs:
`role_standard` is neither a material type nor report-exempt, so the gate asks
for an evaluation report that cannot cover one. A standard reads the
observations evaluation already produced and changes no result, which is why
DEC-39 recommends listing it as report-exempt beside `consent`. That is the
policy owner's decision, not a file edit.

## What has landed

Plan schema 2.0 for all five shapes, the rich rubric at 2.0.0 and the routed
model policy at 2.0.0, approved on 2026-09-11. Their records are in
[`../evals/publications`](../evals/publications), each naming the report it was
approved against and the version it rolls back to.

The predecessors stay in `../artifacts`. Two reasons, and both matter. The
publication gate resolves a rollback plan against that tree and refuses a plan
naming a version it cannot find. And the registry keeps every published
version, so a session composed before the migration still resolves the plan it
pinned by digest; the files are the authoring path, never the registry.

A superseded file the current validator refuses is therefore normal, and the
loader treats an already-published version as unchanged rather than
re-validating it under rules written after it.
