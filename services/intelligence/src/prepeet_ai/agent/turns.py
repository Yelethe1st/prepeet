"""Turn assembly in the agent: deciding when the candidate has finished.

The mirror of `interview.AssembleTurns`, and it has to exist here rather than
only on the server. The model is asked what to say next, and asking it once per
recognized fragment asks it to answer half a sentence: the candidate says "we
migrated the payments service", draws breath, and the interviewer follows up on
a noun phrase. The server assembles the same turns from the events afterwards,
which makes the record right and arrives far too late to stop the question.

Two implementations of one behaviour drift, so neither is trusted to describe
itself. `packages/contracts/interaction/turn-assembly.json` is generated from
the Go function and asserted against here, and a divergence is a red test in
whichever language moved.

Nothing here reads any trait of the candidate. The tolerance comes from the
plan, the persona and the accommodation, and an assembler that gave a hesitant
speaker less room would be measuring their speech rather than their answer.
"""

from __future__ import annotations

from dataclasses import dataclass, field

# Where a recognized fragment is doubtful enough to flag.
#
# Flagged, never dropped: evaluation reads the original segments, so a turn
# that quietly discarded a doubtful one would disagree with the transcript it
# was built from, and the disagreement would surface as an unexplained gap.
LOW_CONFIDENCE = 0.6

PACING_POLICY_VERSION = "turn-pacing-1"

# The signals, spelled as Go spells them on the wire.
FINAL_SEGMENT = "final_segment"
SILENCE = "silence"
PUSH_TO_TALK_RELEASED = "push_to_talk_released"
DONE_ANSWERING = "done_answering"
CONNECTION_LOST = "connection_lost"
CONNECTION_RESUMED = "connection_resumed"
# Speech heard and not yet finalized. The live loop's alone: the server folds
# the record, where every utterance is final, and never sees one. It moves the
# moment silence is measured from and nothing else.
SPEECH_ACTIVITY = "speech_activity"
# A reading of how likely the open answer is to be finished (ICT-18). The
# segment id names the last words the classifier read, and the confidence is
# its probability. A reading of earlier words is stale and ignored: the answer
# it judged has since grown.
END_OF_TURN_ESTIMATE = "end_of_turn_estimate"

# Why a turn ended, which is a fact a reviewer needs and not a detail.
BY_SILENCE = "silence_timeout"
BY_PUSH_TO_TALK = "push_to_talk_release"
BY_EXPLICIT_DONE = "explicit_done"
BY_MAXIMUM_LENGTH = "maximum_length"
BY_END_OF_STREAM = "end_of_stream"
# Silence passed the semantic floor after a confident reading that the
# answer was finished (ICT-18, ADR-0023).
BY_SEMANTIC = "semantic_close"

# What ends an answer, spelled as Go spells it.
MODE_AUTOMATIC = "automatic"
MODE_EXPLICIT = "explicit"


def _as_number(value: object, default: float) -> float:
    """A wire number, or the default when it is absent or not one."""
    if isinstance(value, bool) or not isinstance(value, int | float):
        return default
    return float(value)


@dataclass(frozen=True)
class PacingPolicy:
    """How long the interview waits, and how long it listens.

    Every number is policy rather than a constant, because the same silence has
    to mean different things for different people: a candidate with an
    accommodation is given more room, and a patient persona more still.
    """

    version: str = PACING_POLICY_VERSION
    silence_tolerance_ms: int = 2_000
    maximum_answer_ms: int = 180_000
    flush_after_done_ms: int = 1_500
    accommodation_factor: float = 1.0
    persona_patience_scale: float = 1.0
    # What ends an answer. Explicit means only the candidate does, by
    # releasing push-to-talk or saying they are done, and silence never
    # closes a turn however long it runs: the accommodation for somebody who
    # thinks in silences or speaks through a device. A mode rather than a
    # longer tolerance, because no tolerance is long enough for every pause.
    turn_mode: str = MODE_AUTOMATIC
    # The semantic close (ICT-18, ADR-0023): with a reading at or above the
    # threshold that the answer is finished, silence closes it at the floor
    # rather than the tolerance. Absent, either one, means off. Shadow reads
    # and records what it would have closed, and closes nothing, which is how
    # the threshold is chosen before anybody is cut off by it.
    semantic_close_floor_ms: int = 0
    semantic_close_threshold: float = 0.0
    semantic_close_shadow: bool = False
    # How many questions may be started during the pauses in one answer
    # (ICT-19, ADR-0023). Each is paid for whether used or thrown away, so the
    # cap is what keeps cost from growing with how often somebody pauses.
    # Zero, the default, is off.
    speculative_attempts_per_turn: int = 0

    @property
    def closes_on_silence(self) -> bool:
        """Whether silence may end an answer under this policy."""
        return self.turn_mode != MODE_EXPLICIT

    @property
    def reads_end_of_turn(self) -> bool:
        """Whether the classifier is consulted at all, closing or in shadow.

        Never in explicit mode: there only the candidate ends an answer, and
        a reading that it sounded finished is not them saying so.
        """
        return (
            self.closes_on_silence
            and self.semantic_close_floor_ms > 0
            and 0 < self.semantic_close_threshold <= 1
        )

    @property
    def closes_semantically(self) -> bool:
        """Whether a confident reading may actually close an answer."""
        return self.reads_end_of_turn and not self.semantic_close_shadow

    @classmethod
    def from_context(cls, context: dict[str, object]) -> PacingPolicy:
        """Read the pacing out of the controller's projection.

        A projection carrying none leaves the defaults, which are the
        platform's unaccommodated numbers. Unlike interruption, there is no
        safe "off" here: an assembler with no tolerance closes a turn the
        instant somebody draws breath, so the fallback has to be a working
        policy rather than an absent one.
        """
        carried = context.get("pacing")
        if not isinstance(carried, dict):
            return cls()
        return cls(
            version=str(carried.get("version", PACING_POLICY_VERSION)),
            silence_tolerance_ms=int(_as_number(carried.get("silence_tolerance_ms"), 2_000)),
            maximum_answer_ms=int(_as_number(carried.get("maximum_answer_ms"), 180_000)),
            flush_after_done_ms=int(_as_number(carried.get("flush_after_done_ms"), 1_500)),
            accommodation_factor=_as_number(carried.get("accommodation_factor"), 1.0),
            persona_patience_scale=_as_number(carried.get("persona_patience_scale"), 1.0),
            turn_mode=str(carried.get("turn_mode") or MODE_AUTOMATIC),
            semantic_close_floor_ms=int(_as_number(carried.get("semantic_close_floor_ms"), 0)),
            semantic_close_threshold=_as_number(carried.get("semantic_close_threshold"), 0.0),
            semantic_close_shadow=carried.get("semantic_close_shadow") is True,
            speculative_attempts_per_turn=int(
                _as_number(carried.get("speculative_attempts_per_turn"), 0)
            ),
        )

    @property
    def effective_silence_ms(self) -> int:
        """How long this candidate's silence may run.

        Computed from the plan, the persona and the accommodation, and from no
        trait of the candidate.
        """
        tolerance = float(self.silence_tolerance_ms)
        tolerance *= _or_one(self.accommodation_factor)
        tolerance *= _or_one(self.persona_patience_scale)
        return int(tolerance)

    @property
    def effective_semantic_floor_ms(self) -> int:
        """How long silence must run after a confident reading.

        Scaled by the same accommodation and persona as the tolerance, so
        somebody given more room is given it here too, and never longer than
        the tolerance, because this rule may only shorten the wait.
        """
        floor = float(self.semantic_close_floor_ms)
        floor *= _or_one(self.accommodation_factor)
        floor *= _or_one(self.persona_patience_scale)
        return min(int(floor), self.effective_silence_ms)


def _or_one(scale: float) -> float:
    """A scale, or one when it is unset.

    Both scales default to one rather than zero: a missing factor must never
    mean the turn closes the instant somebody draws breath.
    """
    return 1.0 if scale <= 0 else scale


@dataclass(frozen=True)
class SpeechSignal:
    """One input to assembly: a recognition, or a moment something happened."""

    kind: str
    segment_id: str = ""
    text: str = ""
    start_ms: int = 0
    end_ms: int = 0
    # When a moment-shaped signal happened. Segments use start and end.
    at_ms: int = 0
    confidence: float = 0.0


@dataclass
class InputQuality:
    """What was doubtful about a turn, carried with it rather than found later."""

    low_confidence_segments: list[str] = field(default_factory=list)
    # The connection dropped mid-answer: something that happened to the
    # interview rather than something the candidate did.
    interrupted: bool = False
    # Policy closed the answer before the candidate did.
    truncated: bool = False


@dataclass
class CandidateTurn:
    """One assembled answer.

    Text is joined from accepted finals and nothing else: assembly never
    manufactures words. Evaluation reads the original segments at their exact
    offsets, and segment_ids is what connects the two.
    """

    segment_ids: list[str] = field(default_factory=list)
    text: str = ""
    start_ms: int = 0
    end_ms: int = 0
    completion_kind: str = ""
    input_quality: InputQuality = field(default_factory=InputQuality)
    # The rules this turn was assembled under, so two interviews under
    # different pacing are distinguishable rather than silently incomparable.
    pacing_version: str = ""
    effective_silence_ms: int = 0
    # Shadow only (ICT-18): the semantic rule would have closed this answer,
    # and, worse, the candidate went on speaking after it would have. The
    # second over the first is the early-close-then-resumed rate the policy
    # is enabled by. Live-loop facts, not part of the shared table.
    shadow_would_close: bool = False
    shadow_resumed: bool = False


class TurnAssembler:
    """Folds speech signals into candidate turns, one at a time.

    Streaming where Go's is batch, because the agent has to know a turn ended
    at the moment it ends: the server can afford to assemble the record
    afterwards and the live loop cannot. The same folding either way, which the
    shared table is what proves.
    """

    def __init__(self, policy: PacingPolicy) -> None:
        """Assemble under one policy for the life of one session."""
        self._policy = policy
        self._tolerance = policy.effective_silence_ms
        self._floor = policy.effective_semantic_floor_ms
        # Whether the classifier is confident the words as they stand are a
        # finished answer. Withdrawn by any new words, because its verdict was
        # about an answer that has since grown.
        self._confident = False
        self._open = False
        self._turn = CandidateTurn()
        # When the candidate was last heard, which silence is measured from.
        self._last_speech_ms = 0
        # True between a connection loss and its resume. Silence while
        # suspended is the network, not the candidate, and measuring it
        # against the tolerance would close their answer for them.
        self._suspended = False

    def consume(self, signal: SpeechSignal) -> CandidateTurn | None:
        """Fold one signal, answering the turn it closed if it closed one."""
        if signal.kind == FINAL_SEGMENT:
            return self._append(signal)

        if signal.kind == SILENCE:
            if not self._open or self._suspended or not self._policy.closes_on_silence:
                return None
            return self._silent_for(signal.at_ms - self._last_speech_ms)

        if signal.kind == SPEECH_ACTIVITY:
            self._last_speech_ms = max(self._last_speech_ms, signal.at_ms)
            return None

        if signal.kind == END_OF_TURN_ESTIMATE:
            self._judged(signal)
            return None

        if signal.kind == PUSH_TO_TALK_RELEASED:
            if self._open:
                self._turn.end_ms = max(self._turn.end_ms, signal.at_ms)
                return self._close(BY_PUSH_TO_TALK)
            return None

        if signal.kind == DONE_ANSWERING:
            if self._open:
                self._turn.end_ms = max(self._turn.end_ms, signal.at_ms)
                return self._close(BY_EXPLICIT_DONE)
            return None

        if signal.kind == CONNECTION_LOST:
            self._suspended = True
            if self._open:
                # Recorded on the turn, because an answer given across a
                # reconnection is a different thing to explain than one given
                # straight through, and a reviewer should not have to infer it
                # from a gap in the offsets.
                self._turn.input_quality.interrupted = True
            return None

        if signal.kind == CONNECTION_RESUMED:
            self._suspended = False
            # The clock restarts here. The minute spent disconnected is not a
            # minute of the candidate saying nothing.
            self._last_speech_ms = max(self._last_speech_ms, signal.at_ms)
            return None

        return None

    def close(self, kind: str = BY_END_OF_STREAM) -> CandidateTurn | None:
        """Finish the turn in progress, if there is one."""
        return self._close(kind)

    @property
    def open_answer(self) -> tuple[str, str] | None:
        """The last segment id and the whole text of the open answer.

        What the classifier reads, and the id its reading is bound to.
        """
        if not self._open or not self._turn.segment_ids:
            return None
        return self._turn.segment_ids[-1], self._turn.text

    @property
    def open_segment_ids(self) -> tuple[str, ...]:
        """Every segment of the open answer, which is what it may be cited by."""
        if not self._open:
            return ()
        return tuple(self._turn.segment_ids)

    @property
    def awaits_silence(self) -> bool:
        """Whether silence could close an answer, so its deadline is worth waiting for.

        False with nothing open, in explicit mode, and while the connection is
        lost: in each the deadline passes and nothing closes, and a loop timing
        its wait by it would wake every poll interval for nothing.
        """
        return self._open and not self._suspended and self._policy.closes_on_silence

    @property
    def quiet_deadline_ms(self) -> int:
        """When, on the room clock, silence could next close the open answer.

        The floor after a confident reading, the tolerance otherwise. The loop
        waits until then rather than a fixed tolerance, or a reading that
        arrived mid-pause would be noticed only when the tolerance ran out.
        """
        wait = (
            self._floor if self._confident and self._policy.reads_end_of_turn else self._tolerance
        )
        return self._last_speech_ms + wait

    def _silent_for(self, quiet_ms: int) -> CandidateTurn | None:
        """Apply the silence rules to a pause of this length."""
        if quiet_ms >= self._tolerance:
            return self._close(BY_SILENCE)
        if not (self._confident and self._policy.reads_end_of_turn) or quiet_ms < self._floor:
            return None
        if self._policy.closes_semantically:
            return self._close(BY_SEMANTIC)
        self._turn.shadow_would_close = True
        return None

    def _judged(self, signal: SpeechSignal) -> None:
        """Take a reading, if it is of the words the open answer now ends with."""
        current = self.open_answer
        if current is None or current[0] != signal.segment_id:
            return
        self._confident = signal.confidence >= self._policy.semantic_close_threshold

    def resume(self, segment_ids: list[str], text: str, start_ms: int, now_ms: int) -> None:
        """Reopen an answer another worker was assembling when it stopped.

        The segments are already in the record, so they are taken as they
        stand rather than replayed as recognitions: every id is kept, which a
        single replayed signal could not do, and the boundary that eventually
        closes this answer cites all of it.

        Silence is measured from now. The candidate spent the gap with nobody
        listening, and closing their answer for a pause that was the system's
        would be the same mistake the suspended state exists to prevent.

        Marked interrupted, because it was: whatever they said while no worker
        was listening was never recognised, and a reviewer reading the answer
        should be told it has a hole rather than left to find one.
        """
        if not text.strip() or not segment_ids:
            return
        self._open = True
        self._turn = CandidateTurn(
            segment_ids=list(segment_ids),
            text=text.strip(),
            start_ms=start_ms,
            end_ms=max(start_ms, now_ms),
            pacing_version=self._policy.version,
            effective_silence_ms=self._tolerance,
        )
        self._turn.input_quality.interrupted = True
        self._last_speech_ms = max(start_ms, now_ms)

    def _append(self, signal: SpeechSignal) -> CandidateTurn | None:
        """Add one recognized final, opening a turn if speech has just begun."""
        text = signal.text.strip()
        if not text:
            return None
        if not self._open:
            self._open = True
            self._turn = CandidateTurn(
                start_ms=signal.start_ms,
                pacing_version=self._policy.version,
                effective_silence_ms=self._tolerance,
            )
        if self._turn.shadow_would_close:
            self._turn.shadow_resumed = True
        self._confident = False
        self._turn.segment_ids.append(signal.segment_id)
        self._turn.text = text if not self._turn.text else f"{self._turn.text} {text}"
        self._turn.end_ms = max(self._turn.end_ms, signal.end_ms)
        self._last_speech_ms = max(self._last_speech_ms, signal.end_ms)

        # Zero means the provider did not report a confidence, which is not the
        # same as reporting no confidence at all.
        if 0 < signal.confidence < LOW_CONFIDENCE:
            self._turn.input_quality.low_confidence_segments.append(signal.segment_id)

        # The length bound is checked here rather than on silence, because an
        # answer that runs long does so while somebody is still speaking.
        if (
            self._policy.maximum_answer_ms > 0
            and self._turn.end_ms - self._turn.start_ms >= self._policy.maximum_answer_ms
        ):
            self._turn.input_quality.truncated = True
            return self._close(BY_MAXIMUM_LENGTH)
        return None

    def _close(self, kind: str) -> CandidateTurn | None:
        """Close the open turn, or nothing when there is no answer in it.

        A turn with no words is not closed into existence: a candidate who said
        nothing has not given an answer, and an empty turn would hand the model
        something to follow up on.
        """
        self._confident = False
        if not self._open or not self._turn.text:
            self._open = False
            self._turn = CandidateTurn()
            return None
        self._turn.completion_kind = kind
        finished = self._turn
        self._open = False
        self._turn = CandidateTurn()
        return finished


def assemble_turns(signals: list[SpeechSignal], policy: PacingPolicy) -> list[CandidateTurn]:
    """Fold a whole sequence, as Go's batch function does.

    Deterministic and pure: the same signals under the same policy always give
    the same turns, which is what lets the shared table mean anything.
    """
    assembler = TurnAssembler(policy)
    turns: list[CandidateTurn] = []
    for signal in signals:
        if closed := assembler.consume(signal):
            turns.append(closed)
    if final := assembler.close(BY_END_OF_STREAM):
        turns.append(final)
    return turns
