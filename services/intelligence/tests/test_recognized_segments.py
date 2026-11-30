"""A recognition becomes a segment the platform will accept, whatever its timing.

The platform refuses a final segment unless every word sits inside it with a
span of its own. The recogniser does not promise that: a word can arrive with
no alignment, with a start equal to its end, or a final can arrive with no
words at all. Each used to become a payload the platform refused, and a
refused segment is a sentence missing from the record and from the answer the
interviewer responds to.

What a missing timing becomes is an estimate, and the estimate says so. Word
timing is what delivery measures pauses from, so a gap invented here and not
marked as invented would be a pause the candidate never took.

`recognized-segments.json` is how these payloads cross the Go validator rather
than a restatement of it. This file writes the cases from the real mapping and
asserts they still match; `transcript_recognized_test.go` validates every
payload in it with `validateTranscriptPayload`. Regenerate after a deliberate
change with `PREPEET_UPDATE_CONTRACTS=1 uv run pytest tests/test_recognized_segments.py`.
"""

from __future__ import annotations

import json
import os
import pathlib
from typing import Any

import pytest

from prepeet_ai.agent.conversation import segment_payload
from prepeet_ai.agent.providers import (
    ESTIMATED_WORD_MS,
    segment_from_recognition,
    span_of,
)

REPOSITORY = pathlib.Path(__file__).resolve().parents[3]
TABLE = REPOSITORY / "packages/contracts/interaction/recognized-segments.json"


# Each case is one recognition as the provider handed it over: the words with
# their timings in seconds from the start of the audio stream (None where the
# provider gave none), where that stream began on the room clock, the
# alternative's own span, and when the final arrived.
CASES: list[dict[str, Any]] = [
    {
        "name": "every word aligned",
        "input": {
            "text": "we migrated payments",
            "words": [
                ["we", 0.0, 0.2, 0.9],
                ["migrated", 0.2, 0.8, 0.95],
                ["payments", 0.8, 1.4, 0.8],
            ],
            "offset_ms": 10_000,
            "confidence": 0.9,
            "span": [0.0, 1.4],
            "heard_at_ms": 11_600,
        },
    },
    {
        "name": "one word in the middle without alignment",
        "input": {
            "text": "we migrated payments",
            "words": [
                ["we", 0.0, 0.2, 0.9],
                ["migrated", None, None, 0.95],
                ["payments", 0.8, 1.4, 0.8],
            ],
            "offset_ms": 10_000,
            "confidence": 0.9,
            "span": [0.0, 1.4],
            "heard_at_ms": 11_600,
        },
    },
    {
        "name": "the first word without alignment",
        "input": {
            "text": "so we shipped",
            "words": [["so", None, None, 0.7], ["we", 0.5, 0.7, 0.9], ["shipped", 0.7, 1.2, 0.9]],
            "offset_ms": 2_000,
            "confidence": 0.85,
            "span": [0.1, 1.2],
            "heard_at_ms": 3_400,
        },
    },
    {
        "name": "the last word without alignment and no span",
        "input": {
            "text": "it shipped late",
            "words": [["it", 0.0, 0.3, 0.9], ["shipped", 0.3, 0.9, 0.9], ["late", None, None, 0.6]],
            "offset_ms": 0,
            "confidence": 0.8,
            "span": None,
            "heard_at_ms": 1_200,
        },
    },
    {
        "name": "no word aligned, the alternative's span known",
        "input": {
            "text": "three words here",
            "words": [
                ["three", None, None, 0.9],
                ["words", None, None, 0.9],
                ["here", None, None, 0.9],
            ],
            "offset_ms": 5_000,
            "confidence": 0.9,
            "span": [1.0, 2.5],
            "heard_at_ms": 7_800,
        },
    },
    {
        "name": "no word aligned and no span: placed before the moment it arrived",
        "input": {
            "text": "nothing aligned",
            "words": [["nothing", None, None, 0.9], ["aligned", None, None, 0.9]],
            "offset_ms": 5_000,
            "confidence": 0.9,
            "span": None,
            "heard_at_ms": 9_000,
        },
    },
    {
        "name": "a final with text and no words at all",
        "input": {
            "text": "yes exactly",
            "words": [],
            "offset_ms": 1_000,
            "confidence": 0.88,
            "span": [0.4, 1.0],
            "heard_at_ms": 2_300,
        },
    },
    {
        "name": "a word with no width",
        "input": {
            "text": "uh huh",
            "words": [["uh", 0.5, 0.5, 0.6], ["huh", 0.5, 0.9, 0.7]],
            "offset_ms": 0,
            "confidence": 0.65,
            "span": [0.5, 0.9],
            "heard_at_ms": 1_100,
        },
    },
    {
        "name": "a word that ends before it starts",
        "input": {
            "text": "backwards word",
            "words": [["backwards", 0.9, 0.4, 0.9], ["word", 0.9, 1.3, 0.9]],
            "offset_ms": 0,
            "confidence": 0.9,
            "span": [0.4, 1.3],
            "heard_at_ms": 1_500,
        },
    },
    {
        "name": "confidences outside the unit interval",
        "input": {
            "text": "overconfident",
            "words": [["overconfident", 0.0, 0.6, 1.4]],
            "offset_ms": 0,
            "confidence": -0.2,
            "span": [0.0, 0.6],
            "heard_at_ms": 800,
        },
    },
    {
        "name": "a stream that began at the very start of the room clock",
        "input": {
            "text": "first words",
            "words": [["first", None, None, 0.9], ["words", None, None, 0.9]],
            "offset_ms": 0,
            "confidence": 0.9,
            "span": None,
            "heard_at_ms": 1,
        },
    },
]


def _payload(case_input: dict[str, Any]) -> dict[str, object]:
    """The payload the agent would post for one recognition."""
    span = case_input["span"]
    segment = segment_from_recognition(
        case_input["text"],
        [tuple(word) for word in case_input["words"]],
        offset_ms=case_input["offset_ms"],
        confidence=case_input["confidence"],
        span=tuple(span) if span is not None else None,
        heard_at_ms=case_input["heard_at_ms"],
    )
    assert segment is not None
    return segment_payload(segment)


def _generated() -> dict[str, object]:
    return {
        "about": (
            "Recognitions and the transcript.segment.final payloads the agent posts for them. "
            "Written by services/intelligence/tests/test_recognized_segments.py from "
            "segment_from_recognition; every payload is validated by "
            "services/platform/internal/interview/transcript_recognized_test.go."
        ),
        "cases": [
            {"name": case["name"], "input": case["input"], "payload": _payload(case["input"])}
            for case in CASES
        ],
    }


def test_the_shared_table_matches_the_mapping() -> None:
    generated = _generated()
    if os.environ.get("PREPEET_UPDATE_CONTRACTS") == "1":
        TABLE.write_text(json.dumps(generated, indent=2) + "\n")
    assert json.loads(TABLE.read_text()) == generated, (
        "recognized-segments.json is stale; regenerate it with "
        "PREPEET_UPDATE_CONTRACTS=1 and let the Go validator judge the result"
    )


@pytest.mark.parametrize("case", CASES, ids=[case["name"] for case in CASES])
def test_every_payload_has_the_shape_the_platform_validates(case: dict[str, Any]) -> None:
    # The Go test is the authority; this is the same rule read locally, so a
    # failure names the case here rather than only on the other side.
    payload = _payload(case["input"])
    start, end = payload["start_ms"], payload["end_ms"]
    assert isinstance(start, int) and isinstance(end, int)
    assert 0 <= start < end
    assert 0.0 <= float(payload["confidence"]) <= 1.0  # type: ignore[arg-type]
    words = payload["words"]
    assert isinstance(words, list) and words
    for word in words:
        assert word["w"]
        assert start <= word["start_ms"] < word["end_ms"] <= end
        assert 0.0 <= word["confidence"] <= 1.0


def _words(case_name: str) -> list[dict[str, Any]]:
    case = next(case for case in CASES if case["name"] == case_name)
    words = _payload(case["input"])["words"]
    assert isinstance(words, list)
    return words


def test_aligned_words_carry_the_provider_timing_and_no_estimate_mark() -> None:
    words = _words("every word aligned")

    assert [(w["start_ms"], w["end_ms"]) for w in words] == [
        (10_000, 10_200),
        (10_200, 10_800),
        (10_800, 11_400),
    ]
    assert all("estimated" not in w for w in words)


def test_a_missing_alignment_is_estimated_between_its_neighbours_and_marked() -> None:
    words = _words("one word in the middle without alignment")

    assert words[1] == {
        "w": "migrated",
        "start_ms": 10_200,
        "end_ms": 10_800,
        "confidence": 0.95,
        "estimated": True,
    }
    assert "estimated" not in words[0] and "estimated" not in words[2]


def test_a_final_with_no_words_keeps_its_text_as_estimated_words() -> None:
    words = _words("a final with text and no words at all")

    assert [w["w"] for w in words] == ["yes", "exactly"]
    assert all(w["estimated"] for w in words)
    assert words[0]["start_ms"] == 1_400 and words[-1]["end_ms"] == 2_000


def test_without_any_timing_the_words_end_where_the_final_arrived() -> None:
    words = _words("no word aligned and no span: placed before the moment it arrived")

    assert words[-1]["end_ms"] == 9_000
    assert words[0]["start_ms"] == 9_000 - 2 * ESTIMATED_WORD_MS


def test_a_zero_width_word_is_given_a_millisecond_rather_than_refused() -> None:
    words = _words("a word with no width")

    assert (words[0]["start_ms"], words[0]["end_ms"]) == (500, 501)
    assert "estimated" not in words[0]


def test_an_empty_recognition_is_no_segment() -> None:
    assert (
        segment_from_recognition("   ", [], offset_ms=0, confidence=0.9, span=None, heard_at_ms=100)
        is None
    )


class _Alternative:
    def __init__(self, start: Any, end: Any) -> None:
        self.start_time = start
        self.end_time = end


def test_the_alternative_span_is_read_only_when_it_is_a_real_span() -> None:
    assert span_of(_Alternative(0.4, 1.2)) == (0.4, 1.2)
    # SpeechData defaults both to zero, which is "not given" rather than an
    # utterance that took no time.
    assert span_of(_Alternative(0.0, 0.0)) is None
    assert span_of(_Alternative(1.2, 0.4)) is None
    assert span_of(_Alternative(None, 1.0)) is None
    assert span_of(object()) is None
