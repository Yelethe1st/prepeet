"""The gateway: route resolution, capability checks, and the one call.

A stage hands in a request naming a route. The gateway finds the route,
refuses it if its descriptor cannot do what the stage needs or may not be
sent what the request carries, builds the adapter, and makes exactly one
call. Retry and fallback are the stage's decisions, made against the
failure class this returns, because the stage knows its budget and its
floor and the gateway knows neither.
"""

from __future__ import annotations

import logging
from typing import Any

from prepeet_ai.gateway.adapters import ClientFactory, adapter_for, client_for
from prepeet_ai.gateway.contract import (
    FailureClass,
    GatewayError,
    ModelRequest,
    ModelResponse,
)
from prepeet_ai.gateway.routes import RouteConfig, RouteRegistry

logger = logging.getLogger(__name__)

__all__ = ["Gateway"]


class Gateway:
    """The ModelGateway the stages depend on."""

    def __init__(self, registry: RouteRegistry, clients: ClientFactory = client_for) -> None:
        """Serve the registry's routes, building clients through the factory."""
        self._registry = registry
        self._clients = clients
        self._built: dict[str, Any] = {}

    def _client(self, route: RouteConfig) -> Any:
        if route.name not in self._built:
            self._built[route.name] = self._clients(route)
        return self._built[route.name]

    async def generate(self, request: ModelRequest) -> ModelResponse:
        """Resolve, check, call once."""
        route = self._registry.resolve(request.provider_route)
        if route.capabilities.structured_output == "unsupported":
            raise GatewayError(
                FailureClass.POLICY_REFUSAL,
                f"route {route.name} cannot produce structured output, which stage "
                f"{request.stage} requires",
            )
        if not route.admits(request.data_classification):
            raise GatewayError(
                FailureClass.POLICY_REFUSAL,
                f"route {route.name} is not admitted for {request.data_classification}",
            )
        if request.max_output_tokens > route.capabilities.max_output_tokens:
            raise GatewayError(
                FailureClass.POLICY_REFUSAL,
                f"stage {request.stage} asks for {request.max_output_tokens} output tokens; "
                f"route {route.name} bounds {route.capabilities.max_output_tokens}",
            )
        adapter = adapter_for(route, self._client(route))
        try:
            response = await adapter.generate(request)
        except GatewayError as failure:
            # Sanitized already; the class is the log line's substance.
            logger.info(
                "model route did not answer",
                extra={
                    "stage": request.stage,
                    "route": route.name,
                    "failure_class": failure.failure_class.value,
                    "retryable": failure.retryable,
                },
            )
            raise
        logger.info(
            "model route answered",
            extra={
                "stage": request.stage,
                "route": route.name,
                "latency_ms": response.latency_ms,
                "input_tokens": response.input_tokens,
                "output_tokens": response.output_tokens,
                "usage_reported": response.usage_reported,
            },
        )
        return response
