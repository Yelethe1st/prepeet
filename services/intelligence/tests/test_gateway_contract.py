"""The provider contract suite: one set of behaviours, every adapter.

model-backed-evaluation.md's Phase 2 exit is that the contract tests pass
identically for every supported adapter. So the cases here are written
once and run against a fake of each provider's client that raises what
the real SDK raises, constructed from the SDK's own exception classes.
A behaviour one adapter has and the other lacks is a failure here, not a
surprise in production when the deployment switches routes.
"""

from __future__ import annotations

import asyncio
from types import SimpleNamespace
from typing import Any

import anthropic

# The transport both SDKs are built on. Their errors carry its request and
# response types, so the doubles here are made of the same ones.
import httpx2 as httpx
import openai
import pytest

from prepeet_ai.gateway import (
    DEPLOYMENT_DEFAULT_ROUTE,
    Capabilities,
    FailureClass,
    Gateway,
    GatewayError,
    Message,
    ModelRequest,
    RouteConfig,
    RouteRegistry,
)
from prepeet_ai.gateway.adapters import AnthropicAdapter, OpenAICompatibleAdapter, sanitize
from prepeet_ai.gateway.routes import route_prefix
from prepeet_ai.gateway.structured import parse_object, schema_problems

SECRET = "sk-live-abcdefghijklmnop"

SCHEMA = {
    "type": "object",
    "required": ["answer"],
    "properties": {"answer": {"type": "string"}},
    "additionalProperties": False,
}


def request(**overrides: Any) -> ModelRequest:
    """A well-formed request under a short budget."""
    base: dict[str, Any] = {
        "stage": "evidence",
        "request_id": "ses-1",
        "tenant_id": "",
        "purpose": "practice",
        "provider_route": DEPLOYMENT_DEFAULT_ROUTE,
        "prompt_version": "p-1",
        "policy_version": "2.0.0",
        "input_digest": "sha256:abc",
        "system": "Answer as JSON.",
        "messages": (Message(role="user", content="hello"),),
        "response_schema": SCHEMA,
        "timeout_seconds": 0.2,
        "max_output_tokens": 100,
    }
    base.update(overrides)
    return ModelRequest(**base)


def _http(status: int, headers: dict[str, str] | None = None) -> httpx.Response:
    return httpx.Response(
        status, headers=headers or {}, request=httpx.Request("POST", "https://provider.example")
    )


class Behaviour:
    """What the fake provider does on the next call."""

    def __init__(self) -> None:
        """Answer well until told otherwise."""
        self.text: str = '{"answer": "yes"}'
        self.finish: str = "end_turn"
        self.raise_: BaseException | None = None
        self.hang: bool = False
        self.usage: tuple[int, int] | None = (120, 30)
        self.revision: str | None = "model-2026-01-01"
        self.calls: int = 0


class FakeAnthropic:
    """The pieces of AsyncAnthropic the adapter touches."""

    def __init__(self, behaviour: Behaviour) -> None:
        """Bind the scripted behaviour."""
        self.behaviour = behaviour
        self.messages = self

    async def create(self, **kwargs: Any) -> Any:
        """Answer, hang, or raise as scripted."""
        b = self.behaviour
        b.calls += 1
        self.last_kwargs = dict(kwargs)
        if b.hang:
            await asyncio.sleep(60)
        if b.raise_ is not None:
            raise b.raise_
        finish = {"end_turn": "end_turn", "length": "max_tokens", "content_filter": "refusal"}.get(
            b.finish, b.finish
        )
        usage = (
            None
            if b.usage is None
            else SimpleNamespace(input_tokens=b.usage[0], output_tokens=b.usage[1])
        )
        return SimpleNamespace(
            content=[SimpleNamespace(text=b.text)],
            stop_reason=finish,
            usage=usage,
            model=b.revision,
            _request_id="req-anthropic-1",
        )


class FakeOpenAI:
    """The pieces of AsyncOpenAI the adapter touches."""

    def __init__(self, behaviour: Behaviour) -> None:
        """Bind the scripted behaviour."""
        self.behaviour = behaviour
        self.chat = self
        self.completions = self

    async def create(self, **kwargs: Any) -> Any:
        """Answer, hang, or raise as scripted."""
        b = self.behaviour
        b.calls += 1
        self.last_kwargs = dict(kwargs)
        if b.hang:
            await asyncio.sleep(60)
        if b.raise_ is not None:
            raise b.raise_
        finish = {"end_turn": "stop", "length": "length", "content_filter": "content_filter"}.get(
            b.finish, b.finish
        )
        usage = (
            None
            if b.usage is None
            else SimpleNamespace(prompt_tokens=b.usage[0], completion_tokens=b.usage[1])
        )
        return SimpleNamespace(
            choices=[
                SimpleNamespace(message=SimpleNamespace(content=b.text), finish_reason=finish)
            ],
            usage=usage,
            model=b.revision,
            id="chatcmpl-1",
        )


def anthropic_route() -> RouteConfig:
    """A hosted Anthropic route."""
    return RouteConfig(
        name=DEPLOYMENT_DEFAULT_ROUTE,
        provider="anthropic",
        model="claude-sonnet-5",
        api_key=SECRET,
        capabilities=Capabilities(model_revision="discoverable"),
    )


def local_route() -> RouteConfig:
    """A local OpenAI-compatible server: no key, opaque revision."""
    return RouteConfig(
        name=DEPLOYMENT_DEFAULT_ROUTE,
        provider="openai-compatible",
        model="llama",
        base_url="http://localhost:11434/v1",
        capabilities=Capabilities(model_revision="opaque"),
    )


ADAPTERS = [
    pytest.param(
        lambda b: AnthropicAdapter(anthropic_route(), FakeAnthropic(b)),
        anthropic,
        id="anthropic",
    ),
    pytest.param(
        lambda b: OpenAICompatibleAdapter(local_route(), FakeOpenAI(b)),
        openai,
        id="openai-compatible",
    ),
]


def run(coro: Any) -> Any:
    """Drive one coroutine to completion."""
    return asyncio.run(coro)


@pytest.mark.parametrize(("build", "sdk"), ADAPTERS)
class TestEveryAdapterHonoursTheContract:
    """The same cases, every provider family."""

    def test_successful_structured_output(self, build: Any, sdk: Any) -> None:
        """A well-formed reply is the object asked for, with what it cost."""
        b = Behaviour()
        response = run(build(b).generate(request()))
        assert response.structured_output == {"answer": "yes"}
        assert response.input_tokens == 120 and response.output_tokens == 30
        assert response.usage_reported and response.cost_units == 1
        assert response.provider_request_id
        assert response.latency_ms >= 0

    def test_a_fenced_reply_is_still_the_object(self, build: Any, sdk: Any) -> None:
        """Providers wrap JSON in a code fence sometimes; the packaging is not a failure."""
        b = Behaviour()
        b.text = '```json\n{"answer": "yes"}\n```'
        assert run(build(b).generate(request())).structured_output == {"answer": "yes"}

    def test_a_hanging_provider_is_a_timeout_under_the_stages_budget(
        self, build: Any, sdk: Any
    ) -> None:
        """The stage's timeout holds whatever the SDK's default is."""
        b = Behaviour()
        b.hang = True
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request(timeout_seconds=0.05)))
        assert refused.value.failure_class is FailureClass.TIMEOUT
        assert refused.value.retryable

    def test_the_sdks_own_timeout_is_a_timeout(self, build: Any, sdk: Any) -> None:
        """A timeout raised by the client classifies the same as one we impose."""
        b = Behaviour()
        b.raise_ = sdk.APITimeoutError(request=httpx.Request("POST", "https://p"))
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.TIMEOUT

    def test_an_invalid_credential_is_terminal_and_never_quoted(self, build: Any, sdk: Any) -> None:
        """Authentication is not retried, and the message carries no key."""
        b = Behaviour()
        b.raise_ = sdk.AuthenticationError(
            f"invalid x-api-key {SECRET}", response=_http(401), body=None
        )
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.AUTHENTICATION
        assert not refused.value.retryable
        assert SECRET not in str(refused.value)

    def test_a_rate_limit_carries_retry_after_and_is_retryable(self, build: Any, sdk: Any) -> None:
        """Provider guidance about when to try again travels with the failure."""
        b = Behaviour()
        b.raise_ = sdk.RateLimitError(
            "slow down", response=_http(429, {"retry-after": "7"}), body=None
        )
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.RATE_LIMIT
        assert refused.value.retryable
        assert refused.value.retry_after_seconds == 7.0

    def test_malformed_output_is_invalid_structured_output(self, build: Any, sdk: Any) -> None:
        """Prose where an object was asked for is the model not doing as told."""
        b = Behaviour()
        b.text = "Sure! Here is my answer: yes."
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.INVALID_STRUCTURED_OUTPUT
        assert not refused.value.retryable

    def test_a_truncated_reply_says_it_was_truncated(self, build: Any, sdk: Any) -> None:
        """Running out of output tokens is named, so the stage can rebatch rather than repair."""
        b = Behaviour()
        b.text = '{"answer": "ye'
        b.finish = "length"
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.INVALID_STRUCTURED_OUTPUT
        assert "truncated" in str(refused.value)

    def test_a_safety_refusal_is_recorded_as_a_refusal(self, build: Any, sdk: Any) -> None:
        """The provider declining is not invalid candidate input and not a retry."""
        b = Behaviour()
        b.finish = "content_filter"
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.SAFETY_REFUSAL
        assert not refused.value.retryable

    def test_context_overflow_is_named_rather_than_retried(self, build: Any, sdk: Any) -> None:
        """Too much input is rebatched by the stage, never retried as is."""
        b = Behaviour()
        b.raise_ = sdk.BadRequestError(
            "prompt is too long: 210000 tokens > 200000 maximum context length",
            response=_http(400),
            body=None,
        )
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.CONTEXT_OVERFLOW
        assert not refused.value.retryable

    def test_missing_usage_is_absent_not_zero(self, build: Any, sdk: Any) -> None:
        """A route that does not say what it spent has not spent nothing."""
        b = Behaviour()
        b.usage = None
        response = run(build(b).generate(request()))
        assert response.input_tokens is None and response.output_tokens is None
        assert not response.usage_reported
        assert response.cost_units == 0

    def test_a_provider_outage_is_retryable(self, build: Any, sdk: Any) -> None:
        """A 5xx or a dropped connection is the provider's, and worth trying again."""
        for error in (
            sdk.InternalServerError("upstream", response=_http(503), body=None),
            sdk.APIConnectionError(request=httpx.Request("POST", "https://p")),
        ):
            b = Behaviour()
            b.raise_ = error
            with pytest.raises(GatewayError) as refused:
                run(build(b).generate(request()))
            assert refused.value.failure_class is FailureClass.PROVIDER_UNAVAILABLE
            assert refused.value.retryable

    def test_an_unknown_client_error_is_invalid_input(self, build: Any, sdk: Any) -> None:
        """A 4xx nobody classified is the request's fault, not the provider's."""
        b = Behaviour()
        b.raise_ = sdk.UnprocessableEntityError("bad field", response=_http(422), body=None)
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.INVALID_INPUT

    def test_local_capacity_failures_are_their_own_class(self, build: Any, sdk: Any) -> None:
        """A model that is not loaded is a capacity signal, retried only when capacity says so."""
        b = Behaviour()
        b.raise_ = sdk.InternalServerError(
            "CUDA out of memory while loading model", response=_http(500), body=None
        )
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert refused.value.failure_class is FailureClass.LOCAL_CAPACITY

    def test_cancellation_propagates_rather_than_becoming_a_failure(
        self, build: Any, sdk: Any
    ) -> None:
        """A workflow ending is not a provider fault and must not read as one."""

        async def body() -> None:
            b = Behaviour()
            b.hang = True
            task = asyncio.create_task(build(b).generate(request(timeout_seconds=30)))
            await asyncio.sleep(0.01)
            task.cancel()
            with pytest.raises(asyncio.CancelledError):
                await task

        run(body())

    def test_provider_messages_are_bounded_and_sanitized(self, build: Any, sdk: Any) -> None:
        """A provider's words never carry a key or run past a log line."""
        b = Behaviour()
        b.raise_ = sdk.InternalServerError(
            "boom " + SECRET + " " + ("x" * 5000), response=_http(500), body=None
        )
        with pytest.raises(GatewayError) as refused:
            run(build(b).generate(request()))
        assert SECRET not in str(refused.value)
        assert len(str(refused.value)) < 400


class TestRevisionProvenance:
    """What a provider reveals about its model is recorded as revealed."""

    def test_a_discoverable_revision_is_recorded(self) -> None:
        """Anthropic answers a dated model id; it is the revision."""
        b = Behaviour()
        response = run(AnthropicAdapter(anthropic_route(), FakeAnthropic(b)).generate(request()))
        assert response.model_revision == "model-2026-01-01"

    def test_an_opaque_route_records_no_revision(self) -> None:
        """A local server's model string is a name, not a revision, and is not one."""
        b = Behaviour()
        response = run(OpenAICompatibleAdapter(local_route(), FakeOpenAI(b)).generate(request()))
        assert response.model_revision is None
        assert response.model == "llama"


class TestSanitize:
    """Key shapes and configured secrets never leave an adapter."""

    def test_key_shapes_and_values_are_redacted(self) -> None:
        """Both the shape of a key and its exact value are removed."""
        cleaned = sanitize(
            "token sk-abcdefgh1234 and hf_ABCDEFGH and Bearer xyz and mine", ("mine",)
        )
        assert "sk-" not in cleaned and "hf_" not in cleaned and "xyz" not in cleaned
        assert "mine" not in cleaned


class TestTheGateway:
    """Route resolution and the refusals before any byte leaves."""

    def _gateway(self, route: RouteConfig | None, behaviour: Behaviour) -> Gateway:
        registry = RouteRegistry({} if route is None else {route.name: route})
        built: list[str] = []

        def clients(config: RouteConfig) -> Any:
            built.append(config.name)
            return (
                FakeAnthropic(behaviour)
                if config.provider == "anthropic"
                else FakeOpenAI(behaviour)
            )

        gateway = Gateway(registry, clients)
        gateway.built = built  # type: ignore[attr-defined]
        return gateway

    def test_an_unconfigured_route_is_route_not_configured(self) -> None:
        """The deployment did not name a model: the stage runs its floor, spending nothing."""
        gateway = self._gateway(None, Behaviour())
        with pytest.raises(GatewayError) as refused:
            run(gateway.generate(request()))
        assert refused.value.failure_class is FailureClass.ROUTE_NOT_CONFIGURED
        assert not refused.value.retryable

    def test_a_route_that_cannot_structure_output_is_refused_before_the_call(self) -> None:
        """Capability validation happens before candidate data is sent."""
        b = Behaviour()
        route = RouteConfig(
            name=DEPLOYMENT_DEFAULT_ROUTE,
            provider="openai-compatible",
            model="m",
            base_url="http://x",
            capabilities=Capabilities(structured_output="unsupported"),
        )
        gateway = self._gateway(route, b)
        with pytest.raises(GatewayError) as refused:
            run(gateway.generate(request()))
        assert refused.value.failure_class is FailureClass.POLICY_REFUSAL
        assert b.calls == 0

    def test_a_route_not_admitted_for_the_data_class_is_refused(self) -> None:
        """A route admitted for synthetic data does not see a candidate's transcript."""
        b = Behaviour()
        route = RouteConfig(
            name=DEPLOYMENT_DEFAULT_ROUTE,
            provider="anthropic",
            model="m",
            api_key="k",
            capabilities=Capabilities(admits=("synthetic",)),
        )
        gateway = self._gateway(route, b)
        with pytest.raises(GatewayError) as refused:
            run(gateway.generate(request()))
        assert refused.value.failure_class is FailureClass.POLICY_REFUSAL
        assert b.calls == 0

    def test_a_stage_asking_more_output_than_the_route_bounds_is_refused(self) -> None:
        """The stage's bound must fit inside the route's."""
        b = Behaviour()
        route = RouteConfig(
            name=DEPLOYMENT_DEFAULT_ROUTE,
            provider="anthropic",
            model="m",
            api_key="k",
            capabilities=Capabilities(max_output_tokens=50),
        )
        gateway = self._gateway(route, b)
        with pytest.raises(GatewayError) as refused:
            run(gateway.generate(request(max_output_tokens=100)))
        assert refused.value.failure_class is FailureClass.POLICY_REFUSAL

    def test_one_client_per_route_and_the_call_goes_through(self) -> None:
        """A client is built once and reused; a good route answers."""
        b = Behaviour()
        gateway = self._gateway(anthropic_route(), b)
        first = run(gateway.generate(request()))
        second = run(gateway.generate(request()))
        assert first.structured_output == second.structured_output == {"answer": "yes"}
        assert gateway.built == [DEPLOYMENT_DEFAULT_ROUTE]  # type: ignore[attr-defined]
        assert b.calls == 2


class TestRoutesFromTheEnvironment:
    """Credentials and hosts come from the deployment, by route name."""

    def test_the_deployment_default_reads_the_interviewers_variables(self) -> None:
        """One configured model serves the interview and the evaluation (DEC-23)."""
        env = {
            "PREPEET_LLM_PROVIDER": "anthropic",
            "PREPEET_LLM_MODEL": "claude-sonnet-5",
            "PREPEET_LLM_API_KEY": SECRET,
        }
        registry = RouteRegistry.from_env(env)
        route = registry.resolve(DEPLOYMENT_DEFAULT_ROUTE)
        assert route.provider == "anthropic" and route.model == "claude-sonnet-5"
        assert route.capabilities.model_revision == "discoverable"
        assert registry.names() == (DEPLOYMENT_DEFAULT_ROUTE,)

    def test_a_named_route_reads_its_own_prefix(self) -> None:
        """A route the policy names is configured under a prefix derived from its name."""
        assert route_prefix("eu-local") == "PREPEET_MODEL_ROUTE_EU_LOCAL_"
        env = {
            "PREPEET_MODEL_ROUTE_EU_LOCAL_PROVIDER": "openai-compatible",
            "PREPEET_MODEL_ROUTE_EU_LOCAL_MODEL": "llama",
            "PREPEET_MODEL_ROUTE_EU_LOCAL_BASE_URL": "http://vllm:8000/v1",
            "PREPEET_MODEL_ROUTE_EU_LOCAL_REGION": "eu-west",
        }
        registry = RouteRegistry.from_env(env, names=("eu-local",))
        route = registry.resolve("eu-local")
        assert route.base_url == "http://vllm:8000/v1"
        assert route.capabilities.regional_processing == "eu-west"
        assert route.capabilities.model_revision == "opaque"
        assert route.capabilities.zero_retention == "unverified"

    def test_nothing_configured_means_no_routes(self) -> None:
        """An empty environment is the floors, not an error."""
        assert RouteRegistry.from_env({}).names() == ()

    def test_a_half_configured_route_refuses_at_startup(self) -> None:
        """A provider named without its key fails now, not at the first evaluation."""
        with pytest.raises(GatewayError) as refused:
            RouteRegistry.from_env({"PREPEET_LLM_PROVIDER": "anthropic", "PREPEET_LLM_MODEL": "m"})
        assert refused.value.failure_class is FailureClass.ROUTE_NOT_CONFIGURED


class TestStructuredOutputReading:
    """The reader and the validator the stages hold every reply to."""

    def test_only_one_object_is_accepted(self) -> None:
        """Arrays, prose and broken JSON are all not the object asked for."""
        assert parse_object('{"a": 1}') == {"a": 1}
        assert parse_object("[1, 2]") is None
        assert parse_object("yes") is None
        assert parse_object('{"a": ') is None

    def test_the_validator_names_every_problem(self) -> None:
        """A repair attempt is handed the whole list, not the first item."""
        schema = {
            "type": "object",
            "required": ["kind", "items", "n"],
            "additionalProperties": False,
            "properties": {
                "kind": {"type": "string", "enum": ["a", "b"]},
                "items": {"type": "array", "maxItems": 1, "items": {"type": "integer"}},
                "n": {"type": "number", "minimum": 0, "maximum": 1},
                "s": {"type": "string", "minLength": 2, "maxLength": 3},
            },
        }
        problems = schema_problems(
            schema, {"kind": "c", "items": [1, "x"], "n": 2, "s": "abcd", "extra": True}
        )
        assert any("kind" in p for p in problems)
        assert any("items[1]" in p for p in problems)
        assert any("more than 1" in p for p in problems)
        assert any("above 1" in p for p in problems)
        assert any("longer than 3" in p for p in problems)
        assert any("extra" in p for p in problems)
        assert schema_problems(schema, {"kind": "a", "items": [1], "n": 0.5}) == []
        # A boolean is not an integer, whatever Python says.
        assert schema_problems({"type": "integer"}, True)
        assert schema_problems({"type": "object"}, [])
        assert schema_problems({"type": "string", "minLength": 3}, "ab")
        assert schema_problems({"type": "number", "minimum": 3}, 2)
        assert schema_problems({"type": "array", "minItems": 1}, [])
        assert schema_problems({"type": ["string", "null"]}, None) == []


class TestTheOutputCapIsNamedInTheDialectTheRouteSpeaks:
    """Which parameter bounds the answer, per provider.

    OpenAI renamed this field: a current model refuses `max_tokens` outright
    with "Unsupported parameter", so a route sending the old name fails on
    every call and the failure classifies as invalid_input rather than as the
    configuration mistake it is. The servers that speak the same API locally -
    Ollama, vLLM, LM Studio, a Hugging Face router - did not follow the rename
    and take `max_tokens`.

    So the name belongs to the dialect rather than to the adapter, and sending
    one name to both was the reason a configured OpenAI route could not
    complete a single turn.
    """

    def test_openai_is_sent_the_current_name(self) -> None:
        """A hosted OpenAI route gets max_completion_tokens and nothing else."""
        route = RouteConfig(
            name=DEPLOYMENT_DEFAULT_ROUTE,
            provider="openai",
            model="gpt-5.5",
            api_key=SECRET,
            capabilities=Capabilities(structured_output="native", model_revision="discoverable"),
        )
        client = FakeOpenAI(Behaviour())

        run(OpenAICompatibleAdapter(route, client).generate(request()))

        assert client.last_kwargs.get("max_completion_tokens") == request().max_output_tokens
        assert "max_tokens" not in client.last_kwargs

    def test_a_local_server_is_sent_the_name_it_accepts(self) -> None:
        """A local server gets max_tokens, which is the name it still takes."""
        client = FakeOpenAI(Behaviour())

        run(OpenAICompatibleAdapter(local_route(), client).generate(request()))

        assert client.last_kwargs.get("max_tokens") == request().max_output_tokens
        assert "max_completion_tokens" not in client.last_kwargs
