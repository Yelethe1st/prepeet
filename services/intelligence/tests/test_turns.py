"""Turn assembly, held to the same table Go generated.

The mirror is only worth having if it is provably a mirror. Go writes
`packages/contracts/interaction/turn-assembly.json` from AssembleTurns and this
asserts against the same file, so a threshold that moves in one language is a
red test in the other rather than a candidate cut off mid-sentence in a
deployment nobody has looked at yet.
"""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from prepeet_ai.agent.turns import (
    BY_END_OF_STREAM,
    BY_EXPLICIT_DONE,
    BY_MAXIMUM_LENGTH,
    BY_PUSH_TO_TALK,
    BY_SILENCE,
    DONE_ANSWERING,
    FINAL_SEGMENT,
    PACING_POLICY_VERSION,
    SILENCE,
    SPEECH_ACTIVITY,
    CandidateTurn,
    PacingPolicy,
    SpeechSignal,
    TurnAssembler,
    assemble_turns,
)

TABLE = (
    Path(__file__).resolve().parents[3]
    / "packages"
    / "contracts"
    / "interaction"
    / "turn-assembly.json"
)


def shared_table() -> dict[str, object]:
    """The table Go generated, or a failure naming how to regenerate it."""
    if not TABLE.exists():
        raise AssertionError(
            f"{TABLE} is missing; regenerate with "
            "go test ./internal/interview/ -run TurnAssemblyTable -update-turns"
        )
    return json.loads(TABLE.read_text())


def shared_cases() -> list[dict[str, object]]:
    """Every case in the shared table."""
    cases = shared_table()["cases"]
    assert isinstance(cases, list) and cases, "the shared table has no cases"
    return cases


def policy_from(document: dict[str, object]) -> PacingPolicy:
    """A policy as the table spells it."""
    return PacingPolicy(
        version=str(document["version"]),
        silence_tolerance_ms=int(document["silence_tolerance_ms"]),
        maximum_answer_ms=int(document["maximum_answer_ms"]),
        flush_after_done_ms=int(document["flush_after_done_ms"]),
        accommodation_factor=float(document["accommodation_factor"]),
        persona_patience_scale=float(document["persona_patience_scale"]),
        turn_mode=str(document.get("turn_mode") or "automatic"),
        semantic_close_floor_ms=int(document.get("semantic_close_floor_ms", 0) or 0),
        semantic_close_threshold=float(document.get("semantic_close_threshold", 0.0) or 0.0),
        semantic_close_shadow=document.get("semantic_close_shadow") is True,
    )


def signal_from(document: dict[str, object]) -> SpeechSignal:
    """A signal as the table spells it."""
    return SpeechSignal(
        kind=str(document["kind"]),
        segment_id=str(document.get("segment_id", "")),
        text=str(document.get("text", "")),
        start_ms=int(document.get("start_ms", 0) or 0),
        end_ms=int(document.get("end_ms", 0) or 0),
        at_ms=int(document.get("at_ms", 0) or 0),
        confidence=float(document.get("confidence", 0.0) or 0.0),
    )


def as_wire(turn: CandidateTurn) -> dict[str, object]:
    """One assembled turn in the table's own shape, for comparison.

    Written out field by field rather than by reflection, so a field added in
    Go and forgotten here is a comparison that fails rather than one that
    silently stops covering it.
    """
    return {
        "segment_ids": list(turn.segment_ids),
        "text": turn.text,
        "start_ms": turn.start_ms,
        "end_ms": turn.end_ms,
        "completion_kind": turn.completion_kind,
        "low_confidence_segments": list(turn.input_quality.low_confidence_segments),
        "interrupted": turn.input_quality.interrupted,
        "truncated": turn.input_quality.truncated,
        "pacing_version": turn.pacing_version,
        "effective_silence_ms": turn.effective_silence_ms,
    }


def expected_wire(document: dict[str, object]) -> dict[str, object]:
    """One expected turn from the table, in the same shape."""
    quality = document.get("input_quality") or {}
    assert isinstance(quality, dict)
    return {
        "segment_ids": list(document.get("segment_ids") or []),
        "text": str(document.get("text", "")),
        "start_ms": int(document.get("start_ms", 0) or 0),
        "end_ms": int(document.get("end_ms", 0) or 0),
        "completion_kind": str(document.get("completion_kind", "")),
        "low_confidence_segments": list(quality.get("low_confidence_segments") or []),
        "interrupted": bool(quality.get("interrupted", False)),
        "truncated": bool(quality.get("truncated", False)),
        "pacing_version": str(document.get("pacing_version", "")),
        "effective_silence_ms": int(document.get("effective_silence_ms", 0) or 0),
    }


class TestAgreementWithGo:
    """Every case in the shared table, folded here and compared."""

    def test_the_shared_table_is_present_and_populated(self) -> None:
        """A missing table would make every case below vacuously pass."""
        table = shared_table()
        assert table["pacing_version"] == PACING_POLICY_VERSION
        assert len(shared_cases()) >= 10, "the mirror is worth as much as its coverage"

    @pytest.mark.parametrize("case", shared_cases(), ids=lambda c: str(c["name"]))
    def test_the_case_folds_the_same_way_here(self, case: dict[str, object]) -> None:
        """One case, folded by this assembler, against Go's own answer."""
        policy_doc = case["policy"]
        signals_doc = case["signals"]
        expect_doc = case["expect"] or []
        assert isinstance(policy_doc, dict)
        assert isinstance(signals_doc, list)
        assert isinstance(expect_doc, list)

        produced = assemble_turns([signal_from(s) for s in signals_doc], policy_from(policy_doc))

        assert [as_wire(t) for t in produced] == [expected_wire(e) for e in expect_doc]


class TestTheStreamingFormMatchesTheBatchForm:
    """The agent consumes signals as they arrive; the record folds them later.

    Two shapes of the same policy, and the live one is where a divergence
    would be invisible: the record would say the interview had six turns and
    the model would have been asked eleven questions.
    """

    @pytest.mark.parametrize("case", shared_cases(), ids=lambda c: str(c["name"]))
    def test_consuming_one_at_a_time_gives_the_same_turns(self, case: dict[str, object]) -> None:
        """A turn closed live is the turn the batch fold produces."""
        policy_doc = case["policy"]
        signals_doc = case["signals"]
        assert isinstance(policy_doc, dict)
        assert isinstance(signals_doc, list)
        policy = policy_from(policy_doc)

        assembler = TurnAssembler(policy)
        streamed = []
        for document in signals_doc:
            if closed := assembler.consume(signal_from(document)):
                streamed.append(closed)
        if final := assembler.close(BY_END_OF_STREAM):
            streamed.append(final)

        batched = assemble_turns([signal_from(s) for s in signals_doc], policy)
        assert [as_wire(t) for t in streamed] == [as_wire(t) for t in batched]


class TestReadingThePacingFromTheController:
    """The policy arrives in the projection; the agent must not invent one."""

    def test_a_projection_carrying_pacing_is_read_verbatim(self) -> None:
        """Every number comes across, because the assembler applies all of them."""
        policy = PacingPolicy.from_context(
            {
                "pacing": {
                    "version": "turn-pacing-1",
                    "silence_tolerance_ms": 2_000,
                    "maximum_answer_ms": 180_000,
                    "flush_after_done_ms": 1_500,
                    "accommodation_factor": 2.0,
                    "persona_patience_scale": 1.5,
                }
            }
        )

        assert policy.accommodation_factor == 2.0
        assert policy.effective_silence_ms == 6_000

    def test_a_projection_with_no_pacing_still_listens(self) -> None:
        """The one place where the safe default is not 'off'.

        Interruption defaults to disabled because nobody decided it. Pacing
        cannot: an assembler with no tolerance closes the turn the instant
        somebody draws breath, so a missing policy has to fall back to a
        working one rather than an absent one.
        """
        policy = PacingPolicy.from_context({})

        assert policy.effective_silence_ms > 0
        assert policy.maximum_answer_ms > 0

    def test_an_unreadable_scale_does_not_become_zero(self) -> None:
        """Zero would mean the tolerance collapses to nothing.

        The scales multiply, so a factor read as zero silences the tolerance
        entirely and every breath ends an answer. Both scales are one when
        they are absent or unreadable, which is the same rule Go applies.
        """
        policy = PacingPolicy.from_context(
            {
                "pacing": {
                    "version": "turn-pacing-1",
                    "silence_tolerance_ms": 2_000,
                    "accommodation_factor": None,
                    "persona_patience_scale": "patient",
                }
            }
        )

        assert policy.effective_silence_ms == 2_000


class TestWhatTheAssemblerWillNotDo:
    """The properties the shared table cannot express as a case."""

    def test_an_answer_is_never_closed_into_existence(self) -> None:
        """Silence from somebody who has not spoken is not an answer.

        An empty turn would reach the model as something to follow up on, and
        the interviewer would probe an answer the candidate never gave.
        """
        assembler = TurnAssembler(PacingPolicy())

        closed = assembler.consume(SpeechSignal(kind=SILENCE, at_ms=999_999))

        assert closed is None

    def test_a_doubtful_fragment_is_flagged_and_kept(self) -> None:
        """Dropping it would make the turn disagree with the transcript.

        Evaluation reads the original segments, so a turn that quietly
        discarded one would leave a gap nobody could explain.
        """
        assembler = TurnAssembler(PacingPolicy())
        assembler.consume(
            SpeechSignal(
                kind=FINAL_SEGMENT,
                segment_id="s1",
                text="we migrated the",
                start_ms=0,
                end_ms=1_000,
                confidence=0.3,
            )
        )
        turn = assembler.close()

        assert turn is not None
        assert turn.text == "we migrated the"
        assert turn.input_quality.low_confidence_segments == ["s1"]

    def test_the_completion_kind_says_why_the_answer_ended(self) -> None:
        """A reviewer needs the difference between finishing and being cut off."""
        kinds = set()
        for case in shared_cases():
            for turn in case["expect"] or []:
                kinds.add(turn["completion_kind"])

        assert {
            BY_SILENCE,
            BY_PUSH_TO_TALK,
            BY_EXPLICIT_DONE,
            BY_MAXIMUM_LENGTH,
            BY_END_OF_STREAM,
        } <= kinds, f"the table never exercises some endings: {kinds}"

    def test_saying_done_ends_the_answer_without_waiting_for_silence(self) -> None:
        """The accessible ending, which is the whole point of having one.

        A candidate who cannot rely on a silence timeout - because they pause
        to think, or use a speech device - says they are finished, and it has
        to end the turn then rather than after another two seconds of quiet.
        """
        assembler = TurnAssembler(PacingPolicy())
        assembler.consume(
            SpeechSignal(
                kind=FINAL_SEGMENT,
                segment_id="s1",
                text="that is my answer",
                start_ms=0,
                end_ms=1_000,
                confidence=0.9,
            )
        )

        turn = assembler.consume(SpeechSignal(kind=DONE_ANSWERING, at_ms=1_050))

        assert turn is not None
        assert turn.completion_kind == BY_EXPLICIT_DONE

    def test_speech_not_yet_finalized_moves_where_silence_is_measured_from(self) -> None:
        """A long sentence has no final until it ends, and is not a pause.

        The recogniser's interim results arrive as activity. Silence measured
        from the last final alone closed an answer in the middle of a
        sentence that had simply not been finalized yet.
        """
        assembler = TurnAssembler(PacingPolicy(silence_tolerance_ms=2_000))
        assembler.consume(
            SpeechSignal(
                kind=FINAL_SEGMENT,
                segment_id="s1",
                text="we rebuilt the pipeline",
                start_ms=0,
                end_ms=1_000,
                confidence=0.9,
            )
        )
        assert assembler.consume(SpeechSignal(kind=SPEECH_ACTIVITY, at_ms=2_500)) is None

        assert assembler.consume(SpeechSignal(kind=SILENCE, at_ms=3_500)) is None
        closed = assembler.consume(SpeechSignal(kind=SILENCE, at_ms=4_500))
        assert closed is not None
        assert closed.text == "we rebuilt the pipeline"


class TestTheTurnMode:
    """Explicit mode: a pause is a pause, and only the candidate ends an answer."""

    def test_in_explicit_mode_silence_never_closes_the_answer(self) -> None:
        """However long it runs. The accommodation is that no tolerance is enough."""
        assembler = TurnAssembler(PacingPolicy(turn_mode="explicit", silence_tolerance_ms=100))
        assembler.consume(
            SpeechSignal(
                kind=FINAL_SEGMENT,
                segment_id="s1",
                text="let me think",
                start_ms=0,
                end_ms=1_000,
                confidence=0.9,
            )
        )

        closed = assembler.consume(SpeechSignal(kind=SILENCE, at_ms=600_000))

        assert closed is None

    def test_in_explicit_mode_saying_done_still_ends_it(self) -> None:
        """The one ending that is theirs to give."""
        assembler = TurnAssembler(PacingPolicy(turn_mode="explicit"))
        assembler.consume(
            SpeechSignal(
                kind=FINAL_SEGMENT,
                segment_id="s1",
                text="that is everything",
                start_ms=0,
                end_ms=1_000,
                confidence=0.9,
            )
        )

        closed = assembler.consume(SpeechSignal(kind=DONE_ANSWERING, at_ms=90_000))

        assert closed is not None and closed.completion_kind == BY_EXPLICIT_DONE

    def test_the_mode_is_read_from_the_projection(self) -> None:
        """The platform decides it from the accommodation; the agent applies it."""
        policy = PacingPolicy.from_context(
            {"pacing": {"version": "turn-pacing-1", "turn_mode": "explicit"}}
        )

        assert policy.closes_on_silence is False
