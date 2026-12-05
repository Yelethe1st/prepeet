"""Barge-in in the agent: the same decision Go makes, and speech that can stop.

Speech ran to completion, so interruption was impossible. That is an
accessibility failure before it is a naturalness one: somebody who needs to
stop a question and ask for it again could not, and somebody whose screen
reader was speaking over the interviewer had no way to intervene.

Two halves are tested here. The decision is Go's, mirrored, and proven
identical against the table Go generates: a threshold that drifts in one
language is a red test rather than a candidate who gets cut off anyway. The
speaker is the agent's own, and what it has to get right is the record: a
question stopped halfway has to reach the transcript as the words that
actually played, because one recorded in full shows somebody answering a
question nobody finished asking.
"""

from __future__ import annotations

import asyncio
import json
import pathlib

import pytest

from prepeet_ai.agent.barge_in import (
    BargeInPolicy,
    InterviewerSpeech,
    SpeechObservation,
    decide,
)

REPOSITORY = pathlib.Path(__file__).resolve().parents[3]
TABLE = REPOSITORY / "packages/contracts/interaction/barge-in-decisions.json"


def shared_cases() -> list[dict[str, object]]:
    """The decision table Go generates from DecideBargeIn."""
    document = json.loads(TABLE.read_text())
    return list(document["cases"])


def platform_default() -> BargeInPolicy:
    """The unaccommodated policy, read from the table rather than restated.

    Restating it here would put a third copy of every threshold in the
    repository, and a threshold with three copies is one that eventually moves
    in two of them. Go generates the table from interview.DefaultBargeInPolicy,
    so this is that function's answer arriving by file.
    """
    for case in shared_cases():
        policy = case["policy"]
        if policy["mode"] == "stop" and not policy["from_accommodation"]:
            return BargeInPolicy.from_wire(policy)
    raise AssertionError("the table has no unaccommodated stopping policy")


class TestAgreementWithGo:
    """The mirror is only worth having if it is provably a mirror."""

    def test_the_shared_table_is_present_and_populated(self) -> None:
        """A missing table would make every agreement test vacuously pass."""
        cases = shared_cases()
        assert len(cases) >= 10, "the table has shrunk; Go stopped covering cases"

    @pytest.mark.parametrize("case", shared_cases(), ids=lambda c: str(c["name"]))
    def test_every_case_decides_exactly_as_go_decides(self, case: dict) -> None:
        """Behaviour, action and reason all match, for every case Go pins."""
        policy = BargeInPolicy.from_wire(case["policy"])
        observed = SpeechObservation(
            spoken_for_ms=case["observed"]["spoken_for_ms"],
            energy=case["observed"]["energy"],
            interviewer_speaking_for_ms=case["observed"]["interviewer_speaking_for_ms"],
            push_to_talk=case["observed"]["push_to_talk"],
        )
        expected = case["expect"]

        decision = decide(policy, observed)

        assert decision.interrupt == expected["interrupt"]
        assert decision.action == expected.get("action", "")
        # The reason is pinned too, not only the boolean. It is what a reviewer
        # months later reads to find out what the system thought it heard, and
        # two interviews whose records explain the same decision differently
        # are two interviews nobody can compare.
        assert decision.reason == expected["reason"]
        assert decision.policy_version == expected["policy_version"]

    def test_the_policy_version_is_the_one_the_table_was_generated_under(self) -> None:
        """A table from an older policy would be testing rules nobody runs."""
        document = json.loads(TABLE.read_text())
        for case in document["cases"]:
            assert case["policy"]["version"] == document["policy_version"]


class TestReadingThePolicyFromTheController:
    """The policy arrives in the projection; the agent must not invent one."""

    def test_a_projection_carrying_a_policy_is_read_verbatim(self) -> None:
        """Every threshold comes across, because the agent applies all of them."""
        policy = BargeInPolicy.from_context(
            {
                "barge_in": {
                    "version": "barge-in-1",
                    "mode": "duck",
                    "minimum_speech_ms": 400,
                    "minimum_energy": 0.15,
                    "protected_opening_ms": 700,
                    "from_accommodation": True,
                }
            }
        )
        assert policy.mode == "duck"
        assert policy.minimum_speech_ms == 400
        assert policy.protected_opening_ms == 700
        assert policy.from_accommodation is True

    def test_a_projection_with_no_policy_never_interrupts(self) -> None:
        """The safe default is silence about interruption, not a guess at one.

        An uncontrolled session, or one whose projection predates this field,
        has nobody's decision about interruption behind it. Interrupting on
        invented thresholds would be the false-cutoff problem arriving through
        the back door, and the candidate would have no way to know why the
        interviewer kept stopping.
        """
        policy = BargeInPolicy.from_context({})

        assert policy.mode == "disabled"
        assert policy.from_accommodation is False
        decision = decide(
            policy,
            SpeechObservation(spoken_for_ms=9_000, energy=1.0, interviewer_speaking_for_ms=9_000),
        )
        assert decision.interrupt is False

    def test_a_policy_whose_thresholds_are_unreadable_is_not_a_zero_policy(self) -> None:
        """The dangerous shape of malformed input.

        Coercing an unreadable threshold to zero produces a policy that is
        armed and fires on the first sound the microphone picks up, which is
        strictly worse than the missing-policy case that this class already
        defends: the candidate hears the interviewer stop constantly, and the
        record says a policy was applied. An unreadable policy is nobody's
        decision, exactly like an absent one, and lands in the same place.
        """
        policy = BargeInPolicy.from_context(
            {
                "barge_in": {
                    "version": "barge-in-1",
                    "mode": "stop",
                    "minimum_speech_ms": None,
                    "minimum_energy": "loud",
                    "protected_opening_ms": 700,
                }
            }
        )

        assert policy.mode == "disabled", "a malformed policy stayed armed"
        decision = decide(
            policy,
            SpeechObservation(spoken_for_ms=1, energy=0.001, interviewer_speaking_for_ms=9_000),
        )
        assert decision.interrupt is False

    def test_push_to_talk_still_works_with_no_policy(self) -> None:
        """A deliberate press is not a threshold, so it needs no thresholds.

        This is the case that makes the safe default safe. Defaulting to
        disabled would otherwise leave a candidate with no way at all to stop
        the interviewer, which is worse than the problem it avoids.
        """
        decision = decide(BargeInPolicy.from_context({}), SpeechObservation(push_to_talk=True))
        assert decision.interrupt is True
        assert decision.action == "stop"


class Chunk:
    """One synthesized fragment, with the time it occupies when played."""

    def __init__(self, duration_ms: int, gain: float = 1.0) -> None:
        """Hold a fragment's duration and how loudly it will play."""
        self.duration_ms = duration_ms
        self.gain = gain


def quieter(chunk: Chunk, gain: float) -> Chunk:
    """The same fragment at a lower volume.

    Stands in for the composition root's real attenuator, which multiplies the
    provider's PCM samples. What both have in common is the only thing the
    interruption logic can check: the chunk that reaches the player is not the
    chunk that came out of synthesis.
    """
    return Chunk(chunk.duration_ms, gain=chunk.gain * gain)


class Player:
    """A fake output that records what it was given."""

    def __init__(self) -> None:
        """Start with nothing played."""
        self.played: list[Chunk] = []

    async def __call__(self, chunk: Chunk) -> None:
        """Play one chunk, yielding as a real output does.

        The yield is the whole point of the fake. Real playback awaits the
        audio source consuming the frame, which is what gives anything watching
        the candidate's microphone a chance to run. A fake that never suspended
        would let every utterance finish before an interruption could land, and
        every test here would pass against a speaker that cannot be stopped.
        """
        self.played.append(chunk)
        await asyncio.sleep(0)


def speech(chunks: list[int], policy: BargeInPolicy | None = None) -> tuple:
    """An InterviewerSpeech over a fixed chunk stream, and its player."""
    player = Player()

    async def synthesize(text: str):
        for duration in chunks:
            yield Chunk(duration)

    return (
        InterviewerSpeech(
            synthesize=synthesize,
            play=player,
            policy=policy or platform_default(),
            attenuate=quieter,
        ),
        player,
    )


class TestSpeechThatCanBeStopped:
    """What the candidate heard, measured rather than assumed."""

    def test_an_uninterrupted_utterance_plays_whole(self) -> None:
        """Nothing about interruption changes the ordinary case."""
        speaker, player = speech([300, 300, 300])

        spoken = asyncio.run(speaker.speak("one two three four five six"))

        assert len(player.played) == 3
        assert spoken.played_ms == 900
        assert spoken.whole_ms == 900
        assert spoken.interrupted is False

    def test_an_interruption_stops_the_audio_reaching_the_candidate(self) -> None:
        """The point of the feature: the candidate stops hearing it."""
        speaker, player = speech([300, 300, 300, 300])

        async def run() -> object:
            async def stop_after_two() -> None:
                while len(player.played) < 2:
                    await asyncio.sleep(0)
                speaker.push_to_talk()

            watching = asyncio.create_task(stop_after_two())
            spoken = await speaker.speak("one two three four five six seven eight")
            await watching
            return spoken

        spoken = asyncio.run(run())

        assert len(player.played) == 2, "audio kept reaching the candidate after the stop"
        assert spoken.interrupted is True

    def test_the_whole_utterance_is_still_measured_after_a_stop(self) -> None:
        """Played and whole must differ, or nothing can compute what was heard.

        Reporting the played duration as the whole would make an interrupted
        question look complete, and the transcript would record words the
        candidate never heard. So synthesis is drained after the stop: it runs
        far faster than playback and buying an exact denominator with it is
        cheaper than estimating one.
        """
        speaker, player = speech([250, 250, 250, 250])

        async def run() -> object:
            async def stop_after_one() -> None:
                while len(player.played) < 1:
                    await asyncio.sleep(0)
                speaker.push_to_talk()

            watching = asyncio.create_task(stop_after_one())
            spoken = await speaker.speak("one two three four")
            await watching
            return spoken

        spoken = asyncio.run(run())

        assert spoken.played_ms == 250
        assert spoken.whole_ms == 1_000
        assert spoken.interrupted is True

    def test_the_protected_opening_is_measured_in_what_was_heard(self) -> None:
        """How far in the interviewer is, is how much the candidate has heard.

        Not wall-clock time since speaking began: a stall in the provider would
        make the opening look protected when the candidate has heard nothing,
        and a candidate hearing nothing is exactly who needs to interrupt.
        """
        policy = platform_default()
        speaker, _player = speech([300, 300, 300, 300], policy)
        decisions: list[object] = []

        async def run() -> None:
            async def watch() -> None:
                # 300ms heard, inside the 700ms protection.
                while speaker.heard_ms < 300:
                    await asyncio.sleep(0)
                decisions.append(speaker.heard_candidate(spoken_for_ms=900, energy=0.9))
                # 900ms heard, past it.
                while speaker.heard_ms < 900:
                    await asyncio.sleep(0)
                decisions.append(speaker.heard_candidate(spoken_for_ms=900, energy=0.9))

            watching = asyncio.create_task(watch())
            await speaker.speak("one two three four five six seven eight")
            await watching

        asyncio.run(run())

        assert decisions[0].interrupt is False, "the opening was not protected"
        assert "protected" in decisions[0].reason
        assert decisions[1].interrupt is True, "the opening stayed protected forever"

    def test_ducking_lowers_the_voice_without_cutting_the_question(self) -> None:
        """A ducking persona keeps speaking, so the question still gets asked.

        Recorded as a decision either way. A reviewer asking why an answer
        overlaps a question needs to see that the candidate spoke over it and
        that the policy chose to continue.
        """
        policy = platform_default().with_mode("duck")
        # Six chunks, so the protected opening expires with half the question
        # still to play. Three would have put the observation after the last
        # chunk, and a test where nothing remains to cut cannot tell ducking
        # from stopping.
        speaker, player = speech([300] * 6, policy)
        decisions: list[object] = []

        async def run() -> object:
            async def watch() -> None:
                while speaker.heard_ms < 700:
                    await asyncio.sleep(0)
                decisions.append(speaker.heard_candidate(spoken_for_ms=900, energy=0.9))

            watching = asyncio.create_task(watch())
            spoken = await speaker.speak("one two three four five six seven eight nine ten")
            await watching
            return spoken

        spoken = asyncio.run(run())

        assert decisions[0].interrupt is True
        assert decisions[0].action == "duck"
        assert len(player.played) == 6, "ducking cut the question off"
        assert spoken.interrupted is False

        # And the candidate actually heard a quieter voice, which is the half
        # that was missing. Ducking used to be a decision with no consequence:
        # only a stop touched the audio, so a ducking policy played the
        # question at full volume and the record said it had ducked. The old
        # test asserted every chunk played unchanged and passed for exactly
        # the wrong reason.
        assert speaker.ducked_ms > 0, "the policy ducked and no audio was lowered"
        lowered = [chunk for chunk in player.played if chunk.gain < 1.0]
        assert lowered, "every fragment reached the candidate at full volume"
        # Lowered, not silenced. A duck that muted the voice would be a stop
        # wearing a different name, and the question would be lost.
        assert all(chunk.gain > 0 for chunk in lowered)

    def test_the_question_before_the_duck_is_played_untouched(self) -> None:
        """Ducking starts when the candidate does, not before.

        Attenuating from the first word would lower a question nobody had
        spoken over, which is the accommodation firing on its own.
        """
        policy = platform_default().with_mode("duck")
        speaker, player = speech([300] * 6, policy)

        async def run() -> None:
            async def watch() -> None:
                while speaker.heard_ms < 700:
                    await asyncio.sleep(0)
                speaker.heard_candidate(spoken_for_ms=900, energy=0.9)

            watching = asyncio.create_task(watch())
            await speaker.speak("one two three four five six seven eight nine ten")
            await watching

        asyncio.run(run())

        assert player.played[0].gain == 1.0, "the opening was quiet before anybody spoke"

    def test_a_duck_does_not_leak_into_the_next_question(self) -> None:
        """The same rule a stop follows, for the same reason.

        Left set, the interview would get quieter and quieter: every question
        after the first interruption would play attenuated, and the candidate
        would have no idea why they could barely hear it.
        """
        policy = platform_default().with_mode("duck")
        speaker, player = speech([300] * 6, policy)

        async def run() -> None:
            async def watch() -> None:
                while speaker.heard_ms < 700:
                    await asyncio.sleep(0)
                speaker.heard_candidate(spoken_for_ms=900, energy=0.9)

            watching = asyncio.create_task(watch())
            await speaker.speak("one two three four five six seven eight nine ten")
            await watching
            await speaker.speak("and now the next question entirely")

        asyncio.run(run())

        assert speaker.ducked_ms == 0, "the duck carried into the next question"
        assert player.played[-1].gain == 1.0

    def test_an_accommodation_against_interruption_is_not_overridden(self) -> None:
        """Loud, long, clear speech does not interrupt where it is switched off."""
        policy = platform_default().with_mode("disabled", from_accommodation=True)
        speaker, player = speech([300, 300, 300], policy)

        async def run() -> object:
            async def watch() -> None:
                while len(player.played) < 1:
                    await asyncio.sleep(0)
                speaker.heard_candidate(spoken_for_ms=5_000, energy=1.0)

            watching = asyncio.create_task(watch())
            spoken = await speaker.speak("one two three four five six")
            await watching
            return spoken

        spoken = asyncio.run(run())

        assert len(player.played) == 3
        assert spoken.interrupted is False

    def test_push_to_talk_stops_it_even_where_automatic_interruption_is_off(self) -> None:
        """The deliberate press is the accommodated candidate's only way out."""
        policy = platform_default().with_mode("disabled", from_accommodation=True)
        speaker, player = speech([300, 300, 300, 300], policy)

        async def run() -> object:
            async def watch() -> None:
                while len(player.played) < 1:
                    await asyncio.sleep(0)
                speaker.push_to_talk()

            watching = asyncio.create_task(watch())
            spoken = await speaker.speak("one two three four")
            await watching
            return spoken

        spoken = asyncio.run(run())

        assert len(player.played) == 1
        assert spoken.interrupted is True

    def test_a_stop_never_leaks_into_the_next_question(self) -> None:
        """An interruption belongs to the utterance it interrupted.

        A flag left set would silence the interviewer's next question before
        its first word, and from the candidate's side the interview would
        simply stop.
        """
        speaker, player = speech([300, 300, 300])

        async def run() -> object:
            async def watch() -> None:
                while len(player.played) < 1:
                    await asyncio.sleep(0)
                speaker.push_to_talk()

            watching = asyncio.create_task(watch())
            await speaker.speak("one two three")
            await watching
            return await speaker.speak("four five six")

        second = asyncio.run(run())

        assert second.interrupted is False, "the interruption carried into the next question"
        assert second.played_ms == 900

    def test_a_press_against_silence_does_not_silence_the_next_question(self) -> None:
        """There is nothing to interrupt when nobody is speaking.

        A press that arrives between questions was aimed at nothing, and
        holding it against the next utterance would silence a question before
        its first word. The candidate would be looking at an interviewer that
        had simply stopped, and pressing again would stop it again.

        The other half of the leak test, from the side a person actually hits:
        push-to-talk is a control somebody holds, and they let go of it late.
        """
        speaker, player = speech([300, 300])
        speaker.push_to_talk()

        spoken = asyncio.run(speaker.speak("one two three four"))

        assert len(player.played) == 2
        assert spoken.played_ms == 600
        assert spoken.interrupted is False

    def test_observations_below_the_threshold_leave_the_question_alone(self) -> None:
        """The false-cutoff case, at the speaker rather than at the policy.

        The policy refusing is only half of it. An interviewer that stopped
        anyway because the speaker acted on the observation rather than on the
        decision would be cut off by every cough in the room.
        """
        speaker, player = speech([300, 300, 300])

        async def run() -> object:
            async def watch() -> None:
                while len(player.played) < 2:
                    await asyncio.sleep(0)
                # A cough: loud, far too short.
                speaker.heard_candidate(spoken_for_ms=120, energy=0.95)

            watching = asyncio.create_task(watch())
            spoken = await speaker.speak("one two three four five six")
            await watching
            return spoken

        spoken = asyncio.run(run())

        assert len(player.played) == 3
        assert spoken.interrupted is False


def frames(rms: float, count: int, sample_rate: int = 24_000, samples: int = 240) -> list[bytes]:
    """Frames of a steady amplitude, as 16-bit little-endian mono.

    A square wave rather than a sine: its RMS is exactly its amplitude, so a
    test can ask for an energy and get it, and a failure is about the meter
    rather than about arithmetic in the fixture.
    """
    import struct

    amplitude = int(rms * 32_767)
    frame = struct.pack(f"<{samples}h", *([amplitude] * samples))
    assert sample_rate  # the caller states it for readability
    return [frame] * count


class TestMeasuringTheCandidatesAudio:
    """Turning frames into an observation, without cutting the interviewer off.

    This is where false cutoffs come from. The policy can refuse perfectly and
    still be useless if what reaches it says a cough went on for two seconds.
    """

    def test_silence_is_not_speech(self) -> None:
        """A quiet room accumulates nothing, however long it is quiet for."""
        from prepeet_ai.agent.barge_in import SpeechMeter

        meter = SpeechMeter()
        for frame in frames(0.001, 200):
            meter.heard(frame, sample_rate=24_000)

        assert meter.observation().spoken_for_ms == 0

    def test_continuous_speech_accumulates_its_real_duration(self) -> None:
        """240 samples at 24kHz is 10ms, so a hundred frames is a second."""
        from prepeet_ai.agent.barge_in import SpeechMeter

        meter = SpeechMeter()
        for frame in frames(0.5, 100):
            meter.heard(frame, sample_rate=24_000)

        observed = meter.observation()
        assert observed.spoken_for_ms == 1_000
        assert observed.energy == pytest.approx(0.5, abs=0.01)

    def test_a_gap_of_silence_starts_the_run_again(self) -> None:
        """Two coughs a second apart are two coughs, not two seconds of speech.

        Without this the meter is an integrator: every noise in the room adds
        to one total that eventually crosses any threshold, and the interviewer
        is cut off by a quiet room given enough time.
        """
        from prepeet_ai.agent.barge_in import SpeechMeter

        meter = SpeechMeter()
        for frame in frames(0.6, 15):  # 150ms of noise
            meter.heard(frame, sample_rate=24_000)
        for frame in frames(0.001, 100):  # a second of quiet
            meter.heard(frame, sample_rate=24_000)
        for frame in frames(0.6, 15):  # 150ms more
            meter.heard(frame, sample_rate=24_000)

        assert meter.observation().spoken_for_ms == 150

    def test_a_brief_dip_does_not_break_a_sentence(self) -> None:
        """The gaps between words are silence, and a sentence is still a sentence.

        A meter that reset on every inter-word pause would never accumulate
        enough to cross the threshold, and barge-in would simply not work while
        appearing to be implemented.
        """
        from prepeet_ai.agent.barge_in import SpeechMeter

        meter = SpeechMeter()
        for frame in frames(0.6, 30):  # 300ms
            meter.heard(frame, sample_rate=24_000)
        for frame in frames(0.001, 8):  # 80ms between words
            meter.heard(frame, sample_rate=24_000)
        for frame in frames(0.6, 30):  # 300ms
            meter.heard(frame, sample_rate=24_000)

        # The pause counts towards the run, because it was part of speaking.
        observed = meter.observation()
        assert observed.spoken_for_ms == 680
        # But not towards the energy. Silence inside a run is not quiet speech,
        # and averaging it in would drag a real interruption towards the
        # policy's floor: the longer somebody pauses for breath mid-sentence,
        # the less the system would believe they were speaking.
        assert observed.energy == pytest.approx(0.6, abs=0.01)

    def test_the_energy_reported_is_the_run_s_own(self) -> None:
        """Loud speech after quiet noise reports the loud run's energy.

        Averaging across the reset would let a long quiet passage drag a real
        interruption below the policy's floor.
        """
        from prepeet_ai.agent.barge_in import SpeechMeter

        meter = SpeechMeter()
        for frame in frames(0.02, 20):
            meter.heard(frame, sample_rate=24_000)
        for frame in frames(0.001, 100):
            meter.heard(frame, sample_rate=24_000)
        for frame in frames(0.8, 50):
            meter.heard(frame, sample_rate=24_000)

        assert meter.observation().energy == pytest.approx(0.8, abs=0.01)

    def test_the_meter_forgets_a_run_once_it_is_acted_on(self) -> None:
        """A run that already interrupted must not interrupt the next question.

        Left in place it would cross the threshold instantly against whatever
        the interviewer said next, and the candidate would be unable to hear a
        question at all.
        """
        from prepeet_ai.agent.barge_in import SpeechMeter

        meter = SpeechMeter()
        for frame in frames(0.6, 100):
            meter.heard(frame, sample_rate=24_000)
        assert meter.observation().spoken_for_ms == 1_000

        meter.reset()
        assert meter.observation().spoken_for_ms == 0

    def test_a_partial_frame_is_ignored_rather_than_misread(self) -> None:
        """Half a sample is not a quiet sample.

        Reading it as one would report near-silence at the exact moment the
        stream is misaligned, which is the moment a candidate most needs the
        thing to behave predictably.
        """
        from prepeet_ai.agent.barge_in import SpeechMeter

        meter = SpeechMeter()
        meter.heard(b"\x00", sample_rate=24_000)

        assert meter.observation().spoken_for_ms == 0

    def test_the_meter_never_decides_anything_itself(self) -> None:
        """It measures; the policy decides. The split is what keeps it testable.

        A meter that carried its own interruption threshold would be a second
        policy nobody resolved from an accommodation, and it would be the one
        actually in force.
        """
        from prepeet_ai.agent.barge_in import SpeechMeter

        meter = SpeechMeter()
        for frame in frames(0.9, 300):
            meter.heard(frame, sample_rate=24_000)

        assert isinstance(meter.observation(), SpeechObservation)
        assert meter.observation().push_to_talk is False
        # Under a policy that forbids it, all that measured speech decides
        # nothing at all.
        disabled = platform_default().with_mode("disabled", from_accommodation=True)
        assert decide(disabled, meter.observation()).interrupt is False


class TestFirstAudio:
    """When the candidate first hears the reply (ICT-16)."""

    @staticmethod
    def _speaker(first_chunk_after_s: float, chunks: list[int]) -> InterviewerSpeech:
        """A speaker whose synthesis takes a known time to produce its first chunk."""
        now = [10.0]

        async def synthesize(text: str):
            now[0] += first_chunk_after_s
            for duration in chunks:
                yield Chunk(duration)
                # Later chunks arrive while earlier ones play; that time is
                # not first audio and must not be counted as if it were.
                now[0] += 5.0

        return InterviewerSpeech(
            synthesize=synthesize,
            play=Player(),
            policy=platform_default(),
            attenuate=quieter,
            monotonic=lambda: now[0],
        )

    def test_first_audio_is_how_long_synthesis_took_to_produce_something_to_play(self) -> None:
        """Measured from the call to the first chunk handed to playback."""
        spoken = asyncio.run(self._speaker(0.25, [300, 300]).speak("hello there"))
        assert spoken.first_audio_ms == 250

    def test_an_utterance_that_produced_nothing_has_no_first_audio(self) -> None:
        """Unknown, not zero: nothing was heard, so nothing was heard quickly."""
        spoken = asyncio.run(self._speaker(0.25, []).speak(""))
        assert spoken.first_audio_ms is None
