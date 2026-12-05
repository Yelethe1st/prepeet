"""The engine comparison's native arm, recorded as the composed arm records (ICT-21).

The native arm is one vendor model that hears and speaks for itself, so the
controller approves nothing it says. What it must not do is leave a record a
reader could mistake for a controlled interview, or one the comparison cannot
measure: every turn names the native engine on its model_version, the
transcript and boundaries land in the same shapes the composed loop writes, and
the two tools the model is given post the same durable facts the composed arm
would, after checking them against the plan rather than taking the model's word.
"""

from __future__ import annotations

import asyncio
import dataclasses
from typing import Any

import pytest
from livekit.agents import llm

from prepeet_ai.agent.engine import NativeEngineConfig
from prepeet_ai.agent.native import (
    Heard,
    NativeRecord,
    hard_deadline_seconds,
    heard_from_message,
    native_instructions,
    native_tools,
    realtime_model,
)
from test_model_interviewer import BRIEF

VERSION = "native:openai-realtime:realtime-test"
PINNED = "This practice session is recorded so it can be evaluated."

PLAN: dict[str, object] = {
    "schema_version": "2.0",
    "time": {"target_minutes": 20, "close_reserve_seconds": 120, "max_overrun_seconds": 60},
    "stages": [
        {"id": "intro", "kind": "intro", "min_questions": 1, "max_questions": 1},
        {
            "id": "competency_questions",
            "kind": "coverage",
            "min_questions": 2,
            "max_questions": 4,
            "max_follow_ups_per_topic": 2,
        },
    ],
}

CONTEXT: dict[str, object] = {
    "schema_version": "controller-context-1",
    "coverage": [
        {
            "id": "systems_design",
            "stage_id": "competency_questions",
            "required": True,
            "dimensions": ["tradeoffs", "outcome"],
        },
        {"id": "debugging", "stage_id": "competency_questions", "required": False},
    ],
    "obligations_owed": [
        {"id": "practice-recording", "stage_id": "intro", "text": PINNED, "due": "now"}
    ],
}

NATIVE_BRIEF = dataclasses.replace(BRIEF, engine="native", plan=PLAN)


class _Timeline:
    def __init__(self) -> None:
        self.batches: list[list[dict[str, Any]]] = []
        self.endings: list[str] = []

    async def post(
        self, events: list[dict[str, object]], *, return_context: bool = False
    ) -> dict[str, object]:
        self.batches.append(events)
        return {}

    async def end(self, reason: str) -> None:
        self.endings.append(reason)


def _record() -> tuple[NativeRecord, _Timeline]:
    timeline = _Timeline()
    return NativeRecord(timeline=timeline, version=VERSION, context=CONTEXT), timeline


# What the model is told, since nothing enforces it on this arm.


def test_the_instructions_carry_the_persona_role_and_time() -> None:
    text = native_instructions(NATIVE_BRIEF, CONTEXT)
    for expected in ("Ama", "Warm and structured", "Senior Backend Engineer", "20 minutes"):
        assert expected in text


def test_the_instructions_carry_each_stage_and_its_limits() -> None:
    text = native_instructions(NATIVE_BRIEF, CONTEXT)
    assert "competency_questions" in text
    assert "2 to 4 questions" in text
    assert "at most 2 follow-ups" in text


def test_the_instructions_name_every_coverage_item_by_the_id_the_tool_takes() -> None:
    text = native_instructions(NATIVE_BRIEF, CONTEXT)
    assert "systems_design" in text and "debugging" in text
    assert "tradeoffs" in text
    assert "record_coverage" in text


def test_the_instructions_give_owed_disclosures_in_their_pinned_words() -> None:
    assert f'"{PINNED}"' in native_instructions(NATIVE_BRIEF, CONTEXT)


def test_the_instructions_say_how_to_end() -> None:
    assert "request_end" in native_instructions(NATIVE_BRIEF, CONTEXT)


def test_a_plan_of_stage_names_still_reads() -> None:
    text = native_instructions(BRIEF, {})
    assert "intro" in text and "25 minutes" in text


def test_a_stage_without_limits_and_a_brief_without_competencies_still_read() -> None:
    plan = {"stages": [{"id": "open_floor", "kind": "candidate_questions"}]}
    brief = dataclasses.replace(BRIEF, plan=plan, competencies=())
    text = native_instructions(brief, {})
    assert "- open_floor (candidate_questions)\n" in text
    assert "It assesses" not in text


# The hard deadline.


def test_the_deadline_is_the_target_and_the_permitted_overrun() -> None:
    assert hard_deadline_seconds(NATIVE_BRIEF) == 20 * 60 + 60


def test_without_a_timed_plan_the_deadline_is_the_briefs_minutes() -> None:
    assert hard_deadline_seconds(BRIEF) == 25 * 60


# Each utterance, in the shapes the composed arm writes.


def test_the_candidates_words_land_with_a_boundary_citing_them() -> None:
    record, timeline = _record()
    asyncio.run(record.heard(Heard("candidate", "I led the migration", 1000, 2600, 0.9)))
    segment, boundary = timeline.batches[0]
    assert segment["type"] == "transcript.segment.final"
    assert segment["payload"]["speaker"] == "candidate"
    assert segment["payload"]["text"] == "I led the migration"
    assert boundary["type"] == "turn.boundary"
    assert boundary["payload"]["speaker"] == "candidate"
    assert boundary["payload"]["segment_ids"] == [segment["event_id"]]
    # The vendor's own turn detection closed the answer, and the record says
    # whose it was rather than claiming the composed pacing policy.
    assert boundary["payload"]["completion_kind"] == "silence_timeout"
    assert boundary["payload"]["pacing_version"] == VERSION


def test_word_timing_is_marked_as_an_estimate_and_sits_inside_the_span() -> None:
    record, timeline = _record()
    asyncio.run(record.heard(Heard("candidate", "one two three", 1000, 1900, 0.9)))
    words = timeline.batches[0][0]["payload"]["words"]
    assert [w["w"] for w in words] == ["one", "two", "three"]
    assert all(w["estimated"] for w in words)
    assert words[0]["start_ms"] >= 1000 and words[-1]["end_ms"] <= 1900
    assert all(w["end_ms"] > w["start_ms"] for w in words)


def test_an_interviewer_turn_names_the_native_engine() -> None:
    record, timeline = _record()
    asyncio.run(record.heard(Heard("interviewer", "Tell me about it.", 3000, 4200, latency_ms=640)))
    segment, boundary = timeline.batches[0]
    assert segment["payload"]["speaker"] == "interviewer"
    assert segment["payload"]["action"] == "ask_question"
    assert boundary["payload"]["model_version"] == VERSION
    assert boundary["payload"]["route"] == "native"
    assert boundary["payload"]["latency_ms"] == 640
    assert boundary["payload"]["interrupted"] is False


def test_an_unmeasured_latency_is_absent_rather_than_zero() -> None:
    record, timeline = _record()
    asyncio.run(record.heard(Heard("interviewer", "Go on.", 3000, 3500)))
    assert "latency_ms" not in timeline.batches[0][1]["payload"]


def test_an_interruption_is_recorded() -> None:
    record, timeline = _record()
    asyncio.run(record.heard(Heard("interviewer", "So what", 3000, 3400, interrupted=True)))
    assert timeline.batches[0][1]["payload"]["interrupted"] is True


def test_a_disclosure_in_its_pinned_words_is_recorded_as_one() -> None:
    record, timeline = _record()
    asyncio.run(record.heard(Heard("interviewer", f"  {PINNED} ", 0, 2000)))
    payload = timeline.batches[0][0]["payload"]
    assert payload["action"] == "give_obliged_disclosure"
    assert payload["obligation_id"] == "practice-recording"


def test_a_paraphrased_disclosure_is_an_ordinary_turn() -> None:
    # The comparison measures whether the pinned words were said. A paraphrase
    # credited as the disclosure would measure nothing.
    record, timeline = _record()
    asyncio.run(record.heard(Heard("interviewer", "We record this session.", 0, 2000)))
    payload = timeline.batches[0][0]["payload"]
    assert payload["action"] == "ask_question"
    assert "obligation_id" not in payload


def test_nothing_said_records_nothing() -> None:
    record, timeline = _record()
    asyncio.run(record.heard(Heard("candidate", "   ", 0, 100)))
    assert timeline.batches == []


# Coverage and ending, reported by the model and checked against the plan.


def test_coverage_of_a_planned_item_is_recorded_as_an_opportunity() -> None:
    record, timeline = _record()
    answer = asyncio.run(record.record_coverage("systems_design"))
    (event,) = timeline.batches[0]
    assert event["type"] == "runtime.coverage.updated"
    assert event["payload"] == {"item_id": "systems_design", "kind": "offered"}
    assert "recorded" in answer.lower()


def test_each_coverage_report_is_recorded_so_follow_ups_can_be_counted() -> None:
    # The follow-up measure counts opportunities per item, exactly as it does
    # for the composed arm.
    record, timeline = _record()
    asyncio.run(record.record_coverage("debugging"))
    asyncio.run(record.record_coverage("debugging"))
    assert len(timeline.batches) == 2


def test_an_item_the_plan_does_not_owe_is_refused_back_to_the_model() -> None:
    record, timeline = _record()
    answer = asyncio.run(record.record_coverage("leadership"))
    assert timeline.batches == []
    assert "not a coverage item" in answer and "systems_design" in answer


def test_asking_to_end_is_held_until_the_runner_ends() -> None:
    record, timeline = _record()
    assert not record.end_requested.is_set()
    record.request_end()
    assert record.end_requested.is_set()
    # The tool does not seal: the closing words are still being spoken.
    assert timeline.endings == []


def test_the_model_is_given_exactly_the_two_tools() -> None:
    record, _ = _record()
    names = sorted(tool.info.name for tool in native_tools(record))
    assert names == ["record_coverage", "request_end"]


def test_the_tools_reach_the_record() -> None:
    record, timeline = _record()
    by_name = {tool.info.name: tool for tool in native_tools(record)}
    asyncio.run(by_name["record_coverage"]("systems_design"))
    asyncio.run(by_name["request_end"]())
    assert timeline.batches and record.end_requested.is_set()


# The SDK's conversation items, put on the room clock.


def test_a_users_message_is_the_candidate_on_the_room_clock() -> None:
    message = llm.ChatMessage(
        role="user",
        content=["I led it"],
        transcript_confidence=0.8,
        metrics={"started_speaking_at": 98.0, "stopped_speaking_at": 99.5},
    )
    heard = heard_from_message(message, now_ms=10_000, now_wall=100.0)
    assert heard == Heard("candidate", "I led it", 8_000, 9_500, 0.8)


def test_an_assistants_message_carries_its_latency_and_interruption() -> None:
    message = llm.ChatMessage(
        role="assistant",
        content=["Why?"],
        interrupted=True,
        metrics={"started_speaking_at": 99.0, "stopped_speaking_at": 99.4, "e2e_latency": 0.72},
    )
    heard = heard_from_message(message, now_ms=10_000, now_wall=100.0)
    assert heard is not None
    assert (heard.speaker, heard.interrupted, heard.latency_ms) == ("interviewer", True, 720)
    assert heard.confidence == 1.0


def test_a_message_without_timing_ends_now_and_is_given_a_span() -> None:
    message = llm.ChatMessage(role="user", content=["one two"])
    heard = heard_from_message(message, now_ms=10_000, now_wall=100.0)
    assert heard is not None
    assert heard.end_ms == 10_000 and heard.start_ms < heard.end_ms
    # The vendor reported no confidence, and none is claimed for it.
    assert heard.confidence == 0.0


def test_timing_before_the_room_clock_began_is_clamped() -> None:
    message = llm.ChatMessage(
        role="user",
        content=["early"],
        metrics={"started_speaking_at": 1.0, "stopped_speaking_at": 2.0},
    )
    heard = heard_from_message(message, now_ms=500, now_wall=100.0)
    assert heard is not None
    assert heard.start_ms == 0 and heard.end_ms > heard.start_ms


@pytest.mark.parametrize("role", ["system", "developer"])
def test_instructions_are_not_part_of_the_conversation(role: Any) -> None:
    message = llm.ChatMessage(role=role, content=["You are Ama"])
    assert heard_from_message(message, now_ms=0, now_wall=0.0) is None


# Building the vendor's model.


def test_openai_is_built_with_the_configured_model() -> None:
    config = NativeEngineConfig("openai-realtime", "gpt-realtime", "key", voice="marin")
    model = realtime_model(config)
    assert type(model).__module__.startswith("livekit.plugins.openai")
    assert model.model == "gpt-realtime"


def test_an_eu_endpoint_is_passed_through() -> None:
    config = NativeEngineConfig(
        "openai-realtime", "gpt-realtime", "key", base_url="https://eu.api.openai.com/v1"
    )
    model = realtime_model(config)
    assert "eu.api.openai.com" in str(model._opts.base_url)


def test_gemini_is_built_to_outlast_its_audio_session_limit() -> None:
    config = NativeEngineConfig("gemini-live", "gemini-live-test", "key", voice="Kore")
    model = realtime_model(config)
    assert type(model).__module__.startswith("livekit.plugins.google")
    options = model._opts  # the plugin keeps its configuration here
    assert options.context_window_compression
    assert options.session_resumption
