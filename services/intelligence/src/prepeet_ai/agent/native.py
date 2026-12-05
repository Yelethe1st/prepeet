"""The engine comparison's native arm: one vendor model in the room (ICT-21).

The composed loop proposes every utterance to Go and speaks only what Go
approves. This arm cannot: a vendor realtime model hears and speaks for itself,
which is exactly what the comparison measures. So it is a second entry point,
not a branch in Conversation, and everything here is about keeping its record
honest and comparable:

- every interviewer turn names the native engine on its model_version, so no
  reader can take it for a turn the controller approved;
- the transcript and the turn boundaries land in the shapes the composed loop
  writes, so the same measurements can be derived from both arms;
- the model is given the plan as instructions and two tools, and what the
  tools report is checked against the plan before it is recorded, because the
  model's word is the only source on this arm.

Only sessions the server assigned to the native arm under DEC-41 reach this
module; startup refuses everything else.
"""

from __future__ import annotations

import asyncio
import re
from collections.abc import Mapping
from dataclasses import dataclass
from typing import Any

from prepeet_ai.agent.conversation import _event, segment_payload
from prepeet_ai.agent.engine import NativeEngineConfig
from prepeet_ai.agent.model import stage_names
from prepeet_ai.agent.ports import (
    ACTION_GIVE_DISCLOSURE,
    Timeline,
    TranscriptSegment,
    TranscriptWord,
)
from prepeet_ai.agent.timeline import Brief

__all__ = [
    "NATIVE_ROUTE",
    "Heard",
    "NativeRecord",
    "hard_deadline_seconds",
    "heard_from_message",
    "native_instructions",
    "native_tools",
    "realtime_model",
]

NATIVE_ROUTE = "native"
"""The route every native turn records, beside the engine on its model_version."""

_VENDOR_TURN_ENDING = "silence_timeout"
"""How a native answer is recorded as closing.

The vendor's own turn detection decided it, from the candidate's audio; the
nearest of the platform's completion kinds is a silence ending. Which policy
it was is carried on pacing_version, so it is never read as the composed one.
"""

_MS_PER_ESTIMATED_WORD = 350
"""Span given to an utterance the SDK reported without timing, per word."""


@dataclass(frozen=True)
class Heard:
    """One finished utterance on the room clock, from either side."""

    speaker: str
    text: str
    start_ms: int
    end_ms: int
    # The vendor's transcription confidence for the candidate. Zero when it
    # reported none: nothing is claimed for a transcript nobody scored.
    confidence: float = 1.0
    interrupted: bool = False
    # End of the candidate's speech to the interviewer starting to answer, as
    # the SDK measured it. None when it could not, never zero.
    latency_ms: int | None = None


def heard_from_message(message: Any, *, now_ms: int, now_wall: float) -> Heard | None:
    """Read one SDK conversation item as an utterance on the room clock.

    The SDK times speech in wall-clock seconds and the timeline is on the room
    clock (ADR-0013), so each instant is placed by its distance from now on
    both. An item with no timing ends now and is given a span from its length,
    because a segment must be a span and nothing better is known.
    """
    speaker = {"user": "candidate", "assistant": "interviewer"}.get(getattr(message, "role", ""))
    if speaker is None:
        return None
    text = (getattr(message, "text_content", None) or "").strip()
    metrics: Mapping[str, Any] = getattr(message, "metrics", None) or {}

    def placed(wall: float) -> int:
        return max(0, now_ms - round((now_wall - wall) * 1000))

    started, stopped = metrics.get("started_speaking_at"), metrics.get("stopped_speaking_at")
    if isinstance(started, int | float) and isinstance(stopped, int | float):
        start_ms, end_ms = placed(started), placed(stopped)
    else:
        end_ms = now_ms
        start_ms = max(0, end_ms - _MS_PER_ESTIMATED_WORD * max(len(text.split()), 1))
    end_ms = max(end_ms, start_ms + max(len(text.split()), 1))

    latency = metrics.get("e2e_latency")
    if speaker == "candidate":
        reported = getattr(message, "transcript_confidence", None)
        confidence = float(reported) if isinstance(reported, int | float) else 0.0
    else:
        confidence = 1.0
    return Heard(
        speaker=speaker,
        text=text,
        start_ms=start_ms,
        end_ms=end_ms,
        confidence=min(max(confidence, 0.0), 1.0),
        interrupted=bool(getattr(message, "interrupted", False)),
        latency_ms=round(latency * 1000) if isinstance(latency, int | float) else None,
    )


def _estimated_segment(heard: Heard) -> TranscriptSegment:
    """The utterance as a segment, its words spread evenly and marked as estimates.

    Neither vendor aligns words in its realtime transcript, and Go refuses a
    final segment without word timing. Marking every word estimated is what
    keeps delivery measures from reading pauses into placement nobody measured.
    """
    words = heard.text.split()
    width = (heard.end_ms - heard.start_ms) / len(words)
    timed = tuple(
        TranscriptWord(
            text=word,
            start_ms=heard.start_ms + int(index * width),
            end_ms=max(heard.start_ms + int((index + 1) * width), heard.start_ms + index + 1),
            confidence=heard.confidence,
            estimated=True,
        )
        for index, word in enumerate(words)
    )
    return TranscriptSegment(
        speaker=heard.speaker,
        text=heard.text,
        start_ms=heard.start_ms,
        end_ms=max(heard.end_ms, timed[-1].end_ms),
        confidence=heard.confidence,
        words=timed,
    )


def _normalized(text: str) -> str:
    return re.sub(r"\s+", " ", text).strip()


class NativeRecord:
    """Writes what the native session said and did to the durable timeline."""

    def __init__(self, *, timeline: Timeline, version: str, context: Mapping[str, object]) -> None:
        """Bind to one session's timeline, engine version and projection."""
        self._timeline = timeline
        self._version = version
        self._coverage = [
            str(item["id"])
            for item in _dicts(context.get("coverage"))
            if isinstance(item.get("id"), str)
        ]
        self._owed = {
            _normalized(str(owed["text"])): str(owed["id"])
            for owed in _dicts(context.get("obligations_owed"))
            if owed.get("id") and owed.get("text")
        }
        self.end_requested = asyncio.Event()

    async def heard(self, heard: Heard) -> None:
        """Record one finished utterance and the boundary after it."""
        if not heard.text.strip():
            return
        segment = _estimated_segment(heard)
        if heard.speaker == "candidate":
            event = _event("transcript.segment.final", segment_payload(segment))
            boundary: dict[str, object] = {
                "speaker": "candidate",
                "completion_kind": _VENDOR_TURN_ENDING,
                "segment_ids": [event["event_id"]],
                "pacing_version": self._version,
            }
            await self._timeline.post([event, _event("turn.boundary", boundary)])
            return
        # Credited as a disclosure only in its pinned words. The fold checks
        # the text again, word for word, so a near miss is never counted.
        obligation = self._owed.get(_normalized(heard.text), "")
        spoken: dict[str, object] = {
            **segment_payload(segment),
            "action": ACTION_GIVE_DISCLOSURE if obligation else "ask_question",
            **({"obligation_id": obligation} if obligation else {}),
        }
        boundary = {
            "speaker": "interviewer",
            "model_version": self._version,
            "route": NATIVE_ROUTE,
            "interrupted": heard.interrupted,
            "authorized_text": "",
            **({"latency_ms": heard.latency_ms} if heard.latency_ms is not None else {}),
        }
        await self._timeline.post(
            [_event("transcript.segment.final", spoken), _event("turn.boundary", boundary)]
        )

    async def record_coverage(self, item_id: str) -> str:
        """Record an opportunity on a planned coverage item; answer the model.

        One fact per report, as the composed arm records one per question, so
        the follow-up measure counts both arms the same way. An item the plan
        does not owe is refused back to the model and never recorded.
        """
        if item_id not in self._coverage:
            known = ", ".join(self._coverage) or "none"
            return f"{item_id!r} is not a coverage item in this plan. The items are: {known}."
        await self._timeline.post(
            [_event("runtime.coverage.updated", {"item_id": item_id, "kind": "offered"})]
        )
        return f"Recorded a question on {item_id}."

    def request_end(self) -> str:
        """Note that the model has finished; the runner ends after its closing words."""
        self.end_requested.set()
        return "The interview will end when you finish speaking. Say nothing more after that."


def _dicts(value: object) -> list[dict[str, Any]]:
    return [item for item in value if isinstance(item, dict)] if isinstance(value, list) else []


def native_tools(record: NativeRecord) -> list[Any]:
    """The two tools the native model is given, bound to one session's record."""
    from livekit.agents import llm

    async def record_coverage(coverage_item_id: str) -> str:
        """Record that you asked about a coverage item. Call it for every question on one.

        Args:
            coverage_item_id: The item's id, exactly as listed in your instructions.
        """
        return await record.record_coverage(coverage_item_id)

    async def request_end() -> str:
        """End the interview. Call it once, after you have said your closing words."""
        return record.request_end()

    return [llm.function_tool(record_coverage), llm.function_tool(request_end)]


def _plan_time(plan: Mapping[str, object]) -> Mapping[str, object]:
    time = plan.get("time")
    return time if isinstance(time, dict) else {}


def hard_deadline_seconds(brief: Brief) -> int:
    """When the session must end: the plan's target plus its permitted overrun.

    The same deadline Go enforces with its own seal; the runner holds it as
    well so a model that never asks to end does not talk past it while the
    seal is in flight.
    """
    time = _plan_time(brief.plan)
    target = time.get("target_minutes")
    if not isinstance(target, int) or target <= 0:
        return brief.minutes * 60
    overrun = time.get("max_overrun_seconds")
    return target * 60 + (overrun if isinstance(overrun, int) and overrun > 0 else 0)


def _stage_lines(plan: Mapping[str, object]) -> list[str]:
    stages = plan.get("stages")
    lines = []
    for stage in stages if isinstance(stages, list) else []:
        if not isinstance(stage, dict):
            continue
        line = f"- {stage.get('id')} ({stage.get('kind', 'stage')})"
        low, high = stage.get("min_questions"), stage.get("max_questions")
        if isinstance(low, int) and isinstance(high, int):
            line += f": {low} to {high} questions"
        follow_ups = stage.get("max_follow_ups_per_topic")
        if isinstance(follow_ups, int):
            line += f", at most {follow_ups} follow-ups per topic"
        lines.append(line)
    if not lines:
        lines = [f"- {name}" for name in stage_names(dict(plan))]
    return lines


def native_instructions(brief: Brief, context: Mapping[str, object]) -> str:
    """The plan, persona and limits as the native model's standing instructions.

    On this arm instructions are the only control there is, so they carry what
    the controller would have enforced: the stages and their limits, the
    coverage the plan owes, the disclosures in their pinned words, and the time.
    """
    time = _plan_time(brief.plan)
    target = time.get("target_minutes")
    minutes = target if isinstance(target, int) and target > 0 else brief.minutes
    lines = [
        f"You are {brief.persona_name}, interviewing a candidate for the role of "
        f"{brief.role_title}. Your style: {brief.persona_style}. {brief.persona_description}",
        f"This practice interview is spoken aloud and runs for {minutes} minutes. Ask one "
        "question at a time, then listen. Keep your turns short. Do not score, grade or "
        "coach their answers.",
    ]
    if brief.competencies:
        lines.append("It assesses: " + ", ".join(brief.competencies) + ".")
    lines += ["", "Run the interview in these stages, in order:", *_stage_lines(brief.plan)]

    coverage = _dicts(context.get("coverage"))
    if coverage:
        lines += [
            "",
            "The plan owes the candidate a chance to speak to each of these. Every time you ask "
            "a question about one, follow-ups included, call record_coverage with its id:",
        ]
        for item in coverage:
            need = "required" if item.get("required") else "if there is time"
            line = f"- {item.get('id')} (stage {item.get('stage_id', '?')}, {need})"
            dimensions = [str(d) for d in item.get("dimensions") or []]
            if dimensions:
                line += "; explore: " + ", ".join(dimensions)
            lines.append(line)

    owed = [o for o in _dicts(context.get("obligations_owed")) if o.get("text")]
    if owed:
        lines += [
            "",
            "You must say each of these exactly as written, as a sentence on its own, before "
            "the stage named moves on. Do not paraphrase them:",
        ]
        lines += [f'- (stage {o.get("stage_id", "?")}) "{o["text"]}"' for o in owed]

    lines += [
        "",
        f"When the stages are done, or about {minutes} minutes have passed, thank the candidate, "
        "tell them the interview is over, and then call request_end. The interview is ended "
        f"for you at {hard_deadline_seconds(brief) // 60} minutes, whether or not you have "
        "finished.",
    ]
    return "\n".join(lines)


def realtime_model(config: NativeEngineConfig) -> Any:
    """The vendor's realtime model through its livekit-agents plugin.

    Plugin defaults are kept unless the comparison needs otherwise, so each arm
    is measured as its vendor ships it. Gemini Live cuts an audio session at
    about fifteen minutes and a connection at about ten unless context
    compression and session resumption are on, and an interview runs longer.
    OpenAI Realtime allows sixty minutes and the plugin renews before that.
    """
    if config.engine == "gemini-live":
        from google.genai import types
        from livekit.plugins import google

        # Only what is configured is passed, so an unset voice is the plugin's own.
        chosen: dict[str, Any] = {"voice": config.voice} if config.voice else {}
        return google.realtime.RealtimeModel(
            model=config.model,
            api_key=config.api_key,
            **chosen,
            context_window_compression=types.ContextWindowCompressionConfig(
                sliding_window=types.SlidingWindow()
            ),
            session_resumption=types.SessionResumptionConfig(),
        )
    from livekit.plugins import openai

    options: dict[str, Any] = {"voice": config.voice} if config.voice else {}
    if config.base_url:
        options["base_url"] = config.base_url
    return openai.realtime.RealtimeModel(model=config.model, api_key=config.api_key, **options)
