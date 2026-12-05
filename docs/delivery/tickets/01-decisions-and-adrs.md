# Epic DEC — Decisions and ADRs

**Phase 0** · **Workstream** Product/design, security/privacy, Principal Engineer

Nothing in this epic writes production code. It exists because [dependency-map.md](../dependency-map.md)
names these as blockers: each one, left open, can invalidate work already built. Every ticket here ends
in an accepted ADR or an approved written policy with an owner, a decision date, a review date, and a
recorded fallback scope.

A ticket in this epic is done when the decision is *made and recorded*, not when it is discussed.

---

### DEC-01 · Choose the hosting platform and regional topology

**Depends on** nothing · **Blocks** PLT-01, PLT-05, SEC-08 · **Done** 2026-08-23

Pick the cloud, the first region, and the data-residency position. Residency drives where recordings and
transcripts may live, which the retention schedule and every provider contract then inherit.

Decided in [ADR-0001](../../architecture/decisions/0001-hosting-platform-and-regional-topology.md):
AWS with ECS on Fargate, `eu-west-2` London, in-region storage with disclosed AI sub-processors, single
region with point-in-time recovery, and MinIO standing in for S3 in local development.

**Done when**
- [x] ADR accepted covering platform, first region, expansion path, and residency commitments.
- [x] Fallback scope recorded if the chosen region cannot host a required provider.
- [x] Cost assumptions handed to [cost-and-capacity-model.md](../../operations/cost-and-capacity-model.md).

**Spec** [deployment-topology.md](../../operations/deployment-topology.md)

---

### DEC-02 · Decide whether identity is built or bought

**Depends on** DEC-01 · **Blocks** IAM-01 · **Done** 2026-08-24

Password, OAuth, magic link, OTP and recovery are required for the first release; SSO and SCIM are
deferred but must not be designed out. Decide build versus vendor, and how multi-tenant membership maps
onto whichever is chosen.

Decided in [ADR-0003](../../architecture/decisions/0003-identity-built-in-go.md): built in Go, with
argon2id passwords and revocable opaque sessions rather than JWTs. Enterprise federation is deferred
behind an adapter and adopted for tenant members when a buyer requires it.

**Done when**
- [x] ADR accepted naming the provider or the build, with the enterprise-federation path.
- [x] Cost and lock-in consequences recorded, including that password security becomes a standing obligation.
- [x] Account-enumeration and invitation-confusion positions stated: identical answers for known and unknown addresses, and a dummy verification so timing does not leak what the body does not.

**Spec** [authorization-model.md](../../architecture/authorization-model.md) · [threat-model.md](../../security/threat-model.md)

---

### DEC-03 · Fix the Go modular-monolith boundary and extraction criteria

**Depends on** nothing · **Blocks** CTR-01, PLT-02 · **Done** 2026-08-24

Three deployables, not a service mesh. Write down the module boundaries inside the Go control plane and
the evidence required before any module is extracted, so extraction is a decision rather than a drift.

Decided in [ADR-0005](../../architecture/decisions/0005-module-boundaries-and-extraction.md): no
package under `internal/` imports another, synchronous reads go through interfaces the consumer
declares, state changes other contexts care about travel as events, and the rules are enforced by a
test rather than by review.

**Done when**
- [x] ADR accepted listing modules, their owned tables, and forbidden imports. Table ownership was settled by ADR-0002; this adds the import rules.
- [x] Extraction criteria stated: stable module API, telemetry, load and cost evidence, ownership, migration plan, and an ADR per extraction.
- [x] Enforcement mechanism named and implemented in PLT-04.

**Spec** [architecture-and-implementation-brief.md](../../architecture/architecture-and-implementation-brief.md)

---

### DEC-04 · Decide Temporal hosting and workflow ownership

**Depends on** DEC-01 · **Blocks** PLT-06, SES-04

Cloud or self-hosted, who operates it, and which team owns each workflow. Composition, evaluation,
deletion and outbox delivery all sit on this.

**Done when**
- [x] ADR covering hosting, namespaces, retention of workflow history, and on-call ownership.
- [x] Disaster-recovery implications passed to [disaster-recovery.md](../../operations/disaster-recovery.md).

**Decided** in [ADR-0007](../../architecture/decisions/0007-durable-execution-with-self-hosted-temporal.md):
self-hosted in `eu-west-2` on a database instance of its own, one namespace per environment, thirty days
of history in production, and a payload rule enforced by a data converter rather than by review.

The dependency this ticket had on outbox delivery was wrong and is removed. The dispatcher deliberately
does not run in a workflow, per [INT-02](17-integrations.md): a workflow has a beginning and an end, and
tailing a table does not.

**Spec** [session-lifecycle.md](../../architecture/session-lifecycle.md)

---

### DEC-05 · Decide PostgreSQL schema layout, RLS strategy and connection roles

**Depends on** DEC-01, DEC-03 · **Blocks** PLT-03, PLT-05 · **Done** 2026-08-24

Shared schema with row-level security is the proposal. Confirm it, or replace it, and define the
connection roles, including which role, if any, may bypass RLS and under what audit.

Decided in [ADR-0002](../../architecture/decisions/0002-postgresql-schema-rls-and-connection-roles.md):
one database, a schema per module, forced row-level security on every tenant-owned table, tenant context
set per transaction with `SET LOCAL`, and three roles none of which can bypass the policy.

**Done when**
- [x] ADR accepted covering schema layout, RLS policy shape, connection roles, and migration tooling.
- [x] The bypass path is named, restricted, and audited, or explicitly does not exist. It does not exist: `prepeet_app` is created `NOSUPERUSER NOBYPASSRLS`, every tenant-owned table forces its policy, and a test fails the build if one does not.

**Spec** [data-architecture.md](../../architecture/data-architecture.md)

---

### DEC-06 · Choose the realtime provider, media topology and outage fallback

**Depends on** DEC-01 · **Blocks** RTC-01, RTC-07 · **Done** 2026-08-26

Browser-direct WebRTC to a provider is the proposal. Decide the provider, what happens to an
in-progress interview when it degrades, and whether a fallback path exists at all.

**Done when**
- [x] ADR accepted covering provider, topology, authorization model for media, and degradation behaviour.
- [x] Position recorded on whether a degraded session continues, pauses, or ends.
- [x] Provider terms reviewed against [data-classification.md](../../security/data-classification.md).

**[ADR-0012](../../architecture/decisions/0012-livekit-carries-live-voice.md).** LiveKit,
self-hosted in eu-west-2, the loop on our own Python agent, STT/LLM/TTS behind adapters for
DEC-10 to fill. Browser to our SFU to the agent; Go mints the room grant at start, scoped to one
session and one attempt. Degradation is three tiers ending in pause-with-resume through the
state machine's own reconnecting and interrupted states; continue-degraded is not offered,
because degraded audio silently entering evaluation is the one conversion practice-mode.md
forbids. Self-hosting collapses the terms review to the AWS terms ADR-0001 covers; LiveKit
Cloud is the named exit, gated behind its own review before any activation. The prototype's
device-capture reconnect copy is recorded as a deviation and will be amended with the RTC
screens.

**Spec** [realtime-protocol.md](../../architecture/realtime-protocol.md)

---

### DEC-07 · Decide the recording source, format, alignment and retention

**Depends on** DEC-06 · **Blocks** RTC-05, ART-01 · **Done** 2026-08-26

Word-level timing is what makes articulation measurable and evidence playable. Decide where audio is
captured, in what format, how it is aligned to the transcript, and how long each artifact lives.

**Done when**
- [x] ADR accepted covering capture point, container/codec, alignment method, and per-artifact retention.
- [x] Consequence recorded for candidates who decline audio retention.

**[ADR-0013](../../architecture/decisions/0013-recording-capture-format-alignment-retention.md).**
Server-side SFU egress only, two tracks (candidate and interviewer separate, mixed at playback),
Opus in WebM so egress is a remux and replay is a presigned GET. One clock: every artifact
carries room-time, so evidence spans locate the same moment in transcript and audio by
arithmetic. Transcript-only sessions never start egress, exceeding the consent text's promise
structurally: durable audio never exists. Declining audio keeps score, evidence and coaching and
permanently forfeits replay and delivery measurement, said in those words at choosing and on
results. Durations stay with DEC-15.

**Spec** [articulation-system.md](../../architecture/articulation-system.md) · [retention-and-deletion.md](../../security/retention-and-deletion.md)

---

### DEC-08 · Fix REST, RPC, event and generated-contract conventions

**Depends on** DEC-03 · **Blocks** CTR-01, CTR-02, CTR-03 · **Done** 2026-08-24

Error shape, idempotency, pagination, versioning, envelope fields and compatibility rules, agreed once,
before three languages implement them differently.

Decided in [ADR-0004](../../architecture/decisions/0004-contract-conventions-and-code-generation.md).
The decision that matters is that contracts are hand-authored and everything else is generated from
them, which is what lets the web and Go workstreams start on the same day rather than in sequence.

The stated dependency on DEC-03 does not hold in practice: the deployable boundaries are fixed by the
architecture brief and schema ownership by ADR-0002, so nothing outstanding in DEC-03 changes a wire
contract. DEC-03 still needs its own ADR for the Go import rules PLT-04 enforces.

**Done when**
- [x] ADR accepted covering REST conventions, Protobuf conventions, event envelope, and compatibility policy.
- [x] Breaking-change and deprecation process stated, per surface, with the gates that enforce it.

**Spec** [public-api.md](../../contracts/public-api.md) · [internal-rpc.md](../../contracts/internal-rpc.md) · [event-catalog.md](../../contracts/event-catalog.md)

---

### DEC-09 · Decide the artifact registry, review, publication and rollback model

**Depends on** DEC-03 · **Blocks** CAT-01, QUA-04

Rubrics, calibrations, prompts, personas and interview blueprints are all versioned artifacts pinned into
sessions. Decide where they live, who approves publication, and how a bad publication is rolled back.

**Done when**
- [x] ADR accepted covering storage, schema versioning, digest, approval roles, and rollback.
- [x] Confirmed that publication never mutates an in-flight or historical session.

Accepted as [ADR-0011](../../architecture/decisions/0011-artifact-registry-review-publication-and-rollback.md);
the second box is a test in CAT-01's registry rather than a confirmation in prose.

**Spec** [domain-model.md](../../architecture/domain-model.md)

---

### DEC-10 · Decide model providers, routing, fallback and budgets

**Depends on** DEC-01 · **Blocks** EVL-01, QUA-06 · **Done** 2026-08-27

Which providers, in which regions, with what routing and fallback when one degrades, and what budget
exhaustion does to a session that is already running.

**Done when**
- [x] ADR accepted covering providers, regional policy, routing, fallback, and per-stage budgets.
- [x] Behaviour on budget exhaustion is defined and never silently degrades a candidate result.
- [ ] Provider data-processing terms reviewed and recorded.

Accepted as [ADR-0019](../../architecture/decisions/0019-model-providers-routing-and-budgets.md):
Deepgram for speech to text and Cartesia for speech, and for the language model **any** admissible
provider named per deployment, behind two adapters (Anthropic's API and the OpenAI-compatible chat
API everything else speaks) with open weights on our own infrastructure a first-class choice.
Per-stage routing is pinned on every activity, fallback follows measured equivalence with the
deterministic floors as the terminal fallback, and exhaustion always produces the required result
while marking optional omissions. This summary previously read "Deepgram, Claude and Cartesia",
which described the language model as a fixed vendor choice the ADR does not make.

The third box stays open honestly, and is worth more than a box. The ADR fixes four admissibility
terms (zero retention, no training, UK/EU processing, a DPA compatible with DEC-15); no signed
terms are yet on file, while the shipped voice loop already sends candidate speech to whichever
provider a deployment names. Three of the four cannot be enforced by code at all, and
`PREPEET_LLM_BASE_URL` accepts any host that speaks the chat API, so the restriction that actually
stops an inadmissible endpoint is the network egress rule in
[deployment-topology.md](../../operations/deployment-topology.md), not configuration. What the code
guarantees is the evidence afterwards: every turn records the provider and model that asked it.

**Spec** [evaluation-system.md](../../architecture/evaluation-system.md) · [cost-and-capacity-model.md](../../operations/cost-and-capacity-model.md)

---

### DEC-11 · Settle screening disclosure, candidate access and appeal rights per jurisdiction

**Depends on** nothing · **Blocks** the whole of epic SCR and epic REV

The highest-risk open decision in the specification. For each launch jurisdiction: what a candidate must
be told, what they may see of their own evaluation, whether appeal is a legal right or a product feature,
and who owns the answer.

**Done when**
- [ ] Legal determination recorded per launch jurisdiction, with named approvers.
- [ ] Disclosure text versioned and approved, and consent unbundled from optional processing.
- [x] Appeal status decided: right, tenant option, or platform policy.
- [x] Route guards and API policy requirements handed to SCR-02 and REV-06.

**Two of four, and the two that are open are open because they are not ours to close.**

Accepted as [ADR-0020](../../architecture/decisions/0020-screening-disclosure-access-and-appeal.md),
which answers the second half of this ticket and deliberately refuses the first. The first box asks
for a legal determination with named approvers; counsel gives that and a named person signs it, and
an ADR inventing one would make the most dangerous unanswered question in the product look answered.

**Appeal status** is decided as a per-jurisdiction determination position with the three values this
ticket names, defaulting to a right where no determination exists. Strictest of the three on purpose:
loosening a right that was honoured is a product change, while discovering a right was owed and not
offered is a compliance failure with candidates already affected.

**Route guards and API policy** are handed over in the ADR's closing section, ticket by ticket:
SCR-01 pins the determination version into the campaign, SCR-02 builds immutable disclosure versions
with acceptance recording the version and required and optional consent kept separate, SCR-07
enforces the result-disclosure position on every read path, and REV-06 reads the appeal position
rather than assuming one. Enforcement is server-side and tested by requesting the resource directly,
because hiding a link is not a control and a test that asserts a link is hidden proves nothing about
the endpoint behind it.

The determination is data read at run time, pinned into a campaign the way a rubric is, so no
screening behaviour is compiled against one jurisdiction's answer. **A jurisdiction with no recorded
determination cannot open a campaign at all**, which is what makes it safe to build the whole of SCR
and REV before the legal work lands: the first box being open is now enforced by the code rather than
noted in a document. That is also why this ticket unblocks its 17 dependants without closing.

Consent unbundling is fixed uniformly rather than per jurisdiction, because it is stricter than any
launch jurisdiction is expected to require and a looser rule elsewhere would otherwise become the
shared code path. The second box still needs the approved disclosure text, which needs the same
approver the determination does.

A brief for counsel is written and ready to send:
[screening-legal-brief.md](../../security/screening-legal-brief.md). It asks four questions and
nothing else, recommends determining the United Kingdom alone, and says plainly what ADR-0020 has
already settled so that none of it is re-litigated. The second open box, the approved disclosure
text, can be drafted in parallel rather than after: the ten required areas are already fixed in code.

**Spec** [screen-mode.md](../../product/screen-mode.md) · [responsible-hiring.md](../../security/responsible-hiring.md)

---

### DEC-12 · Define what confidence and coverage mean, and what they may not imply

**Depends on** nothing · **Blocks** EVL-05, REV-02 · **Done** 2026-08-26

Confidence appears on candidate and recruiter surfaces. Decide what the number is derived from, what it
licenses a reader to conclude, and how it is prevented from reading as a probability of job success.

**Done when**
- [x] Written definition approved by product, responsible-AI and legal.
- [x] Numeric thresholds set by QUA-03 rather than guessed here.
- [x] Prohibited interpretations listed and turned into content rules for A11Y-06.

Accepted as [ADR-0015](../../architecture/decisions/0015-confidence-is-qualitative-evidence-sufficiency.md):
confidence is a qualitative per-competency evidence-sufficiency label (high, medium, low,
not_assessable) derived mechanically from stored counts, its rules versioned inside the rubric
artifact. No numeric display exists anywhere until QUA-03 publishes calibrated thresholds; the
box above is satisfied by explicit deferral, which is what it asks. Five prohibited
interpretations are listed in the ADR and handed to A11Y-06 as content rules.

**Spec** [evaluation-system.md](../../architecture/evaluation-system.md)

---

### DEC-13 · Publish the supported language, accent and audio-quality matrix

**Depends on** DEC-06, DEC-07 · **Blocks** QUA-05, SCR-09

State where transcription is good enough to evaluate against, and what happens outside that boundary.
Silence here becomes a fairness problem the moment screening launches.

**Done when**
- [ ] Supported matrix published with measured word-error evidence per QUA-05.
- [ ] Out-of-matrix behaviour defined: warn, mark unassessable, or refuse to start.
- [ ] Accommodation path exists for every unsupported case.

**Spec** [responsible-hiring.md](../../security/responsible-hiring.md) · [articulation-system.md](../../architecture/articulation-system.md)

---

### DEC-14 · Decide reconnect, pause, restart and re-invitation policy for screening

**Depends on** DEC-06, DEC-11 · **Blocks** SES-06, SCR-08

A dropped connection in a screening interview is a fairness event. Decide the grace period, whether the
candidate's time is paused, who authorises a re-invitation, and how an interruption is recorded so it
never reads as poor performance.

**Done when**
- [ ] Policy approved covering grace, pause, maximum duration, and re-invitation authority.
- [x] Policy is versioned configuration, not a UI constant.
- [x] Interruption is represented in evidence as coverage, not as a low score.

[ADR-0016](../../architecture/decisions/0016-reconnect-pause-and-reinvitation-policy.md) closes
this for practice (120s grace, 300s overrun, candidate pause allowed, expiry finalizes as
interrupted) and pre-agrees the screening clauses (no candidate pause, recruiter-authorized
re-invitation as a new session). The first box stays open because the screening half is
provisional on DEC-11's jurisdictional determination; it closes when that lands.

**Spec** [session-lifecycle.md](../../architecture/session-lifecycle.md) · [screen-mode.md](../../product/screen-mode.md)

---

### DEC-15 · Decide retention schedules, legal hold precedence and deletion exceptions

**Depends on** DEC-01, DEC-07, DEC-11 · **Blocks** SEC-05, SEC-06, TEN-07

No duration in the specification is approved. Set them per purpose, mode, jurisdiction and data class,
and decide what happens when a hiring-record duty and a deletion request collide.

**Done when**
- [ ] Schedules approved per data category with legal basis recorded.
- [ ] Legal-hold precedence and candidate-facing explanation approved.
- [ ] Backup expiry treated as documented lag rather than selective editing.

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md)

---

### DEC-16 · Decide the billing unit, quota behaviour and overage messaging

**Depends on** DEC-01 · **Blocks** TEN-08, OPS-05, INT-06 · **Done** 2026-08-26

What a tenant is charged for — created, started, or completed sessions — and what happens at the limit.
An insufficient-evidence session is the awkward case: decide whether it is billable.

**Done when**
- [x] Billing unit decided, including the insufficient-evidence and abandoned-session cases.
- [x] Quota behaviour at limit decided: block, bill overage, or notify only.
- [x] Candidate-facing consequence of a tenant hitting its limit is defined and never mid-interview.

**[ADR-0014](../../architecture/decisions/0014-billing-unit-and-quota-behaviour.md).** A started
session is the unit, metered on the first in_progress transition, which the state machine already
makes exactly-once. Insufficient evidence is billable, the first sixty seconds are not, and a
session interrupted by us never is. At the limit new starts are refused after a soft warning at
80 percent; quota is reserved at start so in-flight interviews always complete, and the candidate
who is refused sees capacity language with no billing vocabulary. Overage is deferred as a future
configurable option, not decided against. Price points and currency stay open and attach to the
unit later without touching the ledger.

**Spec** [cost-and-capacity-model.md](../../operations/cost-and-capacity-model.md)

---

### DEC-17 · Decide whether candidate comparison ships, and under what constraints

**Depends on** DEC-11 · **Blocks** REV-05 · **Done** 2026-08-26 (deferred)

Comparison is off by default. Decide whether it is approved at all, and if so record the constraints —
same role, comparable rubric, two to four candidates, no ranking, mandatory individual review first.

**Done when**
- [x] Decision recorded with responsible-hiring and legal approval, or comparison is explicitly deferred.
- [x] If approved, constraints are written as enforceable server rules for REV-05.

Explicitly deferred as
[ADR-0017](../../architecture/decisions/0017-candidate-comparison-is-deferred.md), the ticket's
own second path. Three reopen triggers are recorded (published QUA-03 calibration, DEC-11 closed
everywhere, a concrete tenant ask); the second box is moot on the deferral path and REV-05
leaves the near-term board.

**Spec** [screen-mode.md](../../product/screen-mode.md) · [responsible-hiring.md](../../security/responsible-hiring.md)

---

### DEC-18 · Decide the shared-brand question for practice and screening

**Depends on** nothing · **Blocks** WEB-02, PRC-01 · **Done** 2026-08-26 (validation in PRC-06)

One brand across practice and screening is convenient and may cost candidate trust: a candidate who
practises on Prepeet may reasonably fear their practice history reaches the employer. Decide, then make
the answer visible in the product.

**Done when**
- [x] Decision recorded, supported by candidate research rather than internal preference.
- [ ] The isolation guarantee is stated in candidate-facing copy wherever the two modes meet.

One brand, accepted as
[ADR-0018](../../architecture/decisions/0018-one-brand-with-stated-isolation.md). The ADR
records the deliberate deviation on research ordering: the candidate research lands in PRC-06's
validation sessions, and a negative result reopens the decision before screening launches while
two brands are still cheap. The second box is the build item: the copy rule is handed to WEB-02
and the SCR disclosure surfaces, and the box closes when those screens ship it.

**Audited against every surface that exists.** Five candidate-facing places where the two modes
meet today, and all five now carry it: the front page states it twice, in the
practice-versus-screen table and in the answer about practice history; the sign-in panel carries it
as one of three assurances; the practice wizard states it in the recording consent, which is
server-supplied so no client can drop or reword it; the prepare screen repeats it beside the
device check; and the no-workspace destination explains that a practice account belongs to the
person rather than to a workspace.

Registration was the gap and is fixed. The account-type choice is the one screen where a candidate
literally chooses between practising and being screened, which is exactly where the fear this ADR
is about arrives, and the prototype states the guarantee there. The port had dropped it. It is
stated only to somebody registering to practise: to somebody buying screening the same sentence
reads as a limitation of what they are purchasing rather than a promise to the people they will
screen.

The box stays open because the screening side does not exist. Nothing in the SCR epic is built, so
the surfaces where a *screen* candidate meets the boundary cannot yet carry it, and those are the
ones the guarantee matters most on.

**Spec** [product-requirements.md](../../product/product-requirements.md) · [user-journeys.md](../../product/user-journeys.md)

### DEC-19 · Decide what "fairness" the controller measures

**Depends on** nothing · **Blocks** structured-controller criterion 20 · **Provisional** 2026-09-08

Made by Claude to unblock, on the owner's instruction that open decisions are made, recorded and
revisited before production rather than left to block delivery. Revisit before any screening
campaign runs for a real employer.

[fairness-measurement.md](../../architecture/fairness-measurement.md) lays out the choice. The
decision is its measurable option:

- **Opportunity fairness is the measure.** The system's conduct compared across candidates: did each
  receive every required opportunity the plan named, within the same bounded probing and the same
  honoured accommodations. Reported per session by the seal and per campaign by the equivalence
  report. Read by `opsctl controller metrics` as "fairness (opportunity)".
- **Outcome fairness is not measured**, and every surface that reports the measure says so in the
  same line. No demographic or protected-characteristic data is collected, stored or inferred, and
  the code that would need it does not exist.
- **The screening gate is set on this decision.** A non-production deployment may set
  `PREPEET_CONTROLLER_FAIRNESS_APPROVED=true` citing DEC-19. Production requires this entry to be
  revisited with product and legal, and the revisit is what closes the box below.

**Done when**
- [x] A measure exists, is stored on every seal, and is read with the other eight.
- [ ] Revisited before production: outcome fairness, groups, and the lawful basis for any of it.

### DEC-20 · Decide the words of the required disclosures

**Depends on** nothing · **Blocks** plan publication · **Provisional** 2026-09-08

Made by Claude to unblock. The five proposed plans named disclosures with no words, and a plan that
owes a disclosure it cannot speak owes an interview that cannot end. The words are in each plan's
`fallback_templates` under the obligation's id, and the validator holds the spoken disclosure to
them verbatim. Three sentences: a recording reminder before the first question, a completion
explanation at the close, and a screening disclosure in the screening shape. They are plain and
say what the platform actually does; they are not reviewed wording.

**Done when**
- [x] Every obligation a plan names has pinned words, enforced at parse time.
- [ ] The wording is reviewed before a screening campaign runs for a real employer.

### DEC-21 · Decide who may approve a platform plan in non-production

**Depends on** DEC-20 · **Blocks** structured-controller criterion 3 reachability · **Provisional** 2026-09-08

Made by Claude to unblock. QUA-04 requires a named approver who is not the author and an evaluation
report over the exact bytes. In non-production the repository owner is that approver: the plans
were authored by the controller work, the owner did not write them, and the committed evaluation
report already covers the pinned bytes. Publishing is `contentctl` with the owner named as approver.
Production keeps QUA-04's second-person rule as written. Nothing here performs the approval: it is
an act a person takes, and the tool records who.

**Done when**
- [ ] The five plans are published in the development registry with the owner as approver.
- [ ] Production publication is by a second person, per QUA-04.

### DEC-22 · Decide the model route for practice in development

**Depends on** DEC-10 · **Blocks** structured-controller criterion 21 · **Settled** 2026-09-11

Provisionally Anthropic and `claude-sonnet-5` on 2026-09-08, chosen without incurring cost. Settled
on 2026-09-11 by the repository owner, who authorised the spend and chose the key already in the
local environment. The route for practice in development is OpenAI, model `gpt-5.5`:

```text
PREPEET_LLM_PROVIDER=openai
PREPEET_LLM_MODEL=gpt-5.5
PREPEET_LLM_API_KEY=<the key already in .env>
PREPEET_LLM_TIMEOUT_SECONDS=25
PREPEET_CONTROLLER_STAGE=structured-practice
```

One route serves both the interviewer and the evaluation stages, which is DEC-23's
`deployment-default`. The interviewer caps its answer at 200 output tokens and gives up after its
own budget, so the model had to answer inside that without spending it on reasoning; measured
against the live API it returns a greeting and a first question in about two and a half seconds and
finishes rather than truncating.

Configuring this uncovered a defect that would have made any OpenAI route unusable. Both call sites
sent `max_tokens`, which current OpenAI models refuse outright, and the refusal classified as
`invalid_input` so the failure named the request rather than the parameter. Fixed in `output_cap`,
which keys the field name on the provider because the local servers speaking the same API kept the
old name.

**Done when**
- [ ] The suite has run against the route and its record verifies (`make controller-readiness`).
- [ ] Terms reviewed before production, per DEC-10.

**Open against this route.** The assessment stage falls back to `aggregate-1` with
`provider_unavailable` and the transport message `Connection error.`, deterministically, while the
evidence stage on the same route in the same session succeeds. Bands are therefore still placed by
the ratio arithmetic rather than against anchors. Not yet root-caused; the stage behaved correctly
in refusing to publish a band it could not obtain.

---

### DEC-23 · Decide how an evaluation stage names the model route it uses

**Depends on** DEC-10, DEC-22 · **Blocks** EVL-01, EVL-02 · **Provisional** 2026-09-10

Made by Claude to unblock. The pinned model policy names a route per stage and carries no credential
and no host, so the deployment has to supply what a name means. Two decisions were needed: what the
default name is, and where its configuration lives.

The default route is `deployment-default`, and it reads the same `PREPEET_LLM_*` variables the
interviewer reads. A deployment that configured a model for the interview has configured one for
evaluation, which is the behaviour somebody setting this up locally expects, and one that configured
nothing runs the deterministic floors at no cost. Any other route named in a policy is configured
under `PREPEET_MODEL_ROUTE_<NAME>_` with the same variable names, so adding a route is configuration
rather than code.

The alternative, a separate variable set per stage from the start, was rejected for the practice
case: it makes the first local run a configuration exercise, and the product is a practice tool
first. A deployment that wants the interview and the evaluation on different models names a second
route in its policy and configures it; nothing about the shape has to change.

**Done when**
- [x] The default route reads the interviewer's variables and an unconfigured deployment runs the floors.
- [x] A named route is configured under its own prefix, with the same variable names.
- [ ] Production names routes explicitly rather than relying on the default, per DEC-10's region terms.

**Spec** [model-backed-evaluation.md](../../architecture/model-backed-evaluation.md)

---

### DEC-24 · Decide what a cost unit is

**Depends on** DEC-10 · **Blocks** EVL-07 · **Provisional** 2026-09-10

Made by Claude to unblock. Stage budgets are denominated in the cost units the RPC contract reports,
and nothing said what one was. Without an answer the budgets were uncheckable: every model stage
would report zero and every budget would be infinite.

A cost unit is one thousand tokens, input and output together, rounded up. It is provider-neutral,
it is derived from a number every provider reports, and it is one number in one place
(`ModelResponse.cost_units`), so changing it is a policy change rather than an archaeology. It is
deliberately not money: prices differ per provider and per model and change without notice, and a
budget denominated in money would be wrong the day after it was written.

What this does not do is price a session. Turning units into money is a billing question with its
own rate table per route, and BIL owns it.

A route that reports no usage counts zero units, and the result carries `USAGE_UNREPORTED`. That is
the honest reading: a route that will not say what it spent has not spent nothing, and a budget it
cannot be held to is a fact an operator should see rather than a number that looks fine.

**Done when**
- [x] Cost units are computed in one place from reported tokens.
- [x] Unreported usage is a warning rather than a zero.
- [ ] The units-to-money rate per route is decided with BIL before a paid deployment.

**Spec** [model-backed-evaluation.md](../../architecture/model-backed-evaluation.md) · [ADR-0019](../../architecture/decisions/0019-model-providers-routing-and-budgets.md)

---

### DEC-25 · Decide what a confirmed email address is required for

**Depends on** IAM-04 · **Blocks** nothing · **Settled** 2026-09-11

A security review found that `email_verified` was recorded at registration, reported to the client
and consulted by nothing. Password registration created an unverified account, authentication granted
the full bundle, and an organisation registration granted owner authority, so an address nobody had
proved reachable could invite candidates, change a colleague's role and publish the rubric other
people are judged against.

The defect was not the absence of a control. It was the absence of a decision: an unenforced control
and a deliberate choice to allow this look identical from the code, and neither the authorization
model nor the product requirements said which it was.

**The policy is that verification gates what reaches somebody else.**

An unverified address may sign in, practise, read, and manage its own data. Practice is the person's
own rehearsal and withholding it would punish them for an email that has not arrived yet; refusing
reads would leave a new member staring at a workspace they belong to and cannot see, which is a
confusing way to ask somebody to check their inbox.

An unverified address may not take an action whose cost falls on somebody else. Creating or changing
a campaign, issuing or revoking an invitation, recording a review, resolving an appeal, drafting or
publishing a rubric or plan, changing members, settings, integrations or retention. Thirteen
capabilities, each declaring `verified: true` in the catalogue rather than the rule being inferred
from a name at decision time.

Two properties are held by test rather than by review. Every tenant capability that changes
something declares it, and every one that only reads does not, checked against the whole catalogue so
the next capability added cannot quietly land on the wrong side. And the decision reads the flag from
the session's own row, joined onto a read that already happens, so the policy costs no extra query.

**Done when**
- [x] The policy is declared per capability and enforced in the one decision path.
- [x] Reading and practising are unaffected, and both are held by test.
- [x] The interface offers a visible way to resend the verification email. `/resend-verification`
      is the public route, reachable from a dead link, and every signed-in page carries a standing
      notice that sends a fresh link to the address already in the session. What is still open is
      the narrower case the box was written for: a refusal on a specific capability answers
      `FORBIDDEN` without naming verification as the reason, so the notice above it is the only
      thing connecting the two.

**Spec** [authorization-model.md](../../architecture/authorization-model.md)

---

### DEC-26 · Decide whether registration asks for the password twice

**Depends on** IAM-02 · **Blocks** nothing · **Settled** 2026-09-12

`screens/register.html` asks for the password once and puts a show and hide button inside the field.
That is the current guidance rather than an oversight: NIST SP 800-63B asks for a reveal and says it
may remove the need for a second entry, on the reasoning that a confirmation is a tax on everybody
who typed it correctly, and that the person it is meant to protect has just been given a way to read
what they typed.

The repository owner asked for the confirmation anyway, and it is the right call for this one screen.

**Registration asks twice. Every other password entry asks once, with a reveal.**

Registration is the only password entry with nothing behind it to catch a typo. Sign-in is checked
against a stored hash and refuses immediately. A reset already asks twice and has the link in the
inbox as a second chance. Registration has neither: the account is created with whatever was typed,
the screen says to check the inbox, and the mistake does not surface until a sign-in fails for a
password nobody ever saw. The recovery from that is a password reset for an address that may not be
verified yet, which is a bad first hour with the product.

The confirmation is a browser-side check and nothing more. It is not in the contract, the server is
not told about it, and the request body carries one password. A second copy in the body would be a
second copy in every proxy log and error report the request passes through, to check something the
browser has already checked.

The reveal is not replaced by it. It ships on both fields here and on the reset screen, which was
also missing it: the prototype draws one on every password input and only sign-in had been ported.

**Done when**
- [x] The rule is in the shared schema rather than in the form, so a component cannot disagree with it.
- [x] A mismatch is reported against the confirmation, which is the field to change.
- [x] The reveal names the field it reveals, so two on one screen are told apart by ear.
- [x] The confirmation never reaches the server, held by test.

**Spec** [screens/register.html](../../../screens/register.html)

---

### DEC-27 · Choose the production email provider

**Depends on** DEC-01, INT-01 · **Blocks** INT-01's delivery-status box · **Provisional** 2026-09-12

Nothing sends mail in production today. `platform/email` speaks SMTP and `PREPEET_SMTP_ADDRESS` is
empty outside the local stack, so verification, recovery, invitations and results notices are built,
queued, drained and delivered to Mailpit and nowhere else.

**Amazon SES in `eu-west-2`, over its SMTP endpoint, is the recommendation.**

ADR-0001 put the deployment in AWS London with an in-region residency commitment, and SES is the one
option that does not add a processor outside that boundary: `email-smtp.eu-west-2.amazonaws.com` is
in the same region as the database the message was composed from. Credentials are IAM-derived rather
than a shared password held by a third party, bounce and complaint feedback arrives as SES event
destinations on SNS, which is where `bounced_at` and `complained_at` have been waiting since 0009,
and at roughly $0.10 per thousand it is the cheapest of the credible options by an order of
magnitude.

What it costs is deliverability work that a specialist provider does for you. A new SES identity
starts in the sandbox at 200 messages a day and one a second, sending only to verified addresses, and
leaving it is an application with a written description of what is being sent. Reputation is then
yours to manage: DKIM, SPF and a DMARC policy on the sending domain, a custom MAIL FROM, a dedicated
IP only once volume justifies one, and attention to the bounce rate before a provider notices it.

The alternatives, and why not: Postmark and Resend have materially better defaults for transactional
mail and simpler event webhooks, and both are a processor outside the residency boundary, which is a
sub-processor disclosure under DEC-11 for a message body that is a link and a name. SendGrid and
Mailgun are the same trade with a worse shared-IP reputation. A self-hosted relay is not a candidate:
running a sender nobody blocks is a full-time job, and this product's mail is the sign-in path.

None of this is reversible-by-accident. All four speak SMTP, `platform/email` was written for that
reason, and switching is a change to four environment variables.

**Provisional because it spends money and names a sub-processor**, neither of which is mine to
decide. What is not provisional is the shape: the transport is SMTP whoever wins.

**Done when**
- [ ] The owner accepts the provider and the spend.
- [ ] The sending domain has DKIM, SPF and a DMARC policy, and production access is granted.
- [ ] Bounce and complaint feedback reaches `bounced_at` and `complained_at`, closing INT-01's
      first box.
- [ ] A staging identity exists, so the path is exercised before a candidate is the first real send.

**Spec** [17-integrations.md](17-integrations.md)

---

### DEC-28 · Decide how long an emailed proof lives, and who says so

**Depends on** IAM-02 · **Blocks** nothing · **Settled** 2026-09-12

Four emails carry a proof: a verification link, a reset link, a magic link and a one-time code. Three
things state how long each lasts. The email says it, the screen that asks for it says it, and the
screen somebody lands on when it has expired says it. They did not agree.

`screens/forgot-password.html` and `screens/auth-expired.html` say reset links last 60 minutes. The
server issues 30. The registration banner said an hour for a verification link that also lasts 30,
and the expired screen explained that "an hour-old link is a much smaller problem than a permanent
one" on a screen reached from four flows whose shortest window is ten minutes.

This was found the way it would be found in production. A registration at 12:44 produced a token
expiring at 13:14, the link was opened at about 13:31, and the screen said it had expired. The email
had said 30 minutes and was right. The screen had said an hour and was wrong, and the screen is what
somebody reads while working out whether they were too slow.

**The server's constants are the authority, and the browser mirrors them in one place.**

The windows are `verifyTTL` 30, `resetTTL` 30, `magicTTL` 15 and `otpTTL` 10 minutes, in
`internal/identity/flows.go`. A sign-in proof is shorter than a verification proof because it grants
more: a magic link opens the account, a verification link only confirms that an address is reachable.

The prototype's 60 minutes is superseded rather than ported. Halving the window halves the exposure
of a forwarded message or a shared mailbox, which is the threat the prototype's own copy names, and
nobody in testing has needed longer than half an hour to open an email. The contract does not carry
these numbers, so the browser repeats them in `features/auth/lifetimes.ts` and a test reads the Go
source and fails naming both values.

**Done when**
- [x] One module owns the four windows in the browser, and five screens read it rather than writing
      a number.
- [x] A test pins each to the Go constant, and fails if a fifth is added that no screen knows about.
- [x] The expiry screen quotes the window of the flow the link came from, not one window for all.

**Spec** [04-identity-and-authorization.md](04-identity-and-authorization.md)

---

### DEC-29 · Decide when an interrupted question counts as a coverage opportunity

**Depends on** ICT-11, ICT-12 · **Blocks** nothing · **Provisional** 2026-11-30

Coverage used to record an opportunity the moment a question was accepted. Acceptance is the
authorization to speak, not proof anybody heard, so a voice that failed left the ledger saying the
candidate had a chance they never had, and the scheduler stopped owing it to them. An opportunity is
now held as `proposed` against its directive and recorded only when speech is reported. That leaves
one case to decide: a question the candidate cut off.

**Only a question spoken in full is an opportunity. An interrupted one leaves the item owed.**

The practice review names interruption beside a speech failure as the case to stop counting, and the
error is cheaper this way round. Counting a half-heard question costs the candidate a chance the
record says they had, which evaluation then reads as something they chose not to say. Not counting
it costs, at worst, the question again.

What it costs is real: somebody who talks over a question because they already know where it is
going has answered it, and the scheduler will still ask for that item. With barge-in on, that may
happen often enough to sound like an interviewer that did not listen.

**Provisional because the better rule needs evidence this repository does not have yet**: how often
candidates interrupt to answer rather than to ask for a repeat. If live sessions show the first is
common, the likely refinement is to count an interrupted question once the candidate's next answer
closes, rather than at the interruption.

**Done when**
- [x] An accepted question is not an opportunity until it is reported spoken, held by test.
- [x] An interrupted question leaves its item owed, held by test.
- [x] An authorized question the interview never delivered is closed as unreached.
- [ ] Interruption reasons are measured in live practice sessions, and this is settled or revised.

**Spec** [practice-implementation-review-2026-09-28.md](../practice-implementation-review-2026-09-28.md)

---

### DEC-30 · Decide what a model may write in a suggested answer rewrite

**Depends on** PRC-02, EVL-07 · **Blocks** nothing · **Provisional** 2026-12-01

practice-mode.md says a suggested rewrite never invents a candidate fact, and that missing evidence
uses placeholders or questions. coaching-2 keeps that by construction: it can only stack quotes and
two fixed questions. The review asked for a semantic rewrite behind fact-preservation validation,
which needs a model, and a model that may write sentences can invent one.

**A model writes in the floor's vocabulary and nothing else: exact runs of the candidate's words
from that answer, and bracketed questions with no figures.** It chooses which sentences belong,
orders them, and writes the questions. `ValidateCoaching`, the gate the floor already passes, holds
every answer on every read, and an answer that fails keeps the floor's rewrite. The other answers
keep the model's. The rewrite is asked for once per session and stored with its provenance, because
a model asked twice answers twice. It is never shown without passing the gate.

What it costs: a rewrite with no connecting words reads as fragments in a better order rather than
as prose. Allowing connectives would need a closed list a validator can check, and every word on it
is a place a claim could hide ("so", "which doubled").

**Provisional because no route is proposed, and proposing one is not this change's to do.** The
policy that routes coaching exists only as a test fixture
(`services/intelligence/tests/fixtures/policy/practice-default@2.1.0.json`). Placing it in
`artifacts-proposed` makes it a governed input: the harness records proposed policies by digest, so
the committed report must be regenerated, and its results digest moves with its inputs. Every
publication record quotes the digest of the run it was approved against, so that regeneration would
leave all seven approvals pointing at a report that no longer exists. Updating them would be writing
approvals nobody gave. And the harness grades nothing a rewrite does, so the fresh report would cover
the policy's bytes without measuring its effect. Until someone proposes it, re-approves against a
fresh report, and the harness can grade a rewrite, every session pins a policy with no coaching
route, never asks a model, and shows coaching-2 exactly as before.

**Done when**
- [x] A model rewrite reaches the candidate only through `ValidateCoaching`, per answer, held by test.
- [x] Sessions whose policy routes no coaching never call the plane and record nothing, held by test.
- [ ] The harness grades rewrites, the routed policy is proposed, and it is approved or revised
      against a fresh report alongside the records that report invalidates.
- [ ] Candidates' reading of fragment rewrites is observed, and connectives are allowed or refused
      on that evidence.

**Spec** [practice-mode.md](../../product/practice-mode.md) ·
[model-backed-evaluation.md](../../architecture/model-backed-evaluation.md)

---

### DEC-31 · Decide how a session's length is measured for the first-minute credit

**Depends on** DEC-16 · **Blocks** nothing · **Provisional** 2026-12-01

ADR-0014 says a screening session that ends within sixty seconds of starting is not invoiced, and
one that ends because our transport or agent failed is never invoiced. It does not say which clock
measures the sixty seconds, or how the platform tells our failure from anyone else's.

**The minute is the session's active time, the `duration_seconds` the session_completed event
already carries, and our failure is the `terminated` completion.** Active time is SES-05's one
definition of how long an interview ran: the span of its transcript, summed per connection epoch.
Using it means a reconnection window the candidate spent away is never what carries a session
past the minute, so a device that fails at once and never comes back is credited even though the
grace window ran on afterwards. `terminated` is the completion only a provider failure produces.
When both apply the interruption is the recorded reason, because it names the cause.

What it gives away. Silence after the last spoken segment is not counted, so a session in which
the candidate heard the first question and sat silent for two minutes reads as short and is
credited. That errs towards the tenant, which is the direction the ADR's rule already leans. A
session our transport broke and that then lapsed by grace expiry is billed, because the
`expired` completion cannot tell a transport fault from a candidate leaving; ADR-0014's promise
for that case is not yet kept. Wall-clock time from `in_progress` would count the silence but
would also count the grace window, which would bill exactly the immediate device failure the rule
was written for.

**Provisional because the transport fault case is open.** Keeping it needs the session to record
whose side its connection was lost on, and the seal to carry that into the completion; nothing
today records it.

**Done when**
- [x] A screening session ending `terminated`, or with under sixty seconds of active time, is
      credited exactly once however often its event is delivered, held by test against PostgreSQL.
- [ ] A session our transport broke is credited even when it ends by grace expiry.

**Spec** [ADR-0014](../../architecture/decisions/0014-billing-unit-and-quota-behaviour.md)

---

### DEC-32 · Decide what a refused screening consent leaves behind

**Depends on** SCR-02, DEC-11 · **Blocks** nothing · **Provisional** 2026-12-02

The screening start now refuses a candidate who declines, or leaves unanswered, a purpose the
campaign's disclosure marks required. Three things the brief does not settle had to be decided.

**A refused start writes nothing.** No acceptance, no decisions, no session, and no re-invitation
claimed. An acceptance row reads as agreement to the disclosure, and writing one beside a refusal
would put a record of consent next to the absence of it. The cost: the employer has no row saying
a candidate looked at the disclosure and said no. The invitation stays accepted and the candidate
can answer again, so nothing is lost that they cannot redo, but the refusal itself is not evidence
anyone can read. Recording it would need a separate refusal record rather than an acceptance.

**A disclosure must require at least one purpose.** One that requires nothing admits a candidate
who agreed to nothing, which is the state the gate exists to end. Which purpose that is, and its
wording, is the employer's and counsel's to write (TEN-06); the platform only refuses a disclosure
with none.

**A campaign opened before a disclosure was required admits nobody.** It has nothing to show and
nothing to gate on. Pins are immutable, so it cannot be given one; a recruiter opens a new campaign.
No employer runs screening yet, so this strands nothing real.

**Done when**
- [x] A required purpose refused or unanswered creates no session and writes nothing, held by test.
- [ ] Whether a refusal should be recorded for the employer is decided with legal, and recorded if so.

**Spec** [responsible-hiring.md](../../security/responsible-hiring.md) ·
[screen-mode.md](../../product/screen-mode.md)

---

### DEC-33 · Decide where a screening candidate reads the disclosure and whose words they agree to

**Depends on** SCR-02, SCR-05, WEB-03 · **Blocks** nothing · **Provisional** 2026-12-02

The candidate consent screen had to depart from what the prototype and the information
architecture draw, in three places.

**Consent is asked after accepting, not on the invitation page.** screens/invitation-accept.html
puts the consent boxes beside Accept. The invitation token is single use, and accepting is what
signs the candidate in, so a disclosure readable only by token would strand anyone who accepted and
then refreshed, came back later, or had the start refused. The disclosure is read as the signed-in
candidate (`GET /screening/disclosure`), with the same authority as the start. Accepting records
nothing about consent: the invitation page says so, and the acceptance and decisions are written
only when the start is admitted. The cost: an invitation can read as accepted for a candidate who
then consents to nothing.

**Every word a candidate agrees to comes from the pinned disclosure.** The prototype's consent
sentences were written into the screen. Each purpose now carries a `statement`, and a disclosure
without one is refused at parse, so the sentence a candidate ticks resolves by digest to the same
sentence forever; screen copy changes with every deploy, and the record says they agreed to the
document with that digest. Sections outside the ten required areas are refused for the same reason
as unknown fields. No disclosure had been published, so tightening the parse broke nothing. The
optional transcript-copy box the prototype pre-ticks is not carried over: nothing is pre-ticked,
and an optional purpose left unticked is sent as an explicit refusal.

**The landing lives where the email points.** The IA names `/invite/[token]`; invitation emails
link to `/screening/accept?token=`, so the page is there, with consent at
`/screening/consent?campaign=`. Both sit outside the practice shell, as WEB-03 requires. The
prototype's decline reasons are not carried over, because the decline endpoint takes none and a
reason "shared with the employer" is a data flow nobody has agreed.

**Done when**
- [x] The consent screen renders only the pinned disclosure's words, held by test.
- [ ] The IA's route name and the email link are reconciled in one direction.
- [ ] Whether a decline reason is collected, and who sees it, is decided with legal.

**Spec** [screen-mode.md](../../product/screen-mode.md) ·
[information-architecture.md](../../product/information-architecture.md)

---

### DEC-34 · Decide that a screening start ships with the screening live room

**Depends on** SES-02, SCR-02, ADR-0014 · **Blocks** nothing · **Provisional** 2026-12-02

The screening prepare screen reads the candidate's session, waits while it composes, checks
devices and takes adjustment requests. Its Start button is present and disabled, saying the
screening interview room is not open yet. That is deliberate rather than unfinished.

The start command already handles screening: it reserves the tenant's quota, moves the session to
connecting, opens epoch one and mints a join grant. Everything after it does not. Event ingest,
replay, resume, transcript and completion are all scoped to practice, so a screening session
started today would hold a reserved, billable start and a grant for a room the browser has no
screening route to use. ADR-0014 credits an early abandon only when a session completes, and this
one would sit in connecting until it expired. Wiring start alone would bill an employer for an
interview no candidate can sit.

So the start endpoint for screening and the live room's screening scope land together, in one
change. No campaign can open until a disclosure is published (TEN-06), so no candidate reaches this
button yet, and the disabled state costs nobody anything today.

**Landed together, 2026-12-02.** `POST /screening/sessions/{id}/start`, `/resume`, `/events` (both
directions) and `/complete` prove ownership with the owner-scoped read, then act under the
session's tenant, so the conversation and the seal are records the hiring team can read. The web
live room is written once and told which mode's routes to speak to (`practiceLive`,
`screeningLive`), and `/screening/session/[id]` opens it on screening's. The prepare screen's Start
is enabled once the microphone passes. Proven end to end against PostgreSQL: start reserves one
quota entry, ingest and replay round-trip, resume opens epoch two, and the seal is visible to the
tenant.

**Done when**
- [x] `POST /screening/sessions/{sessionId}/start` exists, owner-scoped, and the live room's
  ingest, replay, resume and completion accept a screening session under the same scope.
- [x] The prepare screen's Start is enabled and goes to the screening live route.

**Spec** [screen-mode.md](../../product/screen-mode.md) ·
[ADR-0014](../../architecture/decisions/0014-billing-unit-and-quota-behaviour.md)

---

### DEC-35 · Decide how data requests are recorded and answered before fulfilment is automated

**Depends on** SEC-07, DEC-15 · **Blocks** nothing · **Provisional** 2026-12-03

SEC-07's status surface depends on SEC-05 (export) and SEC-06 (deletion), neither built, and
retention-and-deletion.md approves no schedule. Building the surface had to settle three things.

**The request is recorded now, and fulfilment is manual.** A person files a request and sees it
move. A named operator does the work (assembling the export, running the deletion) and records each
step through `opsctl privacy`, with a note the person reads and, at the end, evidence they keep.
When SEC-05 and SEC-06 automate the work, they write the same events, and nothing the person sees
changes. The cost is that a request can sit at received until somebody works the queue. The queue
shows deadlines and flags overdue ones, but it pages nobody yet.

**The response window is thirty days, fixed at receipt.** That reads the one-month response period
data-protection law commonly sets as thirty days. It is provisional until legal approves a
schedule, and it is stored on each request so an approved change never moves a deadline somebody
was already given.

**It is a module and schema of its own.** ADR-0002 gives each module its own schema; the list it
names describes the modules of the time, as `notification` already showed. `privacy` owns the
request and its progress, and fulfilment will read other modules through their ports. The
ownership test declares the schema.

**Done when**
- [ ] Legal approves the response window, and the stored deadline follows it.
- [x] An overdue request alerts somebody rather than waiting to be noticed in the queue.

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md)

---

### DEC-36 · Decide how a data export is made, delivered and bounded

**Depends on** SEC-05, DEC-35, ADR-0020 · **Blocks** nothing · **Provisional** 2026-12-03

**It is assembled when it is asked for.** The API composes every module's own read, as the person,
and stores the result as the request's answer. That answer counts as completed with no operator
step, and its digest is the evidence. If any section fails, nothing is stored and the request
waits on the privacy queue (DEC-35). A copy produced at once beats a queue nobody may be watching,
and a partial copy presented as complete would be worse than none.

**It is delivered through the person's own session and kept for seven days.** No link works for
whoever holds it, and nothing is emailed. Seven days is long enough to come back for it, and short
enough that a full copy of somebody's data does not wait around. After that `opsctl privacy purge`
empties it. The window is provisional, like DEC-35's.

**A screening evaluation goes no further than the candidate's own result page.** ADR-0020 sets what
a candidate sees of a hiring evaluation per jurisdiction, and the export applies it through the same
function the result page does. A data-subject request may entitle the person to more. That is a
legal question this decision leaves open rather than answering it either way.

**Original files and audio are pointed to, not included.** The copy lists each document with its
digest and says where to download it; audio is on request. Both would make the copy large enough to
need object storage and a signed link. That is a different delivery, and it can follow.

**Done when**
- [ ] Legal confirms the retention window and what a data request must include of a screening evaluation.
- [ ] Original files and audio are either included or their absence is approved.

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md) ·
[ADR-0020](../../architecture/decisions/0020-screening-disclosure-access-and-appeal.md)

---

### DEC-37 · Decide how one practice session is deleted without losing progress

**Depends on** SEC-06, PRG-01, IAM-06 · **Blocks** nothing · **Provisional** 2026-12-03

Deleting everything takes progression with it, because progression is derived from practice
sessions. Most people who want something gone want one session gone and their progress tracker
kept. So the narrower deletion comes first, and these are its choices.

**What goes is the session and everything derived from it.** That means its retakes, transcript,
recording, evaluation, the competency readings and requirement outcomes it produced, any readiness
snapshot resting on one of those readings, and any goal milestone it earned. A trend kept from a
deleted session would still be data built from it.

**Recalculation is the reads that already exist.** Nothing writes a new figure. Goal progress,
skills, the delivery baseline and cadence are derived on read from what remains. A milestone the
remaining sessions still reach is earned again from them, dated by them, which is the true history
once the session is gone. Goals stay, because the candidate set them. Readiness snapshots resting
on a deleted reading are removed whole; nothing in production writes snapshots yet, so there is
nothing to rewrite in their place.

**The append-only guards are lifted in one place.** Twelve of these tables refuse DELETE and force
row-level security on their owner. A `SECURITY DEFINER` function, owned by the role that owns them,
turns the named triggers and the forcing off, deletes exactly the rows named, and restores both
before it returns, inside the caller's transaction. The candidate's own scope is its authority. The
locks it takes keep every other writer out meanwhile, so nothing ever sees an unguarded table. The
cost is that those tables are locked for the length of one deletion (bounded by a three-second lock
timeout). The alternative, per-table erasure policies and trigger exceptions, is the change to make
if that is ever felt. The test database's migrator is a superuser, so the tests prove the trigger
handling but cannot prove the row-level-security lift; that half rests on the function's own
reasoning until a non-superuser test database exists.

**It needs a recent sign-in, and it refuses busy sessions.** The catalogue's
`candidate.practice.delete_own` asks for step-up, which the deletion meets with the step-up prompt
(IAM-04's note): an emailed code or a password, then the deletion goes ahead. A session that is running, or being composed, sealed or
evaluated, is refused, because whatever is working on it would write into it afterwards.

**Files follow through the outbox.** The rows and the event share one transaction. The worker
deletes the session's storage prefix and lists it empty before acknowledging, and retries until it
does.

**Done when**
- [ ] The row-level-security lift is proven against a database whose migrator is not a superuser.
- [x] A step-up prompt in the web app replaces "sign in again".

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md) ·
[authorization-model.md](../../architecture/authorization-model.md)

---

### DEC-38 · Decide what a whole-person deletion erases before DEC-15 is settled

**Depends on** SEC-06, DEC-15, DEC-35, DEC-37 · **Blocks** nothing · **Provisional** 2026-12-03

A deletion request touches 74 tables, and 25 migrations refuse deletion by design. Which of those a
person may have erased is DEC-15's legal decision and is not made. The owner chose to build the
workflow now for the part nobody disputes.

**What is erased is the person's own practice.** That means every practice session and what was
derived from it, goals, requirements, personalisation, readiness, the profile, extracted facts, the
person's stored files, and data export copies. No employer holds any of it, no decision rests on it,
and nothing obliges us to keep it. Documents are marked deleted rather than destroyed, because
migration 0017 keeps a document row so a digest something pinned stays answerable. Their files and
extracted facts, which are the content, go.

**What is kept is said to be kept.** Screening interviews stay, as an employer's hiring record; the
person is told to ask that employer. Consent and disclosure records stay, as evidence (SEC-04's
third box). The audit trail stays, with identifiers only. The account stays, because those records
point at it and erasing it is a closure DEC-15 has to define. Backups expire on their schedule
rather than being edited. The request is answered "partly completed" for that reason, every time.

**An operator plans, then erases, and the database enforces the order.** A plan is stored and
reviewed before anything irreversible happens. The erasure function refuses without a planned
deletion and a freeze. While frozen, triggers refuse new practice rows for the person. Each step is
recorded so a rerun resumes rather than repeats. Fulfilment stays an operator's act (DEC-35)
because the erasure is irreversible and the plan deserves a reader.

**The freeze is read under the person's own scope.** That is the scope every practice write already
runs in, since the practice tables admit a row only under the candidate's own `app.user_id`. A
writer that bypassed that scope could not have written a practice row at all.

**Done when**
- [ ] DEC-15 decides what of a person's screening data and account a deletion may erase, and the
  workflow is widened to it.
- [x] An erasure request alerts the privacy team rather than waiting in the queue.

**Spec** [retention-and-deletion.md](../../security/retention-and-deletion.md)

---

### DEC-39 · Decide the provisional role standards readiness is measured against

**Depends on** PRG-02, CAT-01, QUA-04 · **Blocks** PRG-02's first box in production · **Provisional** 2026-12-03

Readiness was computed by nothing because no role standard existed to pin. Writing one requires a
target band per competency per role, which is a product judgement about what "ready" means for a
nurse, a teacher or an account executive. Nobody has made that judgement, and the code could not
wait for it without leaving readiness dark.

**One standard per catalogue role, every competency at solid.** Each standard requires exactly the
competencies its role is evaluated on, derived the way evaluation derives them, and targets
`solid`: the rubric's middle band, the first that says the evidence mostly supports the
competency. A single target across roles is deliberately uninformed rather than invented, because
the readiness card shows per-competency outcomes rather than a figure, so a target that is too low
for one role is visible on its face and is corrected by a new version, not migrated.

**Practice only.** Readiness is computed when a practice evaluation lands and when a practice
session is deleted, and never for a screening. On a screening it would be a hiring signal, and no
decision gives an employer one.

**Only the roles a candidate practised.** A standard is answered when the candidate's history holds
a reading of one of its competencies, so a backend engineer sees a backend card and not seven
unassessed cards for roles they never chose.

**The standards wait in `artifacts-proposed`.** A person has to approve them, and the publication
policy has to say what evidence a role standard needs. Today `role_standard` is neither a material
change type nor report-exempt, so the gate asks for an evaluation report the harness cannot
produce for one, which is the catalogue's position exactly.

**The policy exempts it from the report, and the owner made that call.** Publication policy 1.1.0
lists `role_standard` as report-exempt beside `consent`: a standard judges no transcript and
changes no evaluation result, it only reads the observations evaluation already produced. The
approver and rollback rules still apply, so the standards still need a person who is not their
author.

**Done when**
- [x] The publication policy states what a role standard needs to publish.
- [ ] A person other than their author approves the eight standards, or replaces their targets.
- [ ] The targets are reviewed per role by somebody who hires for it.

**Spec** [practice-mode.md](../../product/practice-mode.md)

---

### DEC-40 · Decide what ending an interview whose interviewer has gone records

**Depends on** DEC-06, RTC-07 · **Blocks** RTC-07's second box for screening · **Provisional** 2026-12-04

The live room now notices when the interviewer has been out of the room for longer than
ADR-0012's twenty-second blip, says so, stops the clock, and records `connection.degraded` with
the interviewer marked absent. A candidate in that state who ends the interview was, until now,
sealed as `candidate`: the record said they chose to stop, and whatever the plan never asked read
as their doing.

**In practice, the ending is sealed as `provider_failure`.** When the candidate's own completion
lands and the last health reading at or before their final cursor says the interviewer was absent,
the seal records `provider_failure` with the candidate as the actor. They pressed end; the system
is why. The completion screen already words that ending as a break on our side, and the live
banner tells a practice candidate before they press it.

**In screening, the reading does not change the seal yet.** The reading is the browser's, which
is the candidate's word. In practice that word only shapes their own record. In screening it would
decide how a recruiter sees the ending and what re-invitation it might earn, and that wants
corroboration from the server's side of the room (the agent's own activity, or the SFU's
participant list) before it counts. Until that exists the screening banner promises nothing
about how the ending is recorded, and the absence events are in the timeline for a reviewer to
see.

**Done when**
- [x] A practice ending under an absent interviewer is sealed as `provider_failure`, at the final cursor.
- [ ] The server corroborates an absence independently of the browser, and screening adopts the same rule.
- [ ] The owner confirms or replaces this position.

**Spec** [0012-livekit-carries-live-voice.md](../../architecture/decisions/0012-livekit-carries-live-voice.md)

---

### DEC-41 · Decide who may take part in the engine comparison, and what its sessions count for

**Depends on** ADR-0012, ADR-0019 · **Blocks** ICT-21 · **Provisional** 2026-12-05

ICT-21 sends real voices to a native speech-to-speech engine that the controller does not govern.
Two questions have to be settled before anyone speaks to it: whose voice may go to that vendor, and
whether an interview the controller did not run may shape a candidate's record.

**Participants are people who opted into the study, never candidates in the ordinary flow.** Until
the vendor's terms are on file beside ADR-0019 (zero retention, no training, UK or EU processing, a
compatible processing agreement), the native arm runs only with the owner and team members who
consent in writing. Students join only once those terms are recorded. The composed arm's providers
have the same open item in ADR-0019, so the same gate applies to student sessions on both arms.

**Study sessions are sealed and receipted, but do not count.** Their results do not enter skills,
progression, goals or readiness, on either arm, so the comparison never changes a person's record
and an ungoverned interview never becomes evidence. Their recordings and transcripts follow the
practice retention schedule and are deletable on request like any other.

Screening is excluded entirely. Nothing in this study runs under employer authority.

**Done when**
- [ ] The study's consent wording and the exclusion from progression are implemented and tested.
- [ ] The owner confirms or replaces this position.

**Exclusion built, consent wording not, 2026-12-05.** Enrolment is an operator act that must
name where the written consent is kept, and every study session, on either arm, is kept out of the
competency history and personal requirements (ICT-21's enrolment note says how). Readiness, goals
and practice cadence all read that history, so they follow. The first box stays open for the consent
wording itself: what a participant reads and signs is not yet written, and nobody should be
enrolled until it is.

**Spec** [ADR-0012](../../architecture/decisions/0012-livekit-carries-live-voice.md) ·
[data-classification.md](../../security/data-classification.md)
