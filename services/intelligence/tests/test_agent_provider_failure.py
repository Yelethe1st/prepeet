"""An interview the system could not carry ends as one.

Every way out of the loop used to converge on the interviewer's own ending.
A recogniser that died looked like a candidate who stopped talking, a model
that stopped answering looked like a model that had finished, and a voice that
failed mid-question took the loop down into the same ordinary seal. The record
then said the plan was done, and whatever was never asked read as the plan's
choice.

These tests drive each failure through the loop and hold it to sealing as
provider_failure, while the ordinary endings stay what they were.
"""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator

import pytest

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.model import Completion, ModelInterviewer
from prepeet_ai.agent.ports import InterviewerUnavailableError, TranscriptSegment, Turn
from prepeet_ai.agent.scripted import ScriptedInterviewer
from test_agent import FakeClock, FakeSTT, FakeTimeline, FakeTTS
from test_model_interviewer import BRIEF, CONTEXT, FakeModel


class DyingSTT(FakeSTT):
    """Recognises the given answers and then fails, as a provider does."""

    async def segments(self) -> AsyncIterator[TranscriptSegment]:
        """Yield the answers, then raise."""
        async for segment in super().segments():
            yield segment
        raise ConnectionError("the recogniser's socket closed")


class MuteTTS(FakeTTS):
    """A voice that fails on its first word."""

    async def speak(self, text: str) -> int:
        """Fail."""
        raise ConnectionError("the synthesiser refused the request")


class GivingUpInterviewer(ScriptedInterviewer):
    """Opens, then reports it can no longer decide anything."""

    async def next_question(self, candidate_said: str) -> Turn | None:
        """The model behind it is gone."""
        raise InterviewerUnavailableError("three consecutive provider failures")


def run(interviewer: object, stt: FakeSTT, tts: FakeTTS) -> FakeTimeline:
    """Run an uncontrolled interview to its end and answer the timeline."""
    timeline = FakeTimeline()
    conversation = Conversation(
        interviewer,  # type: ignore[arg-type]
        stt,
        tts,
        timeline,
        stt._clock,
    )
    asyncio.run(conversation.run())
    return timeline


def scripted() -> ScriptedInterviewer:
    """Two questions after the opening."""
    return ScriptedInterviewer("Welcome.", ["First?", "Second?"])


def test_a_candidate_who_leaves_still_ends_as_the_interviewer_ending() -> None:
    """The ordinary case is untouched: the audio ending is not a failure."""
    clock = FakeClock()
    timeline = run(scripted(), FakeSTT(clock, ["An answer."]), FakeTTS(clock))

    assert timeline.endings == ["interviewer"]


def test_a_recogniser_that_dies_is_a_provider_failure() -> None:
    """Not a candidate who stopped talking, which is what it used to look like."""
    clock = FakeClock()
    timeline = run(scripted(), DyingSTT(clock, ["An answer."]), FakeTTS(clock))

    assert timeline.endings == ["provider_failure"]


def test_a_voice_that_fails_is_a_provider_failure() -> None:
    """The candidate never heard the question, and the record says why."""
    clock = FakeClock()
    timeline = run(scripted(), FakeSTT(clock, ["An answer."]), MuteTTS(clock))

    assert timeline.endings == ["provider_failure"]


def test_an_interviewer_that_gives_up_is_a_provider_failure() -> None:
    """A model past its failure allowance is not a model that has finished."""
    clock = FakeClock()
    timeline = run(
        GivingUpInterviewer("Welcome.", []),
        # A second answer, whose arrival after the pause closes the first and
        # puts it to the interviewer.
        FakeSTT(clock, ["An answer.", "And more."]),
        FakeTTS(clock),
    )

    assert timeline.endings == ["provider_failure"]


def test_the_interview_is_sealed_once_whatever_failed() -> None:
    """A failure is an ending, and an interview has one."""
    clock = FakeClock()
    timeline = run(scripted(), DyingSTT(clock, []), MuteTTS(clock))

    assert len(timeline.endings) == 1


async def _broken(system: str, messages: list[dict[str, str]]) -> str:
    raise TimeoutError("the provider did not answer")


def test_a_model_past_its_failure_allowance_raises_rather_than_ending() -> None:
    """None means the interview is complete, so exhaustion cannot be None.

    Answering None let three provider failures in a row read as the model
    deciding the plan was finished.
    """
    interviewer = ModelInterviewer(brief=BRIEF, complete=_broken, max_consecutive_failures=2)

    async def exhaust() -> None:
        for _ in range(5):
            await interviewer.next_question("An answer.")

    with pytest.raises(InterviewerUnavailableError):
        asyncio.run(exhaust())


def test_the_model_saying_it_is_finished_is_still_none() -> None:
    """The marker is the model's own ending and stays one."""
    interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel([]))

    assert asyncio.run(interviewer.next_question("An answer.")) is None


@pytest.mark.parametrize("reply", ["", "not JSON", Completion(text="{", finish_reason="length")])
def test_an_unusable_primary_reply_tries_the_approved_second_route(reply: str | Completion) -> None:
    """Empty, malformed and cut-off replies are failures, so the ladder applies.

    The second route was tried only when the primary raised. A primary that
    answered with nothing usable went straight to a template, so the approved
    equivalent the deployment had paid to qualify was never asked.
    """
    primary = FakeModel([reply])  # type: ignore[list-item]
    second = FakeModel(['{"action":"follow_up","reason_code":"PROBE","question":"Why a queue?"}'])
    interviewer = ModelInterviewer(
        brief=BRIEF,
        complete=primary,
        complete_fallback=second,
        fallback_version="second-route",
        context=dict(CONTEXT),
    )

    turn = asyncio.run(interviewer.next_question("I moved payments to a queue."))

    assert turn is not None
    assert turn.text == "Why a queue?"
    assert turn.route == "interviewer-fallback"
    assert len(second.calls) == 1
