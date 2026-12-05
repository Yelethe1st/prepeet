"""Providers that can enforce a stage's schema are asked to (ADR-0029).

A route's `structured_output` capability now means what it says: a native
route sends the stage's schema to the provider, a prompted route does not.
Either way the stage still validates every reply itself, because provider
enforcement is not a trust boundary.
"""

from __future__ import annotations

import asyncio

import pytest

from prepeet_ai.coaching.rewrite import rewrite_schema
from prepeet_ai.evaluation.assessment import assessment_schema
from prepeet_ai.evaluation.model_evidence import observation_schema
from prepeet_ai.gateway import (
    DEPLOYMENT_DEFAULT_ROUTE,
    Capabilities,
    FailureClass,
    GatewayError,
    RouteConfig,
    RouteRegistry,
)
from prepeet_ai.gateway.adapters import AnthropicAdapter, OpenAICompatibleAdapter
from prepeet_ai.gateway.structured import provider_schema
from prepeet_ai.transport.server import structured_stage_schemas
from test_gateway_contract import Behaviour, FakeAnthropic, FakeOpenAI, request

CONSTRAINED = {
    "type": "object",
    "required": ["quote", "count", "items"],
    "additionalProperties": False,
    "properties": {
        "quote": {"type": "string", "minLength": 1, "maxLength": 300},
        "count": {"type": "integer", "minimum": 0, "maximum": 9},
        "items": {"type": "array", "maxItems": 5, "items": {"type": "string", "enum": ["a"]}},
        "note": {"type": "string"},
    },
}


class TestTranslatingTheSchema:
    """What the provider is sent, and what it cannot be sent."""

    def test_constraints_the_providers_reject_are_left_to_local_validation(self) -> None:
        """Lengths, bounds and item counts go; types, enums and required stay."""
        sent, problems = provider_schema(CONSTRAINED, "anthropic")

        assert problems == []
        quote = sent["properties"]["quote"]
        assert quote == {"type": "string"}
        assert sent["properties"]["count"] == {"type": "integer"}
        assert sent["properties"]["items"] == {
            "type": "array",
            "items": {"type": "string", "enum": ["a"]},
        }
        assert sent["required"] == ["quote", "count", "items"]
        assert sent["additionalProperties"] is False

    def test_the_stages_own_schema_is_not_changed(self) -> None:
        """The local validator still reads the constraints from the original."""
        provider_schema(CONSTRAINED, "anthropic")
        assert CONSTRAINED["properties"]["quote"]["maxLength"] == 300  # type: ignore[index]

    def test_an_open_object_cannot_be_enforced(self) -> None:
        """Both providers require every object closed."""
        open_object = {"type": "object", "properties": {"a": {"type": "string"}}}
        _, problems = provider_schema(open_object, "anthropic")
        assert problems == ["$: an object must set additionalProperties to false"]

    def test_a_reference_is_outside_the_subset_stages_write(self) -> None:
        """prepeet-structured-1 has no $ref, and the local validator reads none."""
        referring = {**CONSTRAINED, "$defs": {"x": {"type": "string"}}}
        _, problems = provider_schema(referring, "anthropic")
        assert problems == ["$: $defs is outside prepeet-structured-1"]

    def test_openai_strict_mode_needs_every_property_required(self) -> None:
        """An optional field is something OpenAI's strict schema cannot express."""
        _, problems = provider_schema(CONSTRAINED, "openai")
        assert problems == ["$.note: openai strict mode requires every property"]

    def test_anthropic_accepts_optional_properties(self) -> None:
        """The same schema is enforceable on Anthropic."""
        assert provider_schema(CONSTRAINED, "anthropic")[1] == []


class TestTheStagesSchemas:
    """Every structured stage's real schema, against each provider."""

    def test_every_stage_schema_is_enforceable_on_anthropic(self) -> None:
        """So an Anthropic route can be made native for every stage."""
        for stage, schema in structured_stage_schemas().items():
            assert provider_schema(schema, "anthropic")[1] == [], stage

    def test_the_schemas_are_the_stages_own(self) -> None:
        """The startup sample is built by the stages' builders, not copied."""
        stages = structured_stage_schemas()
        assert set(stages) == {"evidence", "assessment", "coaching"}
        assert stages["coaching"]["required"] == rewrite_schema([1])["required"]
        assert stages["evidence"]["required"] == observation_schema(["c"], None)["required"]
        assert "competencies" in assessment_schema(["c"], ["k"], ["b"], ["e"])["properties"]


def _anthropic(mode: str) -> tuple[AnthropicAdapter, FakeAnthropic]:
    client = FakeAnthropic(Behaviour())
    route = RouteConfig(
        name=DEPLOYMENT_DEFAULT_ROUTE,
        provider="anthropic",
        model="claude-sonnet-5-5",
        capabilities=Capabilities(structured_output=mode, model_revision="discoverable"),
    )
    return AnthropicAdapter(route, client), client


def _openai(mode: str) -> tuple[OpenAICompatibleAdapter, FakeOpenAI]:
    client = FakeOpenAI(Behaviour())
    route = RouteConfig(
        name=DEPLOYMENT_DEFAULT_ROUTE,
        provider="openai",
        model="gpt",
        capabilities=Capabilities(structured_output=mode, model_revision="discoverable"),
    )
    return OpenAICompatibleAdapter(route, client), client


class TestTheAdapters:
    """The schema reaches the provider on native routes and only there."""

    def test_a_native_anthropic_route_sends_the_schema(self) -> None:
        """Through output_config.format, as the Messages API takes it."""
        adapter, client = _anthropic("native")
        response = asyncio.run(adapter.generate(request(response_schema=CONSTRAINED)))

        sent = client.last_kwargs["output_config"]["format"]
        assert sent["type"] == "json_schema"
        assert sent["schema"] == provider_schema(CONSTRAINED, "anthropic")[0]
        assert response.route_version.endswith("+native")

    def test_a_prompted_anthropic_route_does_not(self) -> None:
        """Today's behaviour, unchanged, and its version says so."""
        adapter, client = _anthropic("prompted")
        response = asyncio.run(adapter.generate(request()))

        assert "output_config" not in client.last_kwargs
        assert not response.route_version.endswith("+native")

    def test_a_native_openai_route_sends_a_strict_response_format(self) -> None:
        """The capability used to say native and send nothing."""
        adapter, client = _openai("native")
        asyncio.run(adapter.generate(request()))

        sent = client.last_kwargs["response_format"]
        assert sent["type"] == "json_schema"
        assert sent["json_schema"]["strict"] is True
        assert sent["json_schema"]["name"] == "evidence"

    def test_a_prompted_openai_route_does_not(self) -> None:
        """No response_format when the route is not native."""
        adapter, client = _openai("prompted")
        asyncio.run(adapter.generate(request()))
        assert "response_format" not in client.last_kwargs

    def test_a_schema_the_provider_cannot_take_is_refused_not_sent(self) -> None:
        """Never silently downgraded to prompting."""
        adapter, client = _openai("native")
        with pytest.raises(GatewayError) as refused:
            asyncio.run(adapter.generate(request(response_schema=CONSTRAINED)))
        assert refused.value.failure_class is FailureClass.POLICY_REFUSAL
        assert client.behaviour.calls == 0

    def test_a_native_reply_is_still_read_strictly(self) -> None:
        """Enforced or not, a reply that is not one object is a failure."""
        adapter, client = _anthropic("native")
        client.behaviour.text = "not json"
        with pytest.raises(GatewayError) as refused:
            asyncio.run(adapter.generate(request()))
        assert refused.value.failure_class is FailureClass.INVALID_STRUCTURED_OUTPUT


ENV = {"PREPEET_LLM_PROVIDER": "anthropic", "PREPEET_LLM_MODEL": "m", "PREPEET_LLM_API_KEY": "k"}


class TestRouteConfiguration:
    """Which routes are native is configuration, defaulting to prompted."""

    @pytest.mark.parametrize("provider", ["anthropic", "openai"])
    def test_hosted_routes_default_to_prompted_until_qualified(self, provider: str) -> None:
        """ADR-0029: the default changes only after the QUA suite runs native."""
        route = RouteConfig.from_env(
            {**ENV, "PREPEET_LLM_PROVIDER": provider}, DEPLOYMENT_DEFAULT_ROUTE
        )
        assert route is not None
        assert route.capabilities.structured_output == "prompted"

    def test_a_route_is_made_native_by_configuration(self) -> None:
        """One variable per route."""
        env = {**ENV, "PREPEET_LLM_STRUCTURED_OUTPUT": "native"}
        route = RouteConfig.from_env(env, DEPLOYMENT_DEFAULT_ROUTE)
        assert route is not None and route.capabilities.structured_output == "native"

    def test_an_unknown_mode_is_refused_at_startup(self) -> None:
        """A typo must not quietly mean prompted."""
        env = {**ENV, "PREPEET_LLM_STRUCTURED_OUTPUT": "nativ"}
        with pytest.raises(GatewayError) as refused:
            RouteConfig.from_env(env, DEPLOYMENT_DEFAULT_ROUTE)
        assert refused.value.failure_class is FailureClass.ROUTE_NOT_CONFIGURED


class TestTheStartupCheck:
    """A native route that cannot take a stage's schema is refused at startup."""

    def _registry(self, provider: str, mode: str) -> RouteRegistry:
        route = RouteConfig(
            name=DEPLOYMENT_DEFAULT_ROUTE,
            provider=provider,
            model="m",
            capabilities=Capabilities(structured_output=mode),
        )
        return RouteRegistry({DEPLOYMENT_DEFAULT_ROUTE: route})

    def test_a_native_route_that_cannot_enforce_a_stage_is_refused(self) -> None:
        """OpenAI strict mode cannot express the assessment's optional band."""
        registry = self._registry("openai", "native")
        with pytest.raises(GatewayError) as refused:
            registry.check_structured(structured_stage_schemas())
        assert refused.value.failure_class is FailureClass.ROUTE_NOT_CONFIGURED
        assert "assessment" in str(refused.value)

    def test_a_native_anthropic_route_passes(self) -> None:
        """Every stage's schema translates cleanly."""
        self._registry("anthropic", "native").check_structured(structured_stage_schemas())

    def test_a_prompted_route_is_not_checked(self) -> None:
        """Nothing is sent, so there is nothing to refuse."""
        self._registry("openai", "prompted").check_structured(structured_stage_schemas())


def test_schema_translation_never_mutates() -> None:
    """Translating twice gives the same answer: nothing is consumed."""
    first = provider_schema(CONSTRAINED, "anthropic")
    assert provider_schema(CONSTRAINED, "anthropic") == first
