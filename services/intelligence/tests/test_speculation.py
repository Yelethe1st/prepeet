"""Generating the next question during the pause (ICT-19, ADR-0023 decision 4).

At the first pause in an answer the agent may start generating the next
question from the answer so far. If the candidate speaks again it is thrown
away. If the answer closes with exactly those words, the question is proposed
with the answer's digest, and Go admits it under the compatible-advance rule
even though the answer's boundary moved the cursor. Anything else falls back to
today's path: decide after the answer closes.

Bounded: at most one generation in flight, and a pinned cap per answer, so
cost cannot grow with how often somebody pauses.
"""

from __future__ import annotations

import asyncio
import hashlib
import json
import typing
from pathlib import Path

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.model import ModelInterviewer
from prepeet_ai.agent.ports import Anticipates, Turn
from prepeet_ai.agent.speculation import Speculation, turn_digest
from prepeet_ai.agent.turns import MODE_EXPLICIT, CandidateTurn, PacingPolicy
from test_agent import (
    LIVE_CONTEXT,
    CountingInterviewer,
    FakeClock,
    FakeTimeline,
    FakeTTS,
    boundaries_of,
)
from test_agent_turn_completion import Final, Interim, ScriptedHearing, Step, Wait
from test_model_interviewer import CONTEXT, FakeModel, _v2_brief

VECTOR = (
    Path(__file__).parents[3] / "packages" / "test-fixtures" / "interaction" / "turn-digest.json"
)


class TestTheDigest:
    """One definition, in two languages, held to one vector."""

    def test_the_digest_matches_the_shared_vector(self) -> None:
        """Go tests the same file, so the two cannot drift."""
        cases = json.loads(VECTOR.read_text())["cases"]
        assert cases
        for case in cases:
            assert turn_digest(case["text"]) == case["sha256"], case["name"]


class TestThePolicy:
    """The cap is pinned in the pacing policy, and absent means off."""

    def test_absent_means_off(self) -> None:
        """No published cap, no speculation."""
        assert PacingPolicy.from_context({"pacing": {}}).speculative_attempts_per_turn == 0

    def test_the_cap_is_read_from_the_projection(self) -> None:
        """Read beside the semantic close's fields."""
        policy = PacingPolicy.from_context({"pacing": {"speculative_attempts_per_turn": 2}})
        assert policy.speculative_attempts_per_turn == 2


def _structured(question: str) -> str:
    return json.dumps(
        {"question": question, "action": "follow_up", "reason_code": "EXPLORE_TRADEOFF"}
    )


class TestTheModelInterviewerAnticipates:
    """A speculative decision leaves the interviewer exactly as it found it."""

    def test_anticipating_records_nothing(self) -> None:
        """A generation that may be thrown away must not enter the history."""
        model = FakeModel([_structured("What did you weigh?")])
        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=model, context=CONTEXT, max_questions=4
        )
        assert isinstance(interviewer, Anticipates)

        turn = asyncio.run(interviewer.anticipate("I led the migration.", dict(CONTEXT)))

        assert turn is not None and turn.text == "What did you weigh?"
        assert interviewer._history == []
        # It was asked with the answer as the last message, all the same.
        assert model.calls[0][1][-1] == {"role": "user", "content": "I led the migration."}

    def test_answered_records_the_answer_when_the_speculation_is_used(self) -> None:
        """The history then reads exactly as if it had been decided after."""
        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=FakeModel([]), context=CONTEXT, max_questions=4
        )
        interviewer.answered("I led the migration.")
        assert interviewer._history == [{"role": "user", "content": "I led the migration."}]

    def test_it_prompts_from_the_context_it_is_given(self) -> None:
        """Not the one it holds, which the conversation may be replacing."""
        model = FakeModel([_structured("What did you weigh?")])
        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=model, context=CONTEXT, max_questions=4
        )
        given = {**CONTEXT, "last_candidate_turn": {"text": "x", "segment_ids": ["seg-open"]}}

        asyncio.run(interviewer.anticipate("x", given))

        assert "seg-open" in model.calls[0][0]

    def test_a_failure_is_no_question_rather_than_a_fallback(self) -> None:
        """Today's path still runs; a template now would pre-empt it."""

        async def broken(system: str, messages: list[dict[str, str]]) -> str:
            raise RuntimeError("provider down")

        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=broken, context=CONTEXT, max_questions=4
        )
        assert asyncio.run(interviewer.anticipate("x", dict(CONTEXT))) is None
        assert interviewer._consecutive_failures == 0

    def test_the_question_cap_holds(self) -> None:
        """An interviewer that has asked its last question anticipates none."""
        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=FakeModel([]), context=CONTEXT, max_questions=1
        )
        interviewer.heard("Tell me about a system you designed.", "ask_question")
        assert asyncio.run(interviewer.anticipate("x", dict(CONTEXT))) is None


class Anticipating(CountingInterviewer):
    """A scripted interviewer that can also anticipate, slowly if asked."""

    def __init__(self, delay_s: float = 0.0, refuse: bool = False) -> None:
        """Remember every anticipation and every answer recorded."""
        super().__init__("Tell me about a project.", ["And then?", "Anything else?"])
        self.anticipated: list[tuple[str, dict[str, object]]] = []
        self.recorded: list[str] = []
        self._delay_s = delay_s

    async def anticipate(self, candidate_said: str, context: dict[str, object]) -> Turn | None:
        """A follow-up about exactly what was said so far."""
        self.anticipated.append((candidate_said, context))
        if self._delay_s:
            await asyncio.sleep(self._delay_s)
        return Turn(text=f"Why {candidate_said.lower()}?", latency_ms=0, action="follow_up")

    def answered(self, candidate_said: str) -> None:
        """Record the answer a used speculation responded to."""
        self.recorded.append(candidate_said)


class Platform(FakeTimeline):
    """A session whose cursor advances with every event, judging as Go does.

    Proposals without a digest are accepted, as the plain fake accepts them:
    these tests are about speculation, and Go's own tests hold the exact-cursor
    rule. A proposal with a digest is admitted only under the compatible-advance
    rule, or refused stale when refuse_speculation is set.
    """

    def __init__(self, refuse_speculation: bool = False) -> None:
        """A cursor that starts where the live context says."""
        super().__init__()
        self.cursor = int(typing.cast(int, LIVE_CONTEXT["based_on_cursor"]))
        self.log: list[tuple[int, str, str]] = []
        self.closed_text = ""
        self._open_text: list[str] = []
        self._refuse = refuse_speculation

    async def post(
        self, events: list[dict[str, object]], *, return_context: bool = False
    ) -> dict[str, object] | None:
        """Fold each event, then answer as the plain fake does."""
        for event in events:
            self.cursor += 1
            payload = typing.cast(dict[str, object], event.get("payload") or {})
            speaker = str(payload.get("speaker", ""))
            self.log.append((self.cursor, str(event["type"]), speaker))
            if event["type"] == "transcript.segment.final" and speaker == "candidate":
                self._open_text.append(str(payload["text"]).strip())
            if event["type"] == "turn.boundary" and speaker == "candidate":
                self.closed_text, self._open_text = " ".join(self._open_text), []
        return await super().post(events, return_context=return_context)

    async def context(self) -> dict[str, object]:
        """The projection at the current cursor."""
        return {**LIVE_CONTEXT, "based_on_cursor": self.cursor, "obligations_owed": []}

    def _compatible(self, proposal: dict[str, object]) -> bool:
        based = int(typing.cast(int, proposal["based_on_cursor"]))
        between = [entry for entry in self.log if entry[0] > based]
        if not between or between[-1][1] != "turn.boundary":
            return False
        for _, kind, speaker in between:
            if kind not in {"transcript.segment.final", "turn.boundary"} or speaker != "candidate":
                return False
        return proposal["answers_turn_digest"] == turn_digest(self.closed_text)

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Accept, or judge a speculative proposal by the rule."""
        self.proposals.append(proposal)
        speculative = "answers_turn_digest" in proposal
        if speculative and (self._refuse or not self._compatible(proposal)):
            return {"result": "refused_stale_recompute", "reason_code": "STALE_CURSOR"}
        return {
            "result": "accepted",
            "admitted_by": "compatible_advance" if speculative else "exact_cursor",
            "directive": {
                "directive_id": f"d{len(self.proposals)}",
                "action": proposal["action"],
                "content": proposal["content"],
                "status": "accepted",
            },
        }


TOLERANCE_MS = 300


def _converse(
    steps: list[Step],
    interviewer: CountingInterviewer,
    platform: Platform,
    *,
    cap: int = 1,
    turn_mode: str = "automatic",
) -> None:
    clock = FakeClock()
    pacing: dict[str, typing.Any] = {
        **typing.cast(dict[str, typing.Any], LIVE_CONTEXT["pacing"]),
        "turn_mode": turn_mode,
        "flush_after_done_ms": 50,
        "silence_tolerance_ms": TOLERANCE_MS,
        "speculative_attempts_per_turn": cap,
    }
    hearing = ScriptedHearing(clock, steps)
    conversation = Conversation(
        interviewer=interviewer,
        stt=hearing,
        tts=FakeTTS(clock),
        timeline=platform,
        clock=clock,
        context={**LIVE_CONTEXT, "pacing": pacing, "obligations_owed": []},
    )
    hearing.conversation = conversation
    asyncio.run(conversation.run())


ANSWER = "We sharded by tenant"
# The opening is five words, so the room clock reads 500 when they start.
# Without a classifier the loop looks for silence once per tolerance, and
# the room clock moves with the wall clock, so its first look, at 800, is
# only 200ms past the end of the answer. The second, at 1_100, is past the
# tolerance; QUIET_ENOUGH waits long enough for it with room to spare.
QUIET_ENOUGH = Wait(900)
ONE_ANSWER: list[Step] = [Final(ANSWER, 550, 600), QUIET_ENOUGH]


def _speculation_facts(platform: Platform) -> list[dict[str, object]]:
    return [
        typing.cast(dict[str, object], b["speculation"])
        for b in boundaries_of(platform, "interviewer")
        if "speculation" in b
    ]


def _speculative(platform: Platform) -> list[dict[str, object]]:
    return [p for p in platform.proposals if "answers_turn_digest" in p]


class TestAHit:
    """The answer closed with the words the question was generated from."""

    def test_the_question_is_proposed_with_the_answers_digest(self) -> None:
        """And admitted, with no decision made after the answer closed."""
        interviewer, platform = Anticipating(), Platform()
        _converse(ONE_ANSWER, interviewer, platform)

        assert [said for said, _ in interviewer.anticipated] == [ANSWER]
        (proposal,) = _speculative(platform)
        assert proposal["answers_turn_digest"] == hashlib.sha256(ANSWER.encode()).hexdigest()
        assert proposal["content"] == f"Why {ANSWER.lower()}?"
        # Decided during the pause, so nothing was decided after it.
        assert interviewer.answers == []
        # And the interviewer's history gets the answer, as if it had been.
        assert interviewer.recorded == [ANSWER]

    def test_it_is_bound_to_the_cursor_it_was_generated_at(self) -> None:
        """The pause's cursor, behind the boundary that closed the answer."""
        interviewer, platform = Anticipating(), Platform()
        _converse(ONE_ANSWER, interviewer, platform)

        (proposal,) = _speculative(platform)
        boundary = next(
            c for c, kind, who in platform.log if kind == "turn.boundary" and who == "candidate"
        )
        assert typing.cast(int, proposal["based_on_cursor"]) < boundary

    def test_the_open_answer_is_what_the_model_may_cite(self) -> None:
        """Not the last closed answer, which is a different one."""
        interviewer, platform = Anticipating(), Platform()
        _converse(ONE_ANSWER, interviewer, platform)

        _, context = interviewer.anticipated[0]
        last = typing.cast(dict[str, object], context["last_candidate_turn"])
        assert last["text"] == ANSWER
        assert last["segment_ids"]

    def test_the_reply_says_it_hit(self) -> None:
        """Counted for MeasureLoop: one started, none thrown away, admitted."""
        interviewer, platform = Anticipating(), Platform()
        _converse(ONE_ANSWER, interviewer, platform)

        assert _speculation_facts(platform) == [
            {"started": 1, "discarded": 0, "hit": True, "refused": False}
        ]


class TestNewSpeechThrowsItAway:
    """If the candidate speaks again, the generation is cancelled."""

    def test_a_second_recognition_discards_the_first_and_starts_again(self) -> None:
        """Up to the cap, which here allows a second."""
        interviewer, platform = Anticipating(delay_s=0.05), Platform()
        steps: list[Step] = [
            Final("We sharded", 550, 600),
            Wait(20),
            Final("by tenant", 610, 650),
            QUIET_ENOUGH,
        ]
        _converse(steps, interviewer, platform, cap=2)

        assert [said for said, _ in interviewer.anticipated] == [
            "We sharded",
            "We sharded by tenant",
        ]
        (proposal,) = _speculative(platform)
        assert proposal["answers_turn_digest"] == turn_digest("We sharded by tenant")
        assert _speculation_facts(platform) == [
            {"started": 2, "discarded": 1, "hit": True, "refused": False}
        ]

    def test_speech_still_in_progress_discards_it(self) -> None:
        """An interim recognition is the candidate talking."""
        interviewer, platform = Anticipating(delay_s=0.05), Platform()
        steps: list[Step] = [
            Final("We sharded", 550, 600),
            Wait(20),
            Interim(),
            Final("by tenant", 610, 650),
            QUIET_ENOUGH,
        ]
        _converse(steps, interviewer, platform, cap=1)

        # The cap is spent on the first, so the closed answer is decided
        # the ordinary way, after it closed.
        assert _speculative(platform) == []
        assert interviewer.answers == ["We sharded by tenant"]
        assert _speculation_facts(platform) == [
            {"started": 1, "discarded": 1, "hit": False, "refused": False}
        ]


class TestFallingBack:
    """Anything but a hit is today's path, unchanged."""

    def test_a_refusal_decides_again_after_the_answer(self) -> None:
        """The question is not spoken; the ordinary decision is."""
        interviewer, platform = Anticipating(), Platform(refuse_speculation=True)
        _converse(ONE_ANSWER, interviewer, platform)

        assert len(_speculative(platform)) == 1
        assert interviewer.answers == [ANSWER]
        assert interviewer.recorded == []
        spoken = [p["content"] for p in platform.proposals if "answers_turn_digest" not in p]
        assert "And then?" in spoken
        assert _speculation_facts(platform) == [
            {"started": 1, "discarded": 0, "hit": False, "refused": True}
        ]


class TestWhenItIsOff:
    """Off unless the policy, the mode and the interviewer all allow it."""

    def test_a_cap_of_zero_is_off(self) -> None:
        """The default: nothing anticipated, nothing reported."""
        interviewer, platform = Anticipating(), Platform()
        _converse(ONE_ANSWER, interviewer, platform, cap=0)

        assert interviewer.anticipated == []
        assert interviewer.answers == [ANSWER]
        assert _speculation_facts(platform) == []

    def test_explicit_mode_never_speculates(self) -> None:
        """Only the candidate ends the answer there, and its close is not one the rule admits."""
        interviewer, platform = Anticipating(), Platform()
        _converse(ONE_ANSWER, interviewer, platform, turn_mode=MODE_EXPLICIT)

        assert interviewer.anticipated == []

    def test_an_interviewer_that_cannot_anticipate_is_left_alone(self) -> None:
        """Scripted interviewers decide instantly; there is nothing to hide."""
        interviewer, platform = (
            CountingInterviewer("Tell me about a project.", ["And then?"]),
            Platform(),
        )
        _converse(ONE_ANSWER, interviewer, platform)

        assert interviewer.answers == [ANSWER]
        assert _speculative(platform) == []


class Declining(Anticipating):
    """An interviewer whose speculation produces nothing usable."""

    def __init__(self, behaviour: str) -> None:
        """none, raise, or end: what anticipate does."""
        super().__init__()
        self._behaviour = behaviour

    async def anticipate(self, candidate_said: str, context: dict[str, object]) -> Turn | None:
        """Decline in the way the test asked for."""
        self.anticipated.append((candidate_said, context))
        if self._behaviour == "raise":
            raise RuntimeError("provider down")
        if self._behaviour == "end":
            return Turn(text="", latency_ms=0, action="end_session")
        return None


class TestNothingUsable:
    """A speculation that produced nothing a question can be is thrown away."""

    def _run(self, behaviour: str) -> tuple[Declining, Platform]:
        interviewer, platform = Declining(behaviour), Platform()
        _converse(ONE_ANSWER, interviewer, platform)
        return interviewer, platform

    def test_no_question_falls_back(self) -> None:
        """The model declined during the pause; it is asked again after."""
        interviewer, platform = self._run("none")
        assert interviewer.answers == [ANSWER]
        assert _speculation_facts(platform) == [
            {"started": 1, "discarded": 1, "hit": False, "refused": False}
        ]

    def test_a_failure_falls_back(self) -> None:
        """An error in the background is not an error in the interview."""
        interviewer, platform = self._run("raise")
        assert interviewer.answers == [ANSWER]
        assert _speculative(platform) == []

    def test_only_a_question_is_ever_proposed_speculatively(self) -> None:
        """An ending decided on a guess is decided again after the answer."""
        interviewer, platform = self._run("end")
        assert _speculative(platform) == []
        assert interviewer.answers == [ANSWER]


def test_an_answer_that_closed_with_other_words_discards_the_speculation() -> None:
    """Defensive: the words it was started from must be the words that closed."""
    clock = FakeClock()
    interviewer, platform = Anticipating(), Platform()
    conversation = Conversation(
        interviewer=interviewer,
        stt=ScriptedHearing(clock, []),
        tts=FakeTTS(clock),
        timeline=platform,
        clock=clock,
        context={**LIVE_CONTEXT, "obligations_owed": []},
    )

    async def go() -> bool:
        async def started() -> Turn | None:
            return Turn(text="Why?", latency_ms=0, action="follow_up")

        conversation._speculation = Speculation(
            text="We sharded", task=asyncio.create_task(started())
        )
        conversation._tally.started = 1
        answer = CandidateTurn(
            segment_ids=["s1"], text="We sharded by tenant", start_ms=0, end_ms=1
        )
        return await conversation._speculative_reply(answer)

    assert asyncio.run(go()) is False
    assert conversation._tally.discarded == 1
    assert platform.proposals == []
