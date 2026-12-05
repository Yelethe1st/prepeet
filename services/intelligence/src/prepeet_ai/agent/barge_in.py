"""Letting the candidate interrupt, and recording what they actually heard.

The rules are Go's. It resolves the accommodation, it holds the record, and
`interview.DecideBargeIn` is the definition; this is a mirror of it. The mirror
exists because the decision runs once per audio frame while the interviewer is
speaking, and a round trip to Go per frame is not an interruption, it is a
delay.

A mirror drifts. This one is held in step by
`packages/contracts/interaction/barge-in-decisions.json`, which Go generates
from the real function and `tests/test_barge_in.py` asserts against case by
case, reasons included. A threshold changed on one side is a red test rather
than a candidate who gets interrupted anyway.

What the agent owns is the consequence: stopping the audio, and measuring how
much of the utterance reached the candidate. The measurement is the part with
somebody in it. A question cut halfway and recorded in full shows a candidate
answering something nobody finished asking, and every reader afterwards takes
the answer as a response to the whole thing.
"""

from __future__ import annotations

import time
from collections.abc import AsyncIterator, Awaitable, Callable
from dataclasses import dataclass
from typing import Protocol

from prepeet_ai.agent.ports import Spoken

# The modes, spelled as Go spells them on the wire.
STOP = "stop"
DUCK = "duck"
DISABLED = "disabled"


def _numbers(document: dict[str, object], keys: tuple[str, ...]) -> tuple[float, ...] | None:
    """Every named value as a number, or None if any one of them is not.

    All or nothing, because a policy half-read is a policy applying some
    operator's thresholds and some of this function's guesses, and nobody
    could say afterwards which was which.
    """
    read: list[float] = []
    for key in keys:
        value = document.get(key)
        # bool is an int in Python, and a threshold of True is not a threshold.
        if isinstance(value, bool) or not isinstance(value, int | float):
            return None
        read.append(float(value))
    return tuple(read)


@dataclass(frozen=True)
class BargeInPolicy:
    """When and how the candidate may cut the interviewer off.

    Never constructed from judgement about how this candidate speaks. It comes
    from the controller's projection, which resolved it from the persona and
    any accommodation, and the agent's job is to apply it exactly.
    """

    version: str
    mode: str
    minimum_speech_ms: int
    minimum_energy: float
    protected_opening_ms: int
    from_accommodation: bool

    @classmethod
    def disabled(cls) -> BargeInPolicy:
        """The policy for a session nobody decided interruption for."""
        return cls(
            version="",
            mode=DISABLED,
            minimum_speech_ms=0,
            minimum_energy=0.0,
            protected_opening_ms=0,
            from_accommodation=False,
        )

    @classmethod
    def from_wire(cls, document: dict[str, object]) -> BargeInPolicy:
        """Read a policy from its JSON form, or refuse to arm on a bad one.

        A threshold that is not a number is not a zero. Coercing it to one
        produces a policy that is armed and fires on the first sound the
        microphone hears, so the candidate is cut off constantly and the
        record says a policy was applied. An unreadable policy is nobody's
        decision in exactly the way an absent one is, and lands in the same
        place: disabled, with push-to-talk still working.
        """
        thresholds = _numbers(
            document, ("minimum_speech_ms", "minimum_energy", "protected_opening_ms")
        )
        if thresholds is None:
            return cls.disabled()
        speech, energy, opening = thresholds
        return cls(
            version=str(document.get("version", "")),
            mode=str(document.get("mode", DISABLED)),
            minimum_speech_ms=int(speech),
            minimum_energy=energy,
            protected_opening_ms=int(opening),
            from_accommodation=bool(document.get("from_accommodation", False)),
        )

    @classmethod
    def from_context(cls, context: dict[str, object]) -> BargeInPolicy:
        """Read the policy out of the controller's projection.

        A projection carrying none leaves interruption switched off rather than
        guessing at thresholds. Nobody decided this session's interruption
        behaviour, and inventing numbers would be the false-cutoff problem
        arriving through the back door: the candidate would hear the
        interviewer stop repeatedly with no way to find out why.

        Switching it off is only safe because push-to-talk outranks the mode.
        Without that this default would leave somebody with no way at all to
        stop the interviewer.
        """
        carried = context.get("barge_in")
        if not isinstance(carried, dict) or not carried.get("version"):
            return cls.disabled()
        return cls.from_wire(carried)

    def with_mode(self, mode: str, from_accommodation: bool = False) -> BargeInPolicy:
        """The same thresholds under a different mode.

        For a caller that has a policy and needs to reason about what a
        different mode would do with it. Never used to change a live session's
        policy: that is the controller's to resolve, and an agent that could
        edit its own interruption rules could edit away an accommodation.
        """
        return BargeInPolicy(
            version=self.version,
            mode=mode,
            minimum_speech_ms=self.minimum_speech_ms,
            minimum_energy=self.minimum_energy,
            protected_opening_ms=self.protected_opening_ms,
            from_accommodation=from_accommodation,
        )


@dataclass(frozen=True)
class SpeechObservation:
    """What the agent measured about the candidate's audio.

    Measured here and never sent anywhere: it is a stream of guesses about a
    microphone, and only the decision it produced is worth keeping.
    """

    spoken_for_ms: int = 0
    energy: float = 0.0
    interviewer_speaking_for_ms: int = 0
    push_to_talk: bool = False


@dataclass(frozen=True)
class BargeInDecision:
    """What to do, and why.

    The reason never reaches the candidate. It is for the record and for the
    person months later asking why an interview behaved as it did.
    """

    interrupt: bool
    action: str
    reason: str
    policy_version: str


def decide(policy: BargeInPolicy, observed: SpeechObservation) -> BargeInDecision:
    """Answer whether the candidate has interrupted.

    A mirror of Go's `DecideBargeIn`, in the same order, with the same prose.
    The order is the behaviour: push-to-talk is checked before the mode so that
    switching automatic interruption off never takes the deliberate kind away,
    and the protected opening is checked before the thresholds so a candidate
    finishing their previous sentence cannot cut off words they have not heard
    yet and will never know they lost.
    """
    if observed.push_to_talk:
        return BargeInDecision(
            interrupt=True,
            action=STOP,
            reason="the candidate pressed push-to-talk, which is deliberate and not a threshold",
            policy_version=policy.version,
        )

    if policy.mode == DISABLED:
        return BargeInDecision(
            interrupt=False,
            action="",
            reason="automatic interruption is switched off for this interview",
            policy_version=policy.version,
        )
    if observed.interviewer_speaking_for_ms < policy.protected_opening_ms:
        return BargeInDecision(
            interrupt=False,
            action="",
            reason=(
                f"the question's opening is protected for {policy.protected_opening_ms}ms "
                f"and it is {observed.interviewer_speaking_for_ms}ms in"
            ),
            policy_version=policy.version,
        )
    if observed.spoken_for_ms < policy.minimum_speech_ms:
        return BargeInDecision(
            interrupt=False,
            action="",
            reason=(
                f"{observed.spoken_for_ms}ms of sound is below the "
                f"{policy.minimum_speech_ms}ms that counts as speaking"
            ),
            policy_version=policy.version,
        )
    if observed.energy < policy.minimum_energy:
        return BargeInDecision(
            interrupt=False,
            action="",
            reason="the sound is too quiet to be the candidate speaking over the interviewer",
            policy_version=policy.version,
        )

    return BargeInDecision(
        interrupt=True,
        action=policy.mode,
        reason=f"{observed.spoken_for_ms}ms of speech above the threshold",
        policy_version=policy.version,
    )


# VOICING_FLOOR separates a room from a person, and nothing more.
#
# Deliberately far below any interruption threshold: it answers "is there sound
# here", and the policy answers "is that sound the candidate speaking over me".
# Keeping the two apart is what stops the meter becoming a second policy that
# nobody resolved from an accommodation and that is nevertheless the one in
# force.
VOICING_FLOOR = 0.01

# BRIDGED_SILENCE_MS is how long a quiet patch may be and still belong to the
# run around it.
#
# The gaps between words are silence. A meter that started again at every one
# of them would never accumulate enough to cross any threshold, and barge-in
# would not work while appearing to be implemented. Longer than a gap between
# words, shorter than a gap between two coughs.
BRIDGED_SILENCE_MS = 120


class SpeechMeter:
    """Turns raw candidate audio into the observation the policy judges.

    Provider-independent by construction: it reads sample amplitudes, so it
    behaves the same behind any recogniser and a provider change cannot quietly
    alter when candidates get to interrupt.

    It measures and never decides. Everything about when an interruption is
    allowed lives in the policy, which came from the controller, which resolved
    it from the accommodation. A threshold here would be a second policy in the
    only place nobody would think to look for one.
    """

    def __init__(self, bridged_silence_ms: int = BRIDGED_SILENCE_MS) -> None:
        """Start with an empty run."""
        self._bridged_silence_ms = bridged_silence_ms
        self._run_ms = 0
        self._loud_ms = 0
        self._energy_sum = 0.0
        self._quiet_ms = 0

    def heard(self, frame: bytes, sample_rate: int) -> None:
        """Fold one frame of 16-bit little-endian mono audio into the run."""
        samples = len(frame) // 2
        if samples == 0 or sample_rate <= 0:
            # A partial sample is not a quiet sample. Reading it as one would
            # report near-silence exactly when the stream is misaligned, which
            # is when predictable behaviour matters most.
            return
        duration_ms = int(samples * 1_000 / sample_rate)
        energy = _rms(frame, samples)

        if energy >= VOICING_FLOOR:
            # A quiet patch short enough to be a gap between words belongs to
            # the run it sits inside, so it is credited now that speech has
            # resumed around it.
            self._run_ms += self._quiet_ms + duration_ms
            self._quiet_ms = 0
            self._loud_ms += duration_ms
            self._energy_sum += energy * duration_ms
            return

        if self._run_ms == 0:
            return
        self._quiet_ms += duration_ms
        if self._quiet_ms > self._bridged_silence_ms:
            self.reset()

    def observation(self) -> SpeechObservation:
        """The current run, as the policy expects to receive it.

        Energy is the mean over the voiced part of this run alone. Averaging
        across a reset, or across the silence inside a run, would let a quiet
        passage drag a real interruption below the policy's floor.
        """
        mean = self._energy_sum / self._loud_ms if self._loud_ms else 0.0
        return SpeechObservation(spoken_for_ms=self._run_ms, energy=mean)

    def reset(self) -> None:
        """Forget the run.

        Called once a run has been acted on. Left in place it would cross the
        threshold instantly against whatever the interviewer says next, and the
        candidate would be unable to hear a question at all.
        """
        self._run_ms = 0
        self._loud_ms = 0
        self._energy_sum = 0.0
        self._quiet_ms = 0


def _rms(frame: bytes, samples: int) -> float:
    """Root mean square of a frame, normalised so full scale is 1.0."""
    import array

    values = array.array("h")
    values.frombytes(frame[: samples * 2])
    total = 0.0
    for value in values:
        total += float(value) * float(value)
    return float((total / samples) ** 0.5 / 32_768.0)


class AudioChunk(Protocol):
    """One synthesized fragment and the time it occupies when played."""

    duration_ms: int


Synthesize = Callable[[str], AsyncIterator[AudioChunk]]
Play = Callable[[AudioChunk], Awaitable[None]]
Attenuate = Callable[[AudioChunk, float], AudioChunk]
"""Answer the same fragment quieter, by the given factor.

Supplied by the composition root because lowering a voice means touching the
provider's own audio frames, and the interruption logic has no business
knowing their shape. Required rather than optional: ducking was a label with
no audio effect for as long as this was something a caller could forget, and
a candidate talking over an interviewer that did not get quieter is exactly
the accommodation failing silently."""

DUCK_GAIN = 0.3
"""How far the voice drops when the interviewer ducks.

Quiet enough that the candidate can hear themselves think over it, loud
enough that the question is still being asked rather than abandoned - which
is the whole difference between ducking and stopping."""


class InterviewerSpeech:
    """Speaks an utterance, stoppable by candidate audio the policy accepts.

    Satisfies the `TextToSpeech` port by answering a `Spoken`, which carries
    what played alongside what the whole utterance would have been. The
    conversation turns that difference into the transcript's text.

    One instance per room rather than per utterance: the candidate's audio is
    watched continuously and has to reach whatever is speaking now.
    """

    def __init__(
        self,
        synthesize: Synthesize,
        play: Play,
        policy: BargeInPolicy,
        attenuate: Attenuate,
        monotonic: Callable[[], float] = time.monotonic,
    ) -> None:
        """Wire synthesis, playback, the policy and the way to lower a voice.

        monotonic is injectable so a test can say exactly when first audio
        went out; production uses the process's monotonic clock.
        """
        self._monotonic = monotonic
        self._synthesize = synthesize
        self._play = play
        self._policy = policy
        self._attenuate = attenuate
        self._stop = False
        self._duck = False
        self._played_ms = 0
        self._ducked_ms = 0
        # Every decision this utterance produced, in order. Kept so the caller
        # can record why speech stopped, or why it did not stop when the
        # candidate clearly spoke.
        self.decisions: list[BargeInDecision] = []

    @property
    def policy(self) -> BargeInPolicy:
        """The policy in force, for a caller recording what ran."""
        return self._policy

    @property
    def ducked_ms(self) -> int:
        """How much of this utterance the candidate heard at reduced volume.

        A number rather than a flag, because "the policy decided to duck" and
        "the candidate actually heard a quieter voice" are different claims and
        only the second one is the accommodation working.
        """
        return self._ducked_ms

    @property
    def heard_ms(self) -> int:
        """How much of the current utterance has reached the candidate.

        Credited when a chunk finishes playing rather than when it is handed
        to the output, because a fragment still in flight is one the candidate
        has not heard yet. It is what the protected opening is measured in.
        """
        return self._played_ms

    def heard_candidate(self, spoken_for_ms: int, energy: float) -> BargeInDecision:
        """Offer an observation of the candidate's audio to the policy.

        Answers the decision either way. A refusal is as much a fact as a stop:
        a reviewer asking why an answer overlaps a question needs to see that
        the candidate spoke and that the policy chose to continue.
        """
        return self._apply(
            SpeechObservation(
                spoken_for_ms=spoken_for_ms,
                energy=energy,
                # How far in the interviewer is, is how much the candidate has
                # heard. Not elapsed time: a stall in the provider would make
                # the opening look protected while the candidate has heard
                # nothing, and somebody hearing nothing is exactly who needs to
                # interrupt.
                interviewer_speaking_for_ms=self._played_ms,
            )
        )

    def push_to_talk(self) -> BargeInDecision:
        """The candidate pressing the control, which is not a threshold."""
        return self._apply(SpeechObservation(push_to_talk=True))

    def _apply(self, observed: SpeechObservation) -> BargeInDecision:
        decision = decide(self._policy, observed)
        self.decisions.append(decision)
        # Only a stop stops. Ducking lowers the voice and keeps going, so the
        # question still gets asked, and acting on `interrupt` alone would turn
        # every ducking persona into a stopping one.
        if decision.interrupt and decision.action == STOP:
            self._stop = True
        if decision.interrupt and decision.action == DUCK:
            self._duck = True
        return decision

    async def speak(self, text: str) -> Spoken:
        """Play one utterance, answering what reached the candidate.

        After a stop, synthesis is drained without playing. That buys an exact
        denominator for what was heard: the alternative is estimating the
        utterance's full length, and an estimate that runs short would make an
        interrupted question look complete in the transcript. Draining is cheap
        because synthesis runs far faster than playback.
        """
        # A stop belongs to the utterance it stopped. Left set, it would
        # silence the next question before its first word, and from the
        # candidate's side the interview would simply stop.
        self._stop = False
        self._duck = False
        self._played_ms = 0
        self._ducked_ms = 0
        self.decisions = []

        whole_ms = 0
        started = self._monotonic()
        # When the first chunk went to playback: synthesis latency, the part
        # of the turn the candidate hears as silence after the decision.
        first_audio_ms: int | None = None
        async for chunk in self._synthesize(text):
            duration = int(getattr(chunk, "duration_ms", 0))
            whole_ms += duration
            if self._stop:
                continue
            if self._duck:
                # Ducking lasts the rest of the utterance rather than lifting
                # when the candidate pauses. Restoring mid-question would make
                # the voice wobble up and down around whatever the microphone
                # picked up, which is harder to listen through than either
                # volume on its own.
                chunk = self._attenuate(chunk, DUCK_GAIN)
                self._ducked_ms += duration
            if first_audio_ms is None:
                first_audio_ms = int((self._monotonic() - started) * 1000)
            await self._play(chunk)
            self._played_ms += duration

        return Spoken(played_ms=self._played_ms, whole_ms=whole_ms, first_audio_ms=first_audio_ms)
