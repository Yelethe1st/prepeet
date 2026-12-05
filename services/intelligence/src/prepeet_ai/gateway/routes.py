"""Routes: where a stage's model work goes, and what that place can do.

A pinned policy names a route; the deployment supplies what the name
means. The artifact carries no key and no host (Go refuses one that
tries), so the same policy runs unchanged against a hosted provider in
one environment and a local server in another, and which one judged a
session is recorded on the session.

Every route publishes a capability descriptor. A stage says what it
needs, and an incompatible route is refused before any candidate data
leaves the process. Most of the descriptor is what a provider family is
known to do; the verified-terms fields default to unverified, because a
configuration file cannot prove a contract (DEC-10).
"""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field

from prepeet_ai.agent.model import ModelConfig, ModelConfigError, validate
from prepeet_ai.gateway.contract import FailureClass, GatewayError
from prepeet_ai.gateway.structured import provider_schema

__all__ = [
    "DEPLOYMENT_DEFAULT_ROUTE",
    "Capabilities",
    "RouteConfig",
    "RouteRegistry",
    "route_prefix",
]

DEPLOYMENT_DEFAULT_ROUTE = "deployment-default"
"""The route the shipped policy names. It reads the same PREPEET_LLM_*
variables the interviewer reads, so a deployment that configured a model
for the interview has configured one for evaluation, and one that has not
runs the floors. A deployment that wants the two apart names another
route in its policy and configures it under its own prefix (DEC-23)."""


def route_prefix(name: str) -> str:
    """The environment prefix a route's configuration lives under."""
    if name == DEPLOYMENT_DEFAULT_ROUTE:
        return "PREPEET_LLM_"
    cleaned = "".join(ch if ch.isalnum() else "_" for ch in name.upper())
    return f"PREPEET_MODEL_ROUTE_{cleaned}_"


@dataclass(frozen=True)
class Capabilities:
    """What a route can do, as startup validation reads it.

    The vocabulary is the spec's. Where a value is verified only by a
    contract or a region nobody can read from configuration, the default
    says so rather than assuming.
    """

    structured_output: str = "prompted"  # native | prompted | unsupported
    json_schema_subset: str = "prepeet-structured-1"
    streaming: bool = False
    cancellation: bool = True
    seed_control: str = "unsupported"  # supported | ignored | unsupported
    model_revision: str = "opaque"  # immutable | discoverable | opaque
    max_context_tokens: int = 128_000
    max_output_tokens: int = 8_000
    regional_processing: str = "unknown"
    zero_retention: str = "unverified"
    training_disabled: str = "unverified"
    # What the route may be sent. Candidate transcripts are the highest
    # class a stage sends; a route admitted for less refuses them.
    admits: tuple[str, ...] = ("candidate_transcript", "job_context", "synthetic")


def _family_capabilities(provider: str) -> Capabilities:
    """What each provider family is known to do, before any deployment override."""
    if provider == "anthropic":
        return Capabilities(model_revision="discoverable", cancellation=True)
    if provider == "openai":
        # Prompted, not native, until the QUA suite has run each structured
        # stage both ways (ADR-0029). This said native for a long time while
        # the adapter sent no schema at all; the flag now means what it says,
        # and a deployment turns it on per route with STRUCTURED_OUTPUT.
        return Capabilities(model_revision="discoverable")
    # Hugging Face routers and local servers: the chat API, best-effort JSON,
    # and a revision nobody can read from the wire.
    return Capabilities(model_revision="opaque", max_context_tokens=32_000)


_STRUCTURED_MODES = ("native", "prompted", "unsupported")


@dataclass(frozen=True)
class RouteConfig:
    """One configured route: the provider behind a name."""

    name: str
    provider: str
    model: str
    api_key: str = ""
    base_url: str = ""
    timeout_seconds: float = 20.0
    capabilities: Capabilities = field(default_factory=Capabilities)
    # The record the route was qualified under, if any: DEC-22's suite
    # writes it, Go verifies it. Carried so provenance can say so.
    qualification: str = ""

    @property
    def version(self) -> str:
        """The provenance string: provider and configured model."""
        return f"{self.provider}:{self.model}"

    @classmethod
    def from_env(cls, env: Mapping[str, str], name: str) -> RouteConfig | None:
        """Read one route by name; None when the deployment did not configure it."""
        config = ModelConfig.from_env(env, prefix=route_prefix(name))
        if config is None:
            return None
        try:
            validate(config)
        except ModelConfigError as error:
            # A half-configured route is refused loudly at startup rather
            # than discovered at the first evaluation.
            raise GatewayError(
                FailureClass.ROUTE_NOT_CONFIGURED, f"route {name}: {error}"
            ) from error
        capabilities = _family_capabilities(config.provider)
        region = env.get(f"{route_prefix(name)}REGION", "").strip()
        if region:
            capabilities = Capabilities(**{**capabilities.__dict__, "regional_processing": region})
        mode = env.get(f"{route_prefix(name)}STRUCTURED_OUTPUT", "").strip().lower()
        if mode:
            if mode not in _STRUCTURED_MODES:
                # A typo must not quietly mean prompted.
                raise GatewayError(
                    FailureClass.ROUTE_NOT_CONFIGURED,
                    f"route {name}: structured output {mode!r} is not one of {_STRUCTURED_MODES}",
                )
            capabilities = Capabilities(**{**capabilities.__dict__, "structured_output": mode})
        return cls(
            name=name,
            provider=config.provider,
            model=config.model,
            api_key=config.api_key,
            base_url=config.base_url,
            timeout_seconds=config.timeout_seconds,
            capabilities=capabilities,
            qualification=config.qualification,
        )

    def admits(self, data_classification: str) -> bool:
        """Whether this route may be sent data of the given class."""
        return data_classification in self.capabilities.admits


class RouteRegistry:
    """The routes a deployment configured, by name.

    Built once at startup from the environment. A name the policy uses
    and the registry lacks is ROUTE_NOT_CONFIGURED, which every stage
    turns into its floor: a deployment with no model configured evaluates
    exactly as it did before routes existed, and spends nothing.
    """

    def __init__(self, routes: Mapping[str, RouteConfig] | None = None) -> None:
        """Hold the configured routes."""
        self._routes = dict(routes or {})

    @classmethod
    def from_env(cls, env: Mapping[str, str], names: tuple[str, ...] = ()) -> RouteRegistry:
        """Read the deployment default and any named routes the caller lists."""
        routes: dict[str, RouteConfig] = {}
        for name in (DEPLOYMENT_DEFAULT_ROUTE, *names):
            route = RouteConfig.from_env(env, name)
            if route is not None:
                routes[name] = route
        return cls(routes)

    def resolve(self, name: str) -> RouteConfig:
        """The route behind a name, or ROUTE_NOT_CONFIGURED."""
        route = self._routes.get(name)
        if route is None:
            raise GatewayError(
                FailureClass.ROUTE_NOT_CONFIGURED,
                f"route {name} is not configured in this deployment",
            )
        return route

    def check_structured(self, schemas: Mapping[str, dict[str, object]]) -> None:
        """Refuse, at startup, a native route that cannot enforce a stage's schema.

        ADR-0029. Otherwise the first live evaluation would be the one to
        find out. A prompted route sends no schema and is not checked.
        """
        refused: list[str] = []
        for route in self._routes.values():
            if route.capabilities.structured_output != "native":
                continue
            for stage, schema in schemas.items():
                _, problems = provider_schema(dict(schema), route.provider)
                if problems:
                    refused.append(f"route {route.name}, stage {stage}: {problems[0]}")
        if refused:
            raise GatewayError(
                FailureClass.ROUTE_NOT_CONFIGURED,
                "native structured output cannot be enforced: " + "; ".join(refused),
            )

    def names(self) -> tuple[str, ...]:
        """The configured names, for a startup log line."""
        return tuple(sorted(self._routes))
