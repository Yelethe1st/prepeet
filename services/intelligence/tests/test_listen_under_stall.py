"""Quiet is reported only when nothing heard is waiting to be read.

The listening loop waits for a recognition with a timeout, and a timeout is
how it learns the room has gone quiet. When the event loop stalls (a loaded
host, a long garbage collection, a slow synchronous call) the timeout and the
arrival of the candidate's next words can come due in the same turn of the
loop. asyncio handles the timer first, so without care the loop reported quiet
while the words that broke the quiet were already queued, and an answer the
candidate had carried on with was closed on a silence that never happened.

Found in CI, where test_semantic_close's shadow test split one answer in two
about one run in forty; replaying it with random stalls split 12 of 120.
"""

from __future__ import annotations

import asyncio
import time
from collections.abc import AsyncIterator
from typing import Any

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.ports import TranscriptSegment, TranscriptWord
from test_agent import (
    ACCEPTED,
    LIVE_CONTEXT,
    CountingInterviewer,
    FakeClock,
    FakeTimeline,
    FakeTTS,
)

# The loop's quiet wait, and when the next words arrive: well inside it, so on
# an unstalled loop the words always win.
QUIET_MS = 300
ARRIVES_AFTER_S = 0.1
# Long enough that both the arrival and the quiet timer are overdue when the
# loop next runs.
STALL_S = 0.6

WORDS = TranscriptSegment(
    speaker="candidate",
    text="because the team knew it",
    start_ms=1_000,
    end_ms=1_100,
    confidence=0.9,
    words=(TranscriptWord(text="because", start_ms=1_000, end_ms=1_100, confidence=0.9),),
)


class LateWords:
    """A recogniser that hears one thing shortly after listening starts."""

    async def segments(self) -> AsyncIterator[TranscriptSegment]:
        """Yield the words after a short real-time pause."""
        await asyncio.sleep(ARRIVES_AFTER_S)
        yield WORDS
        await asyncio.sleep(10)


def _conversation() -> Conversation:
    clock = FakeClock()
    pacing: dict[str, Any] = {
        **LIVE_CONTEXT["pacing"],  # type: ignore[dict-item]
        "turn_mode": "automatic",
        "silence_tolerance_ms": QUIET_MS,
    }
    return Conversation(
        interviewer=CountingInterviewer("Tell me about a project.", []),
        stt=LateWords(),
        tts=FakeTTS(clock),
        timeline=FakeTimeline(ACCEPTED),
        clock=clock,
        context={**LIVE_CONTEXT, "pacing": pacing},
    )


async def _first_heard(stall_s: float) -> object:
    listening = _conversation()._listen()
    first = asyncio.ensure_future(anext(listening))
    # Let the loop start waiting and the recogniser start its pause.
    await asyncio.sleep(0.02)
    # Then block the whole event loop, as a loaded host would.
    time.sleep(stall_s)
    try:
        return await first
    finally:
        await listening.aclose()


def test_words_that_arrived_during_a_stall_are_read_rather_than_reported_as_quiet() -> None:
    """A stall that makes the timer and the words due together yields the words."""
    assert asyncio.run(_first_heard(STALL_S)) == WORDS


def test_without_a_stall_the_words_arrive_first() -> None:
    """The control: on a loop that is not stalled, the words simply win."""
    assert asyncio.run(_first_heard(0.0)) == WORDS


def test_quiet_is_still_reported_when_nothing_was_heard() -> None:
    """A real silence is reported as one, stall or not."""

    class Silent:
        async def segments(self) -> AsyncIterator[TranscriptSegment]:
            await asyncio.sleep(10)
            yield WORDS

    async def first() -> object:
        conversation = _conversation()
        conversation._stt = Silent()  # type: ignore[assignment]
        listening = conversation._listen()
        try:
            return await anext(listening)
        finally:
            await listening.aclose()

    assert asyncio.run(first()) is None
