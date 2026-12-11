"""Closing finished answers early, never unfinished ones late (ICT-18, ADR-0023).

A reading that the open answer is complete lets silence close it at a short
floor instead of the whole tolerance. It may only shorten the wait: without a
confident reading of the words as they stand, silence closes the answer at the
tolerance exactly as before, and in explicit mode nothing but the candidate
closes it at all.
"""

from __future__ import annotations

import asyncio
import inspect
import typing

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.ports import EndOfTurn
from prepeet_ai.agent.turns import (
    BY_SEMANTIC,
    BY_SILENCE,
    END_OF_TURN_ESTIMATE,
    FINAL_SEGMENT,
    MODE_EXPLICIT,
    SILENCE,
    SPEECH_ACTIVITY,
    PacingPolicy,
    SpeechSignal,
    TurnAssembler,
)
from test_agent import (
    ACCEPTED,
    LIVE_CONTEXT,
    CountingInterviewer,
    FakeClock,
    FakeTimeline,
    FakeTTS,
    boundaries_of,
)
from test_agent_turn_completion import Final, Press, ScriptedHearing, Step, Wait, _done

FLOOR_MS = 600
THRESHOLD = 0.8


def semantic(**overrides: object) -> PacingPolicy:
    """The standard pacing with the semantic close switched on."""
    fields: dict[str, typing.Any] = {
        "semantic_close_floor_ms": FLOOR_MS,
        "semantic_close_threshold": THRESHOLD,
    }
    fields.update(overrides)
    return PacingPolicy(**fields)


def final(segment_id: str, text: str, start_ms: int, end_ms: int) -> SpeechSignal:
    return SpeechSignal(
        kind=FINAL_SEGMENT,
        segment_id=segment_id,
        text=text,
        start_ms=start_ms,
        end_ms=end_ms,
        confidence=0.9,
    )


def reading(segment_id: str, probability: float) -> SpeechSignal:
    return SpeechSignal(kind=END_OF_TURN_ESTIMATE, segment_id=segment_id, confidence=probability)


def silence(at_ms: int) -> SpeechSignal:
    return SpeechSignal(kind=SILENCE, at_ms=at_ms)


class TestThePolicy:
    """Policy read from the projection, and off unless both numbers are present."""

    def test_absent_fields_leave_the_feature_off(self) -> None:
        """Absent fields leave the feature off."""
        policy = PacingPolicy.from_context({"pacing": {"silence_tolerance_ms": 2_000}})
        assert not policy.reads_end_of_turn
        assert not policy.closes_semantically

    def test_the_fields_are_read_from_the_projection(self) -> None:
        """The fields are read from the projection."""
        policy = PacingPolicy.from_context(
            {
                "pacing": {
                    "silence_tolerance_ms": 2_000,
                    "semantic_close_floor_ms": 600,
                    "semantic_close_threshold": 0.8,
                }
            }
        )
        assert policy.closes_semantically
        assert policy.effective_semantic_floor_ms == 600

    def test_accommodations_scale_the_floor_as_they_scale_the_tolerance(self) -> None:
        """Accommodations scale the floor as they scale the tolerance."""
        policy = semantic(accommodation_factor=2.0, persona_patience_scale=1.5)
        assert policy.effective_semantic_floor_ms == 1_800
        assert policy.effective_silence_ms == 6_000

    def test_the_floor_never_exceeds_the_tolerance(self) -> None:
        """The floor never exceeds the tolerance."""
        # The rule may only shorten the wait. A floor written longer than the
        # tolerance would be a rule that lengthened it.
        assert semantic(semantic_close_floor_ms=5_000).effective_semantic_floor_ms == 2_000

    def test_explicit_mode_never_reads_the_classifier(self) -> None:
        """Explicit mode never reads the classifier."""
        assert not semantic(turn_mode=MODE_EXPLICIT).reads_end_of_turn

    def test_a_threshold_outside_zero_to_one_is_off(self) -> None:
        """A threshold outside zero to one is off."""
        assert not semantic(semantic_close_threshold=0.0).reads_end_of_turn
        assert not semantic(semantic_close_threshold=1.5).reads_end_of_turn

    def test_shadow_reads_without_closing(self) -> None:
        """Shadow reads without closing."""
        policy = semantic(semantic_close_shadow=True)
        assert policy.reads_end_of_turn
        assert not policy.closes_semantically


class TestClosingAtTheFloor:
    """The rule itself: a confident reading of the current words, then silence past the floor."""

    def test_a_confident_reading_closes_at_the_floor(self) -> None:
        """A confident reading closes at the floor."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "I would ship it behind a flag", 1_000, 3_000))
        assembler.consume(reading("s1", 0.9))

        closed = assembler.consume(silence(3_000 + FLOOR_MS))

        assert closed is not None
        assert closed.completion_kind == BY_SEMANTIC
        assert closed.end_ms == 3_000

    def test_not_before_the_floor(self) -> None:
        """Not before the floor."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "I would ship it behind a flag", 1_000, 3_000))
        assembler.consume(reading("s1", 0.9))

        assert assembler.consume(silence(3_000 + FLOOR_MS - 1)) is None

    def test_a_reading_below_the_threshold_waits_the_whole_tolerance(self) -> None:
        """A reading below the threshold waits the whole tolerance."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "the first thing I", 1_000, 3_000))
        assembler.consume(reading("s1", THRESHOLD - 0.01))

        assert assembler.consume(silence(3_000 + FLOOR_MS)) is None
        closed = assembler.consume(silence(5_000))
        assert closed is not None and closed.completion_kind == BY_SILENCE

    def test_a_threshold_met_exactly_closes(self) -> None:
        """A threshold met exactly closes."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "that is all", 1_000, 3_000))
        assembler.consume(reading("s1", THRESHOLD))

        closed = assembler.consume(silence(3_000 + FLOOR_MS))
        assert closed is not None and closed.completion_kind == BY_SEMANTIC

    def test_a_threshold_met_in_explicit_mode_does_not_close(self) -> None:
        """A threshold met in explicit mode does not close."""
        assembler = TurnAssembler(semantic(turn_mode=MODE_EXPLICIT))
        assembler.consume(final("s1", "and that is the whole story", 1_000, 3_000))
        assembler.consume(reading("s1", 1.0))

        assert assembler.consume(silence(3_000 + FLOOR_MS)) is None
        assert assembler.consume(silence(60_000)) is None

    def test_a_reading_of_earlier_words_is_stale(self) -> None:
        """A reading of earlier words is stale."""
        # The classifier read "s1", then the candidate said more. Its verdict
        # was about an answer that no longer exists.
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "I led the migration", 1_000, 3_000))
        assembler.consume(final("s2", "and then we", 3_200, 4_000))
        assembler.consume(reading("s1", 0.99))

        assert assembler.consume(silence(4_000 + FLOOR_MS)) is None

    def test_new_words_withdraw_an_earlier_confident_reading(self) -> None:
        """New words withdraw an earlier confident reading."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "I led the migration", 1_000, 3_000))
        assembler.consume(reading("s1", 0.99))
        assembler.consume(final("s2", "and then we", 3_200, 4_000))

        assert assembler.consume(silence(4_000 + FLOOR_MS)) is None

    def test_speech_heard_but_not_final_moves_the_floor_too(self) -> None:
        """Speech heard but not final moves the floor too."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "I led the migration", 1_000, 3_000))
        assembler.consume(reading("s1", 0.99))
        assembler.consume(SpeechSignal(kind=SPEECH_ACTIVITY, at_ms=3_400))

        assert assembler.consume(silence(3_000 + FLOOR_MS)) is None

    def test_with_the_feature_off_a_reading_changes_nothing(self) -> None:
        """With the feature off a reading changes nothing."""
        assembler = TurnAssembler(PacingPolicy())
        assembler.consume(final("s1", "that is all", 1_000, 3_000))
        assembler.consume(reading("s1", 1.0))

        assert assembler.consume(silence(3_000 + FLOOR_MS)) is None


class TestShadow:
    """Shadow reads and records the close it would have made, so a threshold can be chosen first."""

    def test_shadow_marks_the_close_it_would_have_made_and_waits(self) -> None:
        """Shadow marks the close it would have made and waits."""
        assembler = TurnAssembler(semantic(semantic_close_shadow=True))
        assembler.consume(final("s1", "that is all", 1_000, 3_000))
        assembler.consume(reading("s1", 0.95))

        assert assembler.consume(silence(3_000 + FLOOR_MS)) is None
        closed = assembler.consume(silence(5_000))

        assert closed is not None and closed.completion_kind == BY_SILENCE
        assert closed.shadow_would_close
        assert not closed.shadow_resumed

    def test_shadow_counts_an_answer_that_carried_on(self) -> None:
        """Shadow counts an answer that carried on."""
        # The reading said finished, the floor passed, and the candidate kept
        # talking: an early close that would have cut them off.
        assembler = TurnAssembler(semantic(semantic_close_shadow=True))
        assembler.consume(final("s1", "I chose Postgres", 1_000, 3_000))
        assembler.consume(reading("s1", 0.95))
        assembler.consume(silence(3_000 + FLOOR_MS))
        assembler.consume(final("s2", "because the team knew it", 3_900, 5_000))

        closed = assembler.consume(silence(7_000))

        assert closed is not None
        assert closed.shadow_would_close and closed.shadow_resumed

    def test_a_pause_found_by_the_next_recognition_counts_too(self) -> None:
        """A pause found by the next recognition counts too."""
        # The agent learns of a pause from the gap before the next segment as
        # often as from its own quiet timer.
        assembler = TurnAssembler(semantic(semantic_close_shadow=True))
        assembler.consume(final("s1", "I chose Postgres", 1_000, 3_000))
        assembler.consume(reading("s1", 0.95))
        assembler.consume(silence(4_000))
        assembler.consume(final("s2", "because the team knew it", 4_000, 5_000))

        closed = assembler.close()
        assert closed is not None and closed.shadow_resumed


class TestWhatTheLoopWaitsFor:
    """What the live loop asks of the assembler to time its wait for quiet."""

    def test_without_a_confident_reading_the_loop_waits_the_tolerance(self) -> None:
        """Without a confident reading the loop waits the tolerance."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "the first thing I", 1_000, 3_000))
        assert assembler.quiet_deadline_ms == 5_000

    def test_with_one_it_waits_the_floor(self) -> None:
        """With one it waits the floor."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "that is all", 1_000, 3_000))
        assembler.consume(reading("s1", 0.9))
        assert assembler.quiet_deadline_ms == 3_000 + FLOOR_MS

    def test_the_open_answer_is_what_the_classifier_reads(self) -> None:
        """The open answer is what the classifier reads."""
        assembler = TurnAssembler(semantic())
        assembler.consume(final("s1", "I led", 1_000, 2_000))
        assembler.consume(final("s2", "the migration", 2_100, 3_000))
        assert assembler.open_answer == ("s2", "I led the migration")

    def test_nothing_open_reads_as_nothing(self) -> None:
        """Nothing open reads as nothing."""
        assert TurnAssembler(semantic()).open_answer is None


class TestThePortReadsTextOnly:
    """The port's shape is the guarantee that the classifier never hears the candidate."""

    def test_the_signature_takes_the_answer_text_and_nothing_else(self) -> None:
        """The signature takes the answer text and nothing else."""
        # ADR-0023 and responsible-hiring.md: the classifier never hears the
        # candidate, so it cannot score accent, prosody or manner.
        signature = inspect.signature(EndOfTurn.completion)
        parameters = [name for name in signature.parameters if name != "self"]
        assert parameters == ["answer"]
        hints = typing.get_type_hints(EndOfTurn.completion)
        assert hints["answer"] is str
        assert hints["return"] is float


# The live loop, driven by a script of what was heard and when. The tolerance
# is long and the floor short, so which rule closed an answer is plain from
# its kind and from whether the wait could have reached the tolerance.
LOOP_TOLERANCE_MS = 600
LOOP_FLOOR_MS = 100


class ReadingOf:
    """A classifier that answers one probability and records what it read."""

    def __init__(self, probability: float | Exception) -> None:
        """Hold what the fake answers and record what it is asked."""
        self.probability = probability
        self.read: list[object] = []

    async def completion(self, answer: str) -> float:
        """Record the words, then answer the probability or raise."""
        self.read.append(answer)
        if isinstance(self.probability, Exception):
            raise self.probability
        return self.probability


def _loop(
    steps: list[Step],
    end_of_turn: ReadingOf | None,
    *,
    turn_mode: str = "automatic",
    shadow: bool = False,
) -> tuple[CountingInterviewer, FakeTimeline]:
    clock = FakeClock()
    timeline = FakeTimeline(ACCEPTED)
    interviewer = CountingInterviewer("Tell me about a project.", ["And then?", "Anything else?"])
    pacing: dict[str, typing.Any] = {
        **LIVE_CONTEXT["pacing"],  # type: ignore[dict-item]
        "turn_mode": turn_mode,
        "flush_after_done_ms": 50,
        "silence_tolerance_ms": LOOP_TOLERANCE_MS,
        "semantic_close_floor_ms": LOOP_FLOOR_MS,
        "semantic_close_threshold": THRESHOLD,
        "semantic_close_shadow": shadow,
    }
    hearing = ScriptedHearing(clock, steps)
    conversation = Conversation(
        interviewer=interviewer,
        stt=hearing,
        tts=FakeTTS(clock),
        timeline=timeline,
        clock=clock,
        context={**LIVE_CONTEXT, "pacing": pacing},
        end_of_turn=end_of_turn,
    )
    hearing.conversation = conversation
    asyncio.run(conversation.run())
    return interviewer, timeline


def _candidate(timeline: FakeTimeline) -> list[dict[str, object]]:
    return boundaries_of(timeline, "candidate")


# The opening is five words, so the room clock reads 500 when the candidate
# starts; Wait(400) then puts it 300ms past the end of their answer.
FINISHED: list[Step] = [Final("I would ship it behind a flag", 550, 600), Wait(400)]


class TestTheLoopClosesEarly:
    """The live loop consults the classifier and closes at the floor only when it should."""

    def test_a_confident_reading_closes_the_answer_at_the_floor(self) -> None:
        """A confident reading closes the answer at the floor."""
        interviewer, timeline = _loop(FINISHED, ReadingOf(0.95))

        assert interviewer.answers == ["I would ship it behind a flag"]
        assert _candidate(timeline)[0]["completion_kind"] == BY_SEMANTIC
        replies = [b for b in boundaries_of(timeline, "interviewer") if "closed_by" in b]
        assert replies and replies[0]["closed_by"] == "semantic"

    def test_the_classifier_is_given_the_words_and_nothing_else(self) -> None:
        """The classifier is given the words and nothing else."""
        reading = ReadingOf(0.95)
        _loop(FINISHED, reading)

        assert reading.read == ["I would ship it behind a flag"]

    def test_a_doubtful_reading_leaves_the_answer_to_silence(self) -> None:
        """A doubtful reading leaves the answer to silence."""
        steps: list[Step] = [Final("the first thing I", 550, 600), Wait(700)]
        interviewer, timeline = _loop(steps, ReadingOf(0.2))

        assert interviewer.answers == ["the first thing I"]
        assert _candidate(timeline)[0]["completion_kind"] == BY_SILENCE

    def test_explicit_mode_never_asks_the_classifier(self) -> None:
        """Explicit mode never asks the classifier."""
        reading = ReadingOf(1.0)
        _, timeline = _loop(
            [Final("and that is all", 550, 600), Wait(400), Press(_done), Wait(200)],
            reading,
            turn_mode=MODE_EXPLICIT,
        )

        assert reading.read == []
        assert _candidate(timeline)[0]["completion_kind"] == "explicit_done"

    def test_a_failing_classifier_costs_only_the_early_close(self) -> None:
        """A failing classifier costs only the early close."""
        steps: list[Step] = [Final("the first thing I", 550, 600), Wait(700)]
        interviewer, timeline = _loop(steps, ReadingOf(RuntimeError("model down")))

        assert interviewer.answers == ["the first thing I"]
        assert _candidate(timeline)[0]["completion_kind"] == BY_SILENCE

    def test_no_classifier_deployed_is_the_old_loop(self) -> None:
        """No classifier deployed is the old loop."""
        # Long enough for the loop's second look. Without a classifier it
        # looks once per tolerance, and the first look, at 1_100 on the room
        # clock, is 500ms after the answer ended: quiet, not yet silence.
        steps: list[Step] = [Final("the first thing I", 550, 600), Wait(1_300)]
        _, timeline = _loop(steps, None)

        assert _candidate(timeline)[0]["completion_kind"] == BY_SILENCE


class TestTheLoopCountsWhatCameAfter:
    """The counts ADR-0023 enables the policy by: answers that carried on after an early close."""

    def test_an_answer_resumed_before_the_reply_ended_is_marked(self) -> None:
        """An answer resumed before the reply ended is marked."""
        # Closed at 900, the authorized five-word reply ends at 1_400, and the
        # candidate was speaking again at 950: they had not finished.
        steps = [*FINISHED, Final("and roll it out by region", 950, 1_050), Wait(400)]
        _, timeline = _loop(steps, ReadingOf(0.95))

        answers = _candidate(timeline)
        assert len(answers) == 2
        assert "resumed_after_semantic_close" not in answers[0]
        assert answers[1]["resumed_after_semantic_close"] is True

    def test_an_answer_after_the_reply_is_not(self) -> None:
        """An answer after the reply is not."""
        steps = [*FINISHED, Wait(600), Final("we rolled it out by region", 1_500, 1_600), Wait(400)]
        _, timeline = _loop(steps, ReadingOf(0.95))

        answers = _candidate(timeline)
        assert len(answers) == 2
        assert "resumed_after_semantic_close" not in answers[1]

    def test_shadow_records_the_close_it_would_have_made(self) -> None:
        """Shadow records the close it would have made."""
        steps: list[Step] = [Final("I chose Postgres", 550, 600), Wait(300)]
        steps += [Final("because the team knew it", 1_000, 1_100), Wait(1_000)]
        interviewer, timeline = _loop(steps, ReadingOf(0.95), shadow=True)

        assert interviewer.answers == ["I chose Postgres because the team knew it"]
        answer = _candidate(timeline)[0]
        assert answer["completion_kind"] == BY_SILENCE
        assert answer["shadow_would_close"] is True
        assert answer["shadow_resumed"] is True
