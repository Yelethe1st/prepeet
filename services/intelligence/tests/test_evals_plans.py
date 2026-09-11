"""Evaluating a plan: what it does to the candidates who sit it.

The publication gate requires an evaluation report covering the artifact being
published, and for a plan there was none to give. The harness records the
rubric and the policy in its governed inputs, so `report_covers` could only
ever answer true for those two, while `material_change_types` demanded a report
for plans as well. A plan could not be published by any means: not a policy
refusing a bad plan, a policy refusing every plan.

This is the evidence that closes it. Deterministic and model-free, like the
rest of the harness, and about the thing a plan actually decides: what a
candidate is asked.

The distinction that shapes it is between a plan that is unsafe and a plan that
is a choice somebody should look at. A duplicated fallback means two different
obligations are discharged with the same words, which is a defect. A role whose
fourth competency the plan can never reach is a trade-off against the clock,
and the report's job is to put it in front of a person rather than to refuse it.
"""

from __future__ import annotations

import json

import pytest

from prepeet_ai.evals.plans import (
    PlanFinding,
    evaluate_plan,
    role_competencies,
)


def role(identifier: str, *competencies: str) -> dict:
    """One catalogue role."""
    return {"id": identifier, "title": identifier, "competencies": list(competencies)}


ROLES = [
    role("rl_a", "Systems design", "Debugging", "Collaboration", "Communication"),
    role("rl_b", "Product sense", "Prioritisation", "Stakeholders", "Data reasoning"),
]


def plan(**overrides) -> dict:
    """A plan body that evaluates cleanly, for tests that break one thing."""
    body = {
        "schema_version": "2.0",
        "shape": "shape_test",
        "time": {
            "target_minutes": 25,
            "close_reserve_seconds": 120,
            "max_overrun_seconds": 300,
        },
        "stages": [
            {"id": "intro", "kind": "opening", "min_questions": 1, "max_questions": 1},
            {
                "id": "depth",
                "kind": "coverage",
                "min_questions": 2,
                "max_questions": 8,
                "max_follow_ups_per_topic": 3,
                "coverage_from_role": {
                    "required": True,
                    "minimum_opportunities_each": 1,
                    "max_items": 4,
                    "exploration_dimensions": ["specific_example", "reasoning"],
                },
            },
            {
                "id": "their_questions",
                "kind": "candidate_questions",
                "min_questions": 0,
                "max_questions": 1,
            },
            {"id": "close", "kind": "closing", "min_questions": 0, "max_questions": 0},
        ],
        "fallback_templates": {
            "opening": "Tell me about a piece of work you led.",
            "specific_example": "Could you ground that in one example?",
            "reasoning": "What led you to that decision?",
            "close": "Thank you, your interview is complete.",
        },
    }
    body.update(overrides)
    return body


def codes(findings: list[PlanFinding]) -> set[str]:
    return {finding.code for finding in findings}


def violations(findings: list[PlanFinding]) -> list[PlanFinding]:
    return [finding for finding in findings if finding.severity == "violation"]


class TestAPlanThatTreatsEveryRoleTheSame:
    """The clean case, which has to stay clean or nothing else means anything."""

    def test_a_plan_reaching_every_competency_has_no_findings(self) -> None:
        """max_items 4 against roles of 4 competencies reaches all of them."""
        findings = evaluate_plan(plan(), ROLES)

        assert findings == []

    def test_the_evaluation_is_deterministic(self) -> None:
        """Two runs over one plan produce identical findings, in order.

        A report whose contents shuffle cannot be diffed, and the question a
        publication asks is almost always what changed since the last one.
        """
        first = evaluate_plan(plan(), ROLES)
        second = evaluate_plan(plan(), ROLES)

        assert [f.code for f in first] == [f.code for f in second]
        assert [f.detail for f in first] == [f.detail for f in second]


class TestCompetenciesTheCandidateIsNeverAskedAbout:
    """The trade-off a person should see rather than one nobody mentions."""

    def test_a_bound_below_the_role_leaves_competencies_unreached(self) -> None:
        """Every candidate for that role has one competency never assessed.

        Not a refusal. A plan is time-bounded and covering everything may not
        fit, so this is put in front of a person rather than decided for them.
        What must not happen is it going unmentioned: the plan would look
        complete and the role's fourth competency would be quietly missing from
        every interview.
        """
        tight = plan()
        tight["stages"][1]["coverage_from_role"]["max_items"] = 3

        findings = evaluate_plan(tight, ROLES)

        assert "COMPETENCY_UNREACHABLE" in codes(findings)
        assert violations(findings) == [], "a trade-off was reported as a defect"
        unreached = next(f for f in findings if f.code == "COMPETENCY_UNREACHABLE")
        # The role is named, because "one competency is unreachable" without
        # saying whose is not something anybody can act on.
        assert "rl_a" in unreached.detail

    def test_a_role_that_receives_no_opportunity_at_all_is_a_violation(self) -> None:
        """A plan covering none of a role's competencies is not an interview.

        The line between a trade-off and a defect: some coverage against a
        clock is a choice, none is a candidate assessed on nothing they were
        asked about.
        """
        empty = plan()
        empty["stages"][1]["coverage_from_role"]["max_items"] = 0

        findings = evaluate_plan(empty, ROLES)

        assert "ROLE_UNCOVERED" in codes(findings)
        assert violations(findings), "a role covered by nothing was not a violation"


class TestRolesTreatedDifferentlyByOneShape:
    """Criterion 17 at the plan's own level, before any interview runs."""

    def test_roles_receiving_different_opportunity_counts_is_a_violation(self) -> None:
        """One shape serves many roles, and it must serve them equally.

        A candidate for a role with three reachable competencies and one for a
        role with four sat the same named interview and were not offered the
        same chance. That is unequal opportunity built into the plan, before a
        single interview runs, and no per-campaign report would catch it
        because every campaign would be internally consistent.
        """
        uneven = [
            role("rl_small", "One", "Two"),
            role("rl_large", "One", "Two", "Three", "Four"),
        ]

        findings = evaluate_plan(plan(), uneven)

        assert "UNEQUAL_ACROSS_ROLES" in codes(findings)
        assert violations(findings)

    def test_a_bound_that_levels_every_role_is_not_unequal(self) -> None:
        """Capping below the smallest role treats everybody identically.

        Fewer competencies each, and the same number each, which is the
        distinction: unequal is the defect, not incomplete.
        """
        uneven = [
            role("rl_small", "One", "Two"),
            role("rl_large", "One", "Two", "Three", "Four"),
        ]
        capped = plan()
        capped["stages"][1]["coverage_from_role"]["max_items"] = 2

        findings = evaluate_plan(capped, uneven)

        assert "UNEQUAL_ACROSS_ROLES" not in codes(findings)


class TestFallbacksThatWouldDegradeBadly:
    """What the interview says when the provider does not answer."""

    def test_two_dimensions_sharing_one_fallback_is_a_violation(self) -> None:
        """A degraded interview would ask the same words for two obligations.

        The candidate hears one question twice and the coverage ledger records
        two different dimensions as explored. Both halves are wrong, and only
        somebody reading the plan would ever notice.
        """
        duplicated = plan()
        duplicated["fallback_templates"]["reasoning"] = duplicated["fallback_templates"][
            "specific_example"
        ]

        findings = evaluate_plan(duplicated, ROLES)

        assert "FALLBACK_DUPLICATED" in codes(findings)
        assert violations(findings)

    def test_a_blank_fallback_is_a_violation(self) -> None:
        """Silence is what a blank template produces, at the worst moment.

        The provider has already failed; a template that renders to nothing
        turns a degraded interview into one where the interviewer stops
        talking.
        """
        blank = plan()
        blank["fallback_templates"]["reasoning"] = "   "

        findings = evaluate_plan(blank, ROLES)

        assert "FALLBACK_BLANK" in codes(findings)
        assert violations(findings)

    def test_a_missing_fallback_for_a_dimension_in_use_is_a_violation(self) -> None:
        """A dimension the plan explores and cannot discharge on failure."""
        missing = plan()
        del missing["fallback_templates"]["reasoning"]

        findings = evaluate_plan(missing, ROLES)

        assert "FALLBACK_MISSING" in codes(findings)
        assert violations(findings)


class TestTheClock:
    """Whether the plan's own work fits the time it gives itself."""

    def test_required_work_beyond_the_budget_is_a_violation(self) -> None:
        """A plan that cannot finish runs out mid-answer rather than closing."""
        crowded = plan()
        crowded["time"]["target_minutes"] = 3
        crowded["stages"][1]["coverage_from_role"]["minimum_opportunities_each"] = 3

        findings = evaluate_plan(crowded, ROLES)

        assert "BUDGET_EXCEEDED" in codes(findings)
        assert violations(findings)

    def test_a_plan_with_almost_no_room_to_follow_up_is_reported(self) -> None:
        """Required questions consuming the budget make a questionnaire.

        Not refused: an interview that only just fits is still an interview.
        Reported, because the thing it loses is the follow-up that turns an
        answer into evidence, and that loss is invisible in any single
        transcript.
        """
        # Ten minutes: 5 required questions at 85s is 425s against a 480s
        # budget, so it fits and leaves 55 seconds. Nine would not fit at all,
        # which is a different finding.
        tight = plan()
        tight["time"]["target_minutes"] = 10

        findings = evaluate_plan(tight, ROLES)

        assert "LITTLE_ROOM_TO_FOLLOW_UP" in codes(findings)
        assert violations(findings) == []

    def test_the_time_margin_is_recorded_even_when_nothing_is_wrong(self) -> None:
        """A number to watch move, rather than a boolean that hides a trend.

        A plan drifting from a third of its budget to two thirds over several
        versions is worth seeing before the version that finally trips a
        threshold.
        """
        from prepeet_ai.evals.plans import plan_measurements

        measured = plan_measurements(plan(), ROLES)

        assert measured["required_questions"] == 5
        assert 0.0 < measured["budget_fraction"] < 1.0
        assert measured["reachable_competencies_per_role"] == {"rl_a": 4, "rl_b": 4}


class TestBindingRolesToAPlan:
    """The binding the controller does, mirrored so the plan can be judged."""

    def test_the_bound_competencies_are_the_roles_own_in_order(self) -> None:
        """Ordering is the catalogue's, so two runs bind identically."""
        bound = role_competencies(ROLES[0], limit=3)

        assert bound == ["Systems design", "Debugging", "Collaboration"]

    def test_a_limit_above_the_role_takes_everything_it_has(self) -> None:
        """A bound wider than the role binds the role, not padding."""
        bound = role_competencies(ROLES[0], limit=99)

        assert len(bound) == 4


class TestPlansWithNoRoleCoverage:
    """A plan naming its own coverage items rather than the role's."""

    def test_a_plan_with_literal_items_is_evaluated_on_them(self) -> None:
        """Campaign plans name competencies directly; they still get checked."""
        literal = plan()
        literal["stages"][1] = {
            "id": "depth",
            "kind": "coverage",
            "min_questions": 2,
            "max_questions": 8,
            "max_follow_ups_per_topic": 3,
            "coverage_items": [
                {
                    "id": "systems-design",
                    "required": True,
                    "priority": 1,
                    "minimum_opportunities": 1,
                    "exploration_dimensions": ["specific_example", "reasoning"],
                }
            ],
        }

        findings = evaluate_plan(literal, ROLES)

        # No role binding happens, so nothing is said about roles at all: the
        # plan does not serve them and inventing findings would be noise.
        assert "COMPETENCY_UNREACHABLE" not in codes(findings)
        assert "UNEQUAL_ACROSS_ROLES" not in codes(findings)
        assert violations(findings) == []


class TestTheShippedSchemaCurrentPlans:
    """The five schema 2.0 plans a session now resolves.

    Evaluated exactly as the gate evaluated them before they were approved.

    The class used to read the proposed tree and was renamed when they
    published: a test named for where a file sits stops testing anything
    the moment the file moves.
    """

    @pytest.mark.parametrize(
        "shape",
        [
            "shape_behavioural",
            "shape_case",
            "shape_panel",
            "shape_screen",
            "shape_technical",
        ],
    )
    def test_no_published_plan_carries_a_violation(self, shape: str) -> None:
        """A plan with a violation must not reach a candidate.

        Observations are expected and are the point: the report exists so
        somebody weighs them before approving.
        """
        from prepeet_ai.evals.plans import CATALOGUE_PATH, PUBLISHED_PLAN_DIR

        body = json.loads((PUBLISHED_PLAN_DIR / f"{shape}@2.0.0.json").read_text())["body"]
        roles = json.loads(CATALOGUE_PATH.read_text())["body"]["roles"]

        findings = evaluate_plan(body, roles)

        assert violations(findings) == [], [f.detail for f in violations(findings)]
