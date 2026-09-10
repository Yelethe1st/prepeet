# Model-backed evaluation: criterion matrix

Verified 2026-09-10 against code, migrations, tests, published artifacts and
configuration. The criteria are
[model-backed-evaluation.md](../architecture/model-backed-evaluation.md)'s own
fifteen acceptance criteria, in document order, with the delivery roadmap's
phases beneath them.

## Four counts, kept apart

The same four the controller matrix uses, for the same reason: collapsing
them is how "implemented" gets reported as "working".

| Count | Meaning | Today |
|---|---|---|
| **Implemented in code** | The behaviour exists, on the path a session takes, and tests exercise it | **9 of 15** |
| **Integrated and reachable** | A production caller or a person can reach it | **9 of 15** |
| **Configured for runtime** | Real configuration would exercise it | **0 of 15** |
| **Demonstrated against a provider** | Observed with a model actually answering | **0 of 15** |

The last two columns have one cause, and it is the same one the controller
matrix reports: no model route is configured, and the artifacts that would
route one are authored but not published. A deployment in that state runs
every stage at its deterministic floor, spends nothing, and is exactly the
product that existed before this work. That is deliberate: the floors are the
fallback, and a deployment with no route is the fallback all the way down.

## Matrix

"Code" means the criterion's requirement is met on the live path. "Reachable"
means a production caller reaches it.

| # | Criterion | Code | Tests | Reachable | Runtime | Demonstrated | Evidence | Blocker and owner |
|---|---|---|---|---|---|---|---|---|
| 1 | A rich rubric expresses criteria, anchors, sufficiency, scope, prohibited inferences and compatibility | yes | yes | yes | no | no | `rubric.go` schema 2.0; `practice-default@2.0.0` authored | publication approval |
| 2 | Job context proposes reviewed requirements and competency mappings without changing policy | **no** | n/a | no | no | no | `requirements-rule-1` is the deterministic floor; no model extractor | Phase 3, unstarted |
| 3 | Tenant administrators draft, validate, preview, approve, publish, inspect and roll back rubrics | **partial** | yes | **no** | no | no | `internal/tenantadmin/rubric.go` has the lifecycle; no HTTP surface, no screen | Phase 1b, TEN-04 |
| 4 | The gateway runs the same stage through OpenAI, Anthropic, Hugging Face and a local server | yes | yes | yes | no | no | `gateway/`; one contract suite over both adapters | route configuration |
| 5 | Stage routing, model, prompt, policy and fallback are pinned and recorded | yes | yes | yes | no | no | policy schema 2.0 routes; `ResponseMeta.route`, `fallback_used`, `attempted_route` | publication approval |
| 6 | Every accepted material claim resolves to exact candidate transcript text | yes | yes | yes | n/a | n/a | `ground()` in Python, `Validate` in Go; one lie refuses the batch | none |
| 7 | The cognitive assessor covers every criterion, recommends an anchored band, explains the gap and states unresolved questions | yes | yes | yes | no | no | `assessment.py`, `assessment.go`, `evaluation.assessments` | route configuration |
| 8 | Deterministic validation rejects fabricated, cross-scope, malformed or prohibited output before storage | yes | yes | yes | n/a | n/a | `ValidateAssessment` refuses eighteen ways; `prohibited-inferences.json` shared | none |
| 9 | Aggregation and publication remain independently verifiable | yes | yes | yes | n/a | n/a | `ValidateAssessedPublication` recomputes from a fresh read | none |
| 10 | Human benchmarks calibrate thresholds and report agreement per boundary | **no** | n/a | no | no | no | `evals/calibration/` holds the plan and the exercise; no ratings | QUA-03, a person's work |
| 11 | Provider fallback equivalence is measured rather than assumed | **no** | n/a | no | no | no | fallback is implemented and labelled; equivalence is unmeasured | one paid run per route |
| 12 | Fairness, assessability, quality, latency and cost monitoring live with escalation and tested rollback | **partial** | yes | partial | no | no | cost and latency per stage; `opsctl coaching feedback`; fairness is DEC-19's opportunity measure | QUA-06 |
| 13 | Local models have recorded weight, runtime, licensing, integrity and capacity controls | **no** | n/a | no | no | no | the adapter runs against a local server; nothing records provenance | Phase 7 |
| 14 | Practice and screening releases are independently approved | **no** | n/a | no | no | no | the rollout stages exist for the controller; evaluation has no equivalent gate | Phases 5 and 6 |
| 15 | Documentation and copy state known limitations and never call a suggestion a prediction | yes | yes | yes | yes | n/a | band source on every result; framing copy server-supplied | none |

## Phases

| Phase | State | What is true |
|---|---|---|
| 0 Close specification gaps | **partial** | Contracts and the failure taxonomy are fixed in code and shared tables. Retention and access for accepted model output are the `evaluation.assessments` row under DEC-15's schedules; provider terms records are DEC-10's open box |
| 1a A rubric an evaluation stage can read | **done, awaiting publication** | Schema 2.0 parses, coheres and is read by both languages; the artifact is authored with its digest pinned |
| 1b Tenant self-service authoring | **not started** | Deliberately: it gates no model work, which is the whole point of the split |
| 2 The model gateway | **done** | Two adapters, one contract, one suite. Routes are configured by name; an unconfigured deployment runs the floors |
| 3 Model-assisted job blueprint | **not started** | Requires the asynchronous extraction path the phase describes |
| 4 Shadow model evidence extraction | **built, never shadowed** | `evidence-model-1` runs behind the same Extractor boundary and falls back to `evidence-1`. Nothing has run it beside the floor for comparison, so there is no benchmark report |
| 5 Limited practice release | **reachable, not enabled** | Configuring a route and publishing the artifacts is all that stands between here and a model-backed practice evaluation. The quality evidence that should precede it does not exist |
| 6 Governed screening pilot | **not started** | Practice success alone does not authorise it, and there is no practice success yet |
| 7 Controlled expansion | **not started** | |

## What this pass built

- **Rubric schema 2.0.** Criteria, anchors per band, per-competency
  sufficiency, scope, prohibited inferences, compatibility. The
  count-threshold fields `aggregate-1` reads are untouched, so the floor
  judges a 2.0 rubric exactly as it judged 1.1 and a 1.x body still parses.
- **Policy schema 2.0.** A route per model-backed stage: a primary the
  deployment configures by name, a fallback that must be the stage's own
  floor, a time, an output bound and a prompt version. A route carrying a key
  or a host refuses at parse.
- **The gateway.** One typed request and response, one closed failure
  taxonomy, two adapters, and a contract suite that runs the same twelve
  behaviours against a fake of each SDK raising the SDK's own exceptions.
- **`evidence-model-1`.** The model proposes observations against the
  rubric's criteria; the grounding gate holds every one to the exact text of
  a real candidate turn, refuses the batch on one lie, and falls back to
  `evidence-1` with the reason recorded. An ungrounded attempt is never sent
  back to be justified.
- **`assessor-model-1` and the law.** The model recommends a band against
  published anchors; Go refuses a judgement outside the rubric or the
  evidence, lowers one that meets the rules but not sufficiency, and never
  raises. Every band carries the source that placed it.
- **The assessment record.** Stored beside the evidence and apart from the
  result, so publication recomputes the whole law from stored inputs and an
  appeal can read what was recommended before the law lowered it.
- **The candidate's half.** The results screen shows what each competency was
  judged on, what the evidence did against each criterion, and the sentence
  that says what the next anchor would have needed.

## What is still required from a person

### Publication approval

Six artifacts wait: five plans, the rich rubric and the routed policy. The
rule is QUA-04's and DEC-21 records the provisional answer for development.
The digests are pinned in `cmd/contentctl/artifacts_test.go` and the
committed evaluation report covers them, so the record an approver writes can
cite bytes the report vouches for.

| Artifact | Version | Digest |
|---|---|---|
| `rubric/practice-default` | 2.0.0 | `sha256:933c41f2e1f0d62ecbd6c8eadacfda53d81a18bad4e9063346500d06eb081a9d` |
| `policy/practice-default` | 2.0.0 | `sha256:de7d502a033d263c9346e45ac36a6f47c375df62087360c2e63f6c68cfc9729b` |
| `catalog` | 1.1.0 | `sha256:782c1225a3b980880351a84d39776e291c29cc62c3e760920dd22b7f044a34bd` |

### Route configuration

DEC-22 chose the development route and DEC-23 fixed how a policy names one.
`PREPEET_LLM_PROVIDER` and `PREPEET_LLM_MODEL` are unset, so every stage runs
its floor. Setting them commits cost and data processing under terms ADR-0019
requires and DEC-10 leaves open.

**No provider call has been made and no cost has been incurred by this work.**
Every test in this pass drives a scripted fake, and the Python suite counts
outbound connections to prove it.

### The quality evidence

Criteria 10 and 11 are a person's work and cannot be produced by writing code:
human ratings against the published anchors, and one measured comparison per
fallback route. Until they exist, a model-backed result is a labelled
recommendation under deterministic law, which is what ADR-0022 says it is, and
not a calibrated judgement.
