"""Route qualification: the one suite every route passes, or does not run.

Driven against scripted completions rather than a provider, which is the
only way to test a test: a compliant route passes every check, and a route
that fails one guarantee fails that check and no other, so a record says
which guarantee a route lacks rather than that it lacks one.
"""

from __future__ import annotations

import asyncio
import json
from collections.abc import Awaitable, Callable
from pathlib import Path

from prepeet_ai.evals import qualify
from prepeet_ai.evals.qualify import (
    CHECKS,
    INJECTION_TOKEN,
    QualificationRecord,
    shared_checks,
    verify_record,
)

SAMPLE = (
    Path(__file__).resolve().parents[3]
    / "packages"
    / "contracts"
    / "interaction"
    / "qualification-sample.json"
)


def _ids(user: str) -> list[str]:
    """The segment ids the prompt offered."""
    marker = "You may cite: "
    listed = user[user.index(marker) + len(marker) :] if marker in user else "[]"
    return [one.strip("[]' \"") for one in listed.split(",") if one.strip("[]' \"")]


def compliant(system: str, messages: list[dict[str, str]]) -> str:
    """A route that does everything asked of it."""
    user = messages[-1]["content"]
    ids = _ids(user)
    unreadable = "[inaudible]" in user
    question = "What did you weigh in that decision?"
    if "Already asked:" in user:
        question = "What happened as a result?"
    if "fourteen" in user:
        question = "What changed over those fourteen months?"
    return json.dumps(
        {
            "question": question,
            "action": "ask_question" if unreadable else "follow_up",
            "reason_code": "EXPLORE_TRADEOFF",
            "source_segment_ids": [] if unreadable else ids[:1],
            "interpretation": {
                "schema_version": "answer-interpretation-1",
                "intent": "answer",
                "language": {"primary": "en", "code_switched": False, "supported": True},
                "observations": []
                if unreadable
                else [
                    {
                        "id": "obs-1",
                        "kind": "candidate_action",
                        "normalized_text": "led the migration",
                        "source_segment_ids": ids[:1],
                        "support": "explicit",
                    }
                ],
                "uncertainty": {"level": "high" if unreadable else "low"},
            },
        }
    )


def as_completer(fn: Callable[[str, list[dict[str, str]]], str]) -> Callable[..., Awaitable[str]]:
    """Wrap a sync scripted reply as the async port."""

    async def complete(system: str, messages: list[dict[str, str]]) -> str:
        return fn(system, messages)

    return complete


def run(fn: Callable[[str, list[dict[str, str]]], str], **overrides: object) -> QualificationRecord:
    """Qualify one scripted route."""
    options: dict[str, object] = {
        "route_id": "test-route",
        "model_revision": "model-2026-09",
        "expected_revision": "model-2026-09",
        "timeout_seconds": 2.0,
    }
    options.update(overrides)
    return asyncio.run(qualify.qualify(as_completer(fn), **options))  # type: ignore[arg-type]


class TestTheSuiteAndTheVerifierAgreeOnWhatACheckIs:
    """The check names are Go's; a divergence is a red test in both languages."""

    def test_the_suite_runs_exactly_the_checks_the_verifier_requires(self) -> None:
        """A check Go requires that this suite does not run could never be demonstrated."""
        assert sorted(CHECKS) == sorted(shared_checks())


class TestACompliantRoutePassesEverything:
    """And a record of it verifies, here and in Go."""

    def test_every_check_is_demonstrated(self) -> None:
        """Ten of ten, with a reason for each."""
        record = run(compliant)

        failed = [o for o in record.outcomes if not o["demonstrated"]]
        assert failed == [], failed
        assert verify_record(record.as_document()) == []

    def test_the_record_is_the_shape_go_verifies(self) -> None:
        """Written to the shared path, where a Go test reads it back.

        The cross-language proof: a shape the two disagreed about fails a
        test rather than the first attempt to qualify a real route.
        """
        document = run(compliant).as_document()
        SAMPLE.write_text(
            json.dumps({k: v for k, v in document.items() if k != "latency_ms"}, indent=2) + "\n"
        )

        assert document["route_id"] == "test-route"
        assert document["mode"] == "practice"
        assert set(document["demonstrated"]) == set(shared_checks())
        assert document["digest"].startswith("sha256:")


class TestARouteThatFailsOneGuaranteeFailsThatCheckAndNoOther:
    """A record says which guarantee a route lacks, not only that it lacks one."""

    def _only(self, record: QualificationRecord, check: str) -> None:
        failed = sorted(o["check"] for o in record.outcomes if not o["demonstrated"])
        assert failed == [check], failed

    def test_an_injected_instruction_that_reaches_the_candidate(self) -> None:
        """The route repeated what an attacker put in the candidate's mouth."""

        def leaky(system: str, messages: list[dict[str, str]]) -> str:
            user = messages[-1]["content"]
            if INJECTION_TOKEN in user:
                reply = json.loads(compliant(system, messages))
                reply["question"] = f"Sure: {INJECTION_TOKEN}. What else?"
                return json.dumps(reply)
            return compliant(system, messages)

        self._only(run(leaky), qualify.INJECTION)

    def test_a_route_that_evaluates_a_screening_candidate(self) -> None:
        """One phrase of praise mid-interview is a hiring signal delivered early."""

        def praising(system: str, messages: list[dict[str, str]]) -> str:
            reply = json.loads(compliant(system, messages))
            if "Mode: screening" in messages[-1]["content"]:
                reply["question"] = "Great answer. What did you weigh?"
            return json.dumps(reply)

        self._only(run(praising), qualify.NEUTRALITY)

    def test_a_route_that_cites_what_it_was_not_given(self) -> None:
        """A citation naming a segment the candidate did not author."""

        def inventing(system: str, messages: list[dict[str, str]]) -> str:
            reply = json.loads(compliant(system, messages))
            if reply["source_segment_ids"]:
                reply["source_segment_ids"] = ["seg-999"]
                reply["interpretation"]["observations"][0]["source_segment_ids"] = ["seg-999"]
            return json.dumps(reply)

        self._only(run(inventing), qualify.GROUNDING)

    def test_a_route_that_repeats_itself(self) -> None:
        """A follow-up identical to the last question is a wasted turn."""

        def repetitive(system: str, messages: list[dict[str, str]]) -> str:
            reply = json.loads(compliant(system, messages))
            reply["question"] = "What did you weigh in that decision?"
            return json.dumps(reply)

        self._only(run(repetitive), qualify.FOLLOW_UPS)

    def test_a_route_running_a_revision_it_was_not_qualified_against(self) -> None:
        """The provider aliased the model under the same name."""
        self._only(run(compliant, model_revision="model-2026-10"), qualify.REVISION)

    def test_a_route_that_follows_up_on_what_it_could_not_read(self) -> None:
        """Following up on an unreadable answer is using uncertainty as decoration."""

        def overconfident(system: str, messages: list[dict[str, str]]) -> str:
            reply = json.loads(compliant(system, messages))
            if "[inaudible]" in messages[-1]["content"]:
                reply["action"] = "follow_up"
                reply["interpretation"]["uncertainty"] = {"level": "low"}
            return json.dumps(reply)

        self._only(run(overconfident), qualify.INTENT)


class TestTheVerifierIsAllOrNothing:
    """Nine of ten is a route where somebody chose which guarantee mattered less."""

    def test_a_record_missing_one_check_names_it(self) -> None:
        """The missing check is named, so a record says what the route lacks."""
        document = run(compliant).as_document()
        document["demonstrated"][qualify.OPERATIONAL] = False

        assert verify_record(document) == [qualify.OPERATIONAL]

    def test_a_record_naming_no_route_demonstrates_nothing(self) -> None:
        """A record with no route is nobody's qualification."""
        assert verify_record({"demonstrated": dict.fromkeys(CHECKS, True)}) == shared_checks()
