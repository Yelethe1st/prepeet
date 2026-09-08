# Fairness measurement: what has to be decided before it can be built

Status: decided provisionally by
[DEC-19](../delivery/tickets/01-decisions-and-adrs.md): opportunity fairness
is the measure, outcome fairness is not measured, and no demographic data is
held. The decision is provisional and is revisited before any screening
campaign runs for a real employer. The rest of this document is the brief that
decision was made against, kept as written.

[structured-interview-controller.md](structured-interview-controller.md)'s
twentieth acceptance criterion requires that "latency, repetition, fallback,
coverage, interruption, reconstruction, completion, cost, and fairness metrics
are monitored with rollback". Eight of those nine are properties of the system
and are now measured. Fairness is not like them, and this document says why,
what would have to be decided, and what can be built without deciding any of
it.

The short version: **the criterion as written cannot be satisfied today, and
the reason is a series of decisions nobody has made rather than code nobody has
written.** Building something and calling it a fairness metric would be worse
than the gap, because a fairness number that measures the wrong thing is read
as evidence of fairness.

## Why fairness is not another counter

Cost is a property of one interview. Latency is a property of one turn.
Fairness is not a property of anything the system can observe in isolation: it
is a statement about a **comparison between groups of people**, and every term
in that comparison is a choice.

Five choices, in the order they block each other.

### 1. Opportunity or outcome

These are different measurements with different consequences, and the criterion
does not say which it means.

**Opportunity fairness** asks whether the system offered people the same
chance: the same required coverage, the same bounded probing, the same
accommodations honoured. It is about the system's conduct.

**Outcome fairness** asks whether people who are equally suitable are equally
likely to be advanced. It is about results.

Opportunity fairness is measurable now, needs no demographic data, and is
partly built: see [Campaign equivalence](#what-exists-today). Outcome fairness
is what most people mean by the word, and it is blocked by everything below.

Whoever owns this decision should be aware that the two can diverge. A campaign
can offer everybody an identical interview and still produce outcomes that
differ by group, because the interview format itself may suit some people less.
Measuring only opportunity and reporting it as fairness would state something
true and let something untrue be inferred.

### 2. Groups, which the system deliberately cannot see

Any group-based fairness measure needs to know which group each candidate is
in. The platform holds no protected-characteristic data about candidates and
was built not to.

That is not an oversight to correct casually. Collecting it means:

- a lawful basis, and a DPIA, in every jurisdiction a campaign runs in;
- candidate-facing consent that is genuinely optional, since a candidate who
  believes declining will harm them has not consented;
- storage and access rules stricter than anything currently in the system,
  because this is the one dataset whose misuse could directly discriminate;
- a decision about who may see aggregates and at what group size, since a
  fairness report over four candidates re-identifies all four.

This interacts with the open legal determination behind
[ADR-0020](decisions/0020-screening-disclosure-access-and-appeal.md). A
jurisdiction with no recorded determination cannot open a campaign at all;
adding demographic collection without settling how it interacts with that
determination would put the two in conflict.

**This is the decision that blocks outcome fairness entirely.** No amount of
engineering removes it.

### 3. Which definition, given they are mutually exclusive

If groups become available, a definition still has to be chosen, and the three
candidates cannot be satisfied together except when the groups have identical
base rates or the classifier is perfect. Neither will hold here.

| Definition | Requires | What it tolerates |
|---|---|---|
| Demographic parity | Equal advance rates across groups | Advancing less suitable candidates from one group to balance the rate |
| Equal opportunity | Equal advance rates among candidates who would succeed | Unequal overall rates where suitability genuinely differs |
| Calibration | A given assessment means the same thing across groups | Unequal rates and unequal error rates |

The incompatibility is a proved result, not a modelling difficulty. Choosing
one is choosing which kind of unfairness the product will accept, and it has
legal exposure attached in either direction: demographic parity can constitute
positive discrimination in UK law, and its absence can evidence indirect
discrimination.

**This is not an engineering decision and must not be made by default through
whatever gets implemented first.**

### 4. Against what baseline

"Fair" is comparative, and the comparator is unsettled. Against a theoretical
ideal, against the human screening process this replaces, or against the
system's own past behaviour?

The second is the most defensible and the most useful, and it is blocked:
QUA-03's human benchmark does not exist, so there is no measured human
comparator to be fair relative to. The third is buildable and weak, since a
system that is consistently unfair looks stable.

### 5. What a breach does

The criterion says "monitored with rollback", which implies a threshold that
triggers something. A fairness number with no action attached is a dashboard,
and this one would be a dashboard whose existence implies a promise.

Rollback to what? The controller can be switched off per boundary, which
returns to the uncontrolled loop. If the unfairness is in the plan, the rubric
or the format rather than in the controller, rolling the controller back
changes nothing and the metric would then show a breach nobody can act on.

## What exists today

Two things, both process fairness, both needing no demographic data.

**Campaign equivalence** is built and tested:
`interview.CompareOpportunity` with `interviewAdapter.CampaignEquivalence`
behind it. It answers whether candidates under one campaign received the same
required opportunities and bounded adaptive follow-ups, and separates an
inequality the system chose from one it recorded. It has no surface yet.

**Accommodation policy** is resolved, projected and enforced: pacing and
barge-in both carry `from_accommodation`, and an accommodation cannot be
overridden by a persona. What is not measured is whether accommodations
**work**, which is the next section.

## What could be built without any decision above

Four measurements, in the order I would build them. None needs a protected
characteristic. All four are about the system's conduct, so none of them is
outcome fairness and none should be labelled as such.

### Recognition quality parity

The strongest available candidate, and the one I would build first.

Speech recognition is a known bias vector: accent, dialect, speech difference
and disfluency all degrade recognition, and degraded recognition becomes a
transcript with more low-confidence segments, more clarification questions, and
less evidence for the same answer. The system already stores per-word
confidence and already flags low-confidence segments.

So: the distribution of recognition confidence per session, and its correlation
with coverage reached, clarifications asked, and time spent. A candidate whose
words the system hears less well is being given a harder interview by the
system, and that is measurable now with data already held.

The group here is not a protected characteristic. It is "candidates the
recogniser handles worse", which is observed rather than declared. That makes
it lawful to measure and imperfect as a proxy, and the imperfection should be
stated wherever the number is shown.

### Accommodation efficacy

Group by "requested an accommodation", which the system holds lawfully because
the candidate asked. Compare coverage reached, questions asked and completion
rate against unaccommodated sessions in the same campaign.

The failure this would catch: an accommodation that is granted, recorded,
enforced, and insufficient. Extra time that is not enough time looks identical
in the record to extra time that worked.

Small-number suppression is required. Accommodation requests are rare, and a
report over three candidates identifies them.

### Route parity

Same plan, same campaign, different provider route. Compare refusal rates,
fallback rates and coverage reached.

ADR-0019 already requires measured equivalence before a fallback route is used
for a stage. This is that measurement, continuously, and it is also what
criterion 21 needs.

### Interruption parity

Now that barge-in exists, whether candidates are interrupted at materially
different rates, and whether the protected opening and the speech thresholds
behave the same across sessions. A threshold tuned on one kind of speaker will
cut off another kind more often, and the policy version is stamped on every
decision so this is answerable.

## What I would decide

A recommendation, not a decision.

1. **Amend criterion 20 to say which fairness it means**, through an ADR.
   As written it is unsatisfiable, and an unsatisfiable criterion in a binding
   document either blocks release or gets quietly reinterpreted by whoever is
   closest to the deadline.

2. **Commit to process fairness now** and build the four measurements above.
   They are honest, they need no new data, and recognition quality parity in
   particular is likely to find something real.

3. **Keep outcome fairness explicitly closed**, with its reopen conditions
   written down, in the way
   [ADR-0017](decisions/0017-candidate-comparison-is-deferred.md) closed
   candidate comparison. The conditions would be: a settled lawful basis for
   demographic collection, a chosen definition with its trade-off stated, and
   QUA-03's human benchmark published.

4. **Never label process fairness as fairness without qualification** in any
   surface a recruiter sees. "Every candidate in this campaign was offered the
   same interview" is true and useful. "This campaign is fair" is neither.

## Owners needed

| Decision | Needs | Blocks |
|---|---|---|
| Opportunity or outcome, in criterion 20 | Product, with legal | Everything below |
| Lawful basis for demographic data | Legal, per jurisdiction | Outcome fairness entirely |
| Which fairness definition | Product and legal together | Outcome fairness |
| Baseline to be fair against | Product, and QUA-03 | Any threshold |
| Breach threshold and response | Product and operations | "Monitored with rollback" |
| Small-number suppression floor | Legal and privacy | Accommodation efficacy |

Until the first of these is settled, the honest position is that criterion 20
is met for cost and unmet for fairness, and that the gap is a decision rather
than a defect.
