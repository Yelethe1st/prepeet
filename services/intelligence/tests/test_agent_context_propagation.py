"""The interviewer has to see the session as it is, not as it was at join.

Conversation re-reads the projection after every fold, because a proposal
bound to a state the session has left is refused stale. It then rebound its
own attribute to a fresh dictionary, while the model interviewer went on
holding the one it was constructed with. The two agreed for exactly one turn.

What that cost: the platform advanced from the intro stage to competency
questions with seven questions left, and the model was still being prompted
with the one-question intro stage and no candidate segment it could cite. It
answered with an ending, which returned None, which sealed the session. The
candidate's first answer was heard, and nothing they said afterwards was.
"""

from __future__ import annotations

import asyncio
from typing import Any

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.ports import Turn


class _RecordingInterviewer:
    """An interviewer that remembers the context it was holding when asked."""

    def __init__(self, context: dict[str, Any]) -> None:
        self.context = context
        self.stages_seen: list[Any] = []

    async def opening(self) -> Turn:
        return Turn(text="Welcome. Tell me about a piece of work you led.")

    async def next_question(self, candidate_said: str) -> Turn | None:
        self.stages_seen.append(self.context.get("stage_id"))
        return Turn(text="What was the hardest decision in that work?")

    def context_changed(self, context: dict[str, Any]) -> None:
        self.context = context


def test_the_interviewer_is_told_when_the_session_moves_on() -> None:
    joined_with: dict[str, Any] = {"stage_id": "intro", "based_on_cursor": 2}
    moved_on: dict[str, Any] = {
        "stage_id": "competency_questions",
        "based_on_cursor": 6,
    }
    interviewer = _RecordingInterviewer(joined_with)
    conversation = Conversation(
        interviewer=interviewer,
        stt=_NoSpeech(),
        tts=_Silent(),
        timeline=_Controller(moved_on),
        clock=_Clock(),
        context=joined_with,
    )

    asyncio.run(conversation._refresh_context())

    assert interviewer.context["stage_id"] == "competency_questions", (
        "the interviewer is still holding the projection it joined with, so it "
        "will be prompted with a stage the session has already left"
    )
    assert interviewer.context["based_on_cursor"] == 6


def test_a_failed_refresh_leaves_the_interviewer_with_what_it_had() -> None:
    # A refresh that answers nothing must not demote a controlled session by
    # handing the interviewer an empty projection: a stale stage costs a
    # refused proposal, an absent one costs the controller's guarantee.
    joined_with: dict[str, Any] = {"stage_id": "intro", "based_on_cursor": 2}
    interviewer = _RecordingInterviewer(joined_with)
    conversation = Conversation(
        interviewer=interviewer,
        stt=_NoSpeech(),
        tts=_Silent(),
        timeline=_Controller({}),
        clock=_Clock(),
        context=joined_with,
    )

    asyncio.run(conversation._refresh_context())

    assert interviewer.context["stage_id"] == "intro"


class _Controller:
    def __init__(self, serves: dict[str, Any]) -> None:
        self._serves = serves

    async def context(self) -> dict[str, Any]:
        return self._serves

    async def post(self, events: list[dict[str, object]], *, return_context: bool = False) -> None:
        return None

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        return {"result": "accepted"}


class _NoSpeech:
    async def segments(self) -> Any:
        return
        yield  # pragma: no cover - never reached, makes this a generator


class _Silent:
    async def speak(self, text: str) -> int:
        return 0


class _Clock:
    def now_ms(self) -> int:
        return 0
