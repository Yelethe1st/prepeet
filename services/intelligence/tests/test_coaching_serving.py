"""GeneratePracticeCoaching over the wire.

What is attacked here is the boundary rather than the rewriting, which
test_coaching_rewrite.py covers: screening is refused before anything is
read, an unrouted deployment answers "no rewrite" without fetching anybody's
transcript, a routed one fetches the sealed input through its grant and
answers the rewrite with its provenance, and a manifest that is not the
sealed shape is refused rather than coached from nothing.
"""

from __future__ import annotations

import json
from collections.abc import Iterator
from typing import Any

import grpc
import pytest
from grpc_status import rpc_status
from prepeet.intelligence.v1 import intelligence_pb2, intelligence_pb2_grpc
from prepeet.rpc.v1 import failure_pb2

from prepeet_ai.transport import server as transport
from test_coaching_rewrite import ANSWER, ROUTED_POLICY, good_reply
from test_model_evidence import RUBRIC_PATH, ScriptedGateway, pin_from

SEALED = {
    "turns": [
        {"sequence": 2, "speaker": "interviewer", "text": "Tell me about a decision you owned."},
        {"sequence": 3, "speaker": "candidate", "text": ANSWER},
        {"sequence": 5, "speaker": "candidate", "text": "I always test everything carefully."},
    ]
}


def pinned(path: Any) -> intelligence_pb2.PinnedArtifact:
    """A shipped artifact or a fixture, pinned as Go sends it."""
    pin = pin_from(path)
    return intelligence_pb2.PinnedArtifact(
        artifact_type=pin.artifact_type,
        reference=pin.reference,
        version=pin.version,
        schema_version=pin.schema_version,
        digest=pin.digest,
        body=pin.body,
    )


def coaching_request(
    *, purpose: int = intelligence_pb2.PURPOSE_PRACTICE, routed: bool = True
) -> intelligence_pb2.GeneratePracticeCoachingRequest:
    """A request as the worker sends it."""
    policy = (
        ROUTED_POLICY
        if routed
        else RUBRIC_PATH.parent.parent / "policy" / "practice-default@2.0.0.json"
    )
    return intelligence_pb2.GeneratePracticeCoachingRequest(
        context=intelligence_pb2.RequestContext(
            schema_version="1.0", request_id="ses_1", purpose=purpose
        ),
        session_id="ses_1",
        manifest=intelligence_pb2.ObjectRef(
            storage_key="sealed.json", digest="sha256:sealed", fetch_url="http://grant/sealed"
        ),
        pinned_inputs=[pinned(RUBRIC_PATH), pinned(policy)],
        evidence=[
            intelligence_pb2.StoredEvidence(
                id="ev-1",
                competency_id="ownership",
                kind="claim_unverified",
                segment_sequence=3,
                quote="In the end we shipped it and things got better.",
            ),
            intelligence_pb2.StoredEvidence(
                id="ev-2",
                competency_id="testing",
                kind="claim_unverified",
                segment_sequence=5,
                quote="I always test everything carefully.",
            ),
        ],
    )


def serving(gateway: Any) -> Iterator[intelligence_pb2_grpc.IntelligenceServiceStub]:
    """A served instance with the given gateway."""
    served, port = transport.serve(port=0, gateway=gateway)
    channel = grpc.insecure_channel(f"localhost:{port}")
    yield intelligence_pb2_grpc.IntelligenceServiceStub(channel)
    channel.close()
    served.stop(grace=None)


@pytest.fixture
def fetched(monkeypatch: pytest.MonkeyPatch) -> list[tuple[str, str]]:
    """Serve the sealed input through a recorded fetch."""
    calls: list[tuple[str, str]] = []

    def fetch(url: str, digest: str) -> bytes:
        calls.append((url, digest))
        return json.dumps(SEALED).encode()

    monkeypatch.setattr(transport, "fetch_verified", fetch)
    return calls


def failure_of(error: grpc.RpcError) -> failure_pb2.Failure:
    """The typed failure detail on a refusal."""
    status = rpc_status.from_call(error)  # type: ignore[arg-type]
    assert status is not None
    failure = failure_pb2.Failure()
    status.details[0].Unpack(failure)
    return failure


class TestCoachingOverTheWire:
    """The capability's boundary."""

    def test_a_routed_policy_answers_a_rewrite_with_its_provenance(
        self, fetched: list[tuple[str, str]]
    ) -> None:
        """The sealed input is fetched through its grant and the rewrite returned."""
        for stub in serving(ScriptedGateway(good_reply())):
            response = stub.GeneratePracticeCoaching(coaching_request())

        assert fetched == [("http://grant/sealed", "sha256:sealed")]
        document = json.loads(response.coaching)
        assert [answer["sequence"] for answer in document["answers"]] == [3, 5]
        assert response.meta.schema_version == "coaching-rewrite-1"
        assert response.meta.calculation_version == "rewrite-model-1"
        assert response.meta.policy_version == "2.1.0"
        assert response.meta.route == "deployment-default"
        assert response.meta.output_validated and response.meta.usage.provider_calls == 1

    def test_an_unrouted_policy_answers_no_rewrite_and_reads_nothing(
        self, fetched: list[tuple[str, str]]
    ) -> None:
        """No route, no fetch: nobody's answers are read to produce nothing."""
        for stub in serving(ScriptedGateway()):
            response = stub.GeneratePracticeCoaching(coaching_request(routed=False))

        assert response.coaching == b""
        assert response.meta.failure_class == "not_routed"
        assert response.meta.route == "coaching-2"
        assert not response.meta.output_validated
        assert fetched == []

    def test_no_gateway_answers_no_rewrite_and_reads_nothing(
        self, fetched: list[tuple[str, str]]
    ) -> None:
        """A deployment with no model configured runs the floor."""
        for stub in serving(None):
            response = stub.GeneratePracticeCoaching(coaching_request())

        assert response.coaching == b"" and response.meta.failure_class == "not_routed"
        assert fetched == []

    @pytest.mark.parametrize(
        "purpose", [intelligence_pb2.PURPOSE_SCREENING, intelligence_pb2.PURPOSE_UNSPECIFIED]
    )
    def test_anything_but_practice_is_refused(
        self, purpose: int, fetched: list[tuple[str, str]]
    ) -> None:
        """Coaching a screening candidate would advantage whoever screened last."""
        for stub in serving(ScriptedGateway(good_reply())):
            with pytest.raises(grpc.RpcError) as raised:
                stub.GeneratePracticeCoaching(coaching_request(purpose=purpose))

        assert raised.value.code() == grpc.StatusCode.INVALID_ARGUMENT
        assert failure_of(raised.value).code == failure_pb2.FAILURE_CODE_INVALID_INPUT
        assert fetched == []

    def test_a_manifest_without_its_grant_is_refused(self) -> None:
        """A routed request that cannot be read is refused, not coached from nothing."""
        request = coaching_request()
        request.manifest.fetch_url = ""
        for stub in serving(ScriptedGateway(good_reply())):
            with pytest.raises(grpc.RpcError) as raised:
                stub.GeneratePracticeCoaching(request)

        assert failure_of(raised.value).code == failure_pb2.FAILURE_CODE_INVALID_INPUT

    def test_a_manifest_that_is_not_the_sealed_shape_is_refused(
        self, monkeypatch: pytest.MonkeyPatch
    ) -> None:
        """Bytes that are not a sealed input are refused, not coached."""
        monkeypatch.setattr(transport, "fetch_verified", lambda url, digest: b'{"no":"turns"}')
        for stub in serving(ScriptedGateway(good_reply())):
            with pytest.raises(grpc.RpcError) as raised:
                stub.GeneratePracticeCoaching(coaching_request())

        assert failure_of(raised.value).code == failure_pb2.FAILURE_CODE_INVALID_INPUT

    def test_a_pin_that_does_not_verify_is_refused(self) -> None:
        """A policy whose bytes do not match its digest names no route at all."""
        request = coaching_request()
        request.pinned_inputs[1].digest = "sha256:" + "0" * 64
        for stub in serving(ScriptedGateway(good_reply())):
            with pytest.raises(grpc.RpcError) as raised:
                stub.GeneratePracticeCoaching(request)

        assert raised.value.code() == grpc.StatusCode.INVALID_ARGUMENT
