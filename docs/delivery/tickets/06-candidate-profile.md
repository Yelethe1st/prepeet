# Epic PRO — Candidate profile and documents

**Phase 3** · **Workstream** Go, Python, Web

The candidate's own record: profile, CV, job context, goals, preferences, accommodations and consent.
Extraction is assistive, never authoritative — every extracted fact keeps its provenance and the
candidate can correct it.

---

### PRO-01 · Implement candidate profile, career context and preferences

**Depends on** IAM-01, CTR-01 · **Blocks** CAT-03

Disciplines, target roles, seniority, career context, interview defaults, accessibility preferences and
notification settings.

**Done when**
- [x] Profile reads and writes are scoped to the owning candidate and nobody else.
- [x] Accessibility preferences set here are honoured by the prepare and live screens by default.
- [x] Partial profiles are usable; nothing is blocked behind a completeness score.

**Backend and contract complete.** The profile lives in the candidate schema, where IAM-06's
structural guards apply by existing, and the leak hunt for this table found a real gap in the
schema's own discipline: the owner policies lacked the tenant-absence clause, so the owner's
rows were readable through a code path that also set tenant context. Both candidate tables now
carry the clause, the structural guard demands it of every future one, and the adversarial matrix
pins the exact shape that leaked. Owner scoping at the HTTP surface is the absence of a
parameter: /me/profile has no way to name anybody else. The empty profile is the valid zero
value, first reads return it rather than an error, and every bound refuses with a field-level
code. The middle box is kept end to end. The prepare screen arrives with captions and extended thinking
time pre-set from these columns, and pressing start now sends the switches as they stand. The
session records them while it is still ready (migration 0091) and they are fixed by trigger once
it leaves ready. The live screen opens with captions and push-to-talk as chosen, including after a
refresh, because it reads them from the session. The interviewer's pacing reads them too, through
the same mapping a granted screening accommodation takes: extra time doubles the silence
tolerance, push-to-talk switches automatic interruption off, and captions slow the voice. Before
this, "Extra thinking time" on a practice session was a switch that changed nothing the
interviewer did. Screening sessions carry no practice choices, by CHECK, because their
adjustments are recruiter-decided accommodations with their own record. One limit is deliberate:
the candidate can still flip captions or push-to-talk mid-interview, but the server's pacing stays
as it was fixed at start, because a clock that moved under an answer would measure it twice.
The choices are in the data export with the session they belong to.

**Spec** [product-requirements.md](../../product/product-requirements.md)

---

### PRO-02 · Implement CV upload, versioning, replacement and deletion

**Depends on** PLT-05, PRO-01 · **Blocks** PRO-03

Upload with size and type bounds, content digest, version history, and deletion that does not silently
rewrite a session already composed from an earlier version.

**Done when**
- [x] Upload, replace and delete all work, with the digest and version recorded per document.
- [x] Deleting or replacing a CV leaves an already-composed session bundle untouched.
- [x] Failed and partial uploads have their own recoverable states.

**Done.** Browser-direct upload against presigned URLs - the integration suite PUTs real bytes at
LocalStack exactly as a browser would - with every upload a new version and the row as the
authoritative record per data-architecture.md. Rows outlive their objects: after replace and
delete, the old version's record and digest still answer, which is how a bundle that pinned it
stays reconstructable, and bundles themselves are written only by the ready transition and frozen
by trigger, so nothing here can touch one. The states are real: uploading, stored, failed - abort
gives a stalled upload its visible ending, completing a corpse is refused, and recovery is simply
the next version. Bounds refuse by name: three media types, 10 MiB, four parts. Another person's
documents do not exist even by id.

**Spec** [data-architecture.md](../../architecture/data-architecture.md)

---

### PRO-03 · Extract structured facts from CV and job description with provenance

**Depends on** PRO-02, CTR-02 · **Blocks** PRO-04

Python extracts roles, dates, skills and achievements. Every fact records the source span it came from,
a confidence, the extraction version, and its processing status.

**Done when**
- [x] Each fact links to the exact source span that produced it.
- [x] Text the extractor could not parse is surfaced honestly rather than dropped.
- [x] Extraction failure degrades to a manually completed profile rather than blocking the journey.

**Done, at the honest floor.** The pipeline is complete end to end: completing an upload publishes
candidate.document_uploaded.v1 in the same transaction that marks the document stored, the outbox
routes it into an ExtractionWorkflow keyed by document id, and Go's adapter presigns a short-lived
fetch URL that Python reads the document through - verifying the recorded digest itself before
extracting, so a fact can never claim provenance in bytes nobody checked. Facts land in
candidate.extracted_facts with NOT NULL half-open spans (a fact that cannot say where it came from
is not stored), confidence, extractor version and a proposed status for PRO-04; storage is
idempotent by wholesale replacement of proposals, sparing rows the candidate has acted on. Text no
rule matched is stored as kind unparsed rather than dropped. The extractor itself is the floor:
extract-1, deterministic rules over text/plain only - roles, date ranges, skills, achievements.
PDF and DOCX refuse with UNASSESSABLE_INPUT, which the workflow records as extraction_state
unsupported and completes cleanly: the profile continues manually, exactly the degradation the
third criterion asks for. A model-backed extractor is a later ticket's swap behind the same port
and taxonomy. The cross-language test uploads a real text CV to a real bucket and asserts the
spans index back into the uploaded bytes.

**Spec** [evaluation-system.md](../../architecture/evaluation-system.md)

---

### PRO-04 · Let candidates inspect and correct extracted facts

**Depends on** PRO-03, WEB-04 · **Blocks** nothing

*Gap found against the prototype: the profile shows source tags but no per-fact confidence, source span
or correction state.*

**Done when**
- [x] Every extracted fact shows its source span, its confidence and whether it has been corrected.
- [x] Correcting a fact records the correction without destroying the original extraction.
- [x] A corrected fact is the one used in composition from that point forward.

**Done.** The review lifecycle is one guarded move per fact: confirm, correct or reject, each a
status change that never touches the extracted value. A correction lives in its own column beside
the original - a CHECK holds that corrected status and corrected value exist exactly together -
and un-correcting brings the extraction back because it never went anywhere. The wire carries it
all: GET facts answers span, confidence, extractor version, status and both values; POST review
refuses by name what it cannot honestly do. The third box is held by the effective read,
ListEffectiveFacts: corrections win, rejected facts are absent, and it is the one read path a
facts consumer gets - composition does not pin profile facts into bundles yet, so when that
ticket lands it inherits the rule rather than choosing it.

The screen is /candidate/profile, built on WEB-04's states: every fact row shows the reading, its
confidence, the character span it came from and the candidate's act on it; an edit keeps "Parsed
as ..." visible under the correction; rejecting dims and offers restore, because it is a status
and not a deletion. The degradation states are PRO-03's, shown: pending says the reading is still
running and nothing blocks, unsupported offers a different file without an error in sight, failed
leaves the profile fully usable. The section includes the minimal browser-direct uploader - start,
PUT at the presigned URL, complete with the real SHA-256, abort on failure - which was PRO-02's
remaining interface half and is what makes the empty state's "upload your CV" a real action
rather than a promise. The per-fact confidence, span and correction state the prototype lacked
are exactly the gap this ticket named.

**Spec** [product-requirements.md](../../product/product-requirements.md)

---

### PRO-05 · Build the private practice evidence bank

**Depends on** PRO-01, EVL-04 · **Blocks** PRG-01

The candidate's accumulated examples and evidence across sessions, owned by them, excluded from employer
access by construction rather than by filtering.

**Done when**
- [x] The evidence bank is readable only by the owning candidate.
- [x] It is stored in a projection that tenant authority cannot reach, verified by IAM-06 tests.
- [x] The candidate can delete individual items and understand the consequence for progression.

**Done, 2026-12-03.** The evidence bank is what the profile prototype calls it: the candidate's own
written-up examples in Situation, Task, Action, Result form, with a short title and an optional
competency label, kept so they can rehearse a specific example instead of improvising one. Notes
they wrote, not scores the product gave them. Nothing that evaluates, scores readiness or tracks
progression reads an example, so the screen can say so and mean it.

`candidate.evidence_examples` is migration 0090. It has no tenant column and one policy, which admits
only the owner and only with no tenant context set; the same tripwire the profile carries refuses a
write made under a tenant context even by the owner. Proven below the store as the profile is:
another candidate, a tenant context, a tenant context carrying the owner's own id, and no context
all read nothing while naming the row, paired with the owner's own read so the zeros are the policy.
IAM-06's catalogue-driven test, `TestEveryCandidateTableIsOwnerScopedAndTenantFree`, holds every
table in the schema to the same rules and covers this one without being told about it. Through the
API, somebody else's example is not found rather than forbidden.

The privacy workflow learned about the table in the same change. A deletion freeze refuses new
examples, the erasure plan counts "evidence bank examples", and the erasure removes them; both
functions are replaced whole with one area added, because each lists its tables explicitly. The data
export carries every example.

Deleting an example says what it changes, which is PRO-05's third box: "Deleting removes this
example and nothing else. Your results, readiness, goals and progress stay exactly as they are,
because none of them reads your evidence bank." A half-written example is kept as a draft and
offered for finishing rather than refused. The competency is stored as the catalogue's name rather
than an identifier, because it is a label the candidate files by and nothing joins on it.
`/me/evidence-bank` serves it (GET, POST, and PUT and DELETE by example). Evidence:
`examples_test.go`, `examples_integration_test.go`, `evidence_bank_test.go`,
`evidence_bank_integration_test.go`, the evidence bank cases in
`practice_person_erasure_integration_test.go`, `EvidenceBankSection.test.tsx` and `evidence.test.ts`.
The prototype deviations are recorded under WEB-06.

**Spec** [practice-mode.md](../../product/practice-mode.md)
