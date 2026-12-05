"""Provider adapters: the only code that sees a provider's own objects.

Two adapters, one contract. Anthropic's messages API and the OpenAI
chat-completions API that OpenAI, Hugging Face and every local server
(Ollama, vLLM, LM Studio, TGI) speak. Each takes an already-built client
so the contract suite drives it with a fake that raises what the real
SDK raises, and the real client is constructed only in `client_for`,
which nothing under test calls.

Every failure leaves here as one of the gateway's classes with a message
that carries no key, no request body and no provider payload. The
classification is by exception type and status code, which is what the
two SDKs share.
"""

from __future__ import annotations

import asyncio
import re
import time
from collections.abc import Awaitable, Callable
from typing import Any

from prepeet_ai.agent.model import output_cap
from prepeet_ai.gateway.contract import (
    FailureClass,
    GatewayError,
    ModelRequest,
    ModelResponse,
)
from prepeet_ai.gateway.routes import RouteConfig
from prepeet_ai.gateway.structured import parse_object, provider_schema

__all__ = ["AnthropicAdapter", "OpenAICompatibleAdapter", "classify", "client_for", "sanitize"]

_MAX_MESSAGE = 200
_KEY_SHAPES = re.compile(r"\b(sk-[A-Za-z0-9_-]{6,}|hf_[A-Za-z0-9]{6,}|Bearer\s+\S+)")


def sanitize(text: str, secrets: tuple[str, ...] = ()) -> str:
    """A provider's words, bounded and with every secret shape removed.

    The configured key is removed by value as well as by shape, because
    a local server's key can be any string at all.
    """
    cleaned = text
    for secret in secrets:
        if secret:
            cleaned = cleaned.replace(secret, "[redacted]")
    cleaned = _KEY_SHAPES.sub("[redacted]", cleaned)
    cleaned = " ".join(cleaned.split())
    return cleaned[:_MAX_MESSAGE]


def _status_of(error: BaseException) -> int | None:
    code = getattr(error, "status_code", None)
    return code if isinstance(code, int) else None


def _retry_after(error: BaseException) -> float | None:
    response = getattr(error, "response", None)
    headers = getattr(response, "headers", None)
    if headers is None:
        return None
    raw = headers.get("retry-after") if hasattr(headers, "get") else None
    if raw is None:
        return None
    try:
        return max(float(raw), 0.0)
    except (TypeError, ValueError):
        return None


_OVERFLOW_WORDS = ("context", "too long", "maximum length", "token limit", "too many tokens")
_CAPACITY_WORDS = ("out of memory", "cuda", "model not loaded", "no model", "loading model", "gpu")


def classify(error: BaseException, secrets: tuple[str, ...] = ()) -> GatewayError:
    """One provider exception into one gateway failure.

    Type names rather than imports, because both SDKs use the same names
    for the same conditions and importing either would make this module
    depend on a provider it may not be talking to.
    """
    name = type(error).__name__
    status = _status_of(error)
    message = sanitize(str(error), secrets)
    lowered = message.lower()

    if name in ("APITimeoutError", "TimeoutError") or isinstance(error, asyncio.TimeoutError):
        return GatewayError(FailureClass.TIMEOUT, "the route did not answer in time")
    if name in ("AuthenticationError", "PermissionDeniedError") or status in (401, 403):
        return GatewayError(
            FailureClass.AUTHENTICATION, f"the route refused the credential ({status})"
        )
    if name == "RateLimitError" or status == 429:
        return GatewayError(
            FailureClass.RATE_LIMIT,
            "the provider is rate limiting",
            retry_after_seconds=_retry_after(error),
        )
    if (
        name == "RequestTooLargeError"
        or status == 413
        or any(w in lowered for w in _OVERFLOW_WORDS)
    ):
        return GatewayError(
            FailureClass.CONTEXT_OVERFLOW, f"the input exceeds the route's limit: {message}"
        )
    if any(w in lowered for w in _CAPACITY_WORDS):
        return GatewayError(
            FailureClass.LOCAL_CAPACITY, f"the local route has no capacity: {message}"
        )
    if name == "APIConnectionError" or (status is not None and status >= 500):
        # The message is kept. Dropping it made every transport failure read
        # as "the provider is unavailable (no status)", which sends somebody
        # to a status page when the cause was a closed connection, a proxy or
        # a local DNS failure. It has already been through sanitize.
        return GatewayError(
            FailureClass.PROVIDER_UNAVAILABLE,
            f"the provider is unavailable ({status or 'no status'}): {message}",
        )
    if status is not None and 400 <= status < 500:
        return GatewayError(
            FailureClass.INVALID_INPUT, f"the provider refused the request ({status}): {message}"
        )
    return GatewayError(FailureClass.PROVIDER_UNAVAILABLE, f"the route failed: {name}: {message}")


def _counted(value: object) -> int | None:
    """A token count as a number, or None for anything that is not one."""
    if value is None or isinstance(value, bool):
        return None
    try:
        counted = int(float(value))  # type: ignore[arg-type]
    except (TypeError, ValueError):
        return None
    return max(counted, 0)


async def _bounded(call: Awaitable[Any], timeout_seconds: float) -> Any:
    """Await the provider under the stage's own budget, whatever the SDK's."""
    try:
        return await asyncio.wait_for(call, timeout=timeout_seconds)
    except asyncio.CancelledError:
        # A workflow ending is not a provider fault; the cancellation
        # propagates so the in-flight call is abandoned rather than awaited.
        raise
    except TimeoutError as error:
        raise GatewayError(FailureClass.TIMEOUT, "the route did not answer in time") from error


def _structured(text: str, finish_reason: str) -> dict[str, Any]:
    """The reply as the object asked for, or the failure that says why not."""
    if finish_reason in ("refusal", "content_filter"):
        raise GatewayError(
            FailureClass.SAFETY_REFUSAL, "the provider declined to evaluate this content"
        )
    parsed = parse_object(text)
    if parsed is None:
        reason = "truncated" if finish_reason in ("max_tokens", "length") else "not one JSON object"
        raise GatewayError(FailureClass.INVALID_STRUCTURED_OUTPUT, f"the reply was {reason}")
    return parsed


def _enforced(route: RouteConfig, request: ModelRequest) -> dict[str, Any] | None:
    """The schema to send the provider, or None on a route that prompts.

    ADR-0029. A native route whose provider cannot take this schema is refused
    rather than quietly prompted, because the startup check should have said
    so and a silent downgrade would hide that it did not.
    """
    if route.capabilities.structured_output != "native":
        return None
    sent, problems = provider_schema(dict(request.response_schema), route.provider)
    if problems:
        raise GatewayError(
            FailureClass.POLICY_REFUSAL,
            f"route {route.name} cannot enforce the {request.stage} schema: {problems[0]}",
        )
    return sent


def _version(route: RouteConfig, schema: dict[str, Any] | None) -> str:
    """The route version, marked when the provider enforced the schema.

    So the record of every call says which mode produced it, and quality can
    be split by it without a new column.
    """
    return route.version + ("+native" if schema is not None else "")


class AnthropicAdapter:
    """Anthropic's messages API behind the gateway contract."""

    provider = "anthropic"

    def __init__(self, route: RouteConfig, client: Any) -> None:
        """Bind a route to a client the caller built."""
        self._route = route
        self._client = client

    async def generate(self, request: ModelRequest) -> ModelResponse:
        """One bounded structured completion."""
        schema = _enforced(self._route, request)
        native: dict[str, Any] = (
            {"output_config": {"format": {"type": "json_schema", "schema": schema}}}
            if schema is not None
            else {}
        )
        started = time.monotonic()
        try:
            response = await _bounded(
                self._client.messages.create(
                    model=self._route.model,
                    max_tokens=request.max_output_tokens,
                    system=request.system,
                    messages=[{"role": m.role, "content": m.content} for m in request.messages],
                    **native,
                ),
                request.timeout_seconds,
            )
        except GatewayError:
            raise
        except asyncio.CancelledError:
            raise
        except Exception as error:
            raise classify(error, (self._route.api_key,)) from None
        latency_ms = int((time.monotonic() - started) * 1000)

        text = "".join(
            getattr(block, "text", "") for block in getattr(response, "content", []) or []
        )
        finish_reason = str(getattr(response, "stop_reason", "") or "")
        usage = getattr(response, "usage", None)
        input_tokens = _counted(getattr(usage, "input_tokens", None))
        output_tokens = _counted(getattr(usage, "output_tokens", None))
        return ModelResponse(
            structured_output=_structured(text, finish_reason),
            provider=self.provider,
            model=self._route.model,
            model_revision=getattr(response, "model", None) or None,
            route_version=_version(self._route, schema),
            latency_ms=latency_ms,
            input_tokens=input_tokens,
            output_tokens=output_tokens,
            finish_reason=finish_reason,
            provider_request_id=getattr(response, "_request_id", None),
            usage_reported=input_tokens is not None and output_tokens is not None,
        )


class OpenAICompatibleAdapter:
    """The chat-completions API: OpenAI, Hugging Face, and every local server."""

    def __init__(self, route: RouteConfig, client: Any) -> None:
        """Bind a route to a client the caller built."""
        self._route = route
        self._client = client
        self.provider = route.provider

    async def generate(self, request: ModelRequest) -> ModelResponse:
        """One bounded structured completion."""
        schema = _enforced(self._route, request)
        native: dict[str, Any] = (
            {
                "response_format": {
                    "type": "json_schema",
                    "json_schema": {"name": request.stage, "schema": schema, "strict": True},
                }
            }
            if schema is not None
            else {}
        )
        started = time.monotonic()
        try:
            response = await _bounded(
                self._client.chat.completions.create(
                    model=self._route.model,
                    messages=[
                        {"role": "system", "content": request.system},
                        *({"role": m.role, "content": m.content} for m in request.messages),
                    ],
                    **output_cap(self._route.provider, request.max_output_tokens),
                    **native,
                ),
                request.timeout_seconds,
            )
        except GatewayError:
            raise
        except asyncio.CancelledError:
            raise
        except Exception as error:
            raise classify(error, (self._route.api_key,)) from None
        latency_ms = int((time.monotonic() - started) * 1000)

        choices = getattr(response, "choices", None) or []
        choice = choices[0] if choices else None
        text = str(getattr(getattr(choice, "message", None), "content", "") or "")
        finish_reason = str(getattr(choice, "finish_reason", "") or "")
        usage = getattr(response, "usage", None)
        # Local servers often omit usage entirely: a route reporting nothing
        # rather than a route that spent nothing.
        input_tokens = _counted(getattr(usage, "prompt_tokens", None))
        output_tokens = _counted(getattr(usage, "completion_tokens", None))
        revision = getattr(response, "model", None)
        return ModelResponse(
            structured_output=_structured(text, finish_reason),
            provider=self.provider,
            model=self._route.model,
            model_revision=revision
            if self._route.capabilities.model_revision != "opaque"
            else None,
            route_version=_version(self._route, schema),
            latency_ms=latency_ms,
            input_tokens=input_tokens,
            output_tokens=output_tokens,
            finish_reason=finish_reason,
            provider_request_id=getattr(response, "id", None),
            usage_reported=input_tokens is not None and output_tokens is not None,
        )


Adapter = AnthropicAdapter | OpenAICompatibleAdapter


def client_for(route: RouteConfig) -> Any:  # pragma: no cover - SDK glue
    """The real client for a route, built only from configuration."""
    if route.provider == "anthropic":
        from anthropic import AsyncAnthropic

        return AsyncAnthropic(
            api_key=route.api_key,
            base_url=route.base_url or None,
            timeout=route.timeout_seconds,
            # The stage gives up on its own budget; a retrying client would
            # spend that budget on attempts nobody is waiting for.
            max_retries=0,
        )
    from openai import AsyncOpenAI

    return AsyncOpenAI(
        api_key=route.api_key or "not-needed",
        base_url=route.base_url or None,
        timeout=route.timeout_seconds,
        max_retries=0,
    )


def adapter_for(route: RouteConfig, client: Any) -> Adapter:
    """The adapter a route's provider family needs."""
    if route.provider == "anthropic":
        return AnthropicAdapter(route, client)
    return OpenAICompatibleAdapter(route, client)


ClientFactory = Callable[[RouteConfig], Any]
