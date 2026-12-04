# Epic SEC — Security, privacy and data rights

**Phase 0–5, continuous** · **Workstream** Security/privacy

Threat modelling starts in Phase 0 and never finishes. Candidate data rights are product features with
owners and SLAs, not a mailbox somebody checks.

---

### SEC-01 · Produce and maintain the threat model

**Depends on** DEC-01, DEC-02 · **Blocks** nothing, informs everything

Trust boundaries, threats, abuse cases and controls, reviewed on a defined cadence rather than once at
the start.

**Done when**
- [x] Every trust boundary in the architecture has an owner and a control set.
- [x] Abuse cases include candidate-directed harms, not only platform-directed ones.
- [ ] The review cadence is scheduled and the first review has happened. The first review has happened
  and the cadence is defined; nothing schedules it, which is the document's own R10.

**Two of three, and the third is the one the ticket's word "maintain" was actually asking about.**

The previous model listed fourteen threats against generic controls: "Go resource policy, repository
tenant predicates, RLS, adversarial list/batch tests" for cross-tenant leakage, and so on for the rest.
Every line of it was defensible and none of it was checkable, because nothing in it named a file, and a
control nobody can locate is indistinguishable from one nobody wrote. The rewrite traces each threat to
the code, migration or trigger that mitigates it, or says plainly that nothing does.

Each entry now carries two states rather than one, because conflating them is how these documents
overstate themselves. A control state, what the code refuses. An assurance state, what has tried to
break it. Nothing anywhere reads "attacked" by an independent party, and the section that says what has
actually been attacked leads with SEC-02's own limits rather than its coverage: three layers, two
request paths, and no objects, workflows, caches, analytics or telemetry.

**Reading the code rather than the architecture found five places the documents were ahead of it**, and
they are recorded as open risks rather than fixed, because an undiscussed security change buried in a
documentation ticket is worse than the gap.

`recruiting.campaign` carries a tenant policy only. Migration 0043 says per-campaign scope is "the
database's rather than a handler's", and for `campaign_recruiter` that is true, but a query reading
`recruiting.campaign` under tenant scope without the join sees every campaign in the tenant, and
`authz.ScopeCampaign` is consulted by no production code at all. `evaluation.evidence_spans` and
`evaluation.contradictions` grant `DELETE` with `UPDATE`-only triggers, deliberately, so a retried
extraction converges, but `evaluation.results` holds no digest over the spans it cites and nothing
checks whether a result exists before evidence is replaced. Three of ADR-0019's four provider terms are
unenforceable from code, which that ADR already says. No read of a transcript, audio file or evaluation
writes an audit row, which `authorization-model.md` and `data-classification.md` both require.
`SameSite=Lax` is the entire CSRF defence: there is no token, no `Origin` check and no `Sec-Fetch-Site`
check anywhere, which `grep` confirms rather than infers.

**The third box is open on purpose.** The cadence is defined and event-driven, which is right, since a
calendar review of an unchanged system is theatre. But there is no CODEOWNERS file, no scheduled
review, and no CI gate that fails when a migration adds a table or an ADR moves a boundary without this
document moving. The one thing that does hold is indirect: `internal/isolation/registry_test.go` caps
its declaration lists, so widening what the database does not defend is a deliberate edit with a reason
in a commit message, and that edit is the signal a review is due. Until R10 closes, this is maintained
by whoever remembers, and ticking a box that says "scheduled" would be the first untrue line in a
document whose value is that it has none.

**Spec** [threat-model.md](../../security/threat-model.md)

---

### SEC-02 · Prove tenant isolation adversarially

**Depends on** PLT-03, IAM-06 · **Blocks** REL-03

Not a unit test that passes — a deliberate attempt to cross a tenant boundary through every layer:
API, SQL, objects, workflows, caches, analytics and telemetry.

**Done when**
- [ ] Each layer has an explicit cross-tenant attempt that fails. The HTTP handler, the bounded
  context and the database are attacked. Objects, workflows, caches, analytics and telemetry are not.
- [x] The suite runs in CI and a new table without RLS breaks the build.
- [ ] An independent tester repeats the exercise before screening pilot. Nobody but the author has run
  it, and the author cannot tick this one.

**In progress.** The suite is `services/platform/internal/isolation`, and what it does not cover
matters as much as what it does.

Three layers are attacked. The HTTP handler, given another workspace's membership identifier in the
path and another workspace's identifier in the body of the one endpoint that accepts one. The bounded
context, called with a tenant and a membership that do not belong together. The database, sent
statements that name a foreign row by primary key. The ticket also names objects, workflows, caches,
analytics and telemetry, and none of those is attacked at all, which is why the first box is not
ticked.

Every attack obeys three rules, because one that breaks any of them passes whether or not the guard
exists. It names a row that exists under the other tenant at that moment. It is otherwise valid: the
version guard satisfied, the capability held, the session live, and the target deliberately not an
owner, since member administration refuses to touch an owner row for reasons that have nothing to do
with tenancy. And each has a control, the same operation on the same row with the same arguments from
the tenant that owns it, which succeeds. Without the control, a refusal is indistinguishable from an
attack that missed, and an attack that misses is the mistake this repository has already made once.

**Proven by removing each guard and watching a named test fail.** Replacing the memberships tenant
policy with `USING (true)` failed the three database-layer attacks by name. It did not fail the
handler or the context attacks, which is the honest finding rather than a gap: those are defended
twice, by the policy and by the tenant predicate in the query, and removing the predicate as well is
what fails them. Opening `audit.events` the same way fails the audit-trail attack, and making the
membership check in tenant selection always answer yes fails the tenant-selection attack. Each edit
asserted that it had changed the file, and the tree was checked clean again afterwards.

That exercise also found a hole in the gate itself. The first version of the policy rule asked whether
a table had at least one policy keyed to the caller, and the memberships table stayed green with its
tenant policy replaced by `USING (true)`, because two other policies on it still named `app.user_id`.
PostgreSQL ORs permissive policies together, so one that admits everyone re-opens the table however
well the others are written. The rule now demands that every policy on a table be keyed.

**The structural half is the more valuable one.** Every table the migrations create is in exactly one
of three states, and each has to be arrived at on purpose: row-level security keyed to the caller,
row-level security whose policy deliberately admits everyone, or none at all. The last two are
declared in `registry_test.go` with a reason each and a cap on how many there may be, because a list
that grows one justified entry at a time becomes a list of everything. A table carrying a `tenant_id`
can be declared away only through a field that says so in the open, which exactly one table uses:
`integration.outbox`, whose dispatcher acts for no tenant.

A policy counts as keyed when it names `app.tenant_id` or `app.user_id`, or when it delegates to a
table that does, which is how `interview.session_bundles` is scoped through the session it belongs to
without carrying a tenant of its own. Demanding `app.tenant_id` in every policy would have been
simpler and wrong: it would have failed correct tables and taught whoever hit it to write the
predicate the gate wanted rather than the one the data needed.

The gate is static, so it needs no Docker and fails in the ordinary `go test` rather than four minutes
into CI, and it is checked against the live database in the integration run. The two must see exactly
the same set of tables. That equality is not tidiness: the scanner is a parser, and a parser that
stops recognising a statement reports a clean bill of health forever. It had already happened once,
against migration 0005's unqualified `CREATE UNLOGGED TABLE`.

Verified by adding a scratch migration and watching the build break by name, then removing it. A
tenant-scoped table with no policy fails `TestEveryTableIsIsolatedOrDeclaredNotToBe`. A table whose
policy admits everyone fails the same test with a different message and passes once declared, which is
how migration 0043's jurisdiction determination is handled. A table carrying `tenant_id` added to the
declaration without the field that admits it fails
`TestATableCarryingTenantIDCannotBeDeclaredAwayQuietly`, and the cap fails alongside it.

**What this does not cover.** Object storage, Temporal workflows, caches, analytics and telemetry are
not attacked, and neither is any export, webhook or signed URL: the suite exercises one instance's own
request path and says nothing about a leak through something it hands out. Only member administration
and tenant selection are attacked at the handler and context layers, so the interview, evaluation,
billing, candidate, content, progression and recruiting contexts have their tables checked by the
structural gate and no request-level attack of their own. The practice and screening separation is
proven separately in `platform/database/practice_isolation_integration_test.go`. Identity's own tables
carry no row-level security by design, which is declared rather than defended: nothing in this suite
protects them, and what does is the query predicate and the policy layer.

**Spec** [threat-model.md](../../security/threat-model.md) · [release-criteria.md](../release-criteria.md)

---

### SEC-03 · Implement data classification controls across storage and transport

**Depends on** PLT-05, PLT-07 · **Blocks** SEC-07

Restricted, confidential, internal and public each get defined handling — where they may be stored,
logged, exported and processed.

**Done when**
- [ ] Every data category in the inventory has a classification and a handling rule.
- [ ] Restricted content never reaches a log, trace, metric or error report.
- [ ] Exports carry the classification of their most sensitive field.

**Spec** [data-classification.md](../../security/data-classification.md)

---

### SEC-04 · Implement consent lifecycle including withdrawal

**Depends on** SCR-02, CAT-05 · **Blocks** SEC-05

Purpose-specific, versioned consent that can be withdrawn — with an honest account of what withdrawal
can and cannot undo.

**Done when**
- [ ] Withdrawal stops future consent-dependent processing immediately.
- [ ] The candidate is told, in writing, what was stopped and what was retained and why.
- [x] Consent records survive as evidence even after the data they governed is deleted.

**The improvement consent, 2026-12-04.** The prepare screen has always asked whether a practice
session may be used to improve Prepeet, off unless switched on, and promised "you can change your
mind for past sessions at any time in privacy settings". The answer was never sent anywhere. That
kept the default honest, since nothing used a session it should not have, but no yes was ever
recorded and there was nowhere to change one's mind. Now:

- Start carries the choice, and a yes is recorded against the consent text version the screen
  showed (`candidate.improvement_consents`, migration 0092): one row per decision, given or
  withdrawn, append-only by trigger and by revoked privilege, the latest row the standing.
- The privacy page lists each session the person allowed and withdraws any of them
  (`GET /me/improvement-consents`, `POST /me/improvement-consents/{sessionId}/withdraw`). The
  answer says in words what stopped and what was kept and why, and the page shows those words.
- `Store.ImprovementPermitted` is the one read any use of a session for improvement must make. It
  reads the latest decision, so a withdrawal closes it at once. Nothing uses sessions for
  improvement yet, which the withdrawal says rather than implying something was halted.
- The record has no foreign key to the session. Deleting the session (0087) or the person's
  practice (0088) leaves it as evidence, which the erasure report already lists as kept, and the
  data export carries it.

Proven against PostgreSQL: give, withdraw, and the gate answering no immediately afterwards; only
a standing consent can be withdrawn; another person can neither read nor withdraw one; no update or
delete is possible, even for the schema owner; nothing writes one under tenant context; and,
through the server, a consent given at start is listed, withdrawn, exported, and still there after
its session is erased.

**The recording consent, 2026-12-04.** What a practice session was consented to keep, and against
which text version, lived only on the session row, so deleting the session deleted the evidence.
It is now also written to `candidate.recording_consents` (migration 0093) by a trigger on the
session's creation, in the same transaction, so no path can create a session and skip it. Every
existing practice session was backfilled. No foreign key ties it to the session, it is
append-only, and the export carries it. Proven: the record is written at creation, is still there
after the session is erased, is never written for a screening session, and cannot be rewritten or
deleted.

The third box now holds for every consent the product records: the practice recording consent and
the improvement consent survive their sessions, and a screening candidate's disclosure acceptance
(0044) is touched by no deletion path at all. When DEC-15 makes screening data deletable, that
record must be kept the same way. The first two boxes stay open: the improvement consent meets both,
but the recording consent is withdrawn only by ending the interview or deleting the session, and
screening consents have no withdrawal yet.

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md)

---

### SEC-05 · Implement candidate data export and correction

**Depends on** PRO-04, SEC-03 · **Blocks** nothing

A candidate can get a copy of what is held about them, in a usable format, and correct what is wrong.

**Done when**
- [ ] Export includes profile, documents, extracted facts, sessions, transcripts, evaluations and consents.
- [ ] Export is delivered securely and expires.
- [x] Corrections propagate to the surfaces that used the incorrect fact.

**Export, 2026-12-03.** Filing an export request at `/privacy/requests` now assembles the person's
copy at once (`cmd/api/export_assembler.go`) and stores it as the request's answer (migration 0086).
The person downloads it through their own signed-in session (`GET /me/data-requests/{id}/export`),
saved as a dated JSON file whose sha256 digest is shown beside it, until it expires seven days
later (DEC-36). `opsctl privacy purge` then empties it, keeping the row as the record that a copy
was made.

The copy carries the account, the profile, every document's record and the facts extracted from
it, the practice history, and every session the person sat, practice and screening, each with
what was said in it. Practice sessions carry their evaluation as the results page shows it. A
screening interview carries the disclosures accepted, the consents given and the result, at
exactly the level the campaign's determination permits, through the same `DiscloseScreening` the
result page uses. The data requests themselves are included too. Each section is read through its
own module as the person, so the copy holds what the person could reach and nothing a tenant
scope would add. Any failed section fails the whole copy: the request then stays received for the
privacy team, rather than being answered by a copy that is missing something without saying so.
The copy states what it leaves out.

Proven against PostgreSQL: the copy carries a screening interview's consents and filtered result
and a practice transcript, and nobody else's interview. The bytes downloaded are the bytes the
digest was taken over, which is why the body is `bytea` and not `jsonb`. Another person's copy
reads as missing. Only an export request takes a copy, and no operator can write one. A tenant
scope sees none, an expired copy is refused, and a delivered copy can be emptied but never edited
or deleted.

The first box stays open for three reasons. Original files and audio recordings are listed or
pointed to rather than included. A screening evaluation goes no further than the candidate's own
result page shows, which DEC-36 holds open for legal. And deeper records keep each module's field
names rather than a designed schema. The second box stands, with one caveat: row-level security
cannot hide a column, so an operator's purge policy would also admit reading a body. Closing that
needs a second database role.

**Corrections, 2026-12-04.** A fact extracted from a CV is used in two places a person sees: the
profile's fact list, which shows the extraction and the correction side by side, and the practice
interview, whose interviewer is told what the CV says so it can ask about it. The interview reads
the effective facts, which serve a correction in place of the extraction and leave a rejected
fact out, from the moment the review lands. An interview that already ran keeps what it was told,
because that is the record of what happened in it (the brief pinning tests). The export carries
both the original and the correction, since the copy is of what is held.

Proving it end to end found that it had never worked. The mapping from facts to the interviewer's
brief read each value as a bare string and skipped anything else, but extraction stores every
fact as an object (a role's title, a skill's name) and a correction must be one too. Every real
fact was skipped, so no practice interview had ever been grounded in a CV, and the tests that said
otherwise built their facts as strings. Each kind is now said in its own words, and date ranges
and unparsed text are left out as nothing to ask about by name
(`cmd/api/grounding_facts_test.go`). Proven against PostgreSQL through the real document store: a
candidate corrects a misread skill and rejects a role they never held, and the next interview is
told the correction and not the role (`fact_correction_integration_test.go`).

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md)

---

### SEC-06 · Build the durable deletion workflow with reconciliation

**Depends on** PLT-06, DEC-15, TEN-07 · **Blocks** SEC-07

Discover scope, evaluate holds, freeze new processing, delete across every store, request provider
deletion, reconcile, and report what could not be deleted and why.

**Done when**
- [ ] Deletion is idempotent and reports per-system status.
- [ ] No new derivative is created after the freeze.
- [ ] Reconciliation proves the objects are gone; backup expiry is documented rather than faked.

**Per-session practice deletion, 2026-12-03 (DEC-37).** Before the whole-person workflow, the
narrower deletion people actually want: a candidate deletes one practice session from their
history and keeps their progress. `DELETE /interviews/{id}` (`candidate.practice.delete_own`, which
asks for a recent sign-in) runs `interview.erase_practice_session` (migration 0087) in one
transaction. It removes the session and every retake of it: its transcript, seal, media records,
evaluation, competency observations, requirement outcomes and confidence ratings, any readiness
snapshot resting on one of its readings, and any goal milestone it earned. The same transaction
publishes `interview.practice_session_erased.v1`. The worker then removes everything under the
session's storage prefix, unfinished uploads included, and lists the prefix again, failing the
delivery so the outbox retries until it lists empty. That is the third box's reconciliation for
this scope.

Progress is recalculated by the reads that already derive it: goal progress, skills, the delivery
baseline and cadence all work from what remains, and a milestone the remaining sessions still reach
is earned again from them. Goals stay. A session something is still working on is refused
(`SESSION_BUSY`), a screening interview reads as missing, and the append-only guards are lifted
only inside the function's own transaction and restored before it returns, which the tests check.

Proven against PostgreSQL: the deleted session's rows are gone, and a kept session's rows and
readings are intact. A goal drops the milestone the deleted session earned and keeps the one the
remaining evidence still reaches. Retakes go with their session. Another candidate's session, a
screening session and a running session are each refused and left in place. The guards are back
afterwards, and the event names the session for its files. The worker's reconciliation is proven
with a store whose delete leaves an object behind, and the prefix listing against LocalStack. The
boxes stay open: they are about deleting a whole person, which waits on DEC-15 and TEN-07.

**Practice erasure of a whole person, 2026-12-03 (DEC-38).** A deletion request is now answered by
erasing everything the person practised, through a workflow an operator runs and the database
enforces.

- `opsctl privacy plan` measures what would go and what stays (`privacy.erasure_scope`, migration
  0088), stores the plan with the request, and tells the person the work has started.
- `opsctl privacy erase` freezes the person and erases their practice.
- While a person is frozen, insert triggers on every practice table refuse a new row for them,
  whatever code path writes it. That is the second box for this scope.
- The erasure (`privacy.erase_person_practice`) runs every practice session through 0087's
  function, then removes what is not tied to a session: goals, milestones, requirements and their
  outcomes, personalisation, readiness, profile and extracted facts. It marks documents deleted
  (0017 never destroys a document row) and empties every data export copy.
- The person's whole storage prefix is then emptied and listed empty
  (`objectstore.EmptyPrefix`), and the scope is measured again with every erasable count required
  to be zero.
- The request is answered "partly completed" with what went and what stayed and why, plus a
  digest of the stored report. The freeze is lifted, so the person may practise again from an
  empty history.
- Each step is recorded as it finishes, so a failed run resumes at its step and repeats nothing.
  That is the first box for this scope.

Kept, and said to be kept: screening interviews (an employer's hiring record), consent and
disclosure records (evidence, SEC-04), the audit trail (identifiers only), the account (the records
above point at it), and backups, which expire on their own schedule rather than being edited.

Proven against PostgreSQL with a person who both practised and screened. Every practice row goes,
the screening interview, its consent and the account stay, and a session cannot be created while
the person is frozen. A file-store failure leaves the rows erased and the freeze in place, and the
rerun resumes without re-erasing, its report still counting the first run's work. A running session
makes the erasure wait without touching anything. Only a deletion request can be planned, nothing
can be erased unplanned, and the function itself refuses without a plan and a freeze.

The boxes stay open because they speak of deletion as a whole. For practice the first two hold and
the third holds for files. A person's screening data, the account and the wider asset list wait on
DEC-15's schedules and TEN-07's holds.

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md)

---

### SEC-07 · Build the candidate data-request status surface

**Depends on** SEC-05, SEC-06 · **Blocks** nothing

*Gap found against the prototype: settings offer export and deletion, but there is nowhere to see a
request's status, its SLA, or why something was withheld.*

**Done when**
- [ ] A candidate can see each request's state, owner and approved SLA.
- [ ] Exceptions — legal hold, retained hiring record — are explained in plain language.
- [ ] Completion produces evidence the candidate can keep.

**Request record and status surface, 2026-12-03.** A person files a request for a copy, a
correction or deletion at `/privacy/requests` (`POST /me/data-requests`), and the same page lists
each one with its state, its owner, the date it is due, the privacy team's progress in their own
words, and once answered, the evidence they can keep (`GET /me/data-requests`). The page is outside
the practice shell, since a screening candidate holds the same right (`privacy.request_own`, held
by the candidate role), and the screening receipt and the Account navigation both link to it.

The record is migration 0085's `privacy` schema, owned by a new `internal/privacy` module. A request
is written once by its person and never edited, and its progress is an append-only history of
events written only by a named operator (`opsctl privacy queue`, `opsctl privacy record`), each
naming its recorder. Row-level security admits the person to their own requests and an operator to
the queue, and refuses a tenant scope outright. The rules hold at both layers: a correction must
say what is wrong and nothing else carries words, a step needs a note, and an answered step needs
evidence. An answered request takes no further progress, and nothing is updated or deleted. All of
it is proven against PostgreSQL (`internal/privacy`), including the database refusing a request
filed in another person's name and a person recording progress on their own request.

The boxes stay open, because what they promise is not approved yet. The due date is DEC-35's
provisional thirty days, not an approved SLA. Exceptions are explained only as well as the operator
writes the note. And the evidence is whatever the operator records for a correction or a
deletion. An export request is now answered with its own copy and digest (SEC-05), but deletion
stays manual until SEC-06.

**Deadlines watched, 2026-12-03.** A request no longer waits to be noticed. The worker reads the
queue every fifteen minutes (`privacy.request_health`, migration 0089), in counts only: open
requests overdue, due within seven days, and never started. It records these as
`prepeet.privacy.requests.overdue`, `.due_soon` and `.waiting`. While anything is overdue it logs
"data requests are overdue", the line a pager rule matches, with counts and the oldest overdue age
and nothing that identifies a person. And it emails the privacy team
(`PREPEET_PRIVACY_TEAM_EMAIL`) one digest a day when anything needs them, keyed by the date so a
restart or the next tick sends nothing twice. The digest's template has no field a name or an
identifier could go in; who asked for what is still read through `opsctl privacy queue`, as a named
operator, audited. With no address configured the worker says so at start and still warns and
measures. Proven: the counts against chosen moments (filed today, within a week of due, a day
past due), the read leaving a caller's operator scope as it found it, and one digest per day through
the real queue, plus the watcher's decisions (warn, email once, stay quiet, recover once, fail
loudly on an unreadable queue).

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md)

---

### SEC-10 · Rate limit authentication and every other abusable endpoint

**Depends on** IAM-01 · **Blocks** REL-02

[ADR-0003](../../architecture/decisions/0003-identity-built-in-go.md) chose to build authentication
rather than buy it, and named credential stuffing as the standing obligation that comes with that
choice. A vendor would have been doing this work continuously; now it is ours.

Login, registration, password recovery, magic link and OTP are all endpoints where an attacker gets
unlimited attempts unless something stops them. Rate limiting is also the only defence that works
before a breached-password check exists.

Counting is in PostgreSQL rather than in memory. ADR-0001 runs more than one ECS task as the normal
shape for availability, so an in-memory counter is not a smaller version of this: it is wrong, and an
attacker gets the limit multiplied by the task count. PostgreSQL rather than Redis because the write
costs about a millisecond against the hundred argon2id already spends, and because a counter in the
same store as the credentials it protects cannot be down while they are up.

Built in `services/platform/platform/ratelimit` with migration 0005, in two implementations behind one
interface: PostgreSQL for anything deployed, in-memory for tests and local development. The behaviour
every counter must have is written once as a shared contract that each implementation runs, so a third
one, Redis or otherwise, inherits the assertions rather than copying them. What remains is applying it
to the authentication routes, which needs the handlers in IAM-01.

**Done when**
- [x] The limiter counts per key with a moving window, and forgets keys it no longer needs.
- [x] The limiter cannot distinguish a registered address from an unknown one, because it never looks either up.
- [x] An empty key is refused rather than collapsing every anonymous caller into one bucket.
- [x] An unusable rule fails at construction rather than locking out every user at runtime.
- [x] Authentication endpoints are limited per address and per network, not per address alone, since one attacker with many addresses is the ordinary case.
- [x] A limited response is `429` with `Retry-After`, per ADR-0004.
- [x] Limits are configuration rather than constants, so they can be tightened during an incident.
- [x] Two instances share one count, so the limit does not multiply by the task count.
- [x] Concurrent attempts are counted exactly, using one atomic statement rather than a read followed by a write.
- [x] The limiter fails open when the database is unreachable, and says so, because authentication cannot happen without that database anyway.
- [x] Old windows are swept, since the keys are email and network addresses and a counter nobody will read again is only personal data somebody has to store.

**Spec** [threat-model.md](../../security/threat-model.md)

---

### SEC-08 · Run restricted-content scanning across telemetry

**Depends on** PLT-08, SEC-03 · **Blocks** REL-01

An automated scanner that looks for transcript fragments, personal data and secrets in logs, traces,
metrics and error reports.

**Done when**
- [ ] The scanner runs continuously and fails the release gate on a finding.
- [ ] It covers third-party error reporting, not only first-party logs.
- [ ] A finding is treated as an incident, with the same review as a leak.

**In progress.** The Go scanner runs in the test suite and so already fails the build: it records spans
and log output from real requests and asserts no value matches an address, token, connection string or
password hash. The assertions it must satisfy are listed in
[telemetry-conventions.md](../../operations/telemetry-conventions.md) so the web and Python
implementations inherit them rather than reimplementing them.

**Remaining.** Scanning what the collector actually received, rather than what the process produced, and
covering third-party error reporting once one is chosen.

**Spec** [observability.md](../../operations/observability.md) · [telemetry-conventions.md](../../operations/telemetry-conventions.md)

---

### SEC-09 · Commission independent penetration and isolation testing

**Depends on** SEC-02, SCR-07 · **Blocks** REL-03

An external party attempts what the team believes is impossible, before a real candidate's screening
interview depends on it.

**Done when**
- [ ] Scope covers tenant isolation, practice/screen separation, media authorization and privileged access.
- [ ] Findings are triaged against policy with owners and dates.
- [ ] Retest confirms the fixes before the screening pilot opens.

**Spec** [release-criteria.md](../release-criteria.md)
