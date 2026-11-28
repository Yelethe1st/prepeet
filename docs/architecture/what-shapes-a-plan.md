# What shapes a plan, and what does not

**Status note — 2026-09-28:** This is the historical plan-publication review.
Its discussion of campaign requirements concerns screening. Practice now has
`groundingFor` / `BuildGrounding` / `_grounding_lines`, which pass optional job
text and candidate profile facts to the interviewer. They can shape question
wording and examples without changing the pinned coverage obligations. The
claim below that nothing else affects what is asked is therefore too broad
for current practice. See the
[current implementation review](../delivery/practice-implementation-review-2026-09-28.md)
for implemented behaviour and remaining gaps.

A question raised at the plan schema 2.0 publication review: how do the job
description and the interviewer's persona affect the plan a candidate sits?

Answered from the code rather than from intent. The short version is that
neither of them affects it, one of them arguably should, and the other is
currently a sentence in a prompt where the architecture has somewhere better to
put it.

## What actually decides what a candidate is asked

Three things, and only three.

**The pinned plan.** Stages, question and follow-up limits, closing reserve,
fallback templates, and how many of the role's competencies the coverage stage
may take. Published as an artifact, pinned by digest at composition, and
immutable for the life of the session.

**The pinned catalogue role.** The plan says "cover this role's competencies,
at most N of them". The role supplies the list. Every role in the catalogue
holds four competencies, and after the 2.0 revision every shape takes all four.

**The accommodation record.** Silence tolerance and whether the candidate may
interrupt, resolved per request from the fulfilled accommodations so it survives
a reconnect and an agent restart.

Nothing else reaches coverage. Not the campaign's job description, not the
persona, not anything about the candidate.

## The job description

`SubmitJobContext` takes a campaign's job description, extracts requirements
from it with character spans back into the source text, and freezes them when
the campaign opens. The provenance is good: a recruiter can see which sentence
produced which requirement, and correct one without losing the link.

Then the trail stops. `RequirementsForCampaign` has exactly two readers:

- `cmd/api/requirements_adapter.go`, which serves the requirements screen;
- `cmd/api/review_adapter.go`, which shows a reviewer the frozen requirements
  beside a completed interview.

**No path exists from a requirement to a plan, a brief, or the controller's
projection.** The job description shapes what a reviewer judges against and
does not shape a single question the candidate is asked.

### Whether that is wrong

It is a real gap, and it is not obviously a defect.

The argument for leaving it: competencies come from the catalogue role, which is
a curated, versioned, reviewed artifact. A job description is free text written
by whoever was hiring that week. Letting it steer coverage would mean two
candidates for the same role sat materially different interviews because two
recruiters wrote differently, which is exactly the inequality
[criterion 17](structured-interview-controller.md) exists to catch, arriving
through the front door with everybody's approval.

The argument for closing it: a job description that says the role is
safeguarding-heavy, against a plan that never asks about safeguarding, produces
an interview nobody would defend. Today the mismatch is invisible: the
requirements sit on the review screen and the plan sits in the registry and
nothing compares them.

**The cheap version, which does not touch coverage:** compare the frozen
requirements against the competencies the pinned plan will actually reach, and
show the recruiter what the interview will not ask about, before the campaign
opens. That is a warning at campaign setup rather than an input to the
interview, so it changes nobody's questions and closes the case where a plan is
plainly wrong for the job. It also reuses the plan evaluation this review
produced.

Not built. Recorded here as the option, because the alternative reading, letting
job text pick competencies, is a decision with fairness consequences and should
be made deliberately rather than because it sounded helpful.

## The interviewer's persona

The catalogue defines a persona with a name, a style, a voice, a description, a
note on what it suits, and a list of shapes it belongs with. Ravi's description
says, in words: "Moves quickly, probes trade-offs and asks for specifics.
Interrupts less politely than Ama."

That sentence goes into the model's system prompt verbatim:

```
You are {persona_name}, an interviewer. Style: {persona_style}. {persona_description}
```

And that is the entirety of the persona's effect today.

### What the persona does not reach

**Pacing.** `PacingPolicy` carries `PersonaPatienceScale`, the turn assembler
multiplies silence tolerance by it, and `interactionPolicy` sets it to `1` for
every session. A patient persona and a brisk one wait exactly as long.

**Interruption.** `ResolveBargeIn(accommodation, persona)` exists and is
written to let an accommodation override a persona. Nothing calls it with a
persona-derived policy: the adapter builds `DefaultBargeInPolicy()` and only
accommodations modify it. So Ravi interrupts on precisely the same thresholds as
Ama, whatever the description promises.

**Coverage.** Nothing, by design, and this one should stay that way. A persona
that changed which competencies were covered would mean the choice of
interviewer character decided what a candidate was assessed on.

**Shape suitability.** Personas declare which shapes they suit and nothing
enforces it. Ama lists no shapes at all and is selectable for any of them.

### So the persona is a prompt, not a policy

The structures to make it a policy are built and are wired to constants. That
is the honest summary, and it matters for the review because a reviewer reading
the catalogue would reasonably conclude that choosing Ravi produces a brisker,
more interrupt-prone interview. It does not. It produces the same interview with
a different voice and a differently worded prompt.

Two things follow.

**The gap is small and closable.** Giving each persona a patience scale and a
barge-in policy in the catalogue, and resolving them in `interactionPolicy`
where accommodations are already resolved, is a contained change. The
accommodation override is already written and already tested.

**The gap must not be closed carelessly.** A persona that interrupts sooner is a
persona that cuts off people who pause, and people pause for reasons that
correlate with things nobody should be selecting on. If persona ever drives
interruption thresholds, the difference between personas belongs in the
recognition-quality monitoring in
[fairness-measurement.md](fairness-measurement.md), not only in a style note.

## What this review changed

The observation that prompted the question was that three of the five plans
reached only two or three of each role's four competencies. Under
`shape_behavioural` and `shape_technical` a teaching candidate was never asked
about safeguarding awareness; under `shape_case` a nurse was never asked about
escalation and handover.

None of that was a time constraint. `shape_case` used 18% of its budget.

All five plans now take all four competencies, with question limits raised so
the added coverage is explorable rather than merely scheduled: a stage owing
four opportunities with no room beyond them asks four questions and follows up
on none, which reads as broader coverage and is a shallower interview.

The plan evaluation reports no findings of any severity against the revised
five.
