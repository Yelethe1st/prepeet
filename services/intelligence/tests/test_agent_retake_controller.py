"""A retake, driven by the controller, from the agent's side (PRC-03).

The platform half is cmd/api's retake_controller_integration_test.go: the
plan a retake runs, its one question held to its original words, and nothing
left to close as unreached. This is the agent's half of the same contract.
Under a controller that owes the recording reminder now and the completion
explanation before the end, a retake gives the reminder, asks the one
question in the words the platform will accept, gives the completion
explanation once the answer has landed, and seals as a retake. Nothing else
is proposed in between: no second question, and no probe of the answer.
"""

from __future__ import annotations

import asyncio
from typing import Any

from prepeet_ai.agent.conversation import ACTION_GIVE_DISCLOSURE, Conversation
from prepeet_ai.agent.scripted import ScriptedInterviewer
from test_agent import FakeClock, FakeSTT, FakeTTS

QUESTION = "Tell me about a time you changed a design after it shipped."
ASKED = f"Let us take that one again. {QUESTION}"

REMINDER = {
    "id": "recording-reminder",
    "stage_id": "intro",
    "text": "Before we begin: this interview is being recorded and transcribed.",
    "due": "now",
}
EXPLANATION = {
    "id": "completion-explanation",
    "stage_id": "close",
    "text": "That is the end of the interview. What happens next is on the page you return to.",
    "due": "before_ending",
}


class RetakeController:
    """A driving controller for a retake.

    It owes what the retake plan owes and stops owing each disclosure once it
    has been authorized.
    """

    def __init__(self) -> None:
        """Owe both disclosures, and nothing proposed yet."""
        self.owed: list[dict[str, Any]] = [REMINDER, EXPLANATION]
        self.proposed: list[dict[str, object]] = []
        self.endings: list[str] = []

    async def post(self, events: list[dict[str, object]], *, return_context: bool = False) -> None:
        """Accept what was said."""
        return None

    async def context(self) -> dict[str, Any]:
        """The retake plan's projection: one opening stage, no coverage."""
        return {
            "schema_version": "controller-context-1",
            "connection_epoch": 1,
            "based_on_cursor": len(self.proposed),
            "expected_state_digest": f"sha256:{len(self.proposed)}",
            "stage_id": "intro",
            "obligations_owed": list(self.owed),
            "coverage": [],
            "fallbacks": {"opening": QUESTION},
        }

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Authorize, and stop owing a disclosure once it is given."""
        self.proposed.append(proposal)
        if proposal.get("action") == ACTION_GIVE_DISCLOSURE:
            self.owed = [o for o in self.owed if o["id"] != proposal.get("obligation_id")]
        return {
            "result": "accepted",
            "directive": {
                "directive_id": f"d-{len(self.proposed)}",
                "content": proposal.get("content"),
            },
        }

    async def report_speech(
        self, directive_id: str, state: str, heard: str = ""
    ) -> dict[str, object]:
        """Claim every directive."""
        return {"claimed": True}

    async def end(self, ending: str) -> None:
        """Keep the ending."""
        self.endings.append(ending)


def run_retake() -> tuple[RetakeController, FakeTTS]:
    """Run a retake end to end against the controller."""
    clock = FakeClock()
    tts = FakeTTS(clock)
    controller = RetakeController()
    conversation = Conversation(
        interviewer=ScriptedInterviewer(ASKED, []),
        stt=FakeSTT(
            clock,
            ["We rolled the cache back a week after launch and rebuilt it."],
            falls_silent=True,
        ),
        tts=tts,
        timeline=controller,
        clock=clock,
        context=asyncio.run(controller.context()),
        ending="retake",
    )
    asyncio.run(conversation.run())
    return controller, tts


def test_a_retake_gives_the_reminder_asks_once_explains_and_seals_as_a_retake() -> None:
    """The whole retake, in the order the platform enforces."""
    controller, tts = run_retake()

    sequence = [
        (proposal.get("action"), proposal.get("obligation_id") or proposal.get("content"))
        for proposal in controller.proposed
        if proposal.get("action") not in ("wait", "end_session")
    ]
    assert sequence == [
        (ACTION_GIVE_DISCLOSURE, "recording-reminder"),
        ("ask_question", ASKED),
        (ACTION_GIVE_DISCLOSURE, "completion-explanation"),
    ], sequence
    assert controller.endings == ["retake"]
    # What the candidate heard is what was authorized, in that order.
    assert tts.spoken == [REMINDER["text"], ASKED, EXPLANATION["text"]], tts.spoken


def test_the_question_asked_carries_the_original_words() -> None:
    """The platform refuses anything else, so the agent must say exactly this."""
    controller, _ = run_retake()
    questions = [p for p in controller.proposed if p.get("action") == "ask_question"]
    assert len(questions) == 1
    assert QUESTION in str(questions[0].get("content"))


def test_any_interview_the_interviewer_finishes_still_explains_what_happens_next() -> None:
    """Not only retakes: the gap was every ending that was not the deadline.

    Sealing is not a proposal, so nothing on the platform stood between an
    interviewer deciding it was done and a seal with the completion
    explanation still owed.
    """
    clock = FakeClock()
    tts = FakeTTS(clock)
    controller = RetakeController()
    conversation = Conversation(
        interviewer=ScriptedInterviewer("Welcome. Tell me about a piece of work you led.", []),
        stt=FakeSTT(clock, ["I led the booking rebuild."], falls_silent=True),
        tts=tts,
        timeline=controller,
        clock=clock,
        context=asyncio.run(controller.context()),
    )
    asyncio.run(conversation.run())

    assert tts.spoken[-1] == EXPLANATION["text"], tts.spoken
    assert controller.endings == ["interviewer"]
    assert controller.owed == []


def test_an_interview_that_broke_does_not_pretend_to_close_normally() -> None:
    """When the interviewer failed, the seal says so and nothing more is said.

    Driven at the ending itself, as the disclosure-stage tests drive the
    disclosures: the fakes close an answer only when the stream ends, so a
    failure raised from the next question never reaches the loop here.
    """
    clock = FakeClock()
    tts = FakeTTS(clock)
    controller = RetakeController()
    conversation = Conversation(
        interviewer=ScriptedInterviewer(ASKED, []),
        stt=FakeSTT(clock, []),
        tts=tts,
        timeline=controller,
        clock=clock,
        context=asyncio.run(controller.context()),
        ending="retake",
    )
    conversation._failed = True

    asyncio.run(conversation._end_once())

    assert controller.endings == ["provider_failure"]
    assert tts.spoken == [], "a broken interview was given a normal close"
