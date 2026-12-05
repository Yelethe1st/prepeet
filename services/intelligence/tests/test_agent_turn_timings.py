"""Where a turn's time goes, step by step (ICT-16, ADR-0023).

ADR-0012's budget is end of speech to first audible response. One decision
latency, which is all the boundary used to carry, says the budget was missed
and nothing about why. These pin the per-step timings each interviewer turn
now records: on the agent's clock, durations only, never text.
"""

from __future__ import annotations

import asyncio

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.ports import Spoken, Turn
from prepeet_ai.agent.scripted import ScriptedInterviewer
from test_agent import FakeClock, FakeController, FakeSTT

# What each step costs on the fake clock. Distinct values, so a step that
# landed in the wrong bucket shows up as the wrong number.
CONTEXT_MS = 20
MODEL_MS = 400
PROPOSE_MS = 30
CLAIM_MS = 10
POST_MS = 5
FIRST_AUDIO_MS = 150


class TimedController(FakeController):
    """A platform whose every call takes a known time on the room clock."""

    def __init__(self, clock: FakeClock) -> None:
        """Share the conversation's clock."""
        super().__init__()
        self._clock = clock

    async def post(self, events: list[dict[str, object]], *, return_context: bool = False) -> None:
        """Posting takes POST_MS."""
        self._clock.advance(POST_MS)
        await super().post(events)

    async def context(self) -> dict[str, object]:
        """Reading the projection takes CONTEXT_MS."""
        self._clock.advance(CONTEXT_MS)
        return await super().context()

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Judging a proposal takes PROPOSE_MS."""
        self._clock.advance(PROPOSE_MS)
        return await super().propose(proposal)

    async def report_speech(
        self, directive_id: str, event: str, heard_text: str = ""
    ) -> dict[str, object]:
        """Claiming takes CLAIM_MS; the other reports are not on the path."""
        if event == "started":
            self._clock.advance(CLAIM_MS)
        return await super().report_speech(directive_id, event, heard_text)


class TimedInterviewer(ScriptedInterviewer):
    """A scripted interviewer that takes MODEL_MS to decide."""

    def __init__(self, clock: FakeClock, opening: str, questions: list[str]) -> None:
        """Share the conversation's clock."""
        super().__init__(opening, questions)
        self._clock = clock

    async def next_question(self, candidate_said: str) -> Turn | None:
        """Deciding takes MODEL_MS."""
        self._clock.advance(MODEL_MS)
        return await super().next_question(candidate_said)


class TimedTTS:
    """A speaker that reports when its first audio went out."""

    def __init__(self, clock: FakeClock, reports_first_audio: bool = True) -> None:
        """Share the clock; optionally behave like a speaker that cannot tell."""
        self._clock = clock
        self._reports = reports_first_audio

    async def speak(self, text: str) -> Spoken:
        """First audio after FIRST_AUDIO_MS, the rest at 100 ms per word."""
        whole = 100 * len(text.split())
        self._clock.advance(FIRST_AUDIO_MS + whole)
        return Spoken(
            played_ms=whole,
            whole_ms=whole,
            first_audio_ms=FIRST_AUDIO_MS if self._reports else None,
        )


def _interviewer_boundaries(reports_first_audio: bool = True) -> list[dict[str, object]]:
    clock = FakeClock()
    controller = TimedController(clock)
    conversation = Conversation(
        interviewer=TimedInterviewer(
            clock, "Welcome. Tell me about yourself.", ["What did you build last year?"]
        ),
        stt=FakeSTT(clock, ["I build payment systems"], falls_silent=True),
        tts=TimedTTS(clock, reports_first_audio),
        timeline=controller,
        clock=clock,
        context=asyncio.run(controller.context()),
    )
    asyncio.run(conversation.run())
    return [
        event["payload"]  # type: ignore[misc]
        for batch in controller.batches
        for event in batch
        if event["type"] == "turn.boundary" and event["payload"]["speaker"] == "interviewer"  # type: ignore[index]
    ]


def test_the_opening_has_no_answer_to_time_so_carries_no_timings() -> None:
    opening = _interviewer_boundaries()[0]
    assert "timings" not in opening
    assert "closed_by" not in opening


def test_an_answered_turn_records_each_step_in_its_own_bucket() -> None:
    answered = _interviewer_boundaries()[1]
    timings = answered["timings"]
    assert isinstance(timings, dict)

    assert timings["answer_closed_to_boundary_ms"] == POST_MS
    assert timings["model_ms"] == MODEL_MS
    assert timings["propose_ms"] == PROPOSE_MS
    assert timings["claim_ms"] == CLAIM_MS
    assert timings["first_audio_ms"] == FIRST_AUDIO_MS
    # Read at least once before deciding; exactly how often is the
    # controller's business, and a multiple of the cost is all that is fixed.
    assert timings["context_ms"] >= CONTEXT_MS
    assert timings["context_ms"] % CONTEXT_MS == 0


def test_end_of_speech_to_first_audio_includes_the_silence_the_answer_waited() -> None:
    answered = _interviewer_boundaries()[1]
    timings = answered["timings"]
    assert isinstance(timings, dict)

    # The silence wait is time the candidate spent not speaking before the
    # answer was closed. It is the step ADR-0023's semantic close shortens,
    # so it has to be visible on its own.
    assert timings["silence_wait_ms"] > 0
    on_the_path = (
        timings["silence_wait_ms"]
        + timings["answer_closed_to_boundary_ms"]
        + timings["context_ms"]
        + timings["model_ms"]
        + timings["propose_ms"]
        + timings["claim_ms"]
        + timings["first_audio_ms"]
    )
    # Nothing else in this fake takes time between those steps, so the parts
    # account for the whole; in production the remainder is the agent's own
    # overhead, and a large one is itself a finding.
    assert timings["end_to_first_audio_ms"] == on_the_path


def test_the_turn_says_how_the_answer_it_follows_was_closed() -> None:
    answered = _interviewer_boundaries()[1]
    assert answered["closed_by"] == "silence"


def test_a_speaker_that_cannot_report_first_audio_leaves_it_unknown_not_zero() -> None:
    answered = _interviewer_boundaries(reports_first_audio=False)[1]
    timings = answered["timings"]
    assert isinstance(timings, dict)
    assert "first_audio_ms" not in timings
    assert "end_to_first_audio_ms" not in timings
    # The steps that were measured still are.
    assert timings["model_ms"] == MODEL_MS


def test_timings_are_durations_only() -> None:
    for boundary in _interviewer_boundaries()[1:]:
        timings = boundary["timings"]
        assert isinstance(timings, dict)
        for name, value in timings.items():
            assert name.endswith("_ms")
            assert isinstance(value, int) and not isinstance(value, bool)
            assert value >= 0
