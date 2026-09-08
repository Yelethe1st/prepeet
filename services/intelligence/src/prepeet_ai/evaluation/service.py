"""The evidence capability's boundary: fetch the sealed input, extract.

The sealed evaluation-input document arrives as a scoped grant plus the
digest it must hash to, exactly like every other pinned read. Extraction
runs only over verified bytes, so a span can never claim provenance in a
conversation nobody checked.

Which extractor runs is the pinned policy's choice: a policy that routes
the evidence stage asks the model through the gateway and falls back to
evidence-1 when it does not answer or does not ground; one that does not
runs evidence-1 and touches nothing else.
"""

from __future__ import annotations

import json

from prepeet_ai.evaluation.evidence import (
    EXTRACTION_VERSION,
    Contradiction,
    EvidenceSpan,
    extract_contradictions,
    extract_evidence,
)
from prepeet_ai.evaluation.model_evidence import ExtractionOutcome, extract
from prepeet_ai.evaluation.pins import Pins
from prepeet_ai.extraction.service import fetch_verified
from prepeet_ai.gateway.contract import ModelGateway
from prepeet_ai.transport.envelope import Failure, FailureCode, FailureError

SCHEMA_VERSION = "0.2"
"""The observation schema: kind, quote, character range, clock range, and
from 0.2 the criterion the words bear on and one bounded sentence saying
how. Both empty from the floor; additive, so a 0.1 reader still reads."""

__all__ = [
    "EXTRACTION_VERSION",
    "SCHEMA_VERSION",
    "Contradiction",
    "EvidenceSpan",
    "ExtractionOutcome",
    "evidence_from_ref",
    "extract_contradictions",
    "extract_evidence",
]


def evidence_from_ref(
    fetch_url: str,
    digest: str,
    pins: Pins | None = None,
    gateway: ModelGateway | None = None,
    *,
    request_id: str = "",
    purpose: str = "practice",
) -> ExtractionOutcome:
    """Fetch one sealed input document and extract under the pinned policy.

    Raises:
        FailureError: INVALID_INPUT for a request missing its grant or a
            document that is not the sealed shape; ARTIFACT_NOT_FOUND from
            the verified fetch.
    """
    if not fetch_url or not digest:
        raise FailureError(
            Failure(
                code=FailureCode.INVALID_INPUT,
                message="the sealed input needs a fetch URL and its digest",
            )
        )

    body = fetch_verified(fetch_url, digest)
    try:
        document = json.loads(body)
        turns = document["turns"]
        competencies = document["competencies"]
    except (json.JSONDecodeError, KeyError, TypeError) as error:
        raise FailureError(
            Failure(
                code=FailureCode.INVALID_INPUT,
                message="the sealed input is not the evaluation document shape",
            )
        ) from error

    return extract(
        turns,
        competencies,
        pins or Pins(),
        gateway,
        request_id=request_id,
        purpose=purpose,
        input_digest=digest,
    )
