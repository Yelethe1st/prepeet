"""A disclosure is proposed for the stage the interview is in.

The projection's stage_id is the stage a next *question* belongs to, resolved
through StageForNextQuestion, and context.go says so: "they differ at every
stage boundary". The validator judges a question against that stage and
everything else against the stage the interview is actually in.

The agent sent the projection's stage_id for every action, which deadlocked a
live interview. The controller refused ask_question with OBLIGATION_OWED,
because the stage still owed a disclosure; the agent correctly proposed
give_obliged_disclosure to discharge it, and that was refused WRONG_STAGE,
because it carried the next stage rather than the current one. Neither move
was legal, so the interviewer went silent and the candidate sat waiting.

Each owed obligation already carries the stage it belongs to, so the answer
was in the projection the whole time.
"""

from __future__ import annotations

import asyncio
from typing import Any

from prepeet_ai.agent.conversation import ACTION_GIVE_DISCLOSURE, Conversation
from prepeet_ai.agent.ports import Refusal, Turn

# The projection at a stage boundary: the interview is in intro, which still
# owes its disclosure, and a next question would enter competency_questions.
AT_A_STAGE_BOUNDARY: dict[str, Any] = {
    "schema_version": "controller-context-1",
    "connection_epoch": 1,
    "based_on_cursor": 6,
    "expected_state_digest": "sha256:whatever",
    "stage_id": "competency_questions",
    "obligations_owed": [
        {
            "id": "practice-recording",
            "stage_id": "intro",
            "text": "This practice session is recorded so it can be evaluated.",
            "due": "now",
        }
    ],
}


def _conversation() -> Conversation:
    return Conversation(
        interviewer=_Interviewer(),
        stt=_NoSpeech(),
        tts=_Silent(),
        timeline=_Timeline(),
        clock=_Clock(),
        context=AT_A_STAGE_BOUNDARY,
    )


def test_a_disclosure_is_proposed_for_the_stage_that_owes_it() -> None:
    disclosure = Turn(
        text="This practice session is recorded so it can be evaluated.",
        latency_ms=0,
        action=ACTION_GIVE_DISCLOSURE,
        obligation_id="practice-recording",
    )

    proposal = _conversation()._proposal(disclosure)

    assert proposal["stage_id"] == "intro", (
        "the disclosure was proposed for the stage a next question would "
        "enter, which the validator refuses as WRONG_STAGE, leaving the "
        "obligation undischargeable and the interview deadlocked"
    )


def test_a_question_is_still_proposed_for_the_stage_it_would_enter() -> None:
    # The other half of the same rule: a question is judged against the stage
    # it enters, so this one must keep using the projection's stage_id.
    question = Turn(text="What was hardest about that?", latency_ms=12)

    proposal = _conversation()._proposal(question)

    assert proposal["stage_id"] == "competency_questions"


def test_a_disclosure_whose_obligation_is_unknown_falls_back_to_the_projection() -> None:
    # Nothing is invented: an obligation the projection does not list leaves
    # the proposal as it was, and the controller refuses it by name rather
    # than the agent guessing a stage for it.
    stray = Turn(
        text="Something nobody owes.",
        latency_ms=0,
        action=ACTION_GIVE_DISCLOSURE,
        obligation_id="not-in-the-projection",
    )

    proposal = _conversation()._proposal(stray)

    assert proposal["stage_id"] == "competency_questions"


class _Interviewer:
    async def opening(self) -> Turn:
        return Turn(text="Welcome.", latency_ms=0)

    def heard(self, text: str, action: str) -> None:
        pass

    async def reconsider(self, refusal: Refusal) -> Turn | None:
        return None

    def recovery(self) -> Turn | None:
        return None

    async def next_question(self, candidate_said: str) -> Turn | None:
        return None

    def context_changed(self, context: dict[str, object]) -> None:
        return None


class _Timeline:
    async def post(self, events: list[dict[str, object]], *, return_context: bool = False) -> None:
        return None

    async def context(self) -> dict[str, Any]:
        return AT_A_STAGE_BOUNDARY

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


# Obligations carry when they are due. The stage the interview is in owes its
# disclosure "now"; the closing stage's is due "before_ending", which
# ObligationsOwed describes as givable at any point and required before the
# end. Giving every owed disclosure at the first opportunity took that
# literally and proposed the closing one in the opening, where the phase
# refuses it: a candidate mid-answer is PhaseListening, which admits nothing
# but waiting. The refusal was terminal and the retry it was blocking never
# got its turn, so the interview stalled having said one thing.
#
# Due now is what a blocked question is waiting on. The closing disclosure is
# what the ending is waiting on, and the ending is where it belongs.

DUE_NOW = {
    "id": "recording-reminder",
    "stage_id": "intro",
    "text": "This interview is being recorded.",
    "due": "now",
}
BEFORE_ENDING = {
    "id": "completion-explanation",
    "stage_id": "close",
    "text": "Here is what happens next.",
    "due": "before_ending",
}
OWING_BOTH: dict[str, Any] = {
    "stage_id": "competency_questions",
    "based_on_cursor": 4,
    "obligations_owed": [DUE_NOW, BEFORE_ENDING],
}


class _RecordingController:
    """Accepts everything and remembers what it was asked to authorize."""

    def __init__(self) -> None:
        self.proposed: list[dict[str, object]] = []

    async def post(self, events: list[dict[str, object]], *, return_context: bool = False) -> None:
        return None

    async def context(self) -> dict[str, Any]:
        return OWING_BOTH

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        self.proposed.append(proposal)
        return {
            "result": "accepted",
            "directive": {"directive_id": "d-1", "content": proposal.get("content")},
        }

    async def report_speech(
        self, directive_id: str, state: str, heard: str = ""
    ) -> dict[str, object]:
        return {"claimed": True}

    async def end(self, ending: str) -> None:
        return None


def _conversation_owing_both(controller: _RecordingController) -> Conversation:
    return Conversation(
        interviewer=_Interviewer(),
        stt=_NoSpeech(),
        tts=_Silent(),
        timeline=controller,
        clock=_Clock(),
        context=OWING_BOTH,
    )


def _obligations_proposed(controller: _RecordingController) -> list[object]:
    return [
        proposal.get("obligation_id")
        for proposal in controller.proposed
        if proposal.get("action") == ACTION_GIVE_DISCLOSURE
    ]


def test_only_the_disclosure_due_now_is_given_mid_interview() -> None:
    controller = _RecordingController()

    asyncio.run(_conversation_owing_both(controller)._give_owed_disclosures())

    assert _obligations_proposed(controller) == ["recording-reminder"], (
        "the closing disclosure was proposed in the middle of the interview, "
        "where the phase refuses it and the refusal blocks the question that "
        "was waiting on the disclosure it actually owed"
    )


def test_the_ending_gives_the_closing_disclosure_too() -> None:
    # The other half: before_ending must still be given, and the ending is
    # the moment it is due. An interview that ended without it would have
    # assessed somebody without telling them so.
    controller = _RecordingController()

    asyncio.run(_conversation_owing_both(controller)._give_owed_disclosures(due_now_only=False))

    assert _obligations_proposed(controller) == [
        "recording-reminder",
        "completion-explanation",
    ]
