"""The gRPC server: CTR-02's contract, served.

The transport layer owns exactly two translations and nothing else: a request
envelope into capability arguments, and a capability's answer - result or
FailureError - into the response or the gRPC status with the typed Failure
detail. Capability code never imports grpc, and this module never makes a
capability decision; a rule appearing here would be a rule the tests over the
capabilities cannot see.

Run locally with `uv run python -m prepeet_ai.transport.server`; the worker's
PREPEET_INTELLIGENCE_ADDRESS points at it.

Implements the serving half of CTR-02 and the floor of CAT-02.
"""

from __future__ import annotations

import argparse
import dataclasses
import json
import logging
import os
from collections.abc import Mapping
from concurrent import futures
from pathlib import Path

import grpc
from google.rpc import code_pb2, status_pb2
from grpc_status import rpc_status
from prepeet.intelligence.v1 import intelligence_pb2, intelligence_pb2_grpc
from prepeet.rpc.v1 import failure_pb2

from prepeet_ai.articulation import service as articulation
from prepeet_ai.coaching import rewrite as coaching
from prepeet_ai.composition import composer
from prepeet_ai.evaluation import assessment as cognitive
from prepeet_ai.evaluation import service as evidence
from prepeet_ai.evaluation.model_evidence import observation_schema
from prepeet_ai.evaluation.pins import read_pins
from prepeet_ai.extraction import service as extraction
from prepeet_ai.extraction.service import fetch_verified
from prepeet_ai.gateway import Gateway, ModelGateway, RouteRegistry
from prepeet_ai.transport.envelope import Failure, FailureCode, FailureError
from prepeet_ai.transport.tracing import tracing_interceptor

logger = logging.getLogger(__name__)

_PURPOSES = {
    intelligence_pb2.PURPOSE_PRACTICE: "practice",
    intelligence_pb2.PURPOSE_SCREENING: "screening",
}


# The envelope taxonomy's wire values, keyed by the internal codes. The
# conformance tests in tests/test_rpc_contract.py hold the two enums equal, so
# a lookup by name is safe and a drift is a test failure rather than a KeyError
# in production.
def _wire_code(code_name: str) -> int:
    return int(failure_pb2.FailureCode.Value(f"FAILURE_CODE_{code_name}"))


def _abort_with(context: grpc.ServicerContext, error: FailureError) -> None:
    """Turn a capability refusal into the status the contract promises.

    Canonical status plus the typed Failure detail, per
    docs/contracts/internal-rpc.md: the caller branches on the detail's code,
    and the retry decision lives on that code in the descriptor, so nothing
    here says anything about retrying.
    """
    detail = failure_pb2.Failure(
        code=_wire_code(error.failure.code.code),
        message=error.failure.message,
        detail={key: str(value) for key, value in error.failure.detail.items()},
    )
    status = status_pb2.Status(
        code=code_pb2.INVALID_ARGUMENT,
        message=error.failure.message,
    )
    status.details.add().Pack(detail)
    context.abort_with_status(rpc_status.to_status(status))


class IntelligenceService(intelligence_pb2_grpc.IntelligenceServiceServicer):  # type: ignore[misc]
    """The service.

    Capabilities not yet built answer UNIMPLEMENTED, which is the honest
    gRPC vocabulary for exactly that.

    The gateway is optional. Without one every model-backed stage runs its
    deterministic floor, which is what a deployment with no route
    configured means, and what the tests that start this server get.
    """

    def __init__(self, gateway: ModelGateway | None = None) -> None:
        """Serve, with or without a way to reach a model."""
        super().__init__()
        self._gateway = gateway

    def EvaluateTurns(  # noqa: N802 - the generated stub's casing
        self,
        request: intelligence_pb2.EvaluateTurnsRequest,
        context: grpc.ServicerContext,
    ) -> intelligence_pb2.EvaluateTurnsResponse:
        """Extract competency-linked evidence spans from sealed turns."""
        if not request.turns:
            _abort_with(
                context,
                FailureError(
                    Failure(
                        code=FailureCode.INVALID_INPUT,
                        message="there are no turns to evaluate",
                    )
                ),
            )
            raise AssertionError("abort returns") from None

        try:
            pins = read_pins(list(request.pinned_inputs))
            spans = []
            contradictions = []
            outcome = None
            for ref in request.turns:
                outcome = evidence.evidence_from_ref(
                    ref.fetch_url,
                    ref.digest,
                    pins,
                    self._gateway,
                    request_id=request.context.request_id or request.session_id,
                    purpose=_PURPOSES.get(request.context.purpose, "practice"),
                )
                spans.extend(outcome.spans)
                contradictions.extend(outcome.contradictions)
        except FailureError as error:
            logger.info(
                "evidence extraction refused",
                extra={"code": error.failure.code.code},
            )
            _abort_with(context, error)
            raise AssertionError("abort returns") from None
        assert outcome is not None  # request.turns is non-empty

        observations = []
        for span in spans:
            observation = json.dumps(
                {
                    "kind": span.kind,
                    "quote": span.quote,
                    "segment_sequence": span.segment_sequence,
                    "char_start": span.char_start,
                    "char_end": span.char_end,
                    "start_ms": span.start_ms,
                    "end_ms": span.end_ms,
                    "extraction_version": span.extraction_version,
                    "criterion_id": span.criterion_id,
                    "anchor_relevance": span.anchor_relevance,
                },
                sort_keys=True,
                separators=(",", ":"),
            ).encode()
            observations.append(
                intelligence_pb2.CompetencyObservation(
                    competency_id=span.competency_id,
                    turn_id=str(span.segment_sequence),
                    observation=observation,
                )
            )

        for pair in contradictions:
            # A contradiction binds two statements, not a competency: the
            # observation rides with an empty competency id and the kind
            # as its discriminator. The framing is descriptive throughout;
            # nothing in this stream judges the person.
            observation = json.dumps(
                {
                    "kind": "contradiction",
                    "topic": list(pair.topic),
                    "side_a": dataclasses.asdict(pair.side_a),
                    "side_b": dataclasses.asdict(pair.side_b),
                    "extraction_version": pair.extraction_version,
                },
                sort_keys=True,
                separators=(",", ":"),
            ).encode()
            observations.append(
                intelligence_pb2.CompetencyObservation(
                    competency_id="",
                    turn_id=str(pair.side_a.segment_sequence),
                    observation=observation,
                )
            )

        # The provenance is what actually happened: which route answered,
        # whether it was the fallback, and why the preferred one did not.
        return intelligence_pb2.EvaluateTurnsResponse(
            meta=intelligence_pb2.ResponseMeta(
                schema_version=evidence.SCHEMA_VERSION,
                calculation_version=outcome.extraction_version,
                policy_version=pins.policy.version if pins.policy is not None else "none",
                prompt_version=outcome.prompt_version,
                model_version=outcome.model_version,
                input_digest=request.turns[0].digest,
                output_validated=True,
                warnings=list(outcome.warnings),
                usage=intelligence_pb2.Usage(
                    cost_units=outcome.cost_units,
                    provider_calls=outcome.provider_calls,
                    latency_ms=outcome.latency_ms,
                ),
                route=outcome.route,
                fallback_used=outcome.fallback_used,
                attempted_route=outcome.attempted_route,
                failure_class=outcome.failure_class,
            ),
            observations=observations,
        )

    def EvaluateSession(  # noqa: N802 - the generated stub's casing
        self,
        request: intelligence_pb2.EvaluateSessionRequest,
        context: grpc.ServicerContext,
    ) -> intelligence_pb2.EvaluateSessionResponse:
        """Assess the stored evidence against the pinned rubric's anchors.

        The result is a recommendation. Go's ValidateAssessment holds it to
        the rubric and the fresh store, lowers it where sufficiency fails,
        and refuses it where it stepped outside; an empty result body means
        no recommendation was made and the deterministic band stands.
        """
        try:
            pins = read_pins(list(request.pinned_inputs))
        except FailureError as error:
            _abort_with(context, error)
            raise AssertionError("abort returns") from None

        stored = [
            cognitive.StoredEvidence(
                id=span.id,
                competency_id=span.competency_id,
                kind=span.kind,
                segment_sequence=int(span.segment_sequence),
                quote=span.quote,
            )
            for span in request.evidence
        ]
        competencies = _competencies_of(pins, stored)
        outcome = cognitive.assess(
            competencies,
            stored,
            pins,
            self._gateway,
            request_id=request.context.request_id or request.session_id,
            purpose=_PURPOSES.get(request.context.purpose, "practice"),
            input_digest=request.manifest.digest,
        )
        body = (
            json.dumps(outcome.assessment, sort_keys=True, separators=(",", ":")).encode()
            if outcome.assessment is not None
            else b""
        )
        return intelligence_pb2.EvaluateSessionResponse(
            meta=intelligence_pb2.ResponseMeta(
                schema_version=cognitive.ASSESSMENT_SCHEMA_VERSION,
                calculation_version=outcome.assessor_version,
                policy_version=pins.policy.version if pins.policy is not None else "none",
                prompt_version=outcome.prompt_version,
                model_version=outcome.model_version,
                input_digest=request.manifest.digest,
                output_validated=outcome.assessment is not None,
                warnings=list(outcome.warnings),
                usage=intelligence_pb2.Usage(
                    cost_units=outcome.cost_units,
                    provider_calls=outcome.provider_calls,
                    latency_ms=outcome.latency_ms,
                ),
                route=outcome.route,
                fallback_used=outcome.fallback_used,
                attempted_route=outcome.attempted_route,
                failure_class=outcome.failure_class,
            ),
            result=body,
        )

    def AnalyzeArticulation(  # noqa: N802 - the generated stub's casing
        self,
        request: intelligence_pb2.AnalyzeArticulationRequest,
        context: grpc.ServicerContext,
    ) -> intelligence_pb2.AnalyzeArticulationResponse:
        """Measure delivery deterministically from the sealed transcript (ART-01)."""
        try:
            analysis = articulation.analysis_from_ref(
                request.manifest.fetch_url, request.manifest.digest
            )
        except FailureError as error:
            logger.info("articulation refused", extra={"code": error.failure.code.code})
            _abort_with(context, error)
            raise AssertionError("abort returns") from None

        return intelligence_pb2.AnalyzeArticulationResponse(
            meta=intelligence_pb2.ResponseMeta(
                schema_version=articulation.SCHEMA_VERSION,
                calculation_version=articulation.CALCULATION_VERSION,
                policy_version=articulation.POLICY_VERSION,
                input_digest=request.manifest.digest,
                output_validated=True,
                usage=intelligence_pb2.Usage(cost_units=0, provider_calls=0),
            ),
            analysis=analysis,
        )

    def GeneratePracticeCoaching(  # noqa: N802 - the generated stub's casing
        self,
        request: intelligence_pb2.GeneratePracticeCoachingRequest,
        context: grpc.ServicerContext,
    ) -> intelligence_pb2.GeneratePracticeCoachingResponse:
        """Rewrite evidenced answers from the candidate's own words (rewrite-model-1).

        Practice only, refused for anything else: coaching a screening
        candidate mid-pipeline would advantage whoever screened last. The
        route is read before the transcript is fetched, so an unrouted
        deployment never reads anybody's answers to produce nothing. An
        empty body means no rewrite, and Go's coaching-2 stands.
        """
        purpose = _PURPOSES.get(request.context.purpose, "")
        if purpose != "practice":
            _abort_with(
                context,
                FailureError(
                    Failure(
                        code=FailureCode.INVALID_INPUT,
                        message="coaching is practice only",
                    )
                ),
            )
            raise AssertionError("abort returns")
        try:
            pins = read_pins(list(request.pinned_inputs))
            routed = pins.policy is not None and pins.policy.route(coaching.STAGE) is not None
            turns: list[coaching.Turn] = []
            if routed and self._gateway is not None:
                turns = _sealed_turns(request.manifest.fetch_url, request.manifest.digest)
        except FailureError as error:
            _abort_with(context, error)
            raise AssertionError("abort returns") from None

        evidence = [
            coaching.StoredEvidence(
                id=span.id,
                competency_id=span.competency_id,
                kind=span.kind,
                segment_sequence=int(span.segment_sequence),
                quote=span.quote,
            )
            for span in request.evidence
        ]
        outcome = coaching.rewrite(
            turns,
            evidence,
            pins,
            self._gateway,
            request_id=request.context.request_id or request.session_id,
            purpose=purpose,
            input_digest=request.manifest.digest,
        )
        body = (
            json.dumps(outcome.document, sort_keys=True, separators=(",", ":")).encode()
            if outcome.document is not None
            else b""
        )
        return intelligence_pb2.GeneratePracticeCoachingResponse(
            meta=intelligence_pb2.ResponseMeta(
                schema_version=coaching.COACHING_SCHEMA_VERSION,
                calculation_version=outcome.rewriter_version,
                policy_version=pins.policy.version if pins.policy is not None else "none",
                prompt_version=outcome.prompt_version,
                model_version=outcome.model_version,
                input_digest=request.manifest.digest,
                output_validated=outcome.document is not None,
                warnings=list(outcome.warnings),
                usage=intelligence_pb2.Usage(
                    cost_units=outcome.cost_units,
                    provider_calls=outcome.provider_calls,
                    latency_ms=outcome.latency_ms,
                ),
                route=outcome.route,
                fallback_used=outcome.fallback_used,
                attempted_route=outcome.attempted_route,
                failure_class=outcome.failure_class,
            ),
            coaching=body,
        )

    def ExtractCandidateProfile(  # noqa: N802 - the generated stub's casing
        self,
        request: intelligence_pb2.ExtractCandidateProfileRequest,
        context: grpc.ServicerContext,
    ) -> intelligence_pb2.ExtractCandidateProfileResponse:
        """Read a candidate document into span-linked structured facts."""
        try:
            claims = extraction.extract_document(
                fetch_url=request.document.fetch_url,
                media_type=request.document.media_type,
                digest=request.document.digest,
            )
        except FailureError as error:
            logger.info(
                "extraction refused",
                extra={"code": error.failure.code.code},
            )
            _abort_with(context, error)
            raise AssertionError("abort returns") from None

        return intelligence_pb2.ExtractCandidateProfileResponse(
            meta=intelligence_pb2.ResponseMeta(
                schema_version=extraction.SCHEMA_VERSION,
                calculation_version=extraction.EXTRACTOR_VERSION,
                policy_version="none",
                input_digest=request.document.digest,
                output_validated=True,
                usage=intelligence_pb2.Usage(cost_units=0, provider_calls=0),
            ),
            claims=[
                intelligence_pb2.ProfileClaim(
                    kind=claim.kind,
                    value=claim.value,
                    source_span=claim.source_span,
                )
                for claim in claims
            ],
        )

    def ComposeSessionBundle(  # noqa: N802 - the generated stub's casing
        self,
        request: intelligence_pb2.ComposeSessionBundleRequest,
        context: grpc.ServicerContext,
    ) -> intelligence_pb2.ComposeSessionBundleResponse:
        """Compose the immutable bundle for one session."""
        purpose = _PURPOSES.get(request.context.purpose, "")

        pinned = [
            composer.Pinned(
                artifact_type=pin.artifact_type,
                reference=pin.reference,
                version=pin.version,
                schema_version=pin.schema_version,
                digest=pin.digest,
                body=bytes(pin.body),
            )
            for pin in request.pinned_inputs
        ]

        try:
            bundle = composer.compose(
                session_id=request.session_id,
                blueprint_id=request.blueprint_id,
                purpose=purpose,
                pinned=pinned,
            )
        except FailureError as error:
            logger.info(
                "composition refused",
                extra={"code": error.failure.code.code, "session_id": request.session_id},
            )
            _abort_with(context, error)
            raise AssertionError("abort returns") from None

        return intelligence_pb2.ComposeSessionBundleResponse(
            meta=intelligence_pb2.ResponseMeta(
                schema_version=composer.SCHEMA_VERSION,
                calculation_version=composer.CALCULATION_VERSION,
                policy_version="none",
                output_validated=True,
                usage=intelligence_pb2.Usage(cost_units=0, provider_calls=0),
            ),
            bundle=intelligence_pb2.ObjectRef(
                storage_key=bundle.storage_key,
                digest=bundle.digest,
                media_type="application/json",
            ),
            bundle_revision=bundle.revision,
            bundle_body=bundle.body,
        )


def _sealed_turns(fetch_url: str, digest: str) -> list[coaching.Turn]:
    """Fetch and verify the sealed input, and read its turns.

    Raises:
        FailureError: INVALID_INPUT for a request missing its grant or a
            document that is not the sealed shape; ARTIFACT_NOT_FOUND from
            the verified fetch.
    """
    if not fetch_url or not digest:
        raise FailureError(
            Failure(
                code=FailureCode.INVALID_INPUT,
                message="the manifest needs a fetch URL and its digest",
            )
        )
    body = fetch_verified(fetch_url, digest)
    try:
        return [
            coaching.Turn(
                sequence=int(turn["sequence"]),
                speaker=str(turn["speaker"]),
                text=str(turn["text"]),
            )
            for turn in json.loads(body)["turns"]
        ]
    except (json.JSONDecodeError, KeyError, TypeError, ValueError) as error:
        raise FailureError(
            Failure(
                code=FailureCode.INVALID_INPUT,
                message="the manifest is not the sealed evaluation document shape",
            )
        ) from error


def _competencies_of(
    pins: object, evidence: list[cognitive.StoredEvidence]
) -> list[dict[str, str]]:
    """Every competency in scope, named.

    The rubric names the ones it judges explicitly; the evidence names the
    rest, because a practice rubric judges any role's competencies through
    its default criteria and cannot enumerate them. Sorted, so two runs
    over the same session ask the same question.
    """
    names: dict[str, str] = {}
    rubric = getattr(pins, "rubric", None)
    if rubric is not None:
        for competency in rubric.body.get("competencies", []):
            if isinstance(competency, dict) and competency.get("id"):
                names[str(competency["id"])] = str(competency.get("name", competency["id"]))
    for span in evidence:
        names.setdefault(span.competency_id, span.competency_id)
    return [{"id": key, "name": names[key]} for key in sorted(names)]


class TLSConfigError(Exception):
    """Configuration that cannot produce the transport it claims to."""


@dataclasses.dataclass(frozen=True)
class TLSConfig:
    """The server half of this hop's transport security.

    The control plane sends interview briefs over this connection and receives
    transcripts back, so it carries candidate speech. Both ends were plaintext
    with no way to change that, while a comment on the Go dial said the
    deployed path had TLS. This is that path, on the serving side.

    Empty is plaintext, deliberately: `make dev` must not need a certificate
    authority, and refusing to start without one would push every contributor
    towards a shared certificate, which is worse than none. The environments
    where plaintext is not acceptable refuse it in the *client's*
    configuration, where the environment name is known; a server cannot tell
    whether the plaintext it was asked for is a laptop or a mistake.
    """

    cert_file: str = ""
    key_file: str = ""
    # Present means client certificates are required, not merely accepted. A
    # mutual configuration that only requests them authenticates nobody while
    # reading as though it does.
    client_ca_file: str = ""

    @classmethod
    def from_env(cls, env: Mapping[str, str]) -> TLSConfig:
        """Read the configuration without consulting the real environment."""
        return cls(
            cert_file=env.get("PREPEET_RPC_TLS_CERT_FILE", "").strip(),
            key_file=env.get("PREPEET_RPC_TLS_KEY_FILE", "").strip(),
            client_ca_file=env.get("PREPEET_RPC_TLS_CLIENT_CA_FILE", "").strip(),
        )

    @property
    def enabled(self) -> bool:
        """Whether a server certificate was configured at all."""
        return bool(self.cert_file and self.key_file)

    @property
    def mutual(self) -> bool:
        """Whether the client must present a certificate this server trusts."""
        return self.enabled and bool(self.client_ca_file)

    def validate(self) -> None:
        """Refuse a configuration that would serve less than it appears to.

        Half a pair and a lone client authority both fail here rather than at
        bind time, because at bind time the only symptom is a server that came
        up plaintext and said nothing.
        """
        if bool(self.cert_file) != bool(self.key_file):
            raise TLSConfigError(
                "PREPEET_RPC_TLS_CERT_FILE and PREPEET_RPC_TLS_KEY_FILE "
                "must be set together or not at all"
            )
        if self.client_ca_file and not self.enabled:
            raise TLSConfigError(
                "PREPEET_RPC_TLS_CLIENT_CA_FILE needs a server certificate: "
                "client authentication cannot be required over plaintext"
            )

    def read(self) -> grpc.ServerCredentials:
        """Load the material and build the credentials.

        A path that does not resolve names itself. The material never reaches
        an error message: a key file that failed to parse must not have its
        contents quoted into a log line.
        """
        self.validate()
        certificate = _read_file(self.cert_file)
        key = _read_file(self.key_file)
        root = _read_file(self.client_ca_file) if self.client_ca_file else None
        return grpc.ssl_server_credentials(
            [(key, certificate)],
            root_certificates=root,
            require_client_auth=root is not None,
        )


def _read_file(path: str) -> bytes:
    try:
        return Path(path).read_bytes()
    except OSError as error:
        raise TLSConfigError(f"reading {path}: {error.strerror}") from None


def serve(
    port: int, tls: TLSConfig | None = None, gateway: ModelGateway | None = None
) -> tuple[grpc.Server, int]:
    """Start the server; the caller owns its lifetime.

    Returns the bound port as well as the server, because port 0 asks the
    operating system to choose and a caller - a test most of all - needs to
    know what it chose.

    `tls` defaults to plaintext so the local stack and the tests that call this
    directly need no certificate. What is served is logged either way, because
    the failure worth catching is a deployment that meant to be encrypted and
    silently was not.
    """
    # The interceptor joins each call to the trace the Go worker sent, so the
    # work this plane does appears under the request that caused it rather than
    # as an unattached island. PLT-08.
    server = grpc.server(
        futures.ThreadPoolExecutor(max_workers=8),
        interceptors=[tracing_interceptor()],
    )
    intelligence_pb2_grpc.add_IntelligenceServiceServicer_to_server(
        IntelligenceService(gateway), server
    )
    if tls is not None and tls.enabled:
        bound = server.add_secure_port(f"[::]:{port}", tls.read())
        transport_name = "mutual-tls" if tls.mutual else "tls"
    else:
        if tls is not None:
            # A half-configured pair would otherwise land here as plaintext.
            tls.validate()
        bound = server.add_insecure_port(f"[::]:{port}")
        transport_name = "plaintext"
    if bound == 0:
        raise RuntimeError(f"the server could not bind port {port}")
    server.start()
    logger.info(
        "intelligence serving",
        extra={"bound_port": bound, "transport": transport_name},
    )
    return server, bound


def structured_stage_schemas() -> dict[str, dict[str, object]]:
    """Every structured stage's response schema, built by the stage itself.

    The allowlists are placeholders: their values change per session and the
    keywords a provider might reject do not. Built here, the composition root,
    because the gateway may not import the stages that use it.
    """
    return {
        "evidence": observation_schema(["competency"], ["criterion"]),
        "assessment": cognitive.assessment_schema(["competency"], ["criterion"], ["band"], ["e"]),
        "coaching": coaching.rewrite_schema([1]),
    }


def main() -> None:
    """Serve until interrupted."""
    logging.basicConfig(level=logging.INFO)
    parser = argparse.ArgumentParser(description="The Prepeet intelligence plane.")
    parser.add_argument("--port", type=int, default=50051)
    arguments = parser.parse_args()

    # The routes the deployment configured, read once. None configured is
    # not an error: every model-backed stage then runs its floor, and the
    # log line says so rather than leaving it to be discovered per session.
    registry = RouteRegistry.from_env(os.environ)
    # A native route that cannot enforce a stage's schema stops startup here
    # rather than failing the first evaluation (ADR-0029).
    registry.check_structured(structured_stage_schemas())
    logger.info("model routes configured", extra={"routes": list(registry.names())})
    server, _ = serve(arguments.port, TLSConfig.from_env(os.environ), Gateway(registry))
    server.wait_for_termination()


if __name__ == "__main__":
    main()
