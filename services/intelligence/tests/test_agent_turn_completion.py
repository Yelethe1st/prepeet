"""An answer ends where the candidate ended it, and not before.

Three ways the live loop used to close an answer early or not at all:

- Releasing push-to-talk was recorded in the browser's timeline and never
  reached the agent, which only acted on "done answering". Under explicit
  mode a push-to-talk candidate could not end an answer at all.
- An explicit ending closed the answer the moment it arrived. Recognition
  runs behind speech, so the last sentence was usually still in flight; it
  landed after the boundary and opened a new answer of its own. The policy
  has carried `flush_after_done_ms` for exactly this, and nothing read it.
- Silence was measured from the last final recognition. A long sentence the
  recogniser had not finalized yet looked like quiet, and the answer closed
  while the candidate was still speaking.
"""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator, Callable
from dataclasses import dataclass
from typing import Any

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.ports import SpeechActivity, TranscriptSegment, TranscriptWord
from prepeet_ai.agent.worker import INTERVIEWER_IDENTITY, controller_signal
from test_agent import (
    ACCEPTED,
    LIVE_CONTEXT,
    CountingInterviewer,
    FakeClock,
    FakeTimeline,
    FakeTTS,
    boundaries_of,
)

# How far the opening question moves the room clock before the candidate
# speaks: FakeTTS spends 100ms a word on "Tell me about a project."
OPENING_MS = 500

# Short enough for a test to wait out on the wall clock; the platform's own
# number is in the projection and in turn-assembly.json.
FLUSH_MS = 200


def _final(text: str, start_ms: int, end_ms: int) -> TranscriptSegment:
    return TranscriptSegment(
        speaker="candidate",
        text=text,
        start_ms=start_ms,
        end_ms=end_ms,
        confidence=0.9,
        words=(TranscriptWord(text=text, start_ms=start_ms, end_ms=end_ms, confidence=0.9),),
    )


@dataclass
class Final:
    """A recognition arriving now, for speech spoken at the given offsets."""

    text: str
    start_ms: int
    end_ms: int


@dataclass
class Interim:
    """The recogniser hearing speech it has not finalized yet."""


@dataclass
class Press:
    """The candidate using a control, which reaches the agent over the room."""

    act: Callable[[Conversation], None]


@dataclass
class Wait:
    """Time passing: room clock and wall clock together."""

    ms: int


Step = Final | Interim | Press | Wait

# How far the room clock moves per tick while a Wait passes. Small beside
# every tolerance and floor these tests use, so no reading taken mid-wait is
# off by enough to change what closes.
_TICK_MS = 10


class ScriptedHearing:
    """A recogniser driven by a script of what happens and when."""

    def __init__(self, clock: FakeClock, steps: list[Step]) -> None:
        """Play the steps against this clock; the conversation is set once built."""
        self._clock = clock
        self._steps = steps
        self.conversation: Conversation | None = None

    async def segments(self) -> AsyncIterator[TranscriptSegment | SpeechActivity]:
        """Yield what the script says was heard, acting out the rest."""
        for step in self._steps:
            if isinstance(step, Final):
                yield _final(step.text, step.start_ms, step.end_ms)
            elif isinstance(step, Interim):
                yield SpeechActivity(at_ms=self._clock.now_ms())
            elif isinstance(step, Press):
                assert self.conversation is not None
                step.act(self.conversation)
            else:
                await self._pass(step.ms)
        # Leave the room after a moment, so whatever is still open closes as
        # the end of the stream rather than by anything under test.
        await asyncio.sleep(0.05)

    async def _pass(self, ms: int) -> None:
        """Let time pass, moving the room clock with the wall clock.

        In small ticks rather than all at once. Advanced in one jump, the
        room clock ran a whole wait ahead of whatever was still queued: a
        final yielded just before a long wait sat unread while the clock
        already said a second had passed, and a loop whose wait for a
        recognition timed out at that moment read the jump as silence and
        closed an answer whose next words were waiting to be read. It failed
        about one run in forty under load, which is how CI ran it. Ticking,
        the clock is never more than one tick ahead of what has been heard.
        """
        remaining = ms
        while remaining > 0:
            tick = min(remaining, _TICK_MS)
            self._clock.advance(tick)
            await asyncio.sleep(tick / 1_000)
            remaining -= tick


def _converse(
    steps: list[Step], *, turn_mode: str = "explicit", tolerance_ms: int = 100
) -> tuple[CountingInterviewer, FakeTimeline]:
    clock = FakeClock()
    timeline = FakeTimeline(ACCEPTED)
    interviewer = CountingInterviewer("Tell me about a project.", ["And then?", "Anything else?"])
    pacing: dict[str, Any] = {
        **LIVE_CONTEXT["pacing"],  # type: ignore[dict-item]
        "turn_mode": turn_mode,
        "flush_after_done_ms": FLUSH_MS,
        "silence_tolerance_ms": tolerance_ms,
    }
    hearing = ScriptedHearing(clock, steps)
    conversation = Conversation(
        interviewer=interviewer,
        stt=hearing,
        tts=FakeTTS(clock),
        timeline=timeline,
        clock=clock,
        context={**LIVE_CONTEXT, "pacing": pacing},
    )
    hearing.conversation = conversation
    asyncio.run(conversation.run())
    return interviewer, timeline


def _done(conversation: Conversation) -> None:
    conversation.done_answering()


def _release(conversation: Conversation) -> None:
    conversation.push_to_talk_released()


def _kinds(timeline: FakeTimeline) -> list[object]:
    return [boundary["completion_kind"] for boundary in boundaries_of(timeline, "candidate")]


class TestPushToTalkReachesTheAgent:
    """The release used to reach only the browser's timeline."""

    def test_releasing_the_key_ends_the_answer(self) -> None:
        """Under explicit mode nothing else would have ended it."""
        interviewer, timeline = _converse(
            [Final("we shipped it in March", 0, 900), Wait(50), Press(_release), Wait(400)]
        )

        assert interviewer.answers == ["we shipped it in March"]
        assert _kinds(timeline)[0] == "push_to_talk_release"


class TestAnExplicitEndingWaitsForWhatWasStillBeingRecognised:
    """The flush window the pacing policy carried and nothing read."""

    def test_a_final_still_in_flight_joins_the_answer_it_finished(self) -> None:
        """Spoken before the press, recognised after it: still this answer.

        The opening takes the room clock to 500ms, so the press lands at
        1_500, after everything in the late final was said.
        """
        interviewer, timeline = _converse(
            [
                Final("we migrated payments", 0, 600),
                Wait(1_000),
                Press(_done),
                Wait(50),
                Final("over four months", 650, 980),
                Wait(400),
            ]
        )

        assert interviewer.answers == ["we migrated payments over four months"]
        assert _kinds(timeline) == ["explicit_done"]

    def test_done_before_anything_was_recognised_still_ends_that_answer(self) -> None:
        """Pressed with the whole answer in flight, which used to close nothing."""
        interviewer, timeline = _converse(
            [Wait(500), Press(_done), Wait(50), Final("yes", 100, 400), Wait(400)]
        )

        assert interviewer.answers == ["yes"]
        assert _kinds(timeline) == ["explicit_done"]

    def test_a_release_waits_the_same_way(self) -> None:
        """Letting go of the key is the same ending and has the same lag."""
        interviewer, timeline = _converse(
            [
                Final("first part", 0, 500),
                Wait(700),
                Press(_release),
                Wait(50),
                Final("second part", 520, 690),
                Wait(400),
            ]
        )

        assert interviewer.answers == ["first part second part"]
        assert _kinds(timeline) == ["push_to_talk_release"]

    def test_speech_begun_after_the_press_is_the_next_answer(self) -> None:
        """Begun after they said they were done, so not the end of this answer.

        However soon it arrives. And it ends the wait there rather than
        holding the answer open for the rest of the window. The press lands
        at 1_100 on the room clock; this speech began at 5_000.
        """
        interviewer, timeline = _converse(
            [
                Final("that is all", 0, 500),
                Wait(600),
                Press(_done),
                Wait(50),
                Final("oh and one more thing", 5_000, 5_500),
                Wait(400),
            ]
        )

        assert interviewer.answers == ["that is all"]
        assert _kinds(timeline) == ["explicit_done", "end_of_stream"]

    def test_the_wait_is_bounded_by_the_policy(self) -> None:
        """Recognised long after the window, so the answer closed without it."""
        interviewer, timeline = _converse(
            [
                Final("the answer", 0, 500),
                Wait(600),
                Press(_done),
                Wait(FLUSH_MS + 300),
                Final("very late recognition", 520, 590),
                Wait(300),
            ]
        )

        assert interviewer.answers == ["the answer"]
        assert _kinds(timeline)[0] == "explicit_done"

    def test_a_second_press_inside_the_window_is_one_ending(self) -> None:
        """A double press, or a key and a button, ends one answer once."""
        interviewer, timeline = _converse(
            [
                Final("one answer", 0, 500),
                Wait(600),
                Press(_done),
                Press(_done),
                Wait(400),
            ]
        )

        assert interviewer.answers == ["one answer"]
        assert _kinds(timeline) == ["explicit_done"]

    def test_leaving_inside_the_window_still_records_the_ending(self) -> None:
        """The ending is not lost because the stream closed while it was held."""
        interviewer, timeline = _converse([Final("last words", 0, 500), Wait(600), Press(_done)])

        assert interviewer.answers == ["last words"]
        assert _kinds(timeline) == ["explicit_done"]


class TestSpeechNotYetRecognisedIsNotSilence:
    """A long sentence has no final until it ends."""

    def test_interim_recognition_keeps_the_answer_open(self) -> None:
        """A second of interim results is a candidate still talking.

        Tolerance 300ms. The worker used to drop interim results, so the
        loop heard nothing for longer than the tolerance and closed the
        answer mid-sentence; the final for that speech then arrived and
        opened a second answer. Each interim now reaches the loop, which
        keeps it listening, and moves where the assembler measures silence
        from (test_turns covers that alone).
        """
        talking: list[Step] = []
        for _ in range(8):
            talking += [Wait(100), Interim()]
        # Speech is stamped on the room clock, which the opening question has
        # already moved. Stamped from zero, the first final read as arriving
        # 500ms after its words, longer than the tolerance, and a loop that
        # counts silence from the words rightly closed the answer there.
        heard_from = OPENING_MS
        interviewer, timeline = _converse(
            [
                Wait(500),
                Final("we rebuilt the pipeline", heard_from, heard_from + 500),
                *talking,
                # They stop; the final for that sentence is still in flight.
                Wait(200),
                Final("because the old one dropped events", heard_from + 520, heard_from + 1_300),
                # Quiet for real now, past the tolerance.
                Wait(400),
                Wait(400),
            ],
            turn_mode="automatic",
            tolerance_ms=300,
        )

        assert interviewer.answers == ["we rebuilt the pipeline because the old one dropped events"]
        assert _kinds(timeline)[0] == "silence_timeout"

    def test_interim_recognition_writes_nothing_to_the_record(self) -> None:
        """Interim text is a guess the final replaces; only finals are recorded."""
        _, timeline = _converse(
            [Final("short", 0, 300), Interim(), Wait(400)], turn_mode="automatic"
        )

        events = [event for batch in timeline.batches for event in batch]
        candidate_finals = [
            event
            for event in events
            if event["type"] == "transcript.segment.final"
            and event["payload"]["speaker"] == "candidate"  # type: ignore[index]
        ]
        assert len(candidate_finals) == 1
        assert all("interim" not in str(event["type"]) for event in events)


@dataclass
class _Packet:
    topic: str
    data: bytes
    participant: Any = None


@dataclass
class _Participant:
    identity: str


class TestTheBrowsersControlsAreReadFromTheRoom:
    """The data packets the live screen publishes on the controller topic."""

    def test_both_explicit_endings_are_recognised(self) -> None:
        """Done answering and a push-to-talk release, as the browser spells them."""
        assert (
            controller_signal(_Packet("controller", b'{"type": "done_answering"}'))
            == "done_answering"
        )
        assert (
            controller_signal(_Packet("controller", b'{"type": "push_to_talk_released"}'))
            == "push_to_talk_released"
        )

    def test_anything_else_is_ignored(self) -> None:
        """Another topic, another message, or bytes that are not a message."""
        assert controller_signal(_Packet("chat", b'{"type": "done_answering"}')) is None
        assert controller_signal(_Packet("controller", b'{"type": "end_interview"}')) is None
        assert controller_signal(_Packet("controller", b"not json")) is None
        assert controller_signal(_Packet("controller", b"\xff\xfe")) is None
        assert controller_signal(_Packet("controller", b"[1, 2]")) is None
        assert controller_signal(object()) is None

    def test_the_interviewer_cannot_end_the_candidates_answer(self) -> None:
        """A packet from the agent's own identity is not the candidate's control."""
        packet = _Packet(
            "controller",
            b'{"type": "done_answering"}',
            participant=_Participant(INTERVIEWER_IDENTITY),
        )
        assert controller_signal(packet) is None
