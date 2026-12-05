"""The answer rewriter: rewrite-model-1 (the coaching stage).

coaching-2, Go's deterministic floor, can only stack the candidate's
unverified claims and append two fixed questions. It cannot see that an
answer buried its point at the end, or that the question it needs is about
the disagreement rather than the outcome. This stage asks a model to do the
semantic part: choose which of the candidate's own sentences belong in a
stronger answer, put them in an order a listener can follow, and write the
questions that stand where something is missing.

What the model may write is deliberately the floor's vocabulary and nothing
more: a part is either the candidate's exact words or a bracketed question.
That is what makes "never invent a candidate fact" (practice-mode.md) a rule
code can check rather than an instruction a model can ignore. Go's
ValidateCoaching holds every answer to it again before anyone reads it, and
is the boundary; the checks here refuse an answer before it crosses the wire
and keep one bad answer from costing the others.
"""

from __future__ import annotations

import asyncio
import json
import logging
import re
from dataclasses import dataclass, field
from typing import Any

from prepeet_ai.evaluation.pins import Pins, StageRoute
from prepeet_ai.evaluation.prohibited import NON_NEGOTIABLE, prohibited_inference_in
from prepeet_ai.gateway.contract import (
    FailureClass,
    GatewayError,
    Message,
    ModelGateway,
    ModelRequest,
    ModelResponse,
)
from prepeet_ai.gateway.structured import schema_problems

logger = logging.getLogger(__name__)

REWRITER_VERSION = "rewrite-model-1"
COACHING_SCHEMA_VERSION = "coaching-rewrite-1"
STAGE = "coaching"
FLOOR = "coaching-2"

# Bounds on what one answer's rewrite may be. A rewrite longer than this is
# a new answer rather than the candidate's, and a question longer than this
# is a lecture.
MAX_PARTS = 12
MAX_PLACEHOLDER = 160

__all__ = [
    "COACHING_SCHEMA_VERSION",
    "FLOOR",
    "REWRITER_VERSION",
    "STAGE",
    "RewriteOutcome",
    "StoredEvidence",
    "Turn",
    "rewrite",
    "rewrite_schema",
]


@dataclass(frozen=True)
class Turn:
    """One turn of the sealed input."""

    sequence: int
    speaker: str
    text: str


@dataclass(frozen=True)
class StoredEvidence:
    """One stored span, as the rewriter is told how the answer was read."""

    id: str
    competency_id: str
    kind: str
    segment_sequence: int
    quote: str


@dataclass(frozen=True)
class RewriteOutcome:
    """What the stage produced and how."""

    # None means no rewrite: coaching-2 stands for every answer.
    document: dict[str, Any] | None
    rewriter_version: str = ""
    route: str = FLOOR
    model_version: str = ""
    prompt_version: str = ""
    fallback_used: bool = False
    attempted_route: str = ""
    failure_class: str = ""
    cost_units: int = 0
    provider_calls: int = 0
    latency_ms: int = 0
    warnings: tuple[str, ...] = field(default_factory=tuple)


def rewrite_schema(sequences: list[int]) -> dict[str, Any]:
    """The response shape, bounded to the answers offered.

    Sequences are an enum of the answers offered, so a rewrite of a turn
    nobody asked about is a schema failure.
    """
    part = {
        "type": "object",
        "required": ["kind", "text"],
        "additionalProperties": False,
        "properties": {
            "kind": {"type": "string", "enum": ["quote", "placeholder"]},
            "text": {"type": "string"},
        },
    }
    return {
        "type": "object",
        "required": ["schema_version", "answers"],
        "additionalProperties": False,
        "properties": {
            "schema_version": {"type": "string", "enum": [COACHING_SCHEMA_VERSION]},
            "answers": {
                "type": "array",
                "items": {
                    "type": "object",
                    "required": ["sequence", "rewrite"],
                    "additionalProperties": False,
                    "properties": {
                        "sequence": {"type": "integer", "enum": sequences},
                        "rewrite": {"type": "array", "items": part},
                    },
                },
            },
        },
    }


def _system_prompt() -> str:
    return (
        "You help a person practising for interviews improve how they tell an answer "
        "they already gave. You rebuild each answer from two kinds of part only. A quote "
        "part is an exact, contiguous run of the person's own words from that same answer, "
        "copied character for character. A placeholder part is one short question in square "
        "brackets, ending with a question mark, standing where the answer is missing "
        "something a listener needs: the situation, what they personally did, why, or the "
        "result.\n\n"
        "Never write a fact, a name, a number or a digit, a result, or any sentence of your "
        "own outside a bracketed question. Never move words from one answer into another. "
        "Put the point first, then what they did, then the result, using only their words "
        "and questions. Leave out sentences that do not help. If an answer is already "
        "clear, return it with an empty rewrite.\n\n"
        "Say nothing about the person: never comment on personality, confidence, "
        "intelligence, honesty, emotion, health, culture fit or how they will perform in a "
        "job. You are arranging words, not judging anyone."
    )


def _user_prompt(
    coached: list[tuple[Turn, Turn | None, list[StoredEvidence]]], schema: dict[str, Any]
) -> str:
    lines = ["Rebuild each answer below.", ""]
    for answer, question, spans in coached:
        lines.append(f"Answer {answer.sequence}")
        if question is not None:
            lines.append(f"The question asked: {question.text}")
        lines.append(f"The answer, word for word: {answer.text}")
        lines.append("How parts of it were read:")
        for span in spans:
            lines.append(f"- {span.kind} for {span.competency_id}: {span.quote}")
        lines.append("")
    lines.append("Answer with one JSON object matching this schema:")
    lines.append(json.dumps(schema))
    return "\n".join(lines)


def _coached(
    turns: list[Turn], evidence: list[StoredEvidence]
) -> list[tuple[Turn, Turn | None, list[StoredEvidence]]]:
    """Each evidenced candidate turn, with the interviewer turn before it."""
    by_sequence: dict[int, list[StoredEvidence]] = {}
    for span in evidence:
        by_sequence.setdefault(span.segment_sequence, []).append(span)
    ordered = sorted(turns, key=lambda turn: turn.sequence)
    coached = []
    question: Turn | None = None
    for turn in ordered:
        if turn.speaker != "candidate":
            question = turn
            continue
        if turn.sequence in by_sequence:
            coached.append((turn, question, by_sequence[turn.sequence]))
    return coached


_DIGIT = re.compile(r"\d")


def _part_problem(part: dict[str, Any], text: str, prohibited: tuple[str, ...]) -> str:
    """Why a part is not the candidate's words or an honest question, or ''."""
    body = str(part.get("text", ""))
    if part.get("kind") == "quote":
        if not body.strip():
            return "an empty quote"
        if body not in text:
            return "a quote the candidate never said in this answer"
        return ""
    if not (body.startswith("[") and body.endswith("]") and "?" in body):
        return "a placeholder that is not a bracketed question"
    if _DIGIT.search(body):
        return "a placeholder carrying a number"
    if len(body) > MAX_PLACEHOLDER:
        return "a placeholder too long to be one question"
    if prohibited_inference_in(body, prohibited):
        return "a placeholder that reasons about the person"
    return ""


def _answer_problem(
    parts: list[dict[str, Any]], rewrites: int, text: str, prohibited: tuple[str, ...]
) -> str:
    """Why one answer's rewrite is refused, or empty when every part holds."""
    # Two rewrites of one answer are both refused: keeping either would
    # be this code choosing what the model meant.
    if rewrites > 1:
        return "two rewrites of one answer"
    if len(parts) > MAX_PARTS:
        return "a rewrite longer than an answer"
    if parts and not any(p.get("kind") == "quote" for p in parts):
        return "a rewrite with none of the candidate's words"
    for part in parts:
        problem = _part_problem(part, text, prohibited)
        if problem:
            return problem
    return ""


def _kept(
    document: dict[str, Any], texts: dict[int, str], prohibited: tuple[str, ...]
) -> tuple[list[dict[str, Any]], int]:
    """The answers that hold, and how many were dropped.

    Per answer, because a rewrite is per answer: one invented word in answer
    seven is no reason to take the candidate's good rewrite of answer three
    away. Every part of a kept answer holds.
    """
    kept: list[dict[str, Any]] = []
    dropped = 0
    answers = list(document.get("answers", []))
    counts: dict[int, int] = {}
    for answer in answers:
        counts[int(answer["sequence"])] = counts.get(int(answer["sequence"]), 0) + 1
    for answer in answers:
        sequence = int(answer["sequence"])
        parts = list(answer["rewrite"])
        problem = _answer_problem(parts, counts[sequence], texts[sequence], prohibited)
        if problem:
            dropped += 1
            logger.info("a rewritten answer was refused", extra={"problem": problem})
            continue
        kept.append({"sequence": sequence, "rewrite": parts})
    return kept, dropped


async def rewrite_with_model(
    coached: list[tuple[Turn, Turn | None, list[StoredEvidence]]],
    pins: Pins,
    route: StageRoute,
    gateway: ModelGateway,
    *,
    request_id: str,
    purpose: str,
    input_digest: str,
) -> RewriteOutcome:
    """Ask the route to rewrite, or fall back to coaching-2 with the reason."""
    sequences = [answer.sequence for answer, _, _ in coached]
    texts = {answer.sequence: answer.text for answer, _, _ in coached}
    prohibited = tuple(
        sorted(set(NON_NEGOTIABLE) | set(pins.rubric.prohibited if pins.rubric else ()))
    )
    schema = rewrite_schema(sequences)
    policy_version = pins.policy.version if pins.policy is not None else "none"
    messages: tuple[Message, ...] = (Message(role="user", content=_user_prompt(coached, schema)),)
    spent = 0
    calls = 0
    latency = 0
    usage_missing = False

    async def ask(extra: tuple[Message, ...]) -> ModelResponse:
        nonlocal spent, calls, latency, usage_missing
        request = ModelRequest(
            stage=STAGE,
            request_id=request_id,
            tenant_id="",
            purpose=purpose,
            provider_route=route.primary,
            prompt_version=route.prompt_version,
            policy_version=policy_version,
            input_digest=input_digest,
            system=_system_prompt(),
            messages=messages + extra,
            response_schema=schema,
            timeout_seconds=route.timeout_seconds,
            max_output_tokens=route.max_output_tokens,
        )
        try:
            response = await gateway.generate(request)
        except GatewayError as failure:
            if failure.failure_class not in (
                FailureClass.ROUTE_NOT_CONFIGURED,
                FailureClass.POLICY_REFUSAL,
            ):
                calls += 1
            raise
        calls += 1
        spent += response.cost_units
        latency += response.latency_ms
        usage_missing = usage_missing or not response.usage_reported
        return response

    def warnings(*extra: str) -> tuple[str, ...]:
        return (("USAGE_UNREPORTED",) if usage_missing else ()) + extra

    def floor(failure_class: str, detail: str = "") -> RewriteOutcome:
        logger.info(
            "the rewrite fell back to the deterministic floor: %s on route %s%s",
            failure_class,
            route.primary,
            f" ({detail})" if detail else "",
            extra={"route": route.primary, "failure_class": failure_class, "detail": detail},
        )
        return RewriteOutcome(
            document=None,
            route=route.fallback or FLOOR,
            fallback_used=True,
            attempted_route=route.primary,
            failure_class=failure_class,
            cost_units=spent,
            provider_calls=calls,
            latency_ms=latency,
            warnings=warnings(),
        )

    try:
        response = await ask(())
        problems = schema_problems(schema, response.structured_output)
        if problems:
            response = await ask(
                (
                    Message(role="assistant", content=json.dumps(response.structured_output)),
                    Message(
                        role="user",
                        content="The reply did not match the schema: "
                        + "; ".join(problems[:20])
                        + ". Answer again with one JSON object matching the schema.",
                    ),
                )
            )
            if schema_problems(schema, response.structured_output):
                return floor(FailureClass.INVALID_STRUCTURED_OUTPUT.value)
    except GatewayError as failure:
        if failure.failure_class is FailureClass.INVALID_STRUCTURED_OUTPUT and calls == 1:
            try:
                response = await ask(
                    (
                        Message(
                            role="user",
                            content="The reply was not one JSON object. Answer again with one "
                            "JSON object matching the schema and nothing else.",
                        ),
                    )
                )
            except GatewayError as again:
                return floor(again.failure_class.value, str(again))
            if schema_problems(schema, response.structured_output):
                return floor(FailureClass.INVALID_STRUCTURED_OUTPUT.value)
        else:
            return floor(failure.failure_class.value, str(failure))

    kept, dropped = _kept(response.structured_output, texts, prohibited)
    if not kept:
        # No self-repair for invented words: asking the model to justify a
        # fact it made up is asking it to make up a justification.
        return floor(FailureClass.UNGROUNDED_OUTPUT.value)

    return RewriteOutcome(
        document={"schema_version": COACHING_SCHEMA_VERSION, "answers": kept},
        rewriter_version=REWRITER_VERSION,
        route=route.primary,
        model_version=response.route_version
        + (f"@{response.model_revision}" if response.model_revision else ""),
        prompt_version=route.prompt_version,
        cost_units=spent,
        provider_calls=calls,
        latency_ms=latency,
        warnings=warnings(*(("REWRITE_ANSWER_DROPPED",) if dropped else ())),
    )


def rewrite(
    turns: list[Turn],
    evidence: list[StoredEvidence],
    pins: Pins,
    gateway: ModelGateway | None,
    *,
    request_id: str,
    purpose: str,
    input_digest: str,
) -> RewriteOutcome:
    """The stage: the route the policy pinned when there is one, else nothing.

    "Nothing" is coaching-2 standing for every answer, which is what an
    unrouted deployment has always shown.
    """
    if purpose != "practice":
        return RewriteOutcome(document=None, failure_class="not_practice")
    route = pins.policy.route(STAGE) if pins.policy is not None else None
    if route is None or gateway is None:
        return RewriteOutcome(document=None, failure_class="not_routed")
    coached = _coached(turns, evidence)
    if not coached:
        return RewriteOutcome(document=None, failure_class="no_evidence")
    return asyncio.run(
        rewrite_with_model(
            coached,
            pins,
            route,
            gateway,
            request_id=request_id,
            purpose=purpose,
            input_digest=input_digest,
        )
    )
