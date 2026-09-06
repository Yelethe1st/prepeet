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

import logging
import uuid
from dataclasses import replace
from datetime import UTC, datetime
from typing import cast

from prepeet_ai.agent.clock import RoomClock
from prepeet_ai.agent.ports import (
    ControllerTimeline,
    Interviewer,
    SpeechToText,
    Spoken,
    TextToSpeech,
    Timeline,
    TranscriptSegment,
    TranscriptWord,
    Turn,
)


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
        "words": [
            {
                "w": word.text,
                "start_ms": word.start_ms,
                "end_ms": word.end_ms,
                "confidence": word.confidence,
            }
            for word in segment.words
        ],
    }


logger = logging.getLogger(__name__)

PROPOSAL_SCHEMA_VERSION = "action-proposal-2"
"""The proposal shape Go validates. Versioned, because a model prompted
against one shape and judged against another is being tested on something it
was never given."""

RESULT_STALE = "refused_stale_recompute"
"""The one refusal that asks the agent to do something rather than to stop.
Go separates recomputable from terminal precisely so this branch exists: the
model was not wrong, the world moved while it was thinking."""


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
    ) -> None:
        """Wire the ports for one room."""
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
        # Whether this conversation has asked the platform to seal. One
        # interview has one ending, and an agent that does not know whether
        # it has ended the interview is one that may speak into a sealed one.
        self._ended = False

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
        fetched = await self._controller.context()
        if fetched:
            self._context = dict(fetched)

    def _proposal(self, turn: Turn) -> dict[str, object]:
        """The typed proposal for this turn, bound to the current projection."""
        return {
            "schema_version": PROPOSAL_SCHEMA_VERSION,
            "proposal_id": str(uuid.uuid4()),
            "connection_epoch": self._context.get("connection_epoch", 0),
            "based_on_cursor": self._context.get("based_on_cursor", 0),
            "expected_state_digest": self._context.get("expected_state_digest", ""),
            "action": turn.action,
            "stage_id": self._context.get("stage_id", ""),
            "content": turn.text,
            "reason_code": turn.reason_code,
            "source_segment_ids": list(turn.source_segment_ids),
            # The reading that justified this question travels with it.
            # A proposal arriving without the interpretation behind it is
            # one Go cannot bound by its uncertainty, so a model unsure
            # what it heard could follow up as though it were certain.
            **({"interpretation": turn.interpretation} if turn.interpretation else {}),
            "model_provenance": {
                "route": "interviewer-primary",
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

    async def _authorize(self, turn: Turn) -> dict[str, object] | None:
        """Submit the turn as a proposal and answer the directive, if any.

        None means refused, and the caller must not speak. Callers check
        _controlled first, so None is never confused with "no controller".

        A model's reply is a suggestion until Go has validated it against the
        state it was computed from and committed a record of what the
        interviewer may say. The alternative is treating plain text as a
        command, which is a control signal a model can emit by accident into
        a live interview.

        A stale refusal is answered by doing what it asks: reading the state
        again and proposing against that. Resubmitting the same words is
        sound here because of what can and cannot move the fold during this
        call - the agent's own segments and boundaries are posted after a
        directive is accepted, and the candidate's are posted by the loop
        that called this, so neither is in flight. What remains is a pause, a
        reconnect or another worker, none of which changes what there is to
        ask. A second stale refusal means the session is moving faster than
        the agent can propose into, and silence is then the honest outcome
        rather than a third guess.
        """
        await self._refresh_context()
        outcome = await self._controller.propose(self._proposal(turn))
        directive = outcome.get("directive")
        if isinstance(directive, dict):
            return directive

        if outcome.get("result") == RESULT_STALE:
            await self._refresh_context()
            outcome = await self._controller.propose(self._proposal(turn))
            directive = outcome.get("directive")
            if isinstance(directive, dict):
                return directive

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
            await self._say(turn)
            return
        directive = await self._authorize(turn)
        if directive is None:
            # Refused. Silence is the correct outcome: the fallback for a
            # refusal is a different proposal, not the refused words spoken
            # anyway.
            return
        await self._say(turn, directive)

    async def _say(self, turn: Turn, directive: dict[str, object] | None = None) -> None:
        # An accepted directive is the authorization, so its content is what
        # is spoken. Speaking the model's own words instead would say
        # something that had been validated and then edited.
        if directive is not None:
            authorized = str(directive.get("content") or turn.text)
            turn = replace(turn, text=authorized)
        directive_id = str(directive.get("directive_id")) if directive else ""
        if directive_id:
            claim = await self._controller.report_speech(directive_id, "started")
            if claim.get("claimed") is False:
                # Another worker has it. Speaking anyway is how a candidate
                # hears the same question twice.
                return

        start_ms = self._clock.now_ms()
        spoken = await self._tts.speak(turn.text)
        # ICT-11: the transcript carries what the candidate heard, not what
        # the interviewer was authorized to say. An adapter that cannot be
        # interrupted answers a duration and everything below is unchanged.
        heard, duration_ms, interrupted = _heard(turn.text, spoken)
        segment = spoken_segment(heard, start_ms, duration_ms)
        await self._timeline.post(
            [
                _event("transcript.segment.final", segment_payload(segment)),
                # The measured decision latency rides the boundary: the
                # budget in ADR-0012 is checked against stored numbers.
                _event(
                    "turn.boundary",
                    {
                        "speaker": "interviewer",
                        "latency_ms": turn.latency_ms,
                        "model_version": turn.model_version,
                        # The difference between what was authorized and what
                        # was heard, so a reviewer sees an interruption rather
                        # than inferring one from a short question.
                        "interrupted": interrupted,
                        "authorized_text": turn.text if interrupted else "",
                    },
                ),
            ]
        )
        if directive_id:
            await self._controller.report_speech(
                directive_id, "interrupted" if interrupted else "completed", heard
            )

    async def run(self) -> None:
        """Speak the opening, then alternate: hear an answer, ask the next question.

        However the loop leaves - the interviewer deciding it is finished, the
        candidate's audio ending - the platform is asked to seal exactly once
        (ICT-10). This used to return and stop, so an interview the
        interviewer had finished with sat in progress until a grace window or
        a timeout closed it, and the record then said the candidate had
        abandoned an interview they had completed.
        """
        try:
            opening = await self._interviewer.opening()
            await self._offer(opening)

            async for heard in self._stt.segments():
                await self._timeline.post(
                    [
                        _event("transcript.segment.final", segment_payload(heard)),
                        _event("turn.boundary", {"speaker": "candidate"}),
                    ]
                )
                turn = await self._interviewer.next_question(heard.text)
                if turn is None:
                    return
                await self._offer(turn)
        finally:
            # In a finally block because an interview left by an exception is
            # still an interview that has ended, and one sealed by the server
            # says what happened where one abandoned mid-flight does not. The
            # server is idempotent, so a seal another ending already performed
            # converges rather than conflicting.
            await self._end_once()

    async def _end_once(self) -> None:
        """Ask the platform to seal, at most once for this conversation.

        A second request would converge server-side, but sending one means the
        agent does not know whether it has ended the interview, and not
        knowing is the state where it starts speaking into a sealed session.
        """
        if self._ended:
            return
        self._ended = True
        await self._timeline.end("interviewer")
