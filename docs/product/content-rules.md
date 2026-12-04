# Content rules

How Prepeet's words are written, for every surface a person reads. The short form lives in
[information-architecture.md](information-architecture.md#content-rules); this is the long form,
with what to write and what not to. A11Y-06 made it binding, and copy review against it is part
of the definition of done for every candidate-facing ticket
([tickets/README.md](../delivery/tickets/README.md#definition-of-done)).

The rules a machine can check without judgement are checked on every test run, by
`apps/web/src/content-rules.test.ts`, against every string literal and piece of JSX text in the
web app. That test is narrow on purpose, and it is not the review: most of what follows needs a
person to read the copy in place.

## Who is reading

### Candidates: supportive, specific, not scolding

A candidate is practising, often nervous, and reading about themselves. Say what happened, what
it means, and what to do next, in that order.

| Write | Not |
|---|---|
| Your answer described the fix but not how you knew it worked. Say what you checked. | Weak answer. You failed to demonstrate verification. |
| That example was not saved. Nothing you typed is lost; try again. | Error: save failed. |
| This is a problem on our side, not something you did. | Something went wrong. |
| Optional. Only you see this, and it is never used to judge your answers. | Please rate your confidence. |

Name the cause when it is ours. "Not something you did" is said whenever it is true, because a
candidate will otherwise assume it was.

### Recruiters: observable evidence and uncertainty, not character

A recruiter reads to decide. Give them what was observed, what was not, and how sure the record
is, and leave the judgement to them.

| Write | Not |
|---|---|
| Two answers spoke to stakeholder management; neither described a disagreement. | Poor at stakeholder management. |
| The interview ended before system design was reached. | Could not do system design. |
| Claim not checked in the interview: led a team of twelve. | Probably exaggerating team size. |

### Platform and operators: nouns, numbers and actions

Operational copy is read under pressure. Say what it is, how many, and what to do.

| Write | Not |
|---|---|
| 3 exports failed. Retry them, or open the oldest. | Oops! Some exports had trouble. |
| Reconnection window: 10 minutes. | You have a little while to reconnect. |

## What evidence words mean

These words describe the evidence, never the person.

- **Unverified** means the interview could not check it. It never means false. Write "not checked
  in the interview", not "unconfirmed claim" with a warning colour, and never "probably untrue".
- **Contradiction** means two things said need reconciling. It is an invitation to clarify, not an
  accusation of inconsistency.
- **Insufficient evidence** describes coverage, not quality. "Not enough evidence to read this yet"
  is right; "insufficient performance" is wrong.

## Confidence and coverage: the five prohibited interpretations

From [ADR-0015](../architecture/decisions/0015-confidence-is-qualitative-evidence-sufficiency.md)
(DEC-12). Confidence is a qualitative label for how much evidence there was: high, medium, low,
not assessable. These are the readings no copy, chart or layout may invite.

1. **Not a probability of job success.**
   Write: "Confidence says how much evidence there was, not how likely you are to be hired."
   Not: "You have a high probability of being hired." Checked: `not-a-probability-of-success`.
2. **Not comparable across roles or rubric versions.** Labels from different rubrics or roles
   never appear in the same ranking or chart.
   Write: one card per role, each naming its standard and version.
   Not: an average of readiness across two roles. Checked in review; the progression screens
   enforce it structurally.
3. **Not a ranking.** Confidence never sorts people, and a candidate is never compared with others.
   Write: "Compared with your own last three sessions, your pace was steadier."
   Not: "You scored in the top 10% of candidates." Checked: `not-a-ranking`.
4. **Absence is not weakness.** Not assessable and low coverage render as facts about the session,
   next to what would resolve them, never in the colours or words of a low score.
   Write: "Design was not reached, so there is no reading of it yet, not a low one."
   Not: "Design was not reached, which counts as a weak area." Checked: `absence-is-not-weakness`.
5. **No fabricated precision.** No percentages, decimals, intervals or gauges on confidence until
   calibration gives them meaning.
   Write: "Confidence: medium. Two answers spoke to this competency."
   Not: "Confidence: 87%." Checked: `no-fabricated-precision`.

## House style

- **No em dashes.** Use a comma, a colon or a full stop. Checked: `no-em-dash`.
- **Plain words over jargon.** "Interviewer", not "agent"; "your answer", not "the response".
- **Say it once.** A banner that repeats the heading is noise to a screen reader.
- **Words carry the state.** Colour and icons reinforce a state; the words alone must say it,
  because a screen reader and a greyscale screen only get the words.

## Reviewing copy

For each candidate-facing change, read every new or changed string in place and ask:

1. Would a nervous candidate know what happened, what it means and what to do next?
2. If something went wrong on our side, does it say so?
3. Does any evidence word, confidence label or coverage gap read as a judgement of the person?
4. Is anything ranked, compared with other people, or given a precision it does not have?

A change that fails one of these is not done, whatever its tests say.
