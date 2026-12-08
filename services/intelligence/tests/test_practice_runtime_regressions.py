"""Exercise the live boundaries that isolated prompt and controller tests missed."""

from __future__ import annotations

import asyncio
import json

import pytest

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.model import Completion, ModelInterviewer, system_prompt
from prepeet_ai.agent.ports import InterviewerUnavailableError, Refusal, Turn
from test_agent import FakeClock, FakeSTT, FakeTimeline, FakeTTS
from test_model_interviewer import BRIEF, CONTEXT, FakeModel


@pytest.mark.parametrize("reply", ["", "not JSON", Completion(text="{", finish_reason="length")])
def test_unusable_replies_exhaust_the_failure_budget(reply: str | Completion) -> None:
    model = ModelInterviewer(
        brief=BRIEF, complete=FakeModel([reply] * 3), context=CONTEXT, max_questions=10
    )

    async def exercise() -> None:
        assert await model.next_question("Which decision?") is not None
        assert await model.next_question("I asked you to clarify.") is not None
        # Exhausted, which is a provider failure rather than an ending.
        with pytest.raises(InterviewerUnavailableError):
            await model.next_question("Are you listening?")

    asyncio.run(exercise())


def test_fallback_provenance_does_not_claim_the_primary_model_spoke() -> None:
    model = ModelInterviewer(brief=BRIEF, complete=FakeModel([""]))
    turn = asyncio.run(model.next_question("Which decision?"))
    assert turn is not None
    assert turn.route == "interviewer-template"


def test_wait_is_an_action_and_does_not_end_the_interview() -> None:
    model = ModelInterviewer(
        brief=BRIEF,
        context=CONTEXT,
        complete=FakeModel(
            [
                json.dumps(
                    {
                        "action": "wait",
                        "question": "",
                        "reason_code": "CANDIDATE_THINKING",
                        "requested_wait_ms": 5000,
                    }
                )
            ]
        ),
    )
    turn = asyncio.run(model.next_question("Give me a moment to think."))
    assert turn is not None
    assert turn.action == "wait"
    assert turn.requested_wait_ms == 5000
    assert model._asked == 0


def test_coverage_metadata_reaches_the_proposal() -> None:
    target = {"item_id": "systems-design", "dimensions": ["tradeoffs"]}
    update = {
        "item_id": "systems-design",
        "dimension": "candidate_action",
        "status": "addressed",
        "evidence_segment_ids": ["seg-1"],
    }
    model = ModelInterviewer(
        brief=BRIEF,
        context=CONTEXT,
        complete=FakeModel(
            [
                json.dumps(
                    {
                        "question": "Why did you choose a queue?",
                        "action": "follow_up",
                        "reason_code": "EXPLORE_TRADEOFF",
                        "topic_id": "systems-design",
                        "coverage_targets": [target],
                        "coverage_updates": [update],
                        "source_segment_ids": ["seg-1"],
                    }
                )
            ]
        ),
    )
    turn = asyncio.run(model.next_question("I introduced a queue."))
    assert turn is not None
    clock = FakeClock()
    conversation = Conversation(
        model, FakeSTT(clock, []), FakeTTS(clock), FakeTimeline(), clock, context=CONTEXT
    )
    proposal = conversation._proposal(turn)
    assert proposal["topic_id"] == "systems-design"
    assert proposal["coverage_targets"] == [target]
    assert proposal["coverage_updates"] == [update]


def test_zero_budgets_and_the_actual_answer_are_in_the_prompt() -> None:
    prompt = system_prompt(
        BRIEF,
        {
            **CONTEXT,
            "questions_remaining_in_stage": 0,
            "follow_ups_per_topic": 0,
            "last_candidate_turn": {
                "text": "What decision are you talking about?",
                "segment_ids": ["seg-current"],
            },
        },
    )
    assert "0 more questions" in prompt
    assert "0 follow-ups" in prompt
    assert "What decision are you talking about?" in prompt


def test_live_loop_refreshes_after_the_answer_before_calling_the_model() -> None:
    class MovingTimeline(FakeTimeline):
        async def context(self) -> dict[str, object]:
            candidates = [
                e
                for batch in self.batches
                for e in batch
                if e["type"] == "turn.boundary"
                and e.get("payload", {}).get("speaker") == "candidate"
            ]
            return {**CONTEXT, "stage_id": "coverage" if candidates else "intro"}

    class ReadingInterviewer:
        def __init__(self) -> None:
            self.context: dict[str, object] = {"stage_id": "intro"}
            self.seen: list[object] = []

        def context_changed(self, context: dict[str, object]) -> None:
            self.context = context

        def heard(self, text: str, action: str) -> None:
            pass

        async def reconsider(self, refusal: Refusal) -> Turn | None:
            return None

        def recovery(self) -> Turn | None:
            return None

        async def opening(self) -> Turn:
            return Turn(text="Tell me about your project.", latency_ms=0)

        async def next_question(self, candidate_said: str) -> Turn | None:
            self.seen.append(self.context["stage_id"])
            return None

    clock = FakeClock()
    timeline = MovingTimeline(
        {"directive": {"directive_id": "opening", "content": "Tell me about your project."}}
    )
    interviewer = ReadingInterviewer()
    conversation = Conversation(
        interviewer,
        FakeSTT(clock, ["I built a queue.", "More."]),
        FakeTTS(clock),
        timeline,
        clock,
        context=CONTEXT,
    )
    asyncio.run(conversation.run())
    assert interviewer.seen == ["coverage"]


def test_wait_directive_is_completed_without_synthetic_speech_or_transcript() -> None:
    clock = FakeClock()
    timeline = FakeTimeline({"directive": {"directive_id": "wait-1", "action": "wait"}})
    tts = FakeTTS(clock)
    conversation = Conversation(
        ModelInterviewer(brief=BRIEF, complete=FakeModel([])),
        FakeSTT(clock, []),
        tts,
        timeline,
        clock,
        context=CONTEXT,
    )
    asyncio.run(conversation._offer(Turn(text="", latency_ms=0, action="wait")))
    assert tts.spoken == []
    assert timeline.batches == []
    assert timeline.speech[-1] == ("wait-1", "completed", "")
    assert timeline.endings == []


def test_accepted_end_action_seals_without_speaking_an_empty_question() -> None:
    clock = FakeClock()
    timeline = FakeTimeline({"directive": {"directive_id": "end-1", "action": "end_session"}})
    tts = FakeTTS(clock)
    conversation = Conversation(
        ModelInterviewer(brief=BRIEF, complete=FakeModel([])),
        FakeSTT(clock, []),
        tts,
        timeline,
        clock,
        context=CONTEXT,
    )
    asyncio.run(conversation._offer(Turn(text="", latency_ms=0, action="end_session")))
    assert tts.spoken == []
    assert timeline.endings == ["interviewer"]


def test_disclosure_transcript_carries_its_action_and_obligation() -> None:
    clock = FakeClock()
    timeline = FakeTimeline()
    conversation = Conversation(
        ModelInterviewer(brief=BRIEF, complete=FakeModel([])),
        FakeSTT(clock, []),
        FakeTTS(clock),
        timeline,
        clock,
    )
    asyncio.run(
        conversation._say(
            Turn(
                text="This is recorded.",
                latency_ms=0,
                action="give_obliged_disclosure",
                obligation_id="recording",
            )
        )
    )
    segment = timeline.batches[0][0]["payload"]
    assert segment["action"] == "give_obliged_disclosure"
    assert segment["obligation_id"] == "recording"
