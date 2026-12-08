"""A worker that joins an interview already under way.

The worker holding a live interview can die: a deploy, a crash, a node taken
away. Its replacement joins the same room with a fresh process and nothing in
memory. It used to recognise only one kind of unfinished business, a
directive it owed, and in every other case it opened the interview again:
greeted a candidate who had been talking for ten minutes and asked the first
question a second time, with a model whose history was empty.

These tests kill nothing. They start a conversation against the projection a
restarted worker would be served at each phase, and hold it to entering where
the interview actually is: no second opening, no lost answer, and no account
of earlier answers that the record does not contain.
"""

from __future__ import annotations

import asyncio

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.model import OPENING_PROMPT, ModelInterviewer
from prepeet_ai.agent.ports import Refusal, Turn
from prepeet_ai.agent.scripted import ScriptedInterviewer
from test_agent import LIVE_CONTEXT, FakeClock, FakeSTT, FakeTimeline, FakeTTS
from test_model_interviewer import BRIEF, CONTEXT, FakeModel

QUESTION = {
    "speaker": "interviewer",
    "text": "Tell me about a project you led.",
    "action": "ask_question",
    "segment_ids": ["s2"],
    "start_ms": 4_000,
}
DISCLOSURE = {
    "speaker": "interviewer",
    "text": "This session is recorded.",
    "action": "give_obliged_disclosure",
    "segment_ids": ["s1"],
    "start_ms": 0,
}
ANSWER = {
    "speaker": "candidate",
    "text": "I moved our payments to a queue.",
    "segment_ids": ["s3"],
    "start_ms": 9_000,
}


class ProjectedTimeline(FakeTimeline):
    """Serves the projection a restarted worker would read, and accepts."""

    def __init__(self, projection: dict[str, object]) -> None:
        """Answer every proposal with a directive speaking its own words."""
        super().__init__()
        self._projection = projection

    async def context(self) -> dict[str, object]:
        """The session as the platform holds it."""
        return dict(self._projection)

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Accept, as a session with room for the question would."""
        self.proposals.append(proposal)
        return {
            "directive": {
                "directive_id": f"d{len(self.proposals)}",
                "action": proposal["action"],
                "content": proposal["content"],
            }
        }


class RecordingInterviewer:
    """Says what it was asked to do, so the entry can be read off it."""

    def __init__(self) -> None:
        """Nothing restored, nothing asked."""
        self.restored: list[dict[str, object]] | None = None
        self.openings = 0
        self.answers: list[str] = []

    def context_changed(self, context: dict[str, object]) -> None:
        """The projection does not matter here."""

    def restore(self, conversation: list[dict[str, object]]) -> None:
        """Keep what the conversation handed over."""
        self.restored = list(conversation)

    def heard(self, text: str, action: str) -> None:
        """Nothing to keep here."""

    async def reconsider(self, refusal: Refusal) -> Turn | None:
        """Nothing else to propose."""
        return None

    def recovery(self) -> Turn | None:
        """No approved question either."""
        return None

    async def opening(self) -> Turn:
        """Count openings; there must be none on a resume."""
        self.openings += 1
        return Turn(text="Welcome.", latency_ms=0)

    async def next_question(self, candidate_said: str) -> Turn | None:
        """Record the answer it was given and end."""
        self.answers.append(candidate_said)
        return None


def resume(
    phase: str, conversation: list[dict[str, object]], answers: list[str]
) -> tuple[RecordingInterviewer, ProjectedTimeline, FakeTTS]:
    """Join a session at the given phase, as a replacement worker would."""
    projection = {
        **LIVE_CONTEXT,
        "phase": phase,
        "based_on_cursor": 12 if conversation else 0,
        "obligations_owed": [],
        **({"conversation": conversation} if conversation else {}),
    }
    clock = FakeClock()
    clock.advance(60_000)
    timeline = ProjectedTimeline(projection)
    tts = FakeTTS(clock)
    interviewer = RecordingInterviewer()
    conversation_loop = Conversation(
        interviewer,
        FakeSTT(clock, answers, falls_silent=True),
        tts,
        timeline,
        clock,
        context=projection,
    )
    asyncio.run(conversation_loop.run())
    return interviewer, timeline, tts


def test_a_fresh_interview_still_opens() -> None:
    """The ordinary case is untouched: nothing said yet, so the interview opens."""
    interviewer, _, tts = resume("awaiting_opening", [], [])

    assert interviewer.openings == 1
    assert interviewer.restored is None
    assert tts.spoken == ["Welcome."]


def test_a_disclosure_alone_is_not_an_interview_already_opened() -> None:
    """Told it is recorded and then the worker died: the opening is still owed."""
    interviewer, _, _ = resume("awaiting_opening", [DISCLOSURE], [])

    assert interviewer.openings == 1


def test_resuming_while_the_candidate_is_thinking_does_not_open_again() -> None:
    """The question was asked and they have not started answering.

    The replacement restores the exchange and listens. The candidate's answer,
    when it comes, is answered against the question they were actually asked.
    """
    interviewer, _, tts = resume("listening", [DISCLOSURE, QUESTION], ["A queue for payments."])

    assert interviewer.openings == 0
    assert tts.spoken == []
    assert interviewer.restored == [DISCLOSURE, QUESTION]
    assert interviewer.answers == ["A queue for payments."]


def test_an_answer_cut_off_by_the_restart_is_continued_rather_than_lost() -> None:
    """They were part way through when the worker died.

    The half already recorded and the rest they say afterwards are one answer.
    Answering the half would follow up on a fragment, and starting afresh would
    drop it from what the model reasons about.
    """
    unfinished = {**ANSWER, "text": "We migrated the payments", "open": True}

    interviewer, timeline, _ = resume("assembling", [QUESTION, unfinished], ["service to a queue."])

    assert interviewer.openings == 0
    # The open answer is the loop's to finish, not history to restore.
    assert interviewer.restored == [QUESTION]
    assert interviewer.answers == ["We migrated the payments service to a queue."]
    # Already in the record, so it is not posted a second time.
    posted = [
        event["payload"]["text"]
        for batch in timeline.batches
        for event in batch
        if event["type"] == "transcript.segment.final"
    ]
    assert posted == ["service to a queue."]
    # And the boundary cites both halves, so evaluation reads the whole answer.
    boundaries = [
        event["payload"]
        for batch in timeline.batches
        for event in batch
        if event["type"] == "turn.boundary" and event["payload"]["speaker"] == "candidate"
    ]
    assert boundaries[0]["segment_ids"][0] == "s3"
    assert len(boundaries[0]["segment_ids"]) == 2


def test_an_answer_that_was_finished_is_answered_at_once() -> None:
    """The answer closed and the worker died before asking the next question.

    The candidate is waiting for the interviewer. The replacement answers what
    they said, immediately, rather than waiting for them to say something more.
    """
    interviewer, _, _ = resume("deciding", [QUESTION, ANSWER], [])

    assert interviewer.openings == 0
    # The answer reaches the model once, as the turn being answered, rather
    # than once in restored history and again as the new message.
    assert interviewer.restored == [QUESTION]
    assert interviewer.answers == ["I moved our payments to a queue."]


def test_an_interview_that_is_ending_is_not_spoken_into() -> None:
    """A seal in progress is not an interview to resume."""
    interviewer, timeline, tts = resume("ending", [QUESTION, ANSWER], ["Hello?"])

    assert interviewer.openings == 0
    assert interviewer.answers == []
    assert tts.spoken == []
    assert timeline.proposals == []


def test_the_model_resumes_from_the_exchange_it_was_part_of() -> None:
    """The model is sent the history the live loop would have built.

    The opening instruction, then what was asked and answered, in order. Not
    the disclosure, which the live loop never shows the model, and not an
    answer still being given.
    """
    model = FakeModel(['{"action":"follow_up","reason_code":"PROBE","question":"Why a queue?"}'])
    interviewer = ModelInterviewer(brief=BRIEF, complete=model, context=dict(CONTEXT))

    interviewer.restore([DISCLOSURE, QUESTION, ANSWER])
    asyncio.run(interviewer.next_question("Because retries were cheap."))

    assert model.calls[-1][1] == [
        {"role": "user", "content": OPENING_PROMPT},
        {"role": "assistant", "content": "Tell me about a project you led."},
        {"role": "user", "content": "I moved our payments to a queue."},
        {"role": "user", "content": "Because retries were cheap."},
    ]


def test_restored_questions_count_against_the_cap() -> None:
    """A restart is not a way to ask more questions than the plan allows."""
    interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel([]), max_questions=3)
    asked = [{**QUESTION, "text": f"Question {n}"} for n in range(3)]

    interviewer.restore(asked)

    assert asyncio.run(interviewer.next_question("An answer.")) is None


def test_the_scripted_interviewer_resumes_its_script_where_it_was() -> None:
    """The script does not start over either."""
    scripted = ScriptedInterviewer("Welcome.", ["First?", "Second?", "Third?"])

    scripted.restore(
        [
            {**QUESTION, "text": "Welcome."},
            ANSWER,
            {**QUESTION, "text": "First?"},
            ANSWER,
        ]
    )
    turn = asyncio.run(scripted.next_question("Done."))

    assert turn is not None
    assert turn.text == "Second?"
