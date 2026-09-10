# Epic EVL — Evaluation and evidence

**Phase 3** · **Workstream** Python, Go, AI/data quality

Every material conclusion cites evidence. Unknown, insufficient and unassessable are distinct from low
performance, and validation happens in Go before anything is published — a model cannot talk its way
past the schema.

---

### EVL-01 · Build the evidence extraction pipeline

**Depends on** SES-04, RTC-04, CTR-02 · **Blocks** EVL-02

Turn a sealed transcript into evidence spans linked to competencies, with timestamps that resolve back
to the audio.

**Done when**
- [x] Every evidence span carries its source segment, timing and extraction version.
- [x] A span always resolves to real transcript text; fabricated spans fail validation.
- [x] The stage is independently retryable without duplicating evidence.

**Done, at the honest floor, with the honesty gate independent of the extractor.** Completion
now writes the sealed evaluation-input document (turns plus the role's competencies, resolved
through the catalogue in cmd) to the object store under one shared key derivation, and records
its digest on the seal. The worker turns session_completed into the evidence workflow
exactly-once; its adapter presigns the sealed input's own key, Python fetches through the grant
and verifies the digest before reading (the same fetch_verified every capability shares), and
evidence-1 extracts deterministically: competency-token matching, measured outcomes as
supporting - including the adjacent-outcome pattern where the act and the number are neighbouring
sentences - admitted uncertainty as a gap, unlinked mentions as claim_unverified, and silence as
nothing, never a low-value span. Spans carry the exact quote, its character range, and a clock
range tightened to the quoted words.

The second box is the part built to outlive evidence-1: Go's Validate holds every span to the
sealed document itself - quote must be the exact slice at its own range, segment must exist,
competency must have been asked about, timing must sit inside the turn - and one fabrication
refuses the whole batch as SCHEMA_VALIDATION_FAILED, published as evaluation.failed.v1, which
cmd routes into the session's evaluation_failed state. When a model replaces the rule set behind
the same contract, this gate is what still stands. The third box is wholesale replacement per
(session, extraction version) inside one transaction: the retried stage is proven to converge on
identical rows, and the spans table refuses UPDATEs so regeneration can never be an edit.
Aggregation into competency results is EVL-02's, reading these rows.

**Since then, `evidence-model-1`.** The same Extractor boundary, chosen by the
session's pinned policy: where a route is named, the model reads the turns
against the rubric's criteria and proposes observations, and where none is,
`evidence-1` runs exactly as before at no cost. The honesty gate this ticket
built is what decides either way, and it now runs on both sides of the wire:
Python locates every quote in its named turn and derives the offsets rather
than trusting them, refuses an explanation that states a number no cited quote
does or a word from the prohibited-inference vocabulary, and refuses the whole
batch on one proposal that does not resolve. A refused batch falls back to the
floor with the failure class recorded; an ungrounded attempt is never handed
back to the model to justify, because that is asking it to invent a
justification.

**Spec** [evaluation-system.md](../../architecture/evaluation-system.md)

---

### EVL-02 · Implement rubric-based competency evaluation as a durable workflow

**Depends on** EVL-01, CAT-01, PLT-06 · **Blocks** EVL-03

Evaluate against the rubric and calibration pinned in the session bundle, never against whatever is
currently published.

**Done when**
- [x] Evaluation uses only the pinned artifact versions, proven by reconstructing an old session.
- [x] Retry produces one result, one usage record and one notification.
- [x] Model, prompt and policy versions are recorded on the result.

**Done, at the aggregate-1 floor.** Composition now pins the rubric alongside the plan
(rubric/practice-default through the registry's own lifecycle, validated by contentctl with
evaluation.ParseRubric), so the bundle carries the rubric's reference, version and digest from
the moment the session is made. At evaluation time the workflow's rubric source reads the pin
from the session's own bundle and fetches the body from the registry BY DIGEST - the currently
published version is never consulted, and the integration suite proves the stored result carries
the pin's coordinates, not the registry's head.

Aggregation is a pure Go function (aggregate-1): sufficiency before scoring, unassessed as its
own outcome rather than a low band, bands data-driven from the rubric's ascending floors, an
incoherent rubric refused at parse. The workflow chains extraction into aggregation; the result
row is immutable (proven by attacking the trigger from inside the owner's scope - an unscoped
attack matches zero rows and proves nothing), one per session by unique constraint, with
evaluation.completed.v1 published in the same transaction and routed in cmd to review_ready.
The retry proof stores twice and finds one row and exactly one event; "one usage record" is that
single result row - aggregate-1 consumes no metered provider, so there is no provider usage to
record. Model and policy versions were recorded as the honest literal none until a model stood
behind the same contract; they now carry the model that judged the session and the policy version
that governed what it could spend, and stay the literal none for a deployment with no route.

**Spec** [evaluation-system.md](../../architecture/evaluation-system.md)

---

### EVL-03 · Implement sufficiency, coverage and the insufficient-evidence outcome

**Depends on** EVL-02 · **Blocks** EVL-05, REV-02

Decide, per competency, whether there is enough evidence to say anything at all — and represent "not
enough" as its own outcome rather than as a low score.

**Done when**
- [x] Insufficient evidence is a distinct state everywhere it appears: API, storage, and every surface.
- [x] Coverage reports what the conversation reached and what it did not.
- [x] No aggregate score is computed in a way that treats unassessed as zero.

**Done.** Unassessed is now two distinct facts, because they call for different remedies:
NOT_DISCUSSED when the conversation never reached the competency (the plan's problem) and
INSUFFICIENT_EVIDENCE when it did but too thinly (the answer's). Storage carries the status and
reason codes in the result's competency rows; the new GET /interviews/{id}/results endpoint types
status as an enum (assessed, unassessed) with band present only when assessed, and answers
RESULT_NOT_READY as its own 409 - never a 404 - after ownership is confirmed first, so "not
yours" and "not ready" share no answer. The surfaces that exist today are storage and the API;
PRC-01 (the results screen) and the recruiter views inherit the typed state from this contract.

Coverage names both sets - reached and not_reached by competency id - derived as a pure function
of the competency results so a stored result reconstructs the same coverage it was computed with,
with nothing extra to persist or drift. The third box is held two ways: a property test proves
the same evidence earns the same band whether or not other competencies went unassessed, and the
aggregation deliberately has no overall number at all - any average would need a rule for
unassessed, and every candidate rule (zero, exclusion, imputation) misrepresents silence. The
wire test enforces the absence.

**Since then, ADR-0022's law.** Aggregation became finalisation: the floor's
counts, coverage and confidence stand, and where a session's policy routes an
assessor the band is that assessor's recommendation against the rubric's
published anchors. Deterministic code refuses a judgement outside the rubric
or the evidence, lowers one that meets the rules but not sufficiency, and
never raises. Every band records the source that placed it, so `aggregate-1`'s
arithmetic is never presented as equivalent to an assessed result. The
recommendation is stored in its own table apart from both the evidence and the
result, so publication recomputes the whole law from stored inputs rather than
comparing a number with itself, and an appeal can read what was recommended
before the law lowered it.

**Spec** [evaluation-system.md](../../architecture/evaluation-system.md) · [responsible-hiring.md](../../security/responsible-hiring.md)

---

### EVL-04 · Detect unverified claims and contradictions neutrally

**Depends on** EVL-01 · **Blocks** PRO-05, REV-02

Surface claims that could not be verified and statements that conflict — framed as things to ask about,
never as accusations of dishonesty.

**Done when**
- [x] Both sides of a contradiction are quoted with timestamps.
- [x] Copy states that unverified does not mean untrue, everywhere the concept appears.
- [x] No honesty, integrity or credibility inference is produced anywhere in the pipeline.

**Done, at the evidence-1 floor.** The detector is deterministic and deliberately narrow: two
candidate sentences sharing at least two subject tokens, each stating a number, with nothing in
common between their numbers - a restated figure is consistency, unrelated measurements never
pair, and the interviewer's words can never form a side. Each pair carries both exact quotes
with character ranges and room-clock timestamps plus the shared topic tokens that made it, rides
the observation stream as its own kind (no contract change - the observation schema was built to
evolve), passes the same Go honesty gate as spans (each side must slice a real candidate turn
exactly or the whole batch refuses), and is stored one row per pair in evaluation.contradictions
with both sides intact, replaced wholesale on retry, never edited (trigger attacked from inside
the owner scope).

The results endpoint serves the pairs with both sides and server-supplied framing copy -
"unverified does not mean the claim is untrue", "something to ask about, not a conclusion about
the person" - so no consumer can drop or reword it; the copy lives beside the unverified count
because that is where the concept appears today, and PRC/REV screens inherit it from the same
field. The third box is held by test in three places: the Python detector's serialized output,
the Go pipeline's closed vocabulary (kinds, reason codes, statuses), and the whole wire response,
each asserted to contain no honesty, integrity or credibility language. Detection quality beyond
numeric conflicts is a model's job later, behind the same validation gate.

**Spec** [responsible-hiring.md](../../security/responsible-hiring.md)

---

### EVL-05 · Implement confidence semantics and publication validation

**Depends on** EVL-03, DEC-12, QUA-03 · **Blocks** PRC-01, REV-02

Go validates every evaluation before publication: schema, evidence references, sufficiency consistency,
prohibited inference, and mode visibility.

**Done when**
- [x] An evaluation with a dangling evidence reference cannot be published.
- [x] Confidence is computed from a defined, documented basis rather than asserted by a model.
- [x] A validation failure produces a visible, retryable state rather than a published bad result.

**Done, per ADR-0015.** The QUA-03 dependency is resolved by that ADR's explicit deferral:
confidence ships qualitative-only (high, medium, low, not_assessable), derived mechanically from
stored evidence counts by rules that travel INSIDE the versioned rubric
(rubric/practice-default is now 1.1.0), so the label is reconstructable from the pin forever and
QUA-03's calibrated thresholds arrive later as a rubric version bump. An incoherent confidence
block (high demanding less than medium, medium below sufficiency) refuses at parse, so it can
never publish. Unassessed is always not_assessable, never low.

Every competency result now names the stored evidence spans it aggregated, and publication runs
ValidatePublication: an independent gate that re-reads the store FRESH and recomputes the whole
aggregation from the pinned rubric, refusing on any difference - a dangling evidence reference,
an inflated count, a band the ratio did not earn, a confidence the rules did not produce, a
competency nobody asked about - each proven by tampering. The gate recomputes rather than
trusts, which is what keeps it meaningful when a model replaces aggregate-1 behind the same
contract. A refusal becomes evaluation.failed.v1 with SCHEMA_VALIDATION_FAILED and the session
lands in evaluation_failed - visible, retryable, and no result row exists. The results API
serves confidence and evidence_ids per competency with server-supplied framing copy (not a
probability, never a ranking), the same pattern as EVL-04. Mode-visibility checks beyond
practice's owner scope are REV/SCR surface work behind DEC-11.

**Since then, the assessment stage's budget.** A model policy that names the
stage budgets it, and a stage out of budget is omitted and recorded rather
than run. Everything that can go wrong with the assessor leaves the same thing
behind: a published result with the floor's band, labelled as the floor's. No
assessor configured, no route in the policy, an exhausted budget, a route that
timed out and a judgement the law refused each record their own stage outcome,
and none of them fails the workflow. Refusing the whole evaluation over a bad
recommendation would let a model cost a candidate the result their interview
already produced.

**Spec** [evaluation-system.md](../../architecture/evaluation-system.md)

---

### EVL-06 · Map job requirements to evidence without a match percentage

**Depends on** EVL-01, SCR-03 · **Blocks** REV-02

Each job requirement is reported as evidenced, partial, not discussed, or not assessable — with the
evidence attached and no headline compatibility number anywhere.

**Done when**
- [x] Requirements are reported per requirement, with evidence, never as a single percentage.
- [x] "Not discussed" and "not assessable" are distinguishable from "not evidenced".
- [x] Missing evidence produces suggested human follow-up questions.

**Done as the mapping engine; REV-02 is the wire and the screen.** MapRequirements
(evaluation/requirements.go, requirement-map-1) reports each frozen requirement against the
aggregation and the stored spans: evidenced only when every linked competency is assessed
with nothing contradicting it, partial when something was heard but not that, not_discussed
when the linked competencies were never reached (the plan's gap), and not_assessable when
nothing the interview measured maps to the requirement at all (the interview's gap) - both
of which are about the process, never about the candidate. The linking is deliberately
conservative: a competency links only when its whole name appears in the requirement's text
on word boundaries, because a fragment match invents a connection nobody stated and an
invented link becomes invented evidence; the finding names its links so a reviewer can see
why it says what it says. Every status short of evidenced hands the reviewer a suggested
human follow-up naming the requirement itself, and the report type has no aggregate field
at all - a test marshals the whole document and refuses percent, match, score, ratio and
compatibility by name, because a headline number is the decision the platform must not
make. cmd hands recruiting's frozen requirements to this vocabulary when REV-02 composes
the review screen.

**Spec** [screen-mode.md](../../product/screen-mode.md)

---

### EVL-07 · Handle evaluation failure, partial results and budget exhaustion

**Depends on** EVL-02, DEC-10 · **Blocks** REL-02

An optional coaching stage failing must not erase a valid evaluation, and budget exhaustion must not
quietly produce a worse result for the candidate.

**Done when**
- [x] A failed optional stage leaves the core evaluation intact and published.
- [x] Budget exhaustion omits optional narrative but retains the deterministic result and its status.
- [x] Terminal and retryable failures are distinguishable to both the operator and the candidate.

**Done, building what ADR-0019 fixed.** A model policy artifact (policy/practice-default) names
every stage, says which the result cannot do without, and budgets each in the cost units the RPC
contract already reports; it is pinned at composition beside the plan and the rubric, so what a
session was allowed to spend is answerable from the session itself and not from whatever is
configured today. An incoherent policy refuses at parse - no stages, a nameless stage, a
negative budget, the same stage twice, and in particular a required stage budgeted nothing,
which could never run.

evaluation.stage_outcomes records every stage attempt append-only: status, reason, retryable,
required and cost. A retried stage keeps both rows, because "failed once then worked" and
"worked" are different facts an operator needs to tell apart; the latest row is the standing and
the sum is the spend. Delivery consults its budget before running: priced out, it records an
omission and returns, never a failure, and the integration proof reads the core result back
DeepEqual-identical with no analysis stored. A failed optional stage does the same, proven for
both a terminal and a retryable failure, with the record keeping both attempts.

The candidate side is the results API's omissions[]: what is missing, why, whether it is
retryable, and server-supplied words that differ by cause, because a retryable failure is worth
waiting for and an exhausted budget never will be - telling someone to wait for something that
is not coming is worse than telling them it is not coming. Both notes end by saying the results
above are complete and unaffected, asserted by test, and the results screen renders them. A
required stage is never an omission: a result without one does not exist.

**Spec** [evaluation-system.md](../../architecture/evaluation-system.md)
