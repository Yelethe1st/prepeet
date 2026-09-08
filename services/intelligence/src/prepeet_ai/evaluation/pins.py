"""The pinned policy an evaluation stage runs under, read off the request.

Go resolves the rubric and the model policy from the session bundle's
own pins, verifies each body against its digest, and sends them on the
RPC. This module verifies them again, because a body that does not match
its pin would make a result assert an input it did not read, and reads
what the stages need out of them: which route a stage uses, and which
criteria and anchors a competency is judged against.

No pins is the floor: a caller that predates the field, or a session
that pinned a 1.x rubric and a 1.0 policy, evaluates deterministically
exactly as it did before.
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any

from prepeet_ai.composition.canonical import canonical_digest
from prepeet_ai.transport.envelope import Failure, FailureCode, FailureError

__all__ = ["PinnedPolicy", "PinnedRubric", "Pins", "StageRoute", "read_pins"]

EVIDENCE_KINDS = ("supporting", "contradictory", "claim_unverified", "gap")


@dataclass(frozen=True)
class StageRoute:
    """Where one stage's model work goes, as the policy pinned it."""

    primary: str
    fallback: str
    timeout_seconds: float
    max_output_tokens: int
    prompt_version: str


@dataclass(frozen=True)
class PinnedPolicy:
    """The model policy the session composed with."""

    reference: str
    version: str
    digest: str
    body: dict[str, Any]

    def route(self, stage: str) -> StageRoute | None:
        """The stage's route, or None when the policy runs it deterministically."""
        routes = self.body.get("routes")
        if not isinstance(routes, dict):
            return None
        raw = routes.get(stage)
        if not isinstance(raw, dict) or not raw.get("primary"):
            return None
        return StageRoute(
            primary=str(raw["primary"]),
            fallback=str(raw.get("fallback", "")),
            timeout_seconds=float(raw.get("timeout_seconds", 30)),
            max_output_tokens=int(raw.get("max_output_tokens", 2000)),
            prompt_version=str(raw.get("prompt_version", "")),
        )


@dataclass(frozen=True)
class PinnedRubric:
    """The rubric the session composed with."""

    reference: str
    version: str
    digest: str
    body: dict[str, Any]

    @property
    def rich(self) -> bool:
        """Whether the rubric carries criteria and anchors (schema 2.0)."""
        return str(self.body.get("schema_version", "")) == "2.0"

    @property
    def bands(self) -> tuple[str, ...]:
        """The band ids, lowest first."""
        return tuple(
            str(band["id"])
            for band in self.body.get("bands", [])
            if isinstance(band, dict) and band.get("id")
        )

    @property
    def prohibited(self) -> tuple[str, ...]:
        """What the rubric forbids inferring."""
        return tuple(str(p) for p in self.body.get("prohibited_inferences", []))

    def competency_rule(self, competency_id: str) -> dict[str, Any] | None:
        """The rubric's own entry for a competency, if it names one."""
        for competency in self.body.get("competencies", []):
            if isinstance(competency, dict) and competency.get("id") == competency_id:
                return competency
        return None

    def criteria_for(self, competency_id: str) -> list[dict[str, Any]]:
        """The criteria a competency is judged on: its own, else the defaults."""
        if not self.rich:
            return []
        rule = self.competency_rule(competency_id)
        if rule is not None and rule.get("criteria"):
            return [c for c in rule["criteria"] if isinstance(c, dict)]
        return [c for c in self.body.get("default_criteria", []) if isinstance(c, dict)]

    def sufficiency_for(self, competency_id: str) -> tuple[int, int]:
        """(min independent supporting spans, min criteria covered) for a competency."""
        floor = int(self.body.get("sufficiency", {}).get("min_supporting", 1))
        rule = self.competency_rule(competency_id)
        if rule is not None and isinstance(rule.get("sufficiency"), dict):
            own = rule["sufficiency"]
            return (
                int(own.get("min_independent_supporting_spans", floor)),
                int(own.get("min_criteria_covered", 0)),
            )
        return floor, 0


@dataclass(frozen=True)
class Pins:
    """What arrived pinned: either may be absent."""

    rubric: PinnedRubric | None = None
    policy: PinnedPolicy | None = None


def _verified_body(reference: str, digest: str, body: bytes) -> dict[str, Any]:
    try:
        recomputed = canonical_digest(body)
    except (ValueError, UnicodeDecodeError) as error:
        raise FailureError(
            Failure(
                code=FailureCode.INVALID_INPUT,
                message=f"the body pinned for {reference} is not valid JSON",
            )
        ) from error
    if recomputed != digest:
        raise FailureError(
            Failure(
                code=FailureCode.INVALID_INPUT,
                message=f"the body pinned for {reference} does not match its digest",
                detail={"reference": reference},
            )
        )
    import json

    decoded = json.loads(body)
    if not isinstance(decoded, dict):
        raise FailureError(
            Failure(
                code=FailureCode.INVALID_INPUT,
                message=f"the body pinned for {reference} is not an object",
            )
        )
    return decoded


def read_pins(pinned: list[Any]) -> Pins:
    """Verify and read the rubric and policy pins off a request.

    `pinned` is any sequence of objects with artifact_type, reference,
    version, digest and body, which is what the generated message and the
    composition dataclass both are.

    Raises:
        FailureError: INVALID_INPUT for a pin whose body does not match its
            digest or is not a JSON object.
    """
    rubric: PinnedRubric | None = None
    policy: PinnedPolicy | None = None
    for pin in pinned:
        artifact_type = str(pin.artifact_type)
        if artifact_type not in ("rubric", "model_policy"):
            continue
        body = _verified_body(str(pin.reference), str(pin.digest), bytes(pin.body))
        if artifact_type == "rubric":
            rubric = PinnedRubric(str(pin.reference), str(pin.version), str(pin.digest), body)
        else:
            policy = PinnedPolicy(str(pin.reference), str(pin.version), str(pin.digest), body)
    return Pins(rubric=rubric, policy=policy)
