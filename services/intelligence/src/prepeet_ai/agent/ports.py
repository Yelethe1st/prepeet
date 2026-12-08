"""The agent's ports: what the conversation needs, declared by the consumer.

Providers (ADR-0019) sit behind these. The contract is the platform's, not
the provider's: a transcript segment is words on the room clock with
confidence, exactly what the durable timeline stores, so an adapter is a
mapping and never a reconstruction.
"""

from __future__ import annotations

from collections.abc import AsyncIterator
from dataclasses import dataclass, field
from typing import Protocol, runtime_checkable


@dataclass(frozen=True)
class TranscriptWord:
    """One word on the room clock."""

    text: str
    start_ms: int
    end_ms: int
    confidence: float
    # Placed by estimate rather than by the provider, because it gave no
    # alignment. Delivery measures pauses from word timing, and a gap beside
    # an estimated word is not one the candidate necessarily took.
    estimated: bool = False


@dataclass(frozen=True)
class TranscriptSegment:
    """One final utterance: exact text, its span, its words."""

    speaker: str
    text: str
    start_ms: int
    end_ms: int
    confidence: float
    words: tuple[TranscriptWord, ...] = field(default_factory=tuple)


@dataclass(frozen=True)
class SpeechActivity:
    """The recogniser hearing speech it has not finalized yet.

    Nothing to record: interim text is a guess the final replaces. What it
    carries is the fact that the candidate is still talking, which a loop
    measuring silence from the last final cannot otherwise know. A long
    sentence produces no final until it ends, and without this the answer
    closed in the middle of it.
    """

    at_ms: int


class SpeechToText(Protocol):
    """Candidate speech, as it is recognised."""

    def segments(self) -> AsyncIterator[TranscriptSegment | SpeechActivity]:
        """Yield final segments on the room clock until the candidate leaves.

        Interleaved with SpeechActivity wherever the recogniser hears speech
        it has not finalized, so silence is measured from the last thing
        heard rather than the last thing finalized.
        """
        ...


@dataclass(frozen=True)
class Spoken:
    """What actually reached the candidate's ears (ICT-11).

    played_ms and whole_ms differ when the candidate interrupted, and the
    difference is what the transcript has to carry: a record showing the
    authorized text would show somebody answering a question nobody finished
    asking.
    """

    played_ms: int
    whole_ms: int
    # How long after speak() was called the first audio went to playback,
    # when the adapter can tell (ICT-16). None is unknown, never zero: a
    # speaker that cannot say must not look like one that answered instantly.
    first_audio_ms: int | None = None

    @property
    def interrupted(self) -> bool:
        """Whether the utterance was cut short."""
        return self.played_ms < self.whole_ms


class TextToSpeech(Protocol):
    """Speak one utterance, answering how long it took on the room clock."""

    async def speak(self, text: str) -> int:
        """Synthesize and play text; return the utterance's duration in ms.

        An adapter that supports interruption returns a Spoken instead, which
        carries how much of the utterance actually played. The int form stays
        because a provider with no cancellation support is still a provider
        that can run an interview, just not one that can be interrupted.
        """
        ...


class EndOfTurn(Protocol):
    """How likely the open answer is to be finished, read from its words alone.

    ICT-18 and ADR-0023. A confident reading lets silence close the answer at
    a short floor instead of the whole tolerance; it can never lengthen the
    wait or close an answer in explicit mode.

    Text in, probability out, and nothing else. The classifier never hears the
    candidate, so it cannot score an accent, a pace or a manner of speaking,
    which responsible-hiring.md forbids. That is why the signature takes a
    string rather than audio or a segment carrying timing: the restriction is
    a property of the port, not a promise of each adapter.
    """

    async def completion(self, answer: str) -> float:
        """The probability, from 0 to 1, that this answer is complete."""
        ...


@dataclass(frozen=True)
class Refusal:
    """Why the controller refused a proposal, as the interviewer is told it.

    The code alone left the model guessing at what went wrong, and a second
    refusal is silence for a candidate waiting for a question. The platform
    also explains itself and, when the refusal is about the action rather
    than its words, names what the moment would have accepted; both are
    handed on so the second decision can be one of those.
    """

    reason_code: str
    # The platform's explanation, for this decision only. Empty when it gave
    # none.
    detail: str = ""
    # What the moment would have accepted, on a phase or reading refusal.
    # Empty on every other refusal, which is not the same as nothing being
    # acceptable.
    admissible: tuple[str, ...] = ()


@dataclass(frozen=True)
class Turn:
    """What the interviewer decided to say, and how long deciding took.

    latency_ms is measured, never asserted (ADR-0012's budget is checked
    against these), and rides the turn boundary into the durable timeline.
    """

    text: str
    latency_ms: int
    # Which provider and model decided this turn, or "scripted".
    model_version: str = "scripted"
    # What the interviewer is proposing to do, and why. A turn used to be
    # text alone, which made it a control signal a model could emit by
    # accident; these are what let Go judge it as a proposal.
    action: str = "ask_question"
    reason_code: str = "NEXT_PLANNED_QUESTION"
    # The candidate's own words a follow-up is grounded in. Empty for a
    # question that opens a topic rather than probing an answer.
    source_segment_ids: tuple[str, ...] = ()
    # What the model understood of the answer it is responding to. Go
    # validates it and bounds this proposal by the uncertainty it reports, so
    # a reading the model was not confident in cannot be followed up as
    # though it were. None when no reading was asked for.
    interpretation: dict[str, object] | None = None
    # What this turn cost, as the provider reported it.
    #
    # None means nobody reported, which is a different fact from zero and must
    # stay different all the way to storage: a route that reports nothing would
    # otherwise look like the cheapest one available rather than the one nobody
    # can account for.
    #
    # None for a fallback question too, but for the opposite reason: the plan
    # supplied it and no provider was called, so there is no usage to report
    # rather than usage nobody reported. Both read as absent here and the
    # difference is recoverable from the turn's model_version, which carries
    # the fallback marker.
    input_tokens: int | None = None
    output_tokens: int | None = None
    # How much of the prompt the provider served from its cache, and wrote
    # to it (ICT-20). Counts only, None where it said nothing.
    cache_read_tokens: int | None = None
    cache_write_tokens: int | None = None
    # For give_obliged_disclosure: which required disclosure this delivers.
    # The platform holds the text to that obligation's pinned words, so the
    # words come from the projection and never from a model.
    obligation_id: str = ""
    # Which route decided this turn: the primary, or the one approved
    # equivalent the fallback ladder permits. Provenance rather than
    # control, so a session's record says which route asked each question.
    route: str = "interviewer-primary"
    # Preserve the model's plan references through to Go's coverage validator.
    topic_id: str = ""
    coverage_targets: tuple[dict[str, object], ...] = ()
    coverage_updates: tuple[dict[str, object], ...] = ()
    requested_wait_ms: int = 0
    # The state this turn was generated against: connection epoch, cursor and
    # digest. A model's turn is a decision about that state, so it is proposed
    # against it, and a stale refusal then means what it says. None for words
    # nobody generated, a pinned disclosure or a directive being resumed,
    # which are proposed against the state as it stands.
    binding: dict[str, object] | None = None
    # TurnDigest of the answer this turn responds to, as the model saw it.
    # Set only on a question generated during the pause in that answer
    # (ICT-19), which is what lets Go admit it after the answer's boundary
    # moved the cursor. Empty for every other turn.
    answers_turn_digest: str = ""


class InterviewerUnavailableError(Exception):
    """The interviewer cannot decide anything more: its provider is gone.

    Raised rather than answered as None, because None is the interview being
    complete. A model that stopped answering and was read as finished sealed
    the session as though the plan were done, and whatever it never asked
    read as the plan's choice.
    """


ROUTE_RECOVERY = "interviewer-recovery"
"""The route of a question asked because two proposals were refused (ADR-0030).

Its own route rather than the provider fallback's template route, because the
two say different things about a session: one is a provider not answering,
the other is a model answering with things it may not say. Go counts
recoveries from the route it stores with each judgement, so the rate is
monitored rather than discovered.
"""

REASON_REFUSAL_RECOVERY = "REFUSAL_RECOVERY"
"""The reason a recovery question gives for itself when proposed."""

ACTION_GIVE_DISCLOSURE = "give_obliged_disclosure"
"""The one action the agent speaks itself, never the model.

Here rather than in either module that needs it because both do: the
conversation proposes it from the projection's pinned text, and the prompt has
to leave it out of what it offers the model. A disclosure is approved words,
so a model composing or paraphrasing one is the failure the pinning exists to
prevent.
"""


class Interviewer(Protocol):
    """Decides what to say next. Scripted, or a model behind ADR-0019."""

    async def opening(self) -> Turn:
        """The first thing said in the room."""
        ...

    async def next_question(self, candidate_said: str) -> Turn | None:
        """The next question, or None when the interview is over."""
        ...

    def heard(self, text: str, action: str) -> None:
        """Be told what the candidate actually heard.

        Called after speech, with the words that reached them: the whole turn,
        or as far as it got before they interrupted. A draft is not an
        utterance. Recording every turn as it was generated put refused and
        half-spoken questions in the history as though they had been asked,
        and the next question was reasoned from an exchange that never
        happened. Disclosures are reported too, so an interviewer can decide
        for itself what to keep.
        """
        ...

    async def reconsider(self, refusal: Refusal) -> Turn | None:
        """Decide again, the last turn having been refused as `refusal` says.

        The refused turn was never heard, so nothing it said is in the
        history; the refusal is said once, for this decision, and not kept.
        None when there is nothing else to propose.
        """
        ...

    def recovery(self) -> Turn | None:
        """The plan's approved question for this moment, after two refusals (ADR-0030).

        Asked for only when the model's reconsideration was refused too. No
        model is asked: a model that guessed wrong twice has no reason to
        guess right a third time, and the candidate is waiting. On
        ROUTE_RECOVERY with REASON_REFUSAL_RECOVERY, and with a model version
        that marks it as nobody's choice. None when there is no approved
        question to ask, which leaves the moment silent.
        """
        ...

    def restore(self, conversation: list[dict[str, object]]) -> None:
        """Take up an interview another worker was running.

        Handed the projection's conversation, oldest first, as it was heard:
        each entry has a speaker, the text, the interviewer's action, and
        `open` on an answer still being given. Called once, before anything
        is asked, and only when the session is already under way. An
        interviewer that kept no history still has to advance past what was
        asked, or a restart would ask it all again.
        """
        ...

    def context_changed(self, context: dict[str, object]) -> None:
        """Take the projection as it now stands, after the session folded.

        The conversation re-reads the projection after every boundary, since
        a proposal bound to a state the session has left is refused stale. An
        interviewer that is not told goes on being prompted with the state it
        joined with: the right stage for exactly one turn, and thereafter a
        stage the session has finished, with none of the candidate's own
        evidence available to cite.

        Declared on the port rather than checked for at the call site, so an
        interviewer that needs no context says so once, in a no-op, instead of
        every caller having to ask whether this one wants telling.
        """
        ...


@runtime_checkable
class Anticipates(Protocol):
    """An interviewer that can decide during the pause in an answer (ICT-19).

    A capability rather than part of Interviewer, checked once when the
    conversation is built: a scripted interviewer decides instantly, so there
    is no latency to hide, and nothing is gained by making every interviewer
    say so. The model interviewer has it.

    The two halves exist because a speculative decision may be thrown away.
    anticipate decides from the history plus the answer so far and records
    nothing, prompted from the context it is handed rather than the one it
    holds, which the conversation may be replacing while it runs. answered
    records the answer only once a speculative question is admitted, so the
    history then reads exactly as if the question had been decided after.
    """

    async def anticipate(self, candidate_said: str, context: dict[str, object]) -> Turn | None:
        """The next question for an answer that may not be finished, or None."""
        ...

    def answered(self, candidate_said: str) -> None:
        """Record the answer a used speculation responded to."""
        ...


class Timeline(Protocol):
    """The durable timeline the agent is the source of truth for."""

    async def post(
        self, events: list[dict[str, object]], *, return_context: bool = False
    ) -> dict[str, object] | None:
        """Land a batch of control events; the server assigns sequences.

        Answers the acknowledgment, which carries the controller context after
        the fold when return_context asked for it (ICT-17). A timeline that
        answers nothing, or no context, leaves the conversation to read the
        context separately, as it always did.
        """
        ...

    async def end(self, reason: str) -> None:
        """Ask the platform to seal, naming which ending this is (ICT-10).

        The server performs the one seal, at the cursor it holds. The agent
        does not supply one because it does not have one, and asking for a
        seal at a cursor the agent guessed would leave the last thing the
        candidate said outside the record.
        """
        ...


class ControllerTimeline(Timeline, Protocol):
    """The extra surface a controlled session needs.

    Separate from Timeline because the controller rolls out per boundary, and
    a session whose platform serves no projection is still an interview
    somebody is sitting in: it runs on Timeline alone.

    Named as a protocol rather than left as three unrelated methods a
    conversation reaches for by attribute, because the implicit version is
    how `context` came to be missing from the client while every test passed.
    A client that implements two of these and not the third is a controlled
    session running with one of its guarantees quietly absent, and this
    declares the set so that absence is a type error.
    """

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Submit one typed proposal; the answer authorizes speech or refuses.

        With claim_for_speech an accepted directive is claimed in the same call
        (ICT-17) and the answer's `claimed` says whether to speak it. An answer
        without `claimed` leaves the conversation to claim separately.
        """
        ...

    async def report_speech(
        self, directive_id: str, event: str, heard_text: str = ""
    ) -> dict[str, object]:
        """Claim a directive before speaking, and report how the speech ended."""
        ...

    async def context(self) -> dict[str, object]:
        """Re-read the projection, so a proposal binds to the state as it is."""
        ...
