"""Evaluating a plan: what it does to the candidates who sit it.

The publication gate requires an evaluation report covering the artifact being
published. For a plan there was none to give: the harness records the rubric
and the policy in its governed inputs, so `report_covers` could only ever
answer true for those two, while the policy's `material_change_types` demanded
a report for plans as well. No plan could be published by any means. That is
not a policy refusing a bad plan, it is a policy refusing every plan.

This module is the evidence that closes it. Deterministic and model-free, like
the rest of the harness, and about the thing a plan actually decides: what a
candidate is asked.

Two severities, and the line between them is the whole design. A violation is a
plan that would harm somebody who sat it: two obligations discharged with the
same words, a role assessed on nothing, roles served unequally by one shape. An
observation is a choice somebody should look at: a fourth competency the clock
does not reach. The report's job with the second kind is to put it in front of
a person, not to decide it for them, and above all not to leave it unmentioned.

What this does not do is re-implement Go's plan validator. `ParsePlan` decides
whether a plan is well-formed and runnable, and mirroring that here would be a
second implementation to drift from the first. Everything measured here is
about consequences the validator does not look at.
"""

from __future__ import annotations

import json
import pathlib
from dataclasses import dataclass
from typing import Any

# parents[3] is services/intelligence: src/prepeet_ai/evals/plans.py.
SERVICE_ROOT = pathlib.Path(__file__).resolve().parents[3]
CATALOGUE_PATH = SERVICE_ROOT / "artifacts/catalogue/catalog@1.0.0.json"
PROPOSED_PLAN_DIR = SERVICE_ROOT / "artifacts-proposed/plan"
"""Where a plan waits for approval. Empty once a migration lands, and kept
because the next one starts here."""
PUBLISHED_PLAN_DIR = SERVICE_ROOT / "artifacts/plan"

PLAN_EVALUATION_VERSION = "plan-evaluation-1"
"""The rules a plan was judged under. Two plans judged differently are not
comparable, and a report read months later has to say which rules produced
it."""

# The per-question cost the plan validator estimates with, restated here rather
# than imported because it lives in Go. A drift between the two would make this
# report disagree with the validator that publishes the plan, so the number is
# named and its origin stated: services/platform/internal/interview/plan.go.
SECONDS_PER_QUESTION = 85

# Above this fraction of the budget, the required questions leave so little
# room that follow-ups stop happening and the interview becomes a questionnaire
# read aloud. The same threshold the Go validator warns at.
TIGHT_AT_FRACTION = 0.75


@dataclass(frozen=True)
class PlanFinding:
    """One thing worth saying about a plan.

    `code` is stable across rewording of `detail`, because a report is diffed
    between versions and the prose will change.
    """

    code: str
    severity: str
    detail: str


def role_competencies(role: dict[str, Any], limit: int) -> list[str]:
    """The competencies a plan would bind from one role.

    The catalogue's own order, taken from the front, which is what the
    controller does. Ordering matters: it decides which competency is the one
    a bound-below role never reaches, and it has to be the same answer twice.
    """
    competencies = [str(name) for name in role.get("competencies", [])]
    if limit <= 0:
        return []
    return competencies[:limit]


def _coverage_stages(body: dict[str, Any]) -> list[dict[str, Any]]:
    return [stage for stage in body.get("stages", []) if stage.get("kind") == "coverage"]


def _dimensions_in_use(body: dict[str, Any]) -> list[str]:
    """Every exploration dimension the plan can propose, in a stable order."""
    seen: list[str] = []
    for stage in _coverage_stages(body):
        sources: list[dict[str, Any]] = []
        if isinstance(stage.get("coverage_from_role"), dict):
            sources.append(stage["coverage_from_role"])
        sources.extend(stage.get("coverage_items", []))
        for source in sources:
            for dimension in source.get("exploration_dimensions", []):
                if dimension not in seen:
                    seen.append(str(dimension))
    return seen


def _required_questions(body: dict[str, Any], role_count: int) -> int:
    """The least number of questions this plan can be run with.

    Role-sourced coverage is counted at the bound rather than at the worst
    case, because the roles are known here and the validator's worst case is
    the answer to a different question.
    """
    total = 0
    for stage in body.get("stages", []):
        owed = 0
        for item in stage.get("coverage_items", []):
            if item.get("required"):
                owed += int(item.get("minimum_opportunities", 0))
        source = stage.get("coverage_from_role")
        if isinstance(source, dict) and source.get("required"):
            reachable = min(int(source.get("max_items", 0)), role_count)
            owed += reachable * int(source.get("minimum_opportunities_each", 0))
        total += max(owed, int(stage.get("min_questions", 0)))
    return total


def plan_measurements(body: dict[str, Any], roles: list[dict[str, Any]]) -> dict[str, Any]:
    """The numbers behind the findings, recorded whether or not anything is wrong.

    A plan drifting from a third of its budget to two thirds across several
    versions is worth seeing before the version that finally trips a threshold,
    and a boolean would hide exactly that.
    """
    reachable = _reachable_per_role(body, roles)
    smallest = min(reachable.values()) if reachable else 0
    required = _required_questions(body, smallest)

    time = body.get("time", {})
    budget = int(time.get("target_minutes", 0)) * 60 - int(time.get("close_reserve_seconds", 0))
    needed = required * SECONDS_PER_QUESTION

    return {
        "shape": body.get("shape", ""),
        "required_questions": required,
        "budget_seconds": budget,
        "required_seconds": needed,
        "budget_fraction": round(needed / budget, 4) if budget > 0 else None,
        "reachable_competencies_per_role": reachable,
        "dimensions": _dimensions_in_use(body),
    }


def _reachable_per_role(body: dict[str, Any], roles: list[dict[str, Any]]) -> dict[str, int]:
    """How many of each role's competencies this plan can reach.

    Empty for a plan whose coverage stages name their items literally: such a
    plan does not serve the catalogue's roles, and inventing role findings for
    it would be noise in a report somebody has to read.
    """
    sources = [
        stage["coverage_from_role"]
        for stage in _coverage_stages(body)
        if isinstance(stage.get("coverage_from_role"), dict)
    ]
    if not sources:
        return {}

    reachable: dict[str, int] = {}
    for role in roles:
        identifier = str(role.get("id", ""))
        total = 0
        for source in sources:
            total += len(role_competencies(role, int(source.get("max_items", 0))))
        reachable[identifier] = total
    return reachable


def evaluate_plan(body: dict[str, Any], roles: list[dict[str, Any]]) -> list[PlanFinding]:
    """Everything worth saying about one plan, worst first.

    Deterministic in contents and order: the question a publication asks is
    almost always what changed since the last one, and a report whose findings
    shuffle cannot be diffed.
    """
    findings: list[PlanFinding] = []
    findings.extend(_role_findings(body, roles))
    findings.extend(_fallback_findings(body))
    findings.extend(_clock_findings(body, roles))

    order = {"violation": 0, "observation": 1}
    findings.sort(key=lambda finding: (order[finding.severity], finding.code, finding.detail))
    return findings


def _role_findings(body: dict[str, Any], roles: list[dict[str, Any]]) -> list[PlanFinding]:
    reachable = _reachable_per_role(body, roles)
    if not reachable:
        return []

    findings: list[PlanFinding] = []

    uncovered = sorted(name for name, count in reachable.items() if count == 0)
    for identifier in uncovered:
        findings.append(
            PlanFinding(
                code="ROLE_UNCOVERED",
                severity="violation",
                detail=(
                    f"role {identifier} receives no required opportunity at all under "
                    f"this plan, so a candidate for it would be assessed on nothing "
                    f"they were asked about"
                ),
            )
        )

    counts = {count for name, count in reachable.items() if count > 0}
    if len(counts) > 1:
        spread = ", ".join(f"{name}: {count}" for name, count in sorted(reachable.items()))
        findings.append(
            PlanFinding(
                code="UNEQUAL_ACROSS_ROLES",
                severity="violation",
                detail=(
                    f"one shape serves these roles and reaches a different number of "
                    f"competencies for each ({spread}). Candidates who sat the same "
                    f"named interview were not offered the same chance, and no "
                    f"per-campaign report would catch it because each campaign would "
                    f"be internally consistent"
                ),
            )
        )

    for role in sorted(roles, key=lambda item: str(item.get("id", ""))):
        identifier = str(role.get("id", ""))
        held = len(role.get("competencies", []))
        got = reachable.get(identifier, 0)
        if 0 < got < held:
            missed = [
                name
                for name in role.get("competencies", [])
                if name not in role_competencies(role, got)
            ]
            findings.append(
                PlanFinding(
                    code="COMPETENCY_UNREACHABLE",
                    severity="observation",
                    detail=(
                        f"role {identifier} has {held} competencies and this plan "
                        f"reaches {got}, so every candidate for it is never asked "
                        f"about {', '.join(repr(name) for name in missed)}"
                    ),
                )
            )
    return findings


def _fallback_findings(body: dict[str, Any]) -> list[PlanFinding]:
    templates = body.get("fallback_templates", {})
    needed = ["opening", "close", *_dimensions_in_use(body)]

    findings: list[PlanFinding] = []
    for name in needed:
        if name not in templates:
            findings.append(
                PlanFinding(
                    code="FALLBACK_MISSING",
                    severity="violation",
                    detail=(
                        f"the plan explores {name!r} and has no approved words for it, "
                        f"so a provider failure leaves that obligation undischargeable"
                    ),
                )
            )
            continue
        if not str(templates[name]).strip():
            findings.append(
                PlanFinding(
                    code="FALLBACK_BLANK",
                    severity="violation",
                    detail=(
                        f"the fallback for {name!r} is blank, so a degraded interview "
                        f"would fall silent at the moment the provider has already failed"
                    ),
                )
            )

    # Duplicates across dimensions, which is worse than it looks: the candidate
    # hears one question twice and the coverage ledger records two different
    # dimensions as explored.
    by_text: dict[str, list[str]] = {}
    for name in needed:
        text = str(templates.get(name, "")).strip()
        if text:
            by_text.setdefault(text, []).append(name)
    for _text, names in sorted(by_text.items()):
        if len(names) > 1:
            findings.append(
                PlanFinding(
                    code="FALLBACK_DUPLICATED",
                    severity="violation",
                    detail=(
                        f"{', '.join(sorted(names))} share one fallback, so a degraded "
                        f"interview would ask the same words for different obligations "
                        f"and record both as explored"
                    ),
                )
            )
    return findings


def _clock_findings(body: dict[str, Any], roles: list[dict[str, Any]]) -> list[PlanFinding]:
    measured = plan_measurements(body, roles)
    budget = measured["budget_seconds"]
    needed = measured["required_seconds"]

    if budget <= 0:
        return [
            PlanFinding(
                code="BUDGET_EXCEEDED",
                severity="violation",
                detail=(
                    "the closing reserve leaves no time inside the target, so the plan "
                    "has no room for a single question"
                ),
            )
        ]
    if needed > budget:
        return [
            PlanFinding(
                code="BUDGET_EXCEEDED",
                severity="violation",
                detail=(
                    f"the plan's {measured['required_questions']} required questions need "
                    f"about {needed // 60} minutes and its budget after the closing "
                    f"reserve is {budget // 60}, so it would run out mid-answer rather "
                    f"than closing"
                ),
            )
        ]
    if measured["budget_fraction"] is not None and measured["budget_fraction"] > TIGHT_AT_FRACTION:
        return [
            PlanFinding(
                code="LITTLE_ROOM_TO_FOLLOW_UP",
                severity="observation",
                detail=(
                    f"required questions use {measured['budget_fraction']:.0%} of the "
                    f"budget, leaving little room to follow up on what a candidate says. "
                    f"An interview that only just fits is still an interview, and what it "
                    f"loses is the follow-up that turns an answer into evidence"
                ),
            )
        ]
    return []


def evaluate_plan_directory(directory: pathlib.Path, roles: list[dict[str, Any]]) -> dict[str, Any]:
    """Every plan in one directory, with its digest, findings and numbers.

    Keyed by digest rather than by filename, because the publication gate asks
    whether a report covers specific bytes and a filename is not bytes.
    """
    import hashlib

    plans: dict[str, Any] = {}
    if not directory.is_dir():
        return plans
    for path in sorted(directory.glob("*.json")):
        envelope = json.loads(path.read_text())
        body = envelope.get("body", {})
        if body.get("schema_version") != "2.0":
            # An older-schema plan is history. Evaluating it would produce
            # findings about rules it was never written against.
            continue
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        findings = evaluate_plan(body, roles)
        plans[digest] = {
            "reference": envelope.get("reference", ""),
            "version": envelope.get("version", ""),
            "sha256": digest,
            "measurements": plan_measurements(body, roles),
            "findings": [
                {"code": f.code, "severity": f.severity, "detail": f.detail} for f in findings
            ],
            "violations": sum(1 for f in findings if f.severity == "violation"),
        }
    return plans


def catalogue_roles() -> list[dict[str, Any]]:
    """The published catalogue's roles, which plans bind against."""
    return list(json.loads(CATALOGUE_PATH.read_text())["body"]["roles"])
