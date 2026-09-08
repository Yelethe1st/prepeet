"""The provider-neutral model gateway (model-backed-evaluation.md, Phase 2).

Evaluation stages depend on one interface: a typed request in, a typed
response or a typed failure out. Provider adapters translate that to
Anthropic's API or to the OpenAI-compatible chat API that OpenAI, Hugging
Face and every local server speak. Nothing outside an adapter sees a
provider's response object, error object, secret or hidden reasoning.
"""

from prepeet_ai.gateway.contract import (
    FailureClass,
    GatewayError,
    Message,
    ModelGateway,
    ModelRequest,
    ModelResponse,
)
from prepeet_ai.gateway.gateway import Gateway
from prepeet_ai.gateway.routes import (
    DEPLOYMENT_DEFAULT_ROUTE,
    Capabilities,
    RouteConfig,
    RouteRegistry,
)

__all__ = [
    "DEPLOYMENT_DEFAULT_ROUTE",
    "Capabilities",
    "FailureClass",
    "Gateway",
    "GatewayError",
    "Message",
    "ModelGateway",
    "ModelRequest",
    "ModelResponse",
    "RouteConfig",
    "RouteRegistry",
]
