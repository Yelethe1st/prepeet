"""The conversation: speak, listen, write the timeline, in that order.

Pure orchestration over the ports. The agent is the transcript's source of
truth (ADR-0019), so everything said in the room - its own utterances and
the candidate's - becomes a final segment with words on the room clock,
posted through the timeline as it happens. Turn boundaries are the agent's
own decision, recorded as events, so evaluation never infers them.

The interviewer's own words carry word timings spread evenly across the
utterance's measured duration: a deterministic derivation from what was
said and how long it took, honest about being approximate, and enough for
the contract's requirement that final segments carry words.
"""

from __future__ import annotations

import asyncio
import logging
import uuid
from collections.abc import AsyncIterator
from dataclasses import dataclass, field, replace
from datetime import UTC, datetime
from typing import cast

from prepeet_ai.agent.clock import RoomClock
from prepeet_ai.agent.ports import (
    ACTION_GIVE_DISCLOSURE,
    Anticipates,
    ControllerTimeline,
    EndOfTurn,
    Interviewer,
    InterviewerUnavailableError,
    Refusal,
    SpeechActivity,
    SpeechToText,
    Spoken,
    TextToSpeech,
    Timeline,
    TranscriptSegment,
    TranscriptWord,
    Turn,
)
from prepeet_ai.agent.speculation import (
    SPECULABLE_ACTIONS,
    Speculation,
    SpeculationTally,
    turn_digest,
)
from prepeet_ai.agent.turns import (
    BY_END_OF_STREAM,
    BY_EXPLICIT_DONE,
    BY_MAXIMUM_LENGTH,
    BY_PUSH_TO_TALK,
    BY_SEMANTIC,
    BY_SILENCE,
    DONE_ANSWERING,
    END_OF_TURN_ESTIMATE,
    FINAL_SEGMENT,
    PUSH_TO_TALK_RELEASED,
    SILENCE,
    SPEECH_ACTIVITY,
    CandidateTurn,
    PacingPolicy,
    SpeechSignal,
    TurnAssembler,
)

# How an answer was closed, in the vocabulary the turn timings report
# (ICT-16). Coarser than completion_kind on purpose: the question the timings
# answer is whether the candidate waited on a silence window or told us they
# were done, and the two explicit controls are the same answer to it.
_CLOSED_BY = {
    BY_SILENCE: "silence",
    BY_SEMANTIC: "semantic",
    BY_PUSH_TO_TALK: "explicit",
    BY_EXPLICIT_DONE: "explicit",
    BY_MAXIMUM_LENGTH: "length",
    BY_END_OF_STREAM: "end_of_stream",
}


@dataclass
class _TurnTiming:
    """Where the time went between an answer closing and the reply being heard.

    ICT-16 and ADR-0023. Durations only, on the room clock, summed per step
    because a step can run more than once in a turn (a stale proposal is
    proposed again). A step that never ran is absent rather than zero, and so
    is one that could not be measured: an unknown must not read as instant.
    """

    closed_at_ms: int
    speech_end_ms: int
    closed_by: str
    steps: dict[str, int] = field(default_factory=dict)

    def add(self, step: str, ms: int) -> None:
        """Add a measured duration to one step."""
        self.steps[step] = self.steps.get(step, 0) + max(ms, 0)

    def heard_at(self, first_audio_at_ms: int) -> None:
        """Close the turn's clock at the moment the reply was first heard."""
        if self.speech_end_ms > 0:
            self.steps["silence_wait"] = max(self.closed_at_ms - self.speech_end_ms, 0)
            self.steps["end_to_first_audio"] = max(first_audio_at_ms - self.speech_end_ms, 0)

    def payload(self) -> dict[str, int]:
        """The steps as the boundary carries them, each named with its unit."""
        return {f"{step}_ms": ms for step, ms in self.steps.items()}


def _prompt_cache(turn: Turn) -> dict[str, object]:
    """The turn's cache counts as the reply boundary carries them, if any."""
    if turn.cache_read_tokens is None and turn.cache_write_tokens is None:
        return {}
    counts = {"read_tokens": turn.cache_read_tokens, "write_tokens": turn.cache_write_tokens}
    return {"prompt_cache": {name: n for name, n in counts.items() if n is not None}}


def _event(kind: str, payload: dict[str, object] | None = None) -> dict[str, object]:
    event: dict[str, object] = {
        "event_id": str(uuid.uuid4()),
        "type": kind,
        "occurred_at": datetime.now(UTC).isoformat().replace("+00:00", "Z"),
    }
    if payload is not None:
        event["payload"] = payload
    return event


def segment_payload(segment: TranscriptSegment) -> dict[str, object]:
    """The transcript.segment.final payload the timeline validates."""
    return {
        "speaker": segment.speaker,
        "text": segment.text,
        "start_ms": segment.start_ms,
        "end_ms": segment.end_ms,
        "confidence": segment.confidence,
        "words": [_word_payload(word) for word in segment.words],
    }


def _word_payload(word: TranscriptWord) -> dict[str, object]:
    """One word on the wire, marked when its timing is an estimate.

    The mark is omitted rather than false for an aligned word, so a payload
    from a provider that aligned everything is exactly what it always was.
    """
    payload: dict[str, object] = {
        "w": word.text,
        "start_ms": word.start_ms,
        "end_ms": word.end_ms,
        "confidence": word.confidence,
    }
    if word.estimated:
        payload["estimated"] = True
    return payload


logger = logging.getLogger(__name__)

PROPOSAL_SCHEMA_VERSION = "action-proposal-2"
"""The proposal shape Go validates. Versioned, because a model prompted
against one shape and judged against another is being tested on something it
was never given."""

# How a worker enters the interview, decided by _take_up from where the
# projection says the exchange stands.
_ENTER_OPENING = "opening"
_ENTER_LISTENING = "listening"
_ENTER_ANSWERING = "answering"
_ENTER_NOTHING = "nothing"

_STREAM_ENDED: TranscriptSegment | None = None

# One thing the listening loop hands the conversation: a final, a moment of
# speech not yet final, a deliberate signal from the candidate, or None for a
# quiet room.
Heard = TranscriptSegment | SpeechActivity | SpeechSignal | None

# The signals by which the candidate ends an answer themselves.
_EXPLICIT_ENDINGS = frozenset({DONE_ANSWERING, PUSH_TO_TALK_RELEASED})
"""The sentinel that ends the listening queue.

None rather than a marker object because a queue of optional segments already
has the shape, and the one place it is compared is by identity against this
name so the intent survives the reading."""

# The shortest wait for quiet while a classifier is consulted. Once the
# deadline has passed without closing (a suspended connection, say), waiting
# zero would spin the loop.
_QUIET_POLL_MS = 50

REASON_PAST_HARD_DEADLINE = "PAST_HARD_DEADLINE"
"""The refusal that means the interview is over whatever is proposed next."""

REASON_OBLIGATION_OWED = "OBLIGATION_OWED"
"""The refusal that means a required disclosure must be given first.

Actionable without a model: the projection carries the words, and the
controller holds the disclosure to them verbatim, so the agent delivers it
itself and then retries what it was going to say."""


RESULT_STALE = "refused_stale_recompute"
"""The one refusal that asks the agent to do something rather than to stop.
Go separates recomputable from terminal precisely so this branch exists: the
model was not wrong, the world moved while it was thinking."""

RESULT_TERMINAL = "refused_terminal"

# Refusals a different proposal cannot fix. Each has its own answer: an owed
# disclosure is given, a passed deadline ends the interview, and the rest
# are the agent misaddressing the platform, which deciding again would only
# repeat.
_NOT_RECOMPUTABLE = frozenset(
    {
        REASON_OBLIGATION_OWED,
        REASON_PAST_HARD_DEADLINE,
        "CONTROLLER_NOT_DRIVING",
        "WRONG_SESSION",
        "UNKNOWN_SCHEMA",
        "MISSING_PROVENANCE",
        "NO_PROPOSAL_IDENTIFIER",
    }
)


def _recomputable(outcome: dict[str, object]) -> bool:
    """Whether deciding again against fresh state could change the answer.

    Stale always can: the state moved. A terminal refusal can when it is
    about the proposal itself, a repeat, the wrong stage, a spent budget, and
    cannot when it is about the session or the agent.
    """
    result = outcome.get("result")
    if result == RESULT_STALE:
        return True
    return result == RESULT_TERMINAL and outcome.get("reason_code") not in _NOT_RECOMPUTABLE


def _recoverable(outcome: dict[str, object]) -> bool:
    """Whether a second refusal may be answered with the plan's question (ADR-0030).

    Not past the hard deadline, where only an ending is admitted and the
    agent seals instead. Not where a disclosure is owed, which has its own
    path that gives it and proposes again. And not where the refusal named
    the actions it would take and asking is not one: a moment that admits
    only waiting is the candidate still speaking, and silence is right there.
    A refusal that named nothing is not a moment known to forbid a question.
    """
    if outcome.get("reason_code") in {REASON_PAST_HARD_DEADLINE, REASON_OBLIGATION_OWED}:
        return False
    admissible = _refusal(outcome).admissible
    return not admissible or "ask_question" in admissible


def _refusal(outcome: dict[str, object]) -> Refusal:
    """The refusal as the interviewer is told it, from the platform's answer.

    Read defensively: the explanation and the admissible actions are extras
    the platform adds when it has them, and a reconsideration told only the
    code is still a reconsideration.
    """
    admissible = outcome.get("admissible")
    return Refusal(
        reason_code=str(outcome.get("reason_code") or outcome.get("result") or ""),
        detail=str(outcome.get("detail") or ""),
        admissible=tuple(str(action) for action in admissible)
        if isinstance(admissible, list)
        else (),
    )


def _heard(authorized: str, spoken: int | Spoken) -> tuple[str, int, bool]:
    """What reached the candidate, how long it played, and whether it was cut.

    An adapter with no cancellation support answers a plain duration, which is
    the whole utterance and no interruption. One that can be interrupted
    answers a Spoken, and the text is estimated from how much of it played,
    cut at a word: half a word in a transcript reads as a recognition error
    rather than an interruption, and a reader would take it as evidence the
    audio was bad.
    """
    if isinstance(spoken, Spoken):
        if not spoken.interrupted:
            return authorized, spoken.whole_ms, False
        words = authorized.split()
        if not words or spoken.whole_ms <= 0 or spoken.played_ms <= 0:
            return "", max(spoken.played_ms, 0), True
        heard = int(len(words) * spoken.played_ms / spoken.whole_ms)
        return " ".join(words[: max(heard, 0)]), spoken.played_ms, True
    return authorized, int(spoken), False


def spoken_segment(text: str, start_ms: int, duration_ms: int) -> TranscriptSegment:
    """The interviewer's own utterance as a segment, words spread evenly."""
    words = text.split()
    duration = max(duration_ms, len(words) or 1)
    per_word = duration / max(len(words), 1)
    timed: list[TranscriptWord] = []
    for index, word in enumerate(words):
        word_start = start_ms + int(index * per_word)
        word_end = start_ms + int((index + 1) * per_word)
        timed.append(
            TranscriptWord(
                text=word,
                start_ms=word_start,
                end_ms=max(word_end, word_start + 1),
                confidence=1.0,
            )
        )
    end_ms = start_ms + duration
    if timed and timed[-1].end_ms > end_ms:
        end_ms = timed[-1].end_ms
    return TranscriptSegment(
        speaker="interviewer",
        text=text,
        start_ms=start_ms,
        end_ms=end_ms,
        confidence=1.0,
        words=tuple(timed),
    )


class Conversation:
    """One interview's turn loop."""

    def __init__(
        self,
        interviewer: Interviewer,
        stt: SpeechToText,
        tts: TextToSpeech,
        timeline: Timeline,
        clock: RoomClock,
        context: dict[str, object] | None = None,
        ending: str = "interviewer",
        end_of_turn: EndOfTurn | None = None,
    ) -> None:
        """Wire the ports for one room.

        ending names which ending this conversation's own seal is, in the
        words the platform accepts: "interviewer" for an interview the model
        finished, "retake" for a redo session whose one answer has landed.
        The record reads it back as what happened, so a retake sealed as an
        interviewer ending is a retake nobody can find afterwards.

        end_of_turn is the deployment's classifier, when it has one (ICT-18).
        It is consulted only where the pacing policy reads it, so a session
        whose policy leaves the semantic close off runs exactly as before.
        """
        # The controller's projection, when the platform served one. Without
        # it nothing is proposed and the loop runs as it did, because the
        # controller rolls out per boundary and the session without a
        # projection is still an interview somebody is sitting in.
        self._context = context or {}
        self._interviewer = interviewer
        self._stt = stt
        self._tts = tts
        self._timeline = timeline
        self._clock = clock
        # The answer the next interviewer turn replies to, timed from the
        # moment it closed (ICT-16). None before the first answer and after
        # each reply has been heard.
        self._timing: _TurnTiming | None = None
        # The controller context a boundary's acknowledgment brought back,
        # until the next refresh uses it or another post makes it stale.
        self._boundary_context: dict[str, object] | None = None
        # Assembly runs under the projection's pacing, or the platform's
        # defaults where there is none. Unlike interruption there is no safe
        # "off": an assembler with no tolerance closes the answer the instant
        # somebody draws breath.
        pacing = PacingPolicy.from_context(self._context)
        self._turns = TurnAssembler(pacing)
        # The classifier, only where the policy reads it: never in explicit
        # mode, and never when the semantic close is off.
        self._end_of_turn = end_of_turn if pacing.reads_end_of_turn else None
        # The reading in flight, cancelled when new words make it stale.
        self._reading: asyncio.Task[None] | None = None
        # Speculation (ICT-19): how many questions may be started during the
        # pauses in one answer. Zero unless the policy sets a cap, silence can
        # close the answer (an explicit close is not one the compatible-
        # advance rule admits), and the interviewer can anticipate.
        self._speculation_cap = (
            pacing.speculative_attempts_per_turn
            if pacing.closes_on_silence and isinstance(interviewer, Anticipates)
            else 0
        )
        self._speculation: Speculation | None = None
        self._tally = SpeculationTally()
        # When the reply to an answer closed early finished, until the next
        # answer starts. A candidate already speaking again by then had not
        # finished, and that is the rate the semantic close is judged by.
        self._replied_until: int | None = None
        self._resumed = False
        # The end of the last recognition, which silence is measured from.
        # None before the candidate has said anything at all, which is a
        # different state from "they finished speaking at zero".
        self._heard_until: int | None = None
        # Where an explicit done from the room lands while the loop is
        # listening. None outside the loop, so a signal from a room nobody is
        # listening to is dropped rather than queued for a conversation that
        # has ended.
        self._signals: asyncio.Queue[Heard] | None = None
        # How long to wait for a recognition before treating the room as
        # quiet. The assembler's own tolerance, so the moment the agent
        # notices an answer ended is the moment the policy says it ended;
        # floored so a policy of zero cannot spin.
        self._quiet_after_s = max(pacing.effective_silence_ms, 250) / 1_000
        # How long an explicit ending waits for recognition still in flight.
        # Recognition runs behind speech, so when the candidate says they are
        # done, the last thing they said is usually not final yet.
        self._flush_s = max(pacing.flush_after_done_ms, 0) / 1_000
        # Whether this conversation has asked the platform to seal. One
        # interview has one ending, and an agent that does not know whether
        # it has ended the interview is one that may speak into a sealed one.
        self._ended = False
        self._ending = ending
        # Set when the controller refuses because the clock has run out. The
        # loop reads it and ends with the deadline's own reason rather than
        # waiting for a candidate who has been told nothing to leave.
        self._out_of_time = False
        # Set when something the interview depends on failed past what it can
        # absorb: recognition, speech, or the interviewer's provider. The seal
        # then says so, rather than recording an ordinary ending for an
        # interview that broke.
        self._failed = False
        # The recogniser's error, caught where the stream is pumped. That task
        # is never awaited, so an error left there vanished and a dead
        # recogniser looked exactly like a candidate who stopped talking.
        self._speech_error: BaseException | None = None

    @property
    def _controlled(self) -> bool:
        """Whether this session runs under the controller.

        Three states have to stay distinct, and collapsing any two of them is
        a bug with a person in it: uncontrolled (speak, as the loop always
        did), controlled and accepted (speak the authorized words),
        controlled and refused (say nothing). A refusal that fell back to
        "speak anyway" would make the validator decorative.

        The whole controller surface is required, not just `propose`. A client
        that can propose but cannot re-read the projection would bind every
        proposal after the first to a state the session has left, so it would
        be refused into permanent silence: running uncontrolled is the better
        of those two, and running half-controlled is not on offer.
        """
        return bool(self._context) and all(
            hasattr(self._timeline, method) for method in ("propose", "report_speech", "context")
        )

    @property
    def _controller(self) -> ControllerTimeline:
        """The timeline as its controller surface. Only valid when _controlled."""
        return cast(ControllerTimeline, self._timeline)

    async def _refresh_context(self) -> None:
        """Re-read the projection, so proposals are bound to the state as it is.

        A proposal echoes the cursor and digest it was computed from, and the
        session leaves that state the moment anything folds - including the
        interviewer's own accepted directive. An agent holding the projection
        it joined with is therefore correct for exactly one turn: every
        proposal after the opening describes a state the session has left, is
        refused stale, and reaches the candidate as silence. The interview
        asks one question and then sits there.

        A refresh that fails leaves the previous projection in place, and that
        is the important half. `_controlled` is "there is a context", so
        replacing it with the empty answer of a failed read would silently
        demote a controlled session to an uncontrolled one, and the next thing
        the candidate heard would be a model's words that nothing had
        authorized. A stale projection costs a refused proposal; an absent one
        costs the guarantee the controller exists for.
        """
        if self._boundary_context is not None:
            # Already in hand from the boundary that closed the answer, and
            # nothing has been posted since, so it is the state as it is.
            fetched: dict[str, object] = self._boundary_context
            self._boundary_context = None
        else:
            started = self._clock.now_ms()
            fetched = await self._controller.context()
            self._lap("context", started)
        if fetched:
            self._context = dict(fetched)
            # Told, rather than left to share a dictionary. This used to
            # rebind only here, so an interviewer constructed with the same
            # object at room-join silently stopped tracking the session at
            # the first refresh and was prompted with a stage it had left.
            self._interviewer.context_changed(self._context)

    def _stage_for(self, turn: Turn) -> str:
        """The stage this proposal is judged against.

        The projection's stage_id is where a next *question* belongs, resolved
        through the same function the validator uses; context.go says the two
        differ at every stage boundary. The validator judges a question against
        that stage and everything else against the stage the interview is in.

        Sending the projection's stage_id for a disclosure deadlocked a live
        interview at exactly that boundary: the question was refused
        OBLIGATION_OWED because the stage still owed one, and the disclosure
        that would have discharged it was refused WRONG_STAGE for naming the
        stage the interview was moving to. Neither move was legal and the
        interviewer went silent.

        Each owed obligation carries the stage that owes it, so a disclosure
        is proposed for that. An obligation the projection does not list is
        left alone, to be refused by name rather than given a guessed stage.
        """
        if turn.action != ACTION_GIVE_DISCLOSURE or not turn.obligation_id:
            if turn.action not in {
                "ask_question",
                "follow_up",
                "clarify_transcript",
                "transition_topic",
            }:
                return str(self._context.get("current_stage_id", self._context.get("stage_id", "")))
            return str(self._context.get("stage_id", ""))
        owed = self._context.get("obligations_owed")
        if isinstance(owed, list):
            for obligation in owed:
                if not isinstance(obligation, dict):
                    continue
                if obligation.get("id") != turn.obligation_id:
                    continue
                stage = str(obligation.get("stage_id", ""))
                if stage:
                    return stage
        return str(self._context.get("stage_id", ""))

    def _bound(self, turn: Turn) -> Turn:
        """Stamp a generated turn with the state it was decided against.

        Taken from the projection the interviewer was just prompted with, so a
        proposal says which state the model actually saw. Proposing it later
        against a fresher cursor would claim a state the model never saw, and
        the one check that catches a question overtaken by events would pass
        it.
        """
        return replace(
            turn,
            binding={
                "connection_epoch": self._context.get("connection_epoch", 0),
                "based_on_cursor": self._context.get("based_on_cursor", 0),
                "expected_state_digest": self._context.get("expected_state_digest", ""),
            },
        )

    def _proposal(self, turn: Turn) -> dict[str, object]:
        """The typed proposal for this turn.

        Bound to the state the turn was generated against when it was
        generated, and to the projection as it stands for words nobody
        generated.
        """
        state = turn.binding if turn.binding is not None else self._context
        return {
            "schema_version": PROPOSAL_SCHEMA_VERSION,
            "proposal_id": str(uuid.uuid4()),
            "connection_epoch": state.get("connection_epoch", 0),
            "based_on_cursor": state.get("based_on_cursor", 0),
            "expected_state_digest": state.get("expected_state_digest", ""),
            **(
                {"answers_turn_digest": turn.answers_turn_digest}
                if turn.answers_turn_digest
                else {}
            ),
            "action": turn.action,
            "stage_id": self._stage_for(turn),
            "content": turn.text,
            "reason_code": turn.reason_code,
            "source_segment_ids": list(turn.source_segment_ids),
            "topic_id": turn.topic_id,
            "coverage_targets": list(turn.coverage_targets),
            "coverage_updates": list(turn.coverage_updates),
            "requested_wait_ms": turn.requested_wait_ms,
            **({"obligation_id": turn.obligation_id} if turn.obligation_id else {}),
            # The reading that justified this question travels with it.
            # A proposal arriving without the interpretation behind it is
            # one Go cannot bound by its uncertainty, so a model unsure
            # what it heard could follow up as though it were certain.
            **({"interpretation": turn.interpretation} if turn.interpretation else {}),
            "model_provenance": {
                "route": turn.route,
                "model": turn.model_version,
                # What this turn cost, travelling with the proposal that
                # spent it. Sent here rather than reported separately so
                # the spend is bound to the decision it bought: a total
                # arriving on its own could not be attributed to a stage,
                # a route or a refusal, which is every question worth
                # asking about cost.
                # Omitted entirely where nobody reported, so the platform
                # stores absence rather than a zero it would have to
                # distinguish from a real one later.
                **({"input_tokens": turn.input_tokens} if turn.input_tokens is not None else {}),
                **({"output_tokens": turn.output_tokens} if turn.output_tokens is not None else {}),
            },
        }

    async def _authorize(self, turn: Turn) -> tuple[Turn, dict[str, object]] | None:
        """Submit the turn as a proposal and answer what was authorized, if anything.

        Answers the turn that was accepted, which after a recomputation is not
        the one passed in, and its directive. None means refused, and the
        caller must not speak. Callers check _controlled first, so None is
        never confused with "no controller".

        A model's reply is a suggestion until Go has validated it against the
        state it was computed from and committed a record of what the
        interviewer may say. The alternative is treating plain text as a
        command, which is a control signal a model can emit by accident into
        a live interview.

        A generated turn is proposed against the state it was generated from.
        If that is refused stale, or refused for something a different
        proposal could fix, the state is read again and the interviewer
        decides again, once, told why. Resubmitting the same words with a
        newer cursor used to be the answer to staleness, which turned "the
        session moved while you were deciding" into "say it anyway". A second
        refusal is not met with a third guess while somebody waits: it is met
        with the plan's own question, once, when the moment admits a question
        (ADR-0030). Silence there left a candidate who had finished an answer
        waiting for a question that would never come.

        Words nobody generated, a pinned disclosure, have nothing to decide
        again. They are proposed against the state as it stands, and a stale
        refusal is answered by reading the state and proposing them once more.
        """
        if turn.binding is None:
            await self._refresh_context()
        outcome = await self._propose(turn)
        directive = outcome.get("directive")
        if isinstance(directive, dict):
            return turn, directive

        if turn.binding is None:
            if outcome.get("result") == RESULT_STALE:
                await self._refresh_context()
                outcome = await self._propose(turn)
                directive = outcome.get("directive")
                if isinstance(directive, dict):
                    return turn, directive
        elif _recomputable(outcome):
            await self._refresh_context()
            started = self._clock.now_ms()
            again = await self._interviewer.reconsider(_refusal(outcome))
            self._lap("model", started)
            if again is not None:
                turn = self._bound(again)
                outcome = await self._propose(turn)
                directive = outcome.get("directive")
                if isinstance(directive, dict):
                    return turn, directive
                if _recoverable(outcome) and (recovery := self._interviewer.recovery()):
                    # Offered unbound, as approved words are: there is no
                    # model state for it to be bound to. And unbound turns
                    # never reach this branch, so one recovery is all an
                    # answer can have; a refused one is silence, which Go
                    # counts from the route it stores.
                    return await self._authorize(replace(recovery, binding=None))

        # A required disclosure standing between the interview and what the
        # model wanted to say. The words are pinned and in the projection, so
        # the agent gives them without asking a model, which is also what
        # makes the disclosure survive a provider outage. Then the turn is
        # proposed again, once, against the state the disclosure left: the
        # agent moved the session itself, by giving words that do not change
        # what there is to ask, so this is the one place a generated turn is
        # rebound rather than decided again.
        blocked = (
            outcome.get("reason_code") == REASON_OBLIGATION_OWED
            and turn.action != ACTION_GIVE_DISCLOSURE
        )
        if blocked and await self._give_owed_disclosures():
            turn = replace(turn, binding=None)
            await self._refresh_context()
            outcome = await self._propose(turn)
            directive = outcome.get("directive")
            if isinstance(directive, dict):
                return turn, directive

        if outcome.get("reason_code") == REASON_PAST_HARD_DEADLINE:
            # The ceiling is reached and the controller will accept nothing
            # but an ending. Waiting for the model to propose one is waiting
            # on the thing that just failed to; the platform's own timer will
            # seal eventually, and this seals now, with the reason that names
            # what happened.
            self._out_of_time = True
        logger.info(
            "proposal refused; nothing spoken",
            extra={
                "result": outcome.get("result"),
                "reason_code": outcome.get("reason_code"),
            },
        )
        return None

    async def _offer(self, turn: Turn) -> None:
        """Say one turn, through the controller when there is one."""
        if not self._controlled:
            if turn.action == "end_session":
                await self._end_once()
            elif turn.action != "wait":
                await self._say(turn)
            return
        if turn.action == "end_session":
            await self._give_owed_disclosures(due_now_only=False)
        authorized = await self._authorize(turn)
        if authorized is None:
            # Refused, and recomputed once already where that could help.
            # Silence is the correct outcome: the fallback for a refusal is a
            # different proposal, not the refused words spoken anyway.
            return
        await self._say(*authorized)

    async def _say(self, turn: Turn, directive: dict[str, object] | None = None) -> None:
        # An accepted directive is the authorization, so its content is what
        # is spoken. Speaking the model's own words instead would say
        # something that had been validated and then edited.
        if directive is not None:
            authorized = str(directive.get("content") or turn.text)
            turn = replace(turn, text=authorized)
        directive_id = str(directive.get("directive_id")) if directive else ""
        claimed_with_proposal = directive.get("claimed") if directive else None
        if directive_id and claimed_with_proposal is False:
            # Claimed in the proposal's own transaction by another worker.
            # Speaking anyway is how a candidate hears the same question twice.
            return
        if directive_id and claimed_with_proposal is None:
            started = self._clock.now_ms()
            claim = await self._controller.report_speech(directive_id, "started")
            self._lap("claim", started)
            if claim.get("claimed") is False:
                # Another worker has it. Speaking anyway is how a candidate
                # hears the same question twice.
                return

        action = str(directive.get("action", turn.action)) if directive else turn.action
        if action in {"wait", "end_session"}:
            # These actions have no audio or transcript. Complete the durable
            # directive so it cannot block the next question or replay as speech.
            if directive_id:
                await self._controller.report_speech(directive_id, "completed")
            if action == "end_session":
                await self._end_once()
            return

        start_ms = self._clock.now_ms()
        spoken = await self._tts.speak(turn.text)
        timing, self._timing = self._timing, None
        if timing is not None and isinstance(spoken, Spoken) and spoken.first_audio_ms is not None:
            timing.add("first_audio", spoken.first_audio_ms)
            timing.heard_at(start_ms + spoken.first_audio_ms)
        # ICT-11: the transcript carries what the candidate heard, not what
        # the interviewer was authorized to say. An adapter that cannot be
        # interrupted answers a duration and everything below is unchanged.
        heard, duration_ms, interrupted = _heard(turn.text, spoken)
        segment = spoken_segment(heard, start_ms, duration_ms)
        await self._post(
            [
                _event(
                    "transcript.segment.final",
                    {
                        **segment_payload(segment),
                        "action": action,
                        **({"obligation_id": turn.obligation_id} if turn.obligation_id else {}),
                    },
                ),
                # The measured decision latency rides the boundary: the
                # budget in ADR-0012 is checked against stored numbers.
                _event(
                    "turn.boundary",
                    {
                        "speaker": "interviewer",
                        "latency_ms": turn.latency_ms,
                        "model_version": turn.model_version,
                        # Which route asked, so a fallback to the approved equivalent
                        # route is countable from the record and not only from the
                        # directive it produced.
                        "route": turn.route,
                        # The difference between what was authorized and what
                        # was heard, so a reviewer sees an interruption rather
                        # than inferring one from a short question.
                        "interrupted": interrupted,
                        "authorized_text": turn.text if interrupted else "",
                        # Where the time went since the answer this replies
                        # to closed (ICT-16). Absent on the opening, which
                        # replies to nothing.
                        **(
                            {"timings": timing.payload(), "closed_by": timing.closed_by}
                            if timing is not None
                            else {}
                        ),
                        # What the provider's prompt cache served for this
                        # reply (ICT-20). Counts only, absent where unreported.
                        **_prompt_cache(turn),
                        # What speculation did for the answer this replies
                        # to (ICT-19), absent when none was started.
                        **self._take_speculation_facts(),
                    },
                ),
            ]
        )
        if directive_id:
            await self._controller.report_speech(
                directive_id, "interrupted" if interrupted else "completed", heard
            )
        # What reached the candidate, so it is what the interviewer remembers
        # saying. Only now, after speech: a draft refused or cut short is not
        # part of the exchange.
        self._interviewer.heard(heard, action)

    def done_answering(self) -> None:
        """The candidate said, by a control they can reach, that the answer is over."""
        self._explicitly_ended(DONE_ANSWERING)

    def push_to_talk_released(self) -> None:
        """The candidate let go of the talk key, which is them saying they are done.

        Used to reach only the browser's timeline, so under explicit mode a
        push-to-talk candidate had no way to end an answer the agent would
        hear.
        """
        self._explicitly_ended(PUSH_TO_TALK_RELEASED)

    def _explicitly_ended(self, kind: str) -> None:
        """Queue an explicit ending beside the recognitions.

        Arrives from the room's data channel rather than from recognition, so
        it is folded in order with them, and then held for the flush window
        (see _listen) so the sentence still being recognised finishes this
        answer rather than opening the next.
        """
        if self._signals is not None:
            self._signals.put_nowait(SpeechSignal(kind=kind, at_ms=self._clock.now_ms()))

    async def _listen(self) -> AsyncIterator[Heard]:
        """Yield each recognition, and None where the room has gone quiet.

        The quiet is why this exists rather than a plain `async for`. A
        recogniser yields when it hears something and says nothing at all when
        the candidate stops, so an agent driven only by recognitions has no
        moment at which to notice that an answer is over. It would wait for
        the next thing they said, and a candidate who had finished answering
        and was waiting for the next question would be waiting for an agent
        waiting for them.

        The recognitions are pumped into a queue rather than awaited directly,
        because timing out on `__anext__` cancels it, and cancelling an async
        generator mid-step can leave it unusable. Cancelling a queue read
        costs nothing.

        An explicit ending is held here rather than yielded, for up to the
        policy's flush window. Recognition runs behind speech: when somebody
        presses done, the sentence they just finished is usually still being
        recognised, and an ending folded at once closed the answer without
        it and let it open an answer of its own. While an ending is held:
        - a final for speech that began before the press is part of this
          answer, and is yielded ahead of the ending;
        - a final for speech that began after it is the next answer, so the
          ending goes first and stops waiting;
        - a second press is the same ending;
        - quiet is not reported, because the candidate has already said how
          this answer ends.
        The ending is yielded when the window closes, or when the stream
        does, so leaving straight after pressing done still records it.
        """
        queue: asyncio.Queue[Heard] = asyncio.Queue()
        self._signals = queue

        async def pump() -> None:
            try:
                async for segment in self._stt.segments():
                    await queue.put(segment)
            except Exception as error:
                self._speech_error = error
            finally:
                # The sentinel goes in even if recognition failed: the
                # interview still has to end, and one that hung waiting for a
                # provider that had already given up would sit open until a
                # grace window closed it.
                await queue.put(_STREAM_ENDED)

        pumping = asyncio.create_task(pump())
        loop = asyncio.get_running_loop()
        held: SpeechSignal | None = None
        flushed_by = 0.0
        try:
            while True:
                wait = self._quiet_wait_s() if held is None else max(0.0, flushed_by - loop.time())
                try:
                    heard = await asyncio.wait_for(queue.get(), wait)
                except TimeoutError:
                    # Quiet only if nothing is waiting. A loop that stalled
                    # can find the timer and the next words due together,
                    # and the timer is handled first: reporting quiet then
                    # would close an answer the candidate had already
                    # carried on with. What was heard is read instead.
                    if queue.empty():
                        if held is not None:
                            yield held
                            held = None
                        else:
                            yield None
                        continue
                    heard = queue.get_nowait()
                if heard is _STREAM_ENDED:
                    if held is not None:
                        yield held
                    return
                if isinstance(heard, SpeechSignal) and heard.kind in _EXPLICIT_ENDINGS:
                    if held is None:
                        held, flushed_by = heard, loop.time() + self._flush_s
                    continue
                if (
                    held is not None
                    and isinstance(heard, TranscriptSegment)
                    and heard.start_ms > held.at_ms
                ):
                    yield held
                    held = None
                yield heard
        finally:
            self._signals = None
            pumping.cancel()
            if self._reading is not None:
                self._reading.cancel()

    async def _told(self, signal: SpeechSignal) -> list[CandidateTurn]:
        """Fold a deliberate signal from the candidate, answering what it closed."""
        closed = self._turns.consume(signal)
        if closed is None:
            return []
        await self._boundary(closed)
        self._heard_until = None
        return [closed]

    def _speculate(self) -> None:
        """Start the next question from the open answer, if it may be started.

        At most one in flight, at most the cap per answer, and only in a
        controlled session: an uncontrolled loop has no compatible-advance
        rule to admit it. In the background, because the loop must keep
        listening; new speech cancels it.
        """
        if (
            not self._controlled
            or self._speculation is not None
            or self._tally.started >= self._speculation_cap
        ):
            return
        current = self._turns.open_answer
        if current is None:
            return
        text = current[1]
        task = asyncio.create_task(self._anticipate(text, self._turns.open_segment_ids))
        task.add_done_callback(_retrieve)
        self._tally.started += 1
        self._speculation = Speculation(text=text, task=task)

    async def _anticipate(self, text: str, segment_ids: tuple[str, ...]) -> Turn | None:
        """Decide during the pause, bound to the state the decision saw.

        The projection is read rather than refreshed: the loop owns
        self._context, and a speculative read landing after the loop's own
        refresh would roll it back to the pause. The open answer is handed to
        the interviewer as the answer to reason about and cite, which at the
        pause is not yet the projection's last closed turn.
        """
        context = await self._controller.context()
        prompted = {
            **context,
            "last_candidate_turn": {"text": text, "segment_ids": list(segment_ids)},
        }
        turn = await cast(Anticipates, self._interviewer).anticipate(text, prompted)
        if turn is None:
            return None
        return replace(
            turn,
            binding={
                "connection_epoch": context.get("connection_epoch", 0),
                "based_on_cursor": context.get("based_on_cursor", 0),
                "expected_state_digest": context.get("expected_state_digest", ""),
            },
        )

    def _discard_speculation(self) -> None:
        """Throw away the question in flight, counting it."""
        speculation, self._speculation = self._speculation, None
        if speculation is not None:
            speculation.task.cancel()
            self._tally.discarded += 1

    async def _speculative_reply(self, answer: CandidateTurn) -> bool:
        """Reply with the question started during the pause, if it is usable.

        Usable means the answer closed with exactly the words it was started
        from, it produced a plain question, and Go admitted it under the
        compatible-advance rule. Answers whether anything was said; False
        sends the caller down today's path, which decides after the answer.
        """
        speculation, self._speculation = self._speculation, None
        if speculation is None:
            return False
        if speculation.text != answer.text:
            speculation.task.cancel()
            self._tally.discarded += 1
            return False
        started = self._clock.now_ms()
        try:
            turn = await speculation.task
        except Exception:
            turn = None
        self._lap("model", started)
        if turn is None or turn.action not in SPECULABLE_ACTIONS:
            self._tally.discarded += 1
            return False
        outcome = await self._propose(replace(turn, answers_turn_digest=turn_digest(answer.text)))
        directive = outcome.get("directive")
        if not isinstance(directive, dict):
            # Refused, stale or otherwise. Never reconsidered from here: the
            # ordinary path decides again against the state as it now is.
            self._tally.refused = True
            return False
        self._tally.hit = True
        cast(Anticipates, self._interviewer).answered(answer.text)
        await self._say(turn, directive)
        return True

    def _take_speculation_facts(self) -> dict[str, object]:
        """The tally's boundary line, posted once.

        A second boundary for the same answer, a disclosure given before the
        reply, must not repeat it.
        """
        facts = self._tally.facts()
        if facts:
            self._tally = SpeculationTally()
        return facts

    def _still_speaking(self, activity: SpeechActivity) -> list[CandidateTurn]:
        """Note that the candidate is talking, though nothing is final yet.

        Nothing is recorded, because interim text is a guess the final
        replaces. It moves the moment silence is measured from, and closes
        nothing.
        """
        self._turns.consume(SpeechSignal(kind=SPEECH_ACTIVITY, at_ms=activity.at_ms))
        return []

    async def _quiet(self) -> list[CandidateTurn]:
        """Fold a moment of silence, answering the answer it ended.

        Measured on the room clock, so the silence recorded against the turn
        is the silence the transcript shows rather than however long this
        process happened to wait.
        """
        closed = self._turns.consume(SpeechSignal(kind=SILENCE, at_ms=self._clock.now_ms()))
        if closed is None:
            return []
        await self._boundary(closed)
        self._heard_until = None
        return [closed]

    async def _hear(self, heard: TranscriptSegment) -> list[CandidateTurn]:
        """Record one recognition and answer the turns it completed.

        Usually none or one. Two is possible and is why this is a list rather
        than an optional: a long pause can close the previous answer while the
        recognition that revealed it starts one which immediately runs past
        the length policy. Returning only the first would leave a whole answer
        recorded and never responded to.

        The segment always lands, because the transcript is the record of what
        was said and a fragment held back to see whether more is coming is a
        fragment missing from it if the connection drops. What waits is the
        boundary, which is a claim about the answer being over.

        Silence is derived from the segment's own timestamps rather than
        measured here, which is the same rule the server folds by: a gap
        between the last thing heard and the start of this one is quiet the
        candidate spent not speaking, whatever the wall clock did in between.
        """
        event = _event("transcript.segment.final", segment_payload(heard))
        await self._post([event])

        closed: list[CandidateTurn] = []

        # A pause long enough to end an answer ends it; a pause inside one
        # does not. Fed before the segment, so the answer it closes is the
        # previous one rather than the one starting now.
        gap = self._heard_until is not None and heard.start_ms > self._heard_until
        if gap:
            silence = SpeechSignal(kind=SILENCE, at_ms=heard.start_ms)
            if previous := self._turns.consume(silence):
                closed.append(previous)

        # The recognition itself, which can also close a turn: an answer that
        # runs past its maximum does so while somebody is still speaking, so
        # this return is not always empty and dropping it would lose the whole
        # answer a length policy had just ended.
        truncated = self._turns.consume(
            SpeechSignal(
                kind=FINAL_SEGMENT,
                # The id the timeline assigned this segment, so the turn's
                # citations resolve to rows evaluation can read. A separately
                # generated id would name nothing.
                segment_id=str(event["event_id"]),
                text=heard.text,
                start_ms=heard.start_ms,
                end_ms=heard.end_ms,
                confidence=heard.confidence,
            )
        )
        self._heard_until = heard.end_ms
        if truncated is not None:
            closed.append(truncated)
        self._note_resumption(heard.start_ms)
        self._read_answer()

        for turn in closed:
            await self._boundary(turn)
        return closed

    def _quiet_wait_s(self) -> float:
        """How long to wait for a recognition before reporting quiet.

        Until the moment silence could next close the open answer: the last
        speech plus the tolerance, or the floor after a confident reading.
        Waiting a fixed tolerance from whenever the loop began waiting
        counted the recogniser's lateness as silence, and a wait that ended
        just short of the deadline cost a whole second tolerance, so answers
        closed anywhere from one to two tolerances after the candidate
        stopped.

        Never longer than the tolerance, because the deadline is on the
        recogniser's timestamps and the wait on the room clock; where they
        disagree, waiting for the deadline could leave a candidate in silence
        longer than the loop ever did. With nothing that silence could close,
        the tolerance, as it always was.
        """
        if not self._turns.awaits_silence:
            return self._quiet_after_s
        remaining = self._turns.quiet_deadline_ms - self._clock.now_ms()
        return min(max(remaining, _QUIET_POLL_MS) / 1_000, self._quiet_after_s)

    def _read_answer(self) -> None:
        """Ask the classifier about the open answer as it now stands.

        In the background, because the loop must keep listening: the reading
        is about the pause that follows, and arrives through the same queue
        as everything else heard. A reading still in flight is of words that
        have since grown, so it is cancelled rather than awaited.
        """
        current = self._turns.open_answer
        if self._end_of_turn is None or self._signals is None or current is None:
            return
        if self._reading is not None:
            self._reading.cancel()
        self._reading = asyncio.create_task(self._judge(*current, self._signals))

    async def _judge(self, segment_id: str, text: str, queue: asyncio.Queue[Heard]) -> None:
        """One reading, delivered as a signal. A failure only loses the early close."""
        assert self._end_of_turn is not None
        try:
            probability = await self._end_of_turn.completion(text)
        except Exception:
            logger.warning("the end-of-turn classifier failed; silence closes this answer")
            return
        await queue.put(
            SpeechSignal(kind=END_OF_TURN_ESTIMATE, segment_id=segment_id, confidence=probability)
        )

    def _note_resumption(self, started_ms: int) -> None:
        """Mark an answer that began before the reply to an early close ended."""
        if self._replied_until is None:
            return
        self._resumed = started_ms < self._replied_until
        self._replied_until = None

    def _replied(self, answer: CandidateTurn) -> None:
        """Note when the reply to an answer closed early finished."""
        if answer.completion_kind == BY_SEMANTIC:
            self._replied_until = self._clock.now_ms()

    def _semantic_facts(self, turn: CandidateTurn) -> dict[str, object]:
        """What the semantic close did to this answer, present only when true.

        Absent rather than false, so a session without the classifier posts
        exactly the boundary it always did.
        """
        facts: dict[str, object] = {}
        if self._resumed:
            facts["resumed_after_semantic_close"] = True
            self._resumed = False
        if turn.shadow_would_close:
            facts["shadow_would_close"] = True
        if turn.shadow_resumed:
            facts["shadow_resumed"] = True
        return facts

    async def _boundary(self, turn: CandidateTurn) -> None:
        """Record that the candidate's answer ended, and why.

        One boundary per answer rather than one per recognition. The server
        assembles turns from these, so a boundary after every fragment
        collapsed its assembler as thoroughly as it collapsed this one: the
        chunking-invariance the fold is tested for held only for event streams
        the agent never actually produced.

        The answer closed now, so this is where its reply's timing starts.
        """
        closed_at = self._clock.now_ms()
        ack = await self._post(
            [
                _event(
                    "turn.boundary",
                    {
                        "speaker": "candidate",
                        # Why the answer ended, which a reviewer needs and
                        # cannot recover from the offsets: finishing and being
                        # cut off by a length policy look identical there.
                        "completion_kind": turn.completion_kind,
                        "segment_ids": list(turn.segment_ids),
                        "pacing_version": turn.pacing_version,
                        "effective_silence_ms": turn.effective_silence_ms,
                        **self._semantic_facts(turn),
                    },
                )
            ],
            return_context=self._controlled,
        )
        # The context after this boundary folded, when the platform sent it
        # (ICT-17): the read the reply would otherwise make next.
        returned = ack.get("context") if isinstance(ack, dict) else None
        if isinstance(returned, dict) and returned:
            self._boundary_context = cast(dict[str, object], dict(returned))
        timing = _TurnTiming(
            closed_at_ms=closed_at,
            speech_end_ms=turn.end_ms,
            closed_by=_CLOSED_BY.get(turn.completion_kind, turn.completion_kind),
        )
        timing.add("answer_closed_to_boundary", self._clock.now_ms() - closed_at)
        self._timing = timing

    async def _post(
        self, events: list[dict[str, object]], *, return_context: bool = False
    ) -> dict[str, object] | None:
        """Post to the timeline. Any post makes a held boundary context stale."""
        self._boundary_context = None
        if return_context:
            return await self._timeline.post(events, return_context=True)
        return await self._timeline.post(events)

    def _lap(self, step: str, started_ms: int) -> None:
        """Charge the time since started_ms to one step of the pending reply."""
        if self._timing is not None:
            self._timing.add(step, self._clock.now_ms() - started_ms)

    async def _propose(self, turn: Turn) -> dict[str, object]:
        """Submit a proposal, timing the round trip to Go (ICT-16)."""
        started = self._clock.now_ms()
        outcome = await self._controller.propose(self._proposal(turn), claim_for_speech=True)
        self._lap("propose", started)
        directive = outcome.get("directive")
        if isinstance(directive, dict) and isinstance(outcome.get("claimed"), bool):
            # Carried on the directive, because that is what reaches _say.
            outcome = {**outcome, "directive": {**directive, "claimed": outcome["claimed"]}}
        return outcome

    async def _decide(self, candidate_said: str) -> Turn | None:
        """Ask the interviewer for the next turn, timing the model (ICT-16)."""
        started = self._clock.now_ms()
        decided = await self._interviewer.next_question(candidate_said)
        self._lap("model", started)
        return decided

    async def run(self) -> None:
        """Speak the opening, then alternate: hear an answer, ask the next question.

        An answer, not a fragment. Recognisers finalize mid-sentence, and a
        loop that asked the model after each one asked it to respond to half a
        thought: the candidate says "we migrated the payments service", draws
        breath, and the interviewer follows up on a noun phrase. Assembly is
        what turns recognitions into the answer somebody actually gave, and it
        has to happen here, because by the time the server folds the same
        turns the question has been asked.

        However the loop leaves - the interviewer deciding it is finished, the
        candidate's audio ending - the platform is asked to seal exactly once
        (ICT-10). This used to return and stop, so an interview the
        interviewer had finished with sat in progress until a grace window or
        a timeout closed it, and the record then said the candidate had
        abandoned an interview they had completed.
        """
        try:
            await self._converse()
        except InterviewerUnavailableError:
            logger.exception("the interviewer can decide nothing more; ending the interview")
            self._failed = True
        except Exception:
            # Recognition, speech or the platform failing mid-interview. The
            # candidate is still in the room and the record has to say this
            # interview broke, not that it finished.
            logger.exception("the interview could not continue")
            self._failed = True
        finally:
            # Nothing generated for an answer nobody will close is wanted, and
            # a task left pending outlives the conversation that started it.
            self._discard_speculation()
            # In a finally block because an interview left by an exception is
            # still an interview that has ended, and one sealed by the server
            # says what happened where one abandoned mid-flight does not. The
            # server is idempotent, so a seal another ending already performed
            # converges rather than conflicting.
            await self._end_once()

    async def _converse(self) -> None:
        """The interview itself; run() decides how it ended."""
        await self._note_reconstruction()
        entry, answered = self._take_up()
        if entry == _ENTER_NOTHING:
            return
        if not await self._resume_owed_speech():
            if entry == _ENTER_OPENING:
                if self._controlled:
                    await self._give_owed_disclosures()
                opening = await self._interviewer.opening()
                await self._offer(self._bound(opening))
            elif entry == _ENTER_ANSWERING:
                # The candidate finished and is waiting. Asked now,
                # against the session as it stands, rather than after
                # they say something more to prompt it.
                await self._refresh_context()
                turn = await self._decide(answered)
                if turn is None:
                    return
                await self._offer(self._bound(turn))
        if self._ended or self._ran_out_of_time():
            await self._end_once()
            return

        async for heard in self._listen():
            # New speech makes a question started during the pause stale:
            # it answers words the candidate has not finished with.
            if isinstance(heard, SpeechActivity | TranscriptSegment):
                self._discard_speculation()
            # An empty answer list is mid-answer: the candidate is still
            # speaking, and asking now is what this mechanism exists to
            # stop.
            if isinstance(heard, SpeechActivity):
                answers = self._still_speaking(heard)
            elif isinstance(heard, SpeechSignal):
                answers = await self._told(heard)
            elif heard is None:
                answers = await self._quiet()
            else:
                answers = await self._hear(heard)
                if not answers:
                    # A recognition that left the answer open is the
                    # recogniser marking a pause: the moment to start.
                    self._speculate()
            for answer in answers:
                if not await self._speculative_reply(answer):
                    if self._controlled:
                        await self._refresh_context()
                    turn = await self._decide(answer.text)
                    if turn is None:
                        return
                    await self._offer(self._bound(turn))
                self._tally = SpeculationTally()
                self._replied(answer)
                if self._ended or self._ran_out_of_time():
                    return

        # The audio ended. Whatever was still open is the last thing they
        # said and belongs in the record; nothing is asked after it,
        # because there is nobody left to hear the question.
        if final := self._turns.close():
            await self._boundary(final)
        # Ended by the recogniser failing rather than by the candidate
        # leaving. Raised here, after their last words are recorded, so
        # the answer they were giving is in the record and the seal says
        # the interview broke.
        if self._speech_error is not None:
            raise self._speech_error

    async def _end_once(self) -> None:
        """Ask the platform to seal, at most once for this conversation.

        A second request would converge server-side, but sending one means the
        agent does not know whether it has ended the interview, and not
        knowing is the state where it starts speaking into a sealed session.
        """
        if self._ended:
            return
        if self._controlled and not self._failed:
            # Every ending owes the closing disclosure, not only the deadline.
            # Sealing is not a proposal, so the validator that refuses
            # end_session while a disclosure is owed never sees it: when the
            # interviewer simply finished (a retake's one answer landing, or
            # a model reaching its cap) the seal went straight through and the
            # candidate was assessed without being told so. Past the ceiling
            # it is the one thing besides ending the controller admits, and
            # the platform's own timer, which seals without proposing, cannot
            # say the words for us. Skipped only when the interview broke,
            # where the voice that would say them is what failed.
            await self._give_owed_disclosures(due_now_only=False)
        self._ended = True
        if self._out_of_time:
            reason = "deadline"
        elif self._failed:
            reason = "provider_failure"
        else:
            reason = self._ending
        await self._timeline.end(reason)

    async def _give_owed_disclosures(self, *, due_now_only: bool = True) -> bool:
        """Deliver the disclosures owed at this moment, verbatim.

        Answers whether anything was given. Each is proposed as its own
        action with the pinned words and the obligation's id, so the
        controller accepts it as the approved sentence rather than as
        something a model composed. Speaking goes through the same directive
        path as everything else: a disclosure is authorized, claimed and
        recorded like any utterance, which is what makes "the candidate was
        told" a fact in the record and not a prompt's intention.

        Obligations say when they are due and that is honoured here. The
        stage the interview is in owes its disclosure now, and a question
        refused OBLIGATION_OWED is waiting on exactly that one. The closing
        stage's is due before the ending, which is a promise about the whole
        interview rather than permission to give it at the start.

        Giving everything at the first opportunity read "may be given at any
        point" as "give now" and proposed the closing disclosure in the
        opening. A candidate mid-answer is PhaseListening, which admits
        nothing but waiting, so it was refused, and the refusal landed on the
        retry that a real disclosure had just unblocked. The interview said
        one thing and then stopped.

        The ending passes due_now_only=False, because there the rest are due.
        """
        await self._refresh_context()
        owed = self._context.get("obligations_owed")
        if not isinstance(owed, list) or not owed:
            return False
        given = False
        for obligation in owed:
            if not isinstance(obligation, dict):
                continue
            if due_now_only and obligation.get("due", "now") != "now":
                continue
            text = str(obligation.get("text", ""))
            identifier = str(obligation.get("id", ""))
            if not text or not identifier:
                continue
            disclosure = Turn(
                text=text,
                latency_ms=0,
                model_version="pinned",
                action=ACTION_GIVE_DISCLOSURE,
                reason_code="REQUIRED_DISCLOSURE",
                obligation_id=identifier,
            )
            authorized = await self._authorize(disclosure)
            if authorized is None:
                continue
            await self._say(*authorized)
            given = True
            await self._refresh_context()
        return given

    def _ran_out_of_time(self) -> bool:
        """Whether a refusal has said the interview is over.

        A method rather than the attribute read directly, because the flag is
        set inside _authorize and a type checker reading the loop cannot see
        that; it narrows the attribute to its initial False and reports the
        ending as unreachable, which is the opposite of the truth.
        """
        return self._out_of_time

    async def _note_reconstruction(self) -> None:
        """Record that this worker joined a session with state to rebuild.

        Criterion 20 counts reconstructions, and the only party that knows
        one happened is the agent at the moment it happens: the server sees
        a projection read like any other. A cursor above zero at join is the
        definition - something was already folded before this process
        existed - and the fact is posted before anything is spoken so a
        worker that dies again a moment later still left the count.
        """
        if not self._controlled:
            return
        cursor = self._context.get("based_on_cursor")
        if isinstance(cursor, int) and cursor > 0:
            await self._post([_event("agent.resumed", {"cursor": cursor})])

    def _take_up(self) -> tuple[str, str]:
        """Decide how to enter the interview, restoring what it already holds.

        Answers the entry, and for _ENTER_ANSWERING the answer to respond to.

        A worker that joins a session already under way has no history of its
        own. It used to recognise one kind of unfinished business, a directive
        it owed, and otherwise opened: a candidate ten minutes in was greeted
        and asked the first question again by a model that had never heard
        their answers. The projection's conversation is the exchange as it was
        heard, and where it ends is where the interview is:

        - nothing said yet, or only a disclosure: the interview still needs
          opening;
        - the interviewer spoke last: the candidate is thinking or answering,
          so listen;
        - an answer still open: the candidate was part way through it, so it
          is reopened in the assembler and they carry on;
        - an answer closed: they finished and are waiting, so answer it now.

        A session that is ending is not taken up at all. Uncontrolled
        sessions have no projection and open as they always did.
        """
        if not self._controlled:
            return _ENTER_OPENING, ""
        phase = str(self._context.get("phase", ""))
        if phase == "ending":
            return _ENTER_NOTHING, ""
        raw = self._context.get("conversation")
        conversation = [e for e in raw if isinstance(e, dict)] if isinstance(raw, list) else []
        if phase == "awaiting_opening" or not conversation:
            return _ENTER_OPENING, ""

        last = conversation[-1]
        if last.get("speaker") != "candidate":
            self._interviewer.restore(conversation)
            return _ENTER_LISTENING, ""

        # The last answer is the loop's to finish or respond to, so the
        # history handed over stops before it. Restoring it as well would
        # put it in front of the model twice.
        self._interviewer.restore(conversation[:-1])
        if last.get("open"):
            raw_ids = last.get("segment_ids")
            self._turns.resume(
                [str(i) for i in raw_ids] if isinstance(raw_ids, list) else [],
                str(last.get("text", "")),
                int(cast(int, last.get("start_ms", 0)) or 0),
                self._clock.now_ms(),
            )
            return _ENTER_LISTENING, ""
        return _ENTER_ANSWERING, str(last.get("text", ""))

    async def _resume_owed_speech(self) -> bool:
        """Speak the directive a previous worker left owed, if there is one.

        Answers whether this conversation is resuming rather than starting,
        in which case the model is not asked for an opening: the interview
        already has one, and asking again would either repeat a question the
        candidate heard or skip the one they were waiting for.

        The claim inside _say is what makes this safe against a worker that
        is still alive. A directive already being spoken cannot be claimed,
        so this one stays silent rather than starting a second copy of the
        question over the first - and still does not ask for an opening,
        because an interview somebody else is running is not one to open.
        """
        if not self._controlled:
            return False
        owed = self._context.get("pending_directive")
        if not isinstance(owed, dict) or not owed.get("directive_id"):
            return False
        turn = Turn(
            text=str(owed.get("content", "")),
            latency_ms=0,
            model_version="resumed",
            action=str(owed.get("action", "ask_question")),
        )
        await self._say(turn, owed)
        return True


def _retrieve(task: asyncio.Task[Turn | None]) -> None:
    """Read a finished speculation's error so it is never reported unread.

    A speculation thrown away after it failed is still a task whose exception
    nobody awaited, and asyncio logs those as bugs at shutdown.
    """
    if not task.cancelled():
        task.exception()
