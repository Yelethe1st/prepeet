# Epic PRG — Skills, progression, goals and readiness

**Phase 3** · **Workstream** Go, Python, Web

Longitudinal candidate value. Observations are append-only and carry the rubric or personal-criterion
version that produced them, so a change never silently rewrites a candidate's history. Roles, formats,
rubrics, and criteria are not averaged together just because they produced numbers.

---

### PRG-01 · Store append-only competency observations with rubric provenance

**Depends on** EVL-05 · **Blocks** PRG-02, ART-07

Every observation records its evidence, its rubric version and when it was made. Nothing is updated in
place.

**Done when**
- [x] Observations are append-only; a correction adds a record rather than editing one.
- [x] Each observation carries the rubric and calibration version that produced it.
- [x] Re-evaluation under a new rubric is representable without destroying the earlier view.

**Done.** progression.observations is the new context's first table: one row per evaluated
competency per evaluation, projected in the worker from evaluation.completed.v1 (composed with
the review_ready transition; both idempotent, so a redelivery converges - proven with three
appends leaving exactly one history). Append-only is a trigger, attacked with UPDATE and DELETE
from inside the owner's scope; a correction is a new row whose supersedes names its predecessor,
and the predecessor is proven unchanged.

Provenance is the full pin: rubric reference, version and digest, aggregation and extraction
versions, model and policy versions (the honest none at today's floor - "calibration version"
resolves to the rubric version until QUA-03 exists) ride every row, so any historical point on a
future chart reconstructs against exactly what judged it. Re-evaluation is structural: a second
evaluation of the same session and competency under rubric 2.0.0 adds its reading beside the
1.1.0 one, both readable, ordered, the earlier untouched. Unassessed observations are stored
too, deliberately: a chart that dropped them would read silence as decline. The history read
model and the progression screens are PRG-02 and PRG-03's.

**Spec** [domain-model.md](../../architecture/domain-model.md)

---

### PRG-02 · Compute readiness against a pinned role standard

**Depends on** PRG-01, CAT-01 · **Blocks** PRG-04

Readiness is measured against a specific, versioned role standard — never a floating average across
incomparable roles.

**Done when**
- [ ] Readiness names the role standard and version it was computed against.
- [ ] Progression is grouped by role and discipline, and incomparable roles are never averaged.
- [ ] Assessed and unassessed competencies stay visibly distinct.

**Done as a calculation and a read model. Nothing is wired to it yet, and the last section says why.**

`progression.readiness_snapshots` and `progression.readiness_competencies` are migration 0046's two
tables, and the calculation above them is pure: `Compute` takes one pinned standard and the
candidate's history and answers one readiness. The pin travels inside the answer rather than beside
it, so a figure cannot be produced or stored without the reference, version and digest that produced
it. `ParseStandard` refuses a standard that cannot name itself, `Compute` refuses one built by hand
that cannot, and the schema refuses the row. Each of the three was proven by removing it and watching
its own named test fail.

Two roles are two answers at every layer. `ComputeAll` returns a list ordered by discipline then role
and refuses two standards claiming one role, because ambiguity about which answer belongs to a role
is how averaging starts. There is no function that combines two readinesses, no column that could
hold a combined figure and no table for one, so incomparable roles cannot be averaged for want of
anywhere to put the average. The test that matters is the unglamorous one: a backend engineer's
strong systems-design reading does not answer an engineering manager's standard, though both are
software engineering. Comparability includes the rubric, per the evaluation spec, so a reading
produced under another rubric reference is reported as incomparable rather than counted.

Assessed and unassessed are mirror shapes rather than a flag. An unassessed requirement carries no
band, no resolving observation and no date, and must state why: `never_observed`, `not_assessed`,
`incomparable_rubric` or `incomparable_band`, because a competency that has never come up asks for a
different next session from one measured under a rubric this standard cannot be compared with. Four
CHECK constraints hold the mirror in both directions, so a met requirement with no reading is refused
as firmly as an unassessed one wearing a band.

The met, below and unassessed totals are deliberately not stored. A count beside the rows it
summarises is a count that can stop agreeing with them, and the disagreement that would matter here
is exactly the invisible one, an unmeasured competency shown as a pass. They are derived from the
requirement rows when a readiness is computed and again when one is read back, by the same function.
The first attempt did store them, with a CHECK that they summed to the requirement count; writing the
attack showed that check passing while the lie went through, which is how the column came out.

Recomputation converges instead of accumulating. A snapshot's identity is a digest of the pin and
every resolved requirement, so an unchanged answer is the row already written and a changed answer
appends beside it, which makes the history a record of what changed rather than of how often somebody
looked. Append-only by trigger, attacked with UPDATE and DELETE from inside the owner's scope.
Row-level security attacked from a second tenant, aimed at a snapshot id known to exist under the
first: zero rows for the snapshot, zero for its requirements, and nothing from the store; the same
for a second practice candidate. Sixteen guards in all were broken deliberately and each failed a
named test before being restored.

**What is not wired.** No `role_standard` artifact has been published: `services/intelligence/artifacts`
holds none and was outside this change, so the document shape is defined and parsed here but nothing
resolves one yet. `contentctl` does not validate the type, no worker route computes a readiness when
an evaluation publishes, and `GET /api/v1/me/readiness` remains only in the contract. The boxes above
are ticked for the calculation, the schema and the read model, which is what this ticket owns. A
candidate cannot see readiness until PRG-04 builds the screen, and nothing will populate it until a
standard exists to pin.

**Library-only sweep, 2026-12-01.** Unticked. `Compute`, `ComputeAll`, `ParseStandard` and the store's
`SaveReadiness` have no caller in `cmd/api` or `cmd/worker`, and no role standard is published, so
no readiness is ever computed or stored. `/me/progression/readiness` therefore always answers an
empty list, and the dashboard's role cards never render outside tests. The boxes describe readiness
the product does not produce; they are ticked again when a standard is published and something
computes readiness from an evaluation.

**Wired, 2026-12-03. Still unticked, waiting on one approval.** The worker now computes readiness
whenever the history changes: after a practice evaluation's observations are appended, and after a
practice session is deleted, so the answer is always what the remaining history supports. It
recomputes from the whole history rather than folding in the event, so a redelivery converges on
the snapshot already stored. Standards are resolved through the registry's pointer, so a rollback
moves readiness with it, and a draft is never measured against. Only standards whose competencies
the candidate has a reading of are answered (DEC-39), and screenings compute nothing. `contentctl`
validates `role_standard` with the calculation's own check, and a test holds every standard to its
catalogue role's competencies and its rubric's band scale. Eight provisional standards, one per
catalogue role, wait in `artifacts-proposed/role_standard` for a person's approval (DEC-39); the
publication policy exempts them from the evaluation report. The boxes are ticked the day they publish, because until then production
computes nothing.

**Spec** [practice-mode.md](../../product/practice-mode.md)

---

### PRG-03 · Build goals, milestones and practice cadence

**Depends on** PRG-02, WEB-04 · **Blocks** PRC-04

Targets a candidate sets, milestones they pass, and a cadence that encourages practice without becoming
punitive.

**Done when**
- [x] A goal can be created from a gap, a drill or a competency, and tracks real progress.
- [x] Streaks encourage without shaming, and losing one is not framed as a failure.
- [x] Goal state survives a rubric version change.

**Done in the domain and the schema. There is no goals screen, and the last paragraph says why.**

`progression.goals` and `progression.goal_milestones` are migration 0051. Origin is a column with
three values, so a goal raised from a readiness gap, one adopted from a drill and one chosen
outright are different stories a screen can tell rather than the same row. Progress is derived from
the same observations readiness reads, by the same rule for choosing a reading, so a goal and a
readiness view cannot disagree about one competency; a goal with no reading is `not_started` with a
reason, never a zero.

Surviving a rubric version change is why a goal pins its own band scale and rubric reference at
creation. A version bump inside one reference is the same measurement restated and keeps counting. A
different reference measures something else and is reported as incomparable, which is neither a
reset nor a silent substitution. Milestones are the durable half: append-only, one per band, each
naming the observation and the rubric version that earned it, so a later publication cannot take
away what somebody already did. Attacked by editing a goal's competency, which the trigger refuses,
because a goal whose subject moved would re-date every milestone under it.

Cadence is derived from the observation history and stored nowhere. There is no streak column, no
missed count, no target and no last-nagged-at, and the `Cadence` type has no field that counts
something the candidate did not do, so nothing above it can render a reproach. It is weekly rather
than daily, and by week rather than by session, because a daily streak punishes an ordinary life and
counting sessions rewards cramming. The week in progress never ends a run: a Monday morning with
nothing done yet leaves last week's standing. A lapsed run reads as resting, with the longest run
kept, and a candidate who has never practised is not resting, because resting implies something to
rest from.

`progression.goals` has no tenant column and one policy keyed to the person, so no employer
authority reaches a goal. Proven by attacking with the owner's own user id and a tenant set, which
is the only version of that attack that tests the tenant clause: the first version set the tenant
alone, was refused by the candidate clause, and passed with the tenant clause deleted. Thirteen
guards in all were removed one at a time and each failed a named test before being restored.

**What was not wired.** When this landed there was no goals screen and no endpoint. Both exist now:
`/me/goals` creates and tracks goals and the goals page renders them, so the first and third boxes
describe the product. Nothing calls `TrackGoals` on a schedule, so milestones accrue when the goals
are read rather than when an evaluation publishes.

**Library-only sweep, 2026-12-01.** The second box is unticked. `PracticeCadence` has no production caller, no
endpoint serves a cadence, and the goals screen deliberately shows no streak, so the weekly cadence
described above exists only in the domain.

**Served and shown, 2026-12-03.** `GET /me/practice/cadence` serves the cadence, and the goals page
leads with it (`features/goals/CadenceCard.tsx`): weeks in a row, the longest run, weeks practised,
and the days practised in the last seven, as the prototype draws them. The domain gained
`LastSevenDays`, which names only the days something happened, so the empty cells are the screen
drawing nothing rather than the domain recording a miss. Every sentence describes something done:
a run in progress says this week "carries it on", a lapsed run reads "Resting" with its best run
kept, and a candidate who has never practised is told their first session starts the record. The
handler test refuses the words a reproach would need, and so does the card's. The prototype's
weekly target is not ported; WEB-06 records why. Evidence: `goals_test.go` (the last-seven-days
cases), `internal/api/goals_test.go` (the cadence cases), `cmd/api/cadence_integration_test.go`,
`CadenceCard.test.tsx`. The second box is ticked.

**Spec** [product-requirements.md](../../product/product-requirements.md)

---

### PRG-04 · Build the skills and progression screens with evidence freshness

**Depends on** PRG-02, WEB-04 · **Blocks** nothing

Competency evidence, trend over time, evidence freshness, readiness by role, and a route from a gap
straight into a session that targets it.

**Done when**
- [x] Every competency can be expanded to the evidence behind it, with its date.
- [x] Stale evidence is visibly stale rather than silently counted as current.
- [x] Charts carry text summaries and table alternatives.

**Done, on the endpoints added to unblock it.** The screen is `/skills`, reachable from the practice
group in the navigation, and it is a pure function of what the contract returns: the section fetches
and the screen renders, so the three criteria can be tested without a fetch that could fail them for
an unrelated reason.

A competency opens to the readings behind it, each with the date it was measured and the rubric
version that judged it. The version is shown rather than hidden as an implementation detail, because
two readings under different rubrics are not the same measurement and a candidate comparing them
deserves to know which is which. Rows stay closed until asked: the standing is the answer, the dates
are the detail, and a screen that opened everything would bury the reading it exists to give.

Staleness is a word, not a colour. Colour alone is not a reading, and the word is what a screen reader
and a printed page both carry.

The chart's summary and table are rendered for everyone rather than hidden behind a screen reader
label. A summary only some people receive is one nobody proofreads, and it is the sighted reader in a
hurry who most often wants the count rather than the shape.

The rule the rest of this epic turns on holds hardest here. An unassessed competency has no band, no
bar, and no place in any ordering that implies one: it says "not yet assessed" and, when opened, that
no session has covered it. A screen is where never-measured most easily becomes measured-badly, and
the test that would catch that is the unglamorous one that asserts a band is absent.

Four attacks, one per criterion plus the unassessed rule, each failing its own named test: rendering a
band for an unobserved competency, dropping the staleness wording, removing the summary, and removing
the table.

Web: 616 tests, 96.78 percent statements against a 95 floor.

**Still not started, but no longer blocked.** All three boxes are about screens and no screen exists
yet. What has changed is the reason: the contract now declares `GET /me/progression/skills` and
`GET /me/progression/readiness`, both served, so the screens can be typed from `@contracts` as
ADR-0004 requires rather than against locally invented types.

The endpoints were shaped around these three criteria rather than around the store. `skills` returns
every reading behind a competency with its date and rubric version, which is what box one means by
expandable. Freshness is served rather than computed in the browser, because a screen that works out
staleness itself is a screen that can stop working it out, and box two is precisely that a stale
reading must not be silently counted as current. A never-observed competency comes back with standing
`none` and no band field at all, so it cannot be rendered as a poor answer.

Box three, charts with text summaries and table alternatives, is untouched and is A11Y work as much
as progression work.

What the original note said, and which stands as the reason this waited:
ticked boxes above a screen with nothing behind it.

What exists is the reading the screens would render. `progression.Freshness` classifies a reading as
fresh, aging, stale or none, with the age in days, and `none` is separate from `stale` for the same
reason unassessed is separate from a low band: never measured and measured long ago are different
facts. Goal progress carries the freshness of what resolved it, and PRG-05 already refuses to treat
a six-month-old reading as current. The thresholds are 30 and 90 days and are deliberately coarse; a
finer scale would imply a precision the evidence does not have.

**Spec** [information-architecture.md](../../product/information-architecture.md)

---

### PRG-05 · Use prior gaps to inform future session composition

**Depends on** PRG-02, CAT-02 · **Blocks** nothing

A candidate's unassessed and weak competencies shape what the next interview asks about, without turning
practice into a narrow loop.

**Done when**
- [x] Composition can accept a targeted gap and demonstrably covers it.
- [x] Targeting never becomes the only thing asked about.
- [x] The recommendation explains why it was made.
- [x] Sparse, stale or incompatible history produces a cautious recommendation rather than an invented trend.

**Done as a recommendation and a port. Nothing consumes it yet, and the last paragraph says so.**

`progression.Targeting` answers which competencies the next session should cover and why. The
catalogue says what a role could be asked about at all, through `RoleCompetencies`, a port declared
in progression and satisfied in `cmd/api` because ADR-0005 forbids progression importing the
catalogue. The adapter derives identifiers with `catalog.CompetencyID`, the same derivation
evaluation uses, because a recommendation naming "Systems design" could never be shown to have been
covered by an observation of `systems-design`. That is nine lines of mapping, which is the point.

At least one slot is always something the history did not ask for, and `reservedSlots` is the shape
of the answer rather than a tuning parameter. Without it a candidate weak at five things would be
asked about the same five until they were not, and a competency that has quietly regressed since it
was last strong would never come up again. `Covers` and `Targeted` stay two lists so that "targeting
is not the whole session" is something a test can check rather than a promise.

Every target carries a machine-readable reason and the sentence a candidate reads, held together so
two screens cannot explain one recommendation two ways. A competency nobody has been asked about is
targeted without being given a band, which is the unassessed rule carried into recommendations, and
it outranks a weak one because the purpose is to reduce what is unknown rather than to drill what is
already measured. A reading old enough to be stale earns a revisit rather than a pass.

Caution has three shapes and three sentences: no history at all, too little to be a pattern, and a
history that exists but was produced under another rubric. Caution never becomes silence, because a
first-run candidate still gets a full session. Thirteen guards were removed one at a time; two
passed with the guard gone, both because the test never reached the branch, and both were rewritten
until they failed as they should.

**Consumed, 2026-12-01.** `GET /me/practice/suggestions` now serves the recommendation for the role
the candidate last practised, through a one-role port read from the same catalogue document as the
role's title (PRG-06 records the rest). Session composition still orders by interview's own
`TargetOrder` and never changes membership, which is the PRC-06 decision and stays.

**What was not wired, until the note above.** Nothing consumed a recommendation. Interview composition takes its
competencies from the session's configured role, and there is no endpoint through which a candidate
could ask for one, for the same contract reason as PRG-04. "Composition demonstrably covers it" is
ticked for the recommendation and the port, which is the half this ticket owns; wiring it into the
session bundle is interview's and needs a contract change.

**Spec** [practice-mode.md](../../product/practice-mode.md)

---

### PRG-06 · Let candidates define and measure personal interview requirements

**Depends on** CAT-02, EVL-05, PRG-01, WEB-04 · **Blocks** nothing

A practice candidate chooses what they want a session to test — for example greeting, introduction,
answer structure, technical trade-offs, questions or closing — and sees cumulative, actionable progress
without inviting the system to infer confidence or another prohibited trait.

**Done when**
- [x] A candidate can create, edit, pause and retire a personal requirement and select it for a practice session.
- [x] Candidate-authored intent resolves to candidate-visible, versioned, observable criteria that are pinned before session start.
- [x] The system rejects or safely reframes a requirement that asks for personality, emotion, accent quality, inferred confidence or another prohibited inference.
- [x] Evaluation reports achieved, partially achieved, not demonstrated or not assessable for every selected requirement, with resolving evidence and criterion version.
- [x] A session that offered no fair opportunity to demonstrate a criterion returns not assessable and never a zero or failure.
- [x] Results state which criteria were demonstrated, what was missing and one or two concrete next actions where useful.
- [x] Progress metrics expose their definition, evidence, sufficiency, version and comparison basis; incompatible sessions remain separate.
- [x] Optional pre/post confidence is candidate self-report stored separately from evaluated observations.
- [x] Prior observations produce explainable next-session suggestions and drills, and the candidate can inspect, stop using, export or delete the private history.
- [x] No personal requirement, observation, metric or recommendation is reachable through employer authority.

**Done.** The last two boxes closed on 2026-12-03; see the end of this ticket.

Migrations 0052 and 0053 and `internal/progression/requirements.go`. Goals and personal requirements
live in progression rather than in the candidate profile, against what the domain model said;
[ADR-0021](../../architecture/decisions/0021-goals-and-personal-requirements-live-in-progression.md)
records the deviation and the model is updated in the same change.

**Prohibited inference.** `Resolve` checks prohibitions before the catalogue and always, so a request
that mixes an observable behaviour with a prohibited one is not half accepted. A protected
characteristic is refused outright and never reframed, because reframing implies the request was
reasonable and merely badly worded. A request with a recoverable observable intent, "sound more
confident" being the one that matters, is reframed to the behaviour underneath it and says plainly
what it declined to assess; the reframing is stored on the requirement, because one shown once at
creation is a substitution the candidate cannot go back and check. A request the catalogue cannot
read asks for clarification rather than inventing criteria. There is no path from an intent to a
criterion that does not go through `Resolve`.

**Not assessable.** `opportunity` is a separate argument to `Judge` rather than something inferred
from the findings, because "we asked and they did not" and "we never asked" produce identical
findings and opposite outcomes, and a function that had to guess would eventually guess wrong in the
direction that hurts a candidate. `Score` returns nothing rather than zero for anything unassessed,
so a metric cannot average silence into a decline. Four CHECK constraints hold the same line in the
schema: a not-assessable row must state why and must list nothing as demonstrated or missing, and
the three assessed outcomes each have to mean what they say. An achievement claimed without evidence
is not counted, which was the guard whose first test never reached it.

**Metrics.** The series key is requirement, criterion version, role and shape together, so two roles,
two shapes or two criterion versions are separate series rather than one flattering average. Every
metric carries its definition, its comparison basis in words, the criterion version, the assessed
count and the sufficiency. The unassessable are counted apart and never as failures. Three sessions
is the sufficiency threshold and deliberately not two, because a line through two points is the
shape most easily mistaken for a trend; below it the metric is still shown with its sufficiency
stated, since hiding it leaves the candidate with nothing when they are most interested.

**Employer authority.** None of these tables carries a tenant column, and each has one policy keyed
to the person with no tenant context set. The claim is therefore structural rather than checked:
there is no employer scope in which a personal requirement exists. Attacked with the owner's own
user id and a tenant set, across requirements and criteria, and paired with the same read at the
same moment with the tenant cleared so the refusal cannot be the row being absent. A second
candidate's DELETE was aimed at four rows known to exist under the first. `confidence_self_reports`
carries no rubric, band, criterion or evidence column, asserted against `information_schema`, so a
self-rating cannot become an evaluated reading by being joined to one.

**Erasure.** These tables admit DELETE, which nothing else in progression does. Practice requirement
history is the candidate's private evidence about themselves: no employer sees it, no decision rests
on it and no audit obligation attaches to it, so the right to erase has nothing to weigh against.
Erasing a requirement cascades to its criteria and its outcomes, because erasure that left the
results behind would not be erasure. UPDATE is still refused: editing a recorded result is not
erasure and has no honest use. Twenty-three guards were removed one at a time; two passed with the
guard gone because their tests never reached the branch, and both were rewritten.

**The four open boxes.**

Create, edit, pause and retire exist in the store and are proven against PostgreSQL, but "select it
for a practice session" does not: selection happens in the interview wizard and the pin goes into
the session bundle, which is interview's, and there is no endpoint either. Same for pinning before
session start: criteria are versioned and immutable per version here, and nothing pins them into a
bundle. Both wait on a contract change and on interview.

Evaluation reporting an outcome is representable and storable, and `Judge` produces the four values
correctly, but nothing produces one: the stage that would judge a personal requirement lives in
`services/intelligence`, which was outside this change, and no worker route projects a requirement
outcome the way `evaluation.completed.v1` is projected into an observation. The box is about
evaluation doing it, so it stays open.

Inspect, stop using, export and delete are all built: `Export` answers everything this context holds
in one transaction, `SetPersonalisation` stops history shaping recommendations without deleting it,
and `EraseRequirement` cascades. What is missing from that box is the first half. Suggestions and
drills from prior requirement outcomes are not built; PRG-05's targeting works from competency
observations only, and no code reads `PersonalisationEnabled` yet, so the switch is stored and
honoured by nothing.

**Selection and pinning, 2026-11-30.** `/me/requirements` lists, creates, revises, activates,
pauses, retires and erases requirements; a write answers the criteria the request resolved to, a
requirement starts as a draft the candidate activates after reading them, and a refusal carries the
resolver's own sentence under `REQUIREMENT_PROHIBITED` or `REQUIREMENT_UNCLEAR`. Creating a practice
interview takes up to three active requirements as `requirement_ids` and pins each into the session
config at its current version, criteria included; the config is what composition pins into the
bundle, so an edit afterwards is a new version for the next session. The session view answers them
as `requirements`, and the prepare screen shows them. The adapter now judges lifecycle moves with
`MoveTo`, because the status write alone let a retired requirement be reactivated. Evidence:
`personal_requirements_test.go`, `personal_requirements_integration_test.go`,
`requirement_pin_test.go`, and the web's `RequirementsPanel`, `Wizard` and `PrepareScreen` tests.
The UI has no prototype; the gap is recorded under WEB-06.

**Judging, 2026-12-01.** `requirements-judge-1` (`internal/progression/requirements_judge.go`) reads
a session for each catalogue criterion and answers two things separately: whether the session gave a
fair chance to show it, and whether the transcript shows it. Consecutive candidate segments are
joined into answers first, because the sealed input holds recognition segments. A requirement had a
fair chance only if every one of its criteria did, so a partial result never blames the candidate
for a criterion the session made no room for; a criterion with no rule is never guessed at. Closing
counts as reachable only when the seal is the candidate's, the interviewer's or a retake's. The
worker judges every pinned requirement when `evaluation.completed.v1` arrives, beside the
competency observations and before the results email, skipping any requirement erased since, and
records outcomes idempotently per session and requirement. Every kind the judge produces is written
against the real schema's CHECK constraints in `requirements_integration_test.go`.
`GET /interviews/{id}/requirement-outcomes` answers each pinned requirement with its outcome, an
explicit `judged: false` while it is still being recorded, and nothing for an erased one; the
results screen shows them under "What you asked this session to look for", with not assessable
written as the session never making room rather than as a low result.

The rules are a floor, the way evidence-1 and coaching-2 are: phrase and timing checks a candidate
can be shown, which a model reading would replace behind the same two answers. They read words, so
an answer whose structure or trade-offs are expressed without the phrases they look for is read as
not shown. The outcome row records the criterion version but not which judge produced it; a second
judge will need that column.

**Suggestions and the private history, backend, 2026-12-01.** `SuggestFromRequirements`
(`internal/progression/requirements_suggest.go`) answers which active requirements the next session
should look for. It reads only results at the requirement's current version, because a revision
measures something else. A requirement just shown in full is not suggested. The rest are ordered
untried, unmeasured, not shown, then partly shown: unknown before weak, the order PRG-05 uses for
competencies. The drills are the next actions the judge already wrote for that session, carried
rather than restated, so the results screen and the suggestion cannot disagree. A session that made
no room is suggested as unmeasured and never worded as a miss, and one session says it is one
session. At most three, which is what a session can take.

`GET /me/practice/suggestions` answers those beside PRG-05's competency recommendation for the role
the candidate last practised, which is PRG-05's first consumer. `PUT /me/practice/personalisation`
is the switch, and `GET /me/practice/history` is the export, the same answer for inspecting and
downloading. Erasure stays `DELETE /me/requirements/{id}`. The switch is now honoured in two places.
Suggestions read nothing from the history when it is off, rather than reading it and hiding the
result. Composition (`orderFromHistory` in `cmd/api/interview_adapter.go`) leaves the plan's own
order, and treats a switch it cannot read as off. Evidence: `requirements_suggest_test.go`,
`composition_history_test.go`, `practice_suggestions_test.go`, `practice_history_test.go`, and the
switch and suggestion cases in `personal_requirements_integration_test.go` and
`requirements_integration_test.go`.

**Suggestions and the private history, web, 2026-12-01.** The dashboard's "Recommended next"
(`features/dashboard/RecommendedNext.tsx`) shows both kinds of suggestion in the server's own
sentences. It names the part of the session the history did not choose, so the targets are never
read as the whole of it, and it says plainly when the candidate has turned their history off. The
goals page's "Your practice history" (`features/requirements/PracticeHistoryPanel.tsx`) holds the
switch, says nothing is deleted either way, and shows what is held on request with a download of
that same answer. Erasure is on each requirement's card. The prototype gaps are recorded under
WEB-06. With that the tenth box is ticked.

Two limits are deliberate. The wizard does not yet pre-select a suggested requirement or role, so
a suggestion is acted on by choosing it when starting. And competency observations cannot be erased
here: they are the evaluation's record of a session, and deleting a session is the prototype's way to
remove them, which has no endpoint yet.

**Library-only sweep, 2026-12-01.** Two boxes unticked. `Measure` and `Score` have no production caller and no
endpoint serves a requirement metric, so no candidate sees a progress metric with its definition and
sufficiency; results are shown per session only. `NewSelfReport` and `RecordSelfReport` have no
caller either, so there is no way for a candidate to give a confidence rating and none is ever
stored. Both are proven in the domain and the schema, and both wait on a contract and a screen.

**Metrics served and shown, 2026-12-03.** `GET /me/practice/requirement-metrics` serves `Measure`'s
series, one per requirement, criterion version, role and shape. Each carries its definition, its
comparison basis, the criterion version, the assessed and not-assessable counts, the sufficiency
and how current its evidence is. The rate is absent when nothing was assessed, never a zero. Each
requirement's card on the goals page shows its own series (`features/requirements/RequirementProgress.tsx`):
the role and shape by name, results counted in sessions ("achieved in 3 of 4 sessions"), sessions
that gave no fair chance on their own line and never counted, "2 of 3 sessions towards a trend"
until there are three, and the definition and basis one click away. When there is more than one
series the card says they are kept apart and never averaged. The rate is deliberately not shown as
a percentage on the card, because a percentage is the number people read without its definition.

Two fixes came with it. `Measure` aged a metric's evidence from its own last session, so every
metric read "fresh" forever; it now takes the moment it is read at. And the metric now carries its
role and shape as identifiers, so the screen can name them from the catalogue. A role or shape the
catalogue no longer offers keeps its identifier rather than hiding the series. Evidence:
`requirements_test.go` (the metric cases), `requirement_metrics_test.go`,
`requirement_metrics_integration_test.go`, `RequirementProgress.test.tsx` and the progress cases in
`RequirementsPanel.test.tsx`. The seventh box is ticked; self-reported confidence is the one left.

**Self-rated confidence, 2026-12-03.** `GET /interviews/{sessionId}/confidence` and
`PUT /interviews/{sessionId}/confidence/{phase}` read and record the candidate's own one-to-five
rating, before and after a practice session. The prepare page asks "How confident do you feel going
in?" and the completion page asks "How confident do you feel now?" (`features/confidence/ConfidenceCheck.tsx`),
each saying it is optional, only the candidate sees it, and it is never used to judge their answers.
A choice saves at once and can be changed: the insert query's comment always said a second answer
was a correction, while the query itself dropped it, and it now replaces the first. On the way out
both answers are shown side by side and nothing is computed from them, because comparing the two is
the candidate's to do. The adapter proves the session is the caller's own practice session first,
so another candidate's session and the candidate's own screening interview are both not found. If
the ratings cannot be read the question is simply not asked, rather than putting an error on the
prepare or completion screen. Evidence: `confidence_test.go`, `confidence_integration_test.go`, the
two self-report cases in `requirements_integration_test.go`, `ConfidenceCheck.test.tsx` and both
page tests. With that every box on this ticket is ticked.

**Spec** [practice-mode.md](../../product/practice-mode.md) · [product-requirements.md](../../product/product-requirements.md) · [domain-model.md](../../architecture/domain-model.md)
