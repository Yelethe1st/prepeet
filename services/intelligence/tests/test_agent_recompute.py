"""What a refused proposal costs, and what the model is told it said.

Two faults the implementation review found together. A proposal refused as
stale was relabelled with the fresh cursor and sent again with the same words,
which turns "the session moved while you were thinking" into "say it anyway".
And the model's history recorded every draft as though the candidate had heard
it: a refused question, or one cut off half way, sat in the history as asked,
so the next question was reasoned from an exchange that never happened.

The contract held here: a model turn is bound to the state it was generated
against; a refusal a different proposal could fix is recomputed once against
the state as it now is, with the reason; and the history holds what was heard.
"""

from __future__ import annotations

import asyncio
from dataclasses import replace

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.model import OPENING_PROMPT, ModelInterviewer
from prepeet_ai.agent.ports import (
    REASON_REFUSAL_RECOVERY,
    ROUTE_RECOVERY,
    Refusal,
    Spoken,
    Turn,
)
from prepeet_ai.agent.scripted import ScriptedInterviewer
from test_agent import LIVE_CONTEXT, FakeClock, FakeSTT, FakeTimeline, FakeTTS
from test_model_interviewer import BRIEF, CONTEXT, FakeModel


class MovingTimeline(FakeTimeline):
    """A session that folds something every time it is read.

    Every read answers a later cursor, which is what a live session looks like
    to an agent: its own segments, the candidate's, a reconnect. Proposals are
    answered from a script, then accepted with their own words.
    """

    def __init__(self, outcomes: list[dict[str, object]]) -> None:
        """Answer the scripted outcomes in order, then accept."""
        super().__init__()
        self.cursor = 10
        self._outcomes = list(outcomes)

    async def context(self) -> dict[str, object]:
        """The session, one fold later than last time."""
        self.cursor += 1
        return {**LIVE_CONTEXT, "based_on_cursor": self.cursor, "obligations_owed": []}

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Answer the next scripted outcome, or accept."""
        self.proposals.append(proposal)
        if self._outcomes:
            return self._outcomes.pop(0)
        return {
            "directive": {
                "directive_id": f"d{len(self.proposals)}",
                "action": proposal["action"],
                "content": proposal["content"],
            }
        }


class ReconsideringInterviewer:
    """Proposes one question, and a different one when asked to reconsider."""

    def __init__(self) -> None:
        """Nothing asked, nothing heard."""
        self.reasons: list[str] = []
        self.refusals: list[Refusal] = []
        self.heard_texts: list[tuple[str, str]] = []
        self.recoveries = 0

    def context_changed(self, context: dict[str, object]) -> None:
        """Not needed here."""

    def restore(self, conversation: list[dict[str, object]]) -> None:
        """Not needed here."""

    def heard(self, text: str, action: str) -> None:
        """Keep what the conversation reports was heard."""
        self.heard_texts.append((text, action))

    async def opening(self) -> Turn:
        """The first draft."""
        return Turn(text="Tell me about a project.", latency_ms=0, action="ask_question")

    async def next_question(self, candidate_said: str) -> Turn | None:
        """Not reached in these tests."""
        return None

    async def reconsider(self, refusal: Refusal) -> Turn | None:
        """A second, different draft, recording why it was asked for."""
        self.reasons.append(refusal.reason_code)
        self.refusals.append(refusal)
        return Turn(text="What did you build last?", latency_ms=0, action="ask_question")

    def recovery(self) -> Turn | None:
        """The plan's question for this moment, counting how often it was asked for."""
        self.recoveries += 1
        return Turn(
            text="Walk me through a decision you made.",
            latency_ms=0,
            model_version="m/fallback",
            route=ROUTE_RECOVERY,
            reason_code=REASON_REFUSAL_RECOVERY,
        )


def offer_opening(
    outcomes: list[dict[str, object]],
) -> tuple[ReconsideringInterviewer, MovingTimeline, FakeTTS]:
    """Generate the opening against one state, then offer it."""
    clock = FakeClock()
    timeline = MovingTimeline(outcomes)
    tts = FakeTTS(clock)
    interviewer = ReconsideringInterviewer()
    context = {**LIVE_CONTEXT, "based_on_cursor": 10, "obligations_owed": []}
    conversation = Conversation(
        interviewer, FakeSTT(clock, []), tts, timeline, clock, context=context
    )

    async def go() -> None:
        turn = conversation._bound(await interviewer.opening())
        await conversation._offer(turn)

    asyncio.run(go())
    return interviewer, timeline, tts


STALE = {"result": "refused_stale_recompute", "reason_code": "STALE_CURSOR"}
REPEATED = {"result": "refused_terminal", "reason_code": "REPEATED_QUESTION"}


def test_a_turn_is_proposed_against_the_state_it_was_generated_from() -> None:
    """Not relabelled with whatever the session has folded since.

    A fresh cursor on an old draft tells the validator the model saw a state
    it never saw, and the one check that would catch a question overtaken by
    events then passes it.
    """
    _, timeline, _ = offer_opening([])

    assert timeline.proposals[0]["based_on_cursor"] == 10


def test_a_stale_refusal_is_recomputed_rather_than_resubmitted() -> None:
    """The session moved while the model was thinking, so it thinks again."""
    interviewer, timeline, tts = offer_opening([STALE])

    assert interviewer.reasons == ["STALE_CURSOR"]
    first, second = timeline.proposals
    assert first["content"] == "Tell me about a project."
    # The second is a new decision against the state as it now is, not the
    # same words with a newer cursor stamped on them.
    assert second["content"] == "What did you build last?"
    assert second["based_on_cursor"] > first["based_on_cursor"]
    assert tts.spoken == ["What did you build last?"]


def test_a_refusal_a_different_question_could_fix_is_recomputed_with_its_reason() -> None:
    """Refused as a repeat: the model is told so, and asks something else."""
    interviewer, timeline, tts = offer_opening([REPEATED])

    assert interviewer.reasons == ["REPEATED_QUESTION"]
    assert len(timeline.proposals) == 2
    assert tts.spoken == ["What did you build last?"]


PHASE = {
    "result": "refused_terminal",
    "reason_code": "PHASE_FORBIDS_ACTION",
    "detail": "follow_up is not something the interview can do while listening",
    "admissible": ["end_session", "wait"],
}


def test_a_reconsideration_is_told_what_was_wrong_and_what_would_be_taken() -> None:
    """The platform's explanation and its admissible actions reach the model.

    Told only a code, the model guesses at what went wrong, and a second
    refusal is silence for a candidate waiting for a question.
    """
    interviewer, _, _ = offer_opening([PHASE])

    assert interviewer.refusals == [
        Refusal(
            reason_code="PHASE_FORBIDS_ACTION",
            detail="follow_up is not something the interview can do while listening",
            admissible=("end_session", "wait"),
        )
    ]


def test_a_refusal_without_an_explanation_reconsiders_with_the_code_alone() -> None:
    """Most refusals name no admissible actions, and that is not an error."""
    interviewer, _, _ = offer_opening([REPEATED])

    assert interviewer.refusals == [Refusal(reason_code="REPEATED_QUESTION")]


def test_recomputing_is_bounded_to_once() -> None:
    """A second refusal is not answered with a third guess while somebody waits.

    The model is asked again once. What follows a second refusal is the
    plan's own question (ADR-0030), which is not a guess: no model is asked.
    """
    interviewer, _, _ = offer_opening([REPEATED, REPEATED])

    assert interviewer.reasons == ["REPEATED_QUESTION"]
    assert interviewer.recoveries == 1


def test_a_second_refusal_is_answered_by_the_plans_question() -> None:
    """ADR-0030: the candidate hears the plan's question instead of silence.

    Proposed through the controller like any turn, on its own route and with
    its own reason, so the record says the model did not choose it.
    """
    interviewer, timeline, tts = offer_opening([REPEATED, REPEATED])

    assert len(timeline.proposals) == 3
    recovery = timeline.proposals[2]
    assert recovery["action"] == "ask_question"
    assert recovery["reason_code"] == REASON_REFUSAL_RECOVERY
    assert recovery["model_provenance"] == {"route": ROUTE_RECOVERY, "model": "m/fallback"}
    assert tts.spoken == ["Walk me through a decision you made."]
    assert interviewer.heard_texts == [("Walk me through a decision you made.", "ask_question")]


def test_a_recovery_is_proposed_against_the_state_as_it_stands() -> None:
    """Nothing generated it, so there is no model state for it to be bound to."""
    _, timeline, _ = offer_opening([REPEATED, REPEATED])

    assert timeline.proposals[2]["based_on_cursor"] > timeline.proposals[1]["based_on_cursor"]


def test_a_moment_that_admits_no_question_stays_silent() -> None:
    """A refusal naming what it would accept, without ask_question, is respected.

    Only waiting admitted is the candidate still speaking or the interviewer
    still being heard, and silence is the right answer there.
    """
    interviewer, timeline, tts = offer_opening([PHASE, PHASE])

    assert interviewer.recoveries == 0
    assert len(timeline.proposals) == 2
    assert tts.spoken == []


def test_a_moment_that_admits_a_question_is_offered_the_plans_one() -> None:
    """Admissible actions that include asking let the recovery through."""
    asking = {**PHASE, "admissible": ["ask_question", "end_session", "wait"]}
    interviewer, _, tts = offer_opening([asking, asking])

    assert interviewer.recoveries == 1
    assert tts.spoken == ["Walk me through a decision you made."]


def test_a_refused_recovery_is_silence_and_is_not_retried() -> None:
    """At most one recovery: a refused one ends in silence, which Go counts."""
    interviewer, timeline, tts = offer_opening([REPEATED, REPEATED, REPEATED])

    assert interviewer.recoveries == 1
    assert len(timeline.proposals) == 3
    assert tts.spoken == []
    assert interviewer.heard_texts == []


def test_a_stale_recovery_is_proposed_once_more_as_it_stands() -> None:
    """Approved words refused only for staleness are re-read and offered again.

    The same rule a pinned disclosure follows, and still one recovery.
    """
    interviewer, timeline, tts = offer_opening([REPEATED, REPEATED, STALE])

    assert interviewer.recoveries == 1
    assert [p["content"] for p in timeline.proposals[2:]] == [
        "Walk me through a decision you made.",
        "Walk me through a decision you made.",
    ]
    assert tts.spoken == ["Walk me through a decision you made."]


def test_past_the_hard_deadline_nothing_is_recovered() -> None:
    """Only an ending is admitted there, and the agent seals instead."""
    deadline = {"result": "refused_terminal", "reason_code": "PAST_HARD_DEADLINE"}
    interviewer, timeline, tts = offer_opening([REPEATED, deadline])

    assert interviewer.recoveries == 0
    assert len(timeline.proposals) == 2
    assert tts.spoken == []


def test_a_first_refusal_alone_never_recovers() -> None:
    """The model's reconsideration comes first; the plan is the second answer."""
    interviewer, _, tts = offer_opening([REPEATED])

    assert interviewer.recoveries == 0
    assert tts.spoken == ["What did you build last?"]


class NothingToRecover(ReconsideringInterviewer):
    """A plan with nothing left to ask, or a cap already reached."""

    def recovery(self) -> Turn | None:
        """Nothing."""
        self.recoveries += 1
        return None


def test_no_recovery_to_offer_is_silence() -> None:
    """With no approved question for the moment there is nothing to say."""
    clock = FakeClock()
    timeline = MovingTimeline([REPEATED, REPEATED])
    tts = FakeTTS(clock)
    interviewer = NothingToRecover()
    conversation = Conversation(
        interviewer,
        FakeSTT(clock, []),
        tts,
        timeline,
        clock,
        context={**LIVE_CONTEXT, "based_on_cursor": 10, "obligations_owed": []},
    )

    async def go() -> None:
        await conversation._offer(conversation._bound(await interviewer.opening()))

    asyncio.run(go())

    assert interviewer.recoveries == 1
    assert len(timeline.proposals) == 2
    assert tts.spoken == []


class NothingReconsidered(ReconsideringInterviewer):
    """A model that, asked again, has nothing to propose."""

    async def reconsider(self, refusal: Refusal) -> Turn | None:
        """Nothing."""
        self.reasons.append(refusal.reason_code)
        return None


def test_a_reconsideration_that_proposes_nothing_is_not_a_second_refusal() -> None:
    """None from the model is the interview being over, not a refused question."""
    clock = FakeClock()
    timeline = MovingTimeline([REPEATED])
    interviewer = NothingReconsidered()
    conversation = Conversation(
        interviewer,
        FakeSTT(clock, []),
        FakeTTS(clock),
        timeline,
        clock,
        context={**LIVE_CONTEXT, "based_on_cursor": 10, "obligations_owed": []},
    )

    async def go() -> None:
        await conversation._offer(conversation._bound(await interviewer.opening()))

    asyncio.run(go())

    assert interviewer.recoveries == 0
    assert len(timeline.proposals) == 1


def test_only_what_was_spoken_is_reported_as_heard() -> None:
    """The refused draft is never reported; the accepted one is, once."""
    interviewer, _, _ = offer_opening([STALE])

    assert interviewer.heard_texts == [("What did you build last?", "ask_question")]


class CuttingTTS(FakeTTS):
    """The candidate interrupts after half of every utterance."""

    async def speak(self, text: str) -> Spoken:  # type: ignore[override]
        """Play half and report it."""
        self.spoken.append(text)
        whole = 100 * len(text.split())
        return Spoken(played_ms=whole // 2, whole_ms=whole)


def test_an_interrupted_question_is_reported_as_far_as_it_got() -> None:
    """The candidate heard half a question, and that half is what happened."""
    clock = FakeClock()
    timeline = MovingTimeline([])
    interviewer = ReconsideringInterviewer()
    conversation = Conversation(
        interviewer,
        FakeSTT(clock, []),
        CuttingTTS(clock),
        timeline,
        clock,
        context={**LIVE_CONTEXT, "obligations_owed": []},
    )
    turn = Turn(text="Tell me about the hardest bug.", latency_ms=0, action="ask_question")

    asyncio.run(conversation._offer(conversation._bound(turn)))

    assert interviewer.heard_texts == [("Tell me about", "ask_question")]


def test_the_model_keeps_what_was_heard_and_never_its_drafts() -> None:
    """End to end through the model: a refused draft never enters the history."""
    model = FakeModel(
        [
            '{"action":"ask_question","reason_code":"OPEN","question":"Tell me about a project."}',
            '{"action":"ask_question","reason_code":"OPEN","question":"What did you build last?"}',
            '{"action":"follow_up","reason_code":"PROBE","question":"Why a queue?"}',
        ]
    )
    interviewer = ModelInterviewer(brief=BRIEF, complete=model, context=dict(CONTEXT))
    clock = FakeClock()
    timeline = MovingTimeline([REPEATED])
    conversation = Conversation(
        interviewer,
        FakeSTT(clock, []),
        FakeTTS(clock),
        timeline,
        clock,
        context={**LIVE_CONTEXT, "obligations_owed": []},
    )

    async def go() -> None:
        await conversation._offer(conversation._bound(await interviewer.opening()))
        await interviewer.next_question("I moved payments to a queue.")

    asyncio.run(go())

    # The reconsideration was told why, without the note joining the history.
    reconsidered = model.calls[1][1]
    assert "REPEATED_QUESTION" in reconsidered[-1]["content"]
    # With no admissible actions named, it is not told it has none.
    assert "accepts only" not in reconsidered[-1]["content"]
    # And the history the third call reasoned from is the exchange that
    # happened: the refused draft is nowhere in it.
    assert model.calls[2][1] == [
        {"role": "user", "content": OPENING_PROMPT},
        {"role": "assistant", "content": "What did you build last?"},
        {"role": "user", "content": "I moved payments to a queue."},
    ]


def test_a_refused_question_does_not_spend_the_cap() -> None:
    """Only questions the candidate heard count against the plan's budget."""
    interviewer = ModelInterviewer(
        brief=BRIEF,
        complete=FakeModel(['{"action":"ask_question","reason_code":"OPEN","question":"Q?"}']),
        context=dict(CONTEXT),
        max_questions=3,
    )

    asyncio.run(interviewer.opening())

    assert interviewer._asked == 0
    interviewer.heard("Q?", "ask_question")
    assert interviewer._asked == 1
    interviewer.heard("This session is recorded.", "give_obliged_disclosure")
    assert interviewer._asked == 1


def test_a_disclosure_turn_is_not_bound_and_is_not_recomputed() -> None:
    """Pinned words have nothing to reconsider; they are proposed as they stand."""
    clock = FakeClock()
    timeline = MovingTimeline([STALE])
    interviewer = ReconsideringInterviewer()
    conversation = Conversation(
        interviewer,
        FakeSTT(clock, []),
        FakeTTS(clock),
        timeline,
        clock,
        context={**LIVE_CONTEXT, "obligations_owed": []},
    )
    disclosure = Turn(
        text="This session is recorded.",
        latency_ms=0,
        action="give_obliged_disclosure",
        reason_code="REQUIRED_DISCLOSURE",
        obligation_id="ob-1",
    )

    asyncio.run(conversation._offer(disclosure))

    assert interviewer.reasons == []
    assert [p["content"] for p in timeline.proposals] == [
        "This session is recorded.",
        "This session is recorded.",
    ]
    # Reported like any utterance. Keeping it out of the model's history is
    # the model's decision, held by the cap test above.
    assert interviewer.heard_texts == [("This session is recorded.", "give_obliged_disclosure")]


def test_bound_turns_keep_their_binding_through_replace() -> None:
    """The binding is data on the turn, so ordinary edits carry it."""
    clock = FakeClock()
    conversation = Conversation(
        ReconsideringInterviewer(),
        FakeSTT(clock, []),
        FakeTTS(clock),
        MovingTimeline([]),
        clock,
        context={**LIVE_CONTEXT, "based_on_cursor": 42},
    )
    bound = conversation._bound(Turn(text="Q?", latency_ms=0))

    assert replace(bound, text="R?").binding == bound.binding
    assert bound.binding is not None
    assert bound.binding["based_on_cursor"] == 42


def test_the_model_is_told_the_explanation_and_the_actions_it_may_choose() -> None:
    """Through the model's own prompt: the detail, then the actions, by name."""
    model = FakeModel(
        [
            '{"action":"ask_question","reason_code":"OPEN","question":"What did you build last?"}',
        ]
    )
    interviewer = ModelInterviewer(brief=BRIEF, complete=model, context=dict(CONTEXT))

    asyncio.run(
        interviewer.reconsider(
            Refusal(
                reason_code="UNCERTAINTY_FORBIDS_ACTION",
                detail=(
                    "the model read this answer as unassessable, which does not support follow_up"
                ),
                admissible=("ask_question", "end_session", "wait"),
            )
        )
    )

    note = model.calls[0][1][-1]["content"]
    assert "UNCERTAINTY_FORBIDS_ACTION" in note
    assert "unassessable, which does not support follow_up" in note
    assert "accepts only: ask_question, end_session, wait" in note


def test_the_model_recovers_with_the_plans_template_and_no_provider_call() -> None:
    """ModelInterviewer.recovery: approved words, marked as nobody's choice."""
    model = FakeModel([])
    interviewer = ModelInterviewer(brief=BRIEF, complete=model, context=dict(CONTEXT))

    turn = interviewer.recovery()

    assert turn is not None
    assert model.calls == []
    assert turn.text == interviewer._fallback_text()
    assert turn.action == "ask_question"
    assert turn.route == ROUTE_RECOVERY
    assert turn.reason_code == REASON_REFUSAL_RECOVERY
    assert turn.model_version.endswith("/fallback")
    assert turn.latency_ms == 0


def test_a_recovery_is_not_a_provider_failure() -> None:
    """The provider answered; its proposals were refused. The allowance is untouched."""
    interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel([]), context=dict(CONTEXT))
    interviewer._consecutive_failures = 1

    for _ in range(5):
        interviewer.recovery()

    assert interviewer._consecutive_failures == 1


def test_the_model_does_not_recover_past_the_question_cap() -> None:
    """A recovery is a question, and counts against the cap like one."""
    interviewer = ModelInterviewer(
        brief=BRIEF, complete=FakeModel([]), context=dict(CONTEXT), max_questions=1
    )
    interviewer.heard("Q?", "ask_question")

    assert interviewer.recovery() is None


def test_a_script_recovers_with_its_next_line() -> None:
    """A script has no template; its next line is its approved question."""
    script = ScriptedInterviewer("Welcome.", ["First?", "Second?"])

    turn = script.recovery()

    assert turn is not None
    assert turn.text == "First?"
    assert turn.route == ROUTE_RECOVERY
    assert turn.reason_code == REASON_REFUSAL_RECOVERY
    assert asyncio.run(script.next_question("")) == Turn(text="Second?", latency_ms=0)
    assert script.recovery() is None
