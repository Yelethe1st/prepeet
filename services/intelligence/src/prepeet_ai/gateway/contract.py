"""The gateway contract: what a stage sends, what it gets back, what can fail.

Business stages depend only on these types. The request carries everything
a call needs to be reproduced and audited (stage, route, model, prompt and
policy versions, the input digest) and everything a call needs to be
bounded (timeout, output size). The response carries what actually
happened (which provider and model answered, the revision if the provider
reveals one, tokens and latency) rather than what was asked for, because
fallback routing makes the two differ and reproducing a result needs the
truth.

Failures are one closed taxonomy whatever the provider, because Go decides
whether to retry by the class and cannot decide by inspecting a message.
"""

from __future__ import annotations

import math
from dataclasses import dataclass, field
from enum import StrEnum
from typing import Protocol

__all__ = [
    "FailureClass",
    "GatewayError",
    "Message",
    "ModelGateway",
    "ModelRequest",
    "ModelResponse",
]


class FailureClass(StrEnum):
    """Why a route did not answer, normalized across providers.

    The value is the wire word: it rides ResponseMeta.failure_class to Go
    and is recorded on the stage outcome, so the names are stable.
    """

    INVALID_INPUT = "invalid_input"
    POLICY_REFUSAL = "policy_refusal"
    AUTHENTICATION = "authentication"
    RATE_LIMIT = "rate_limit"
    PROVIDER_UNAVAILABLE = "provider_unavailable"
    TIMEOUT = "timeout"
    CONTEXT_OVERFLOW = "context_overflow"
    INVALID_STRUCTURED_OUTPUT = "invalid_structured_output"
    UNGROUNDED_OUTPUT = "ungrounded_output"
    SAFETY_REFUSAL = "safety_refusal"
    BUDGET_EXHAUSTED = "budget_exhausted"
    LOCAL_CAPACITY = "local_capacity"
    ROUTE_NOT_CONFIGURED = "route_not_configured"

    @property
    def retryable(self) -> bool:
        """Whether the same call could plausibly succeed a moment later.

        Deterministic failures are never retried: a fabricated quote is
        fabricated again, an invalid key is invalid again, and the money
        spent finding that out twice is the candidate's evaluation budget.
        """
        return self in _RETRYABLE


_RETRYABLE = frozenset(
    {
        FailureClass.RATE_LIMIT,
        FailureClass.PROVIDER_UNAVAILABLE,
        FailureClass.TIMEOUT,
        FailureClass.LOCAL_CAPACITY,
    }
)


class GatewayError(Exception):
    """A route not answering, as control flow.

    The message is sanitized by the adapter that raised it: no key, no
    request body, no provider payload, and bounded in length. It is for an
    operator's log line and nothing branches on it.
    """

    def __init__(
        self,
        failure_class: FailureClass,
        message: str,
        *,
        retry_after_seconds: float | None = None,
    ) -> None:
        """Wrap the class, the sanitized message and any retry-after guidance."""
        super().__init__(message)
        self.failure_class = failure_class
        self.message = message
        self.retry_after_seconds = retry_after_seconds

    @property
    def retryable(self) -> bool:
        """Delegates to the class; nothing about the message decides this."""
        return self.failure_class.retryable


@dataclass(frozen=True)
class Message:
    """One turn of the conversation a stage sends."""

    role: str
    content: str


@dataclass(frozen=True)
class ModelRequest:
    """Everything one model call needs to be bounded and reproduced."""

    stage: str
    request_id: str
    tenant_id: str
    purpose: str
    provider_route: str
    prompt_version: str
    policy_version: str
    input_digest: str
    system: str
    messages: tuple[Message, ...]
    response_schema: dict[str, object]
    timeout_seconds: float
    max_output_tokens: int
    # What the request carries, by the platform's classification. A route
    # whose descriptor does not admit this class is refused before any byte
    # leaves.
    data_classification: str = "candidate_transcript"
    # The model is the route's, not the stage's: a stage names a route and
    # the deployment names the model behind it. Present here only so a
    # response can be checked against what the route said it would use.
    model: str = ""


@dataclass(frozen=True)
class ModelResponse:
    """What a call actually produced, and what it cost."""

    structured_output: dict[str, object]
    provider: str
    model: str
    # The revision the provider reports, when it reports one. None is
    # "opaque", recorded as a monitoring limitation rather than hidden.
    model_revision: str | None
    route_version: str
    latency_ms: int
    # None where the provider reported nothing. Never zero: zero is a claim
    # about cost and this is the absence of one.
    input_tokens: int | None
    output_tokens: int | None
    finish_reason: str
    provider_request_id: str | None
    # Kept beside the counts so a caller can tell "spent nothing" from "did
    # not say". The proto has no null; Go reads this and records a warning.
    usage_reported: bool = field(default=True)

    @property
    def cost_units(self) -> int:
        """Tokens as the contract's cost units: one per thousand, rounded up.

        A provisional exchange rate, recorded as DEC-24. It is what the
        stage budgets are denominated in, and it is one number in one
        place so changing it is a policy change rather than an archaeology.
        """
        if self.input_tokens is None or self.output_tokens is None:
            return 0
        return math.ceil((self.input_tokens + self.output_tokens) / 1000)


class ModelGateway(Protocol):
    """What a stage asks: one structured completion under one route."""

    async def generate(self, request: ModelRequest) -> ModelResponse:
        """Answer the request, or raise GatewayError."""
