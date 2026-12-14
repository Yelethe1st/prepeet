"""Silence is counted from the last speech, not from when the loop last woke.

Without an end-of-turn classifier the live loop waited a whole tolerance for
each recognition, starting whenever it began waiting. Recognition runs behind
speech, so a final usually arrives some time after the words it carries ended;
the loop then waited a full tolerance from that arrival, and the answer closed
somewhere between one and two tolerances after the candidate stopped. The
assembler already knew when silence could close the answer (the last speech
plus the tolerance), and only the classifier path waited for that.
"""

from __future__ import annotations

import asyncio
from typing import Any

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.turns import (
    CONNECTION_LOST,
    FINAL_SEGMENT,
    MODE_EXPLICIT,
    PacingPolicy,
    SpeechSignal,
    TurnAssembler,
)
from test_agent import (
    ACCEPTED,
    LIVE_CONTEXT,
    CountingInterviewer,
    FakeClock,
    FakeTimeline,
    FakeTTS,
    boundaries_of,
)
from test_agent_turn_completion import Final, ScriptedHearing, Step, Wait, _final

TOLERANCE_MS = 300
# How late the final for the candidate's last words arrives. Most of a
# tolerance, so the old wait closed the answer near two tolerances after
# they stopped and the new one is easy to tell apart from it.
RECOGNITION_LAG_MS = 250
# Headroom for the clock ticking in steps and a loaded test host. Well short of
# the lag, so the old behaviour cannot pass.
SLACK_MS = 100
OPENING = "Tell me about a project."
# FakeTTS spends 100ms of room clock a word, so listening starts here and the
# candidate's speech is stamped from here.
LISTENING_FROM_MS = 100 * len(OPENING.split())
SPOKE_UNTIL_MS = LISTENING_FROM_MS + 400


def _final_signal(start_ms: int, end_ms: int) -> SpeechSignal:
    return SpeechSignal(
        kind=FINAL_SEGMENT,
        segment_id="s1",
        text="we rebuilt the pipeline",
        start_ms=start_ms,
        end_ms=end_ms,
        confidence=0.9,
    )


class TestWhetherSilenceCanCloseTheAnswer:
    """What the loop asks before waiting for a deadline rather than polling."""

    def test_an_open_answer_in_automatic_mode_awaits_silence(self) -> None:
        """Silence will close it, so there is a deadline worth waiting for."""
        assembler = TurnAssembler(PacingPolicy(silence_tolerance_ms=TOLERANCE_MS))
        assembler.consume(_final_signal(0, 400))
        assert assembler.awaits_silence
        assert assembler.quiet_deadline_ms == 400 + TOLERANCE_MS

    def test_nothing_open_awaits_nothing(self) -> None:
        """Before the candidate says anything there is no answer to close."""
        assert not TurnAssembler(PacingPolicy()).awaits_silence

    def test_explicit_mode_never_awaits_silence(self) -> None:
        """Only the candidate ends an answer there, so no deadline ever comes."""
        assembler = TurnAssembler(PacingPolicy(turn_mode=MODE_EXPLICIT))
        assembler.consume(_final_signal(0, 400))
        assert not assembler.awaits_silence

    def test_a_lost_connection_awaits_nothing_until_it_resumes(self) -> None:
        """A minute disconnected is not a minute of the candidate being quiet."""
        assembler = TurnAssembler(PacingPolicy())
        assembler.consume(_final_signal(0, 400))
        assembler.consume(SpeechSignal(kind=CONNECTION_LOST, at_ms=500))
        assert not assembler.awaits_silence


class StampedTimeline(FakeTimeline):
    """A timeline that notes the room clock whenever a candidate answer closes."""

    def __init__(self, clock: FakeClock) -> None:
        """Share the conversation's clock."""
        super().__init__(ACCEPTED)
        self._clock = clock
        self.closed_at_ms: list[int] = []

    async def post(self, events: list[dict[str, object]], *, return_context: bool = False) -> None:
        """Stamp each candidate boundary, then record as usual."""
        for event in events:
            payload = event.get("payload")
            if (
                event["type"] == "turn.boundary"
                and isinstance(payload, dict)
                and payload.get("speaker") == "candidate"
            ):
                self.closed_at_ms.append(self._clock.now_ms())
        await super().post(events, return_context=return_context)


def _conversation(clock: FakeClock, hearing: object) -> tuple[Conversation, StampedTimeline]:
    timeline = StampedTimeline(clock)
    pacing: dict[str, Any] = {
        **LIVE_CONTEXT["pacing"],  # type: ignore[dict-item]
        "turn_mode": "automatic",
        "silence_tolerance_ms": TOLERANCE_MS,
    }
    conversation = Conversation(
        interviewer=CountingInterviewer(OPENING, ["And then?"]),
        stt=hearing,  # type: ignore[arg-type]
        tts=FakeTTS(clock),
        timeline=timeline,
        clock=clock,
        context={**LIVE_CONTEXT, "pacing": pacing},
    )
    return conversation, timeline


def _silence_waited(steps: list[Step], speech_end_ms: int) -> int:
    """How long after the candidate stopped their answer was closed."""
    clock = FakeClock()
    hearing = ScriptedHearing(clock, steps)
    conversation, timeline = _conversation(clock, hearing)
    hearing.conversation = conversation
    asyncio.run(conversation.run())
    kinds = [b["completion_kind"] for b in boundaries_of(timeline, "candidate")]
    assert kinds[:1] == ["silence_timeout"], kinds
    return timeline.closed_at_ms[0] - speech_end_ms


def test_a_late_final_does_not_add_its_lateness_to_the_silence() -> None:
    """The answer closes one tolerance after speech ends, however late the final.

    The candidate speaks for 400ms and the final for those words arrives
    250ms after they stop. Waiting a whole tolerance from the arrival closed
    the answer about 550ms after they stopped, where the deadline is 300ms.
    """
    waited = _silence_waited(
        [
            Wait(400 + RECOGNITION_LAG_MS),
            Final("we rebuilt the pipeline", LISTENING_FROM_MS, SPOKE_UNTIL_MS),
            Wait(1_000),
        ],
        speech_end_ms=SPOKE_UNTIL_MS,
    )
    assert TOLERANCE_MS <= waited < TOLERANCE_MS + SLACK_MS


def test_a_final_on_time_still_waits_the_whole_tolerance() -> None:
    """A final on time closes at the tolerance too, and never before it.

    This one also failed before the fix, at about 550ms. The loop's own
    timer ran a few milliseconds faster than the room clock, so its quiet
    came just short of the tolerance, closed nothing, and the loop waited a
    whole tolerance more.
    """
    waited = _silence_waited(
        [
            Wait(400),
            Final("we rebuilt the pipeline", LISTENING_FROM_MS, SPOKE_UNTIL_MS),
            Wait(1_000),
        ],
        speech_end_ms=SPOKE_UNTIL_MS,
    )
    assert TOLERANCE_MS <= waited < TOLERANCE_MS + SLACK_MS


def test_the_wait_is_never_longer_than_the_tolerance() -> None:
    """A recogniser stamping words ahead of the room clock cannot stretch the wait.

    The deadline is on the recogniser's timestamps and the wait on the room
    clock. Where those disagree, waiting for the deadline could leave the
    candidate in silence for longer than the loop ever used to; the tolerance
    is the most it waits, as it always was.
    """
    clock = FakeClock()
    conversation, _ = _conversation(clock, object())

    async def hear_far_ahead() -> float:
        await conversation._hear(_final("we rebuilt the pipeline", 0, 60_000))
        return conversation._quiet_wait_s()

    assert asyncio.run(hear_far_ahead()) == TOLERANCE_MS / 1_000
