"""The LiveKit worker: joins rooms as the interviewer and runs a conversation.

Everything here is SDK and provider glue, constructed from deployment
configuration and exercised against a live room, which is why it is
excluded from unit coverage: the orchestration it hands to is proven in
conversation.py against fakes.

Run with: uv run python -m prepeet_ai.agent.worker dev
"""

from __future__ import annotations

import contextlib
import json
import logging
import os
from dataclasses import dataclass
from typing import TYPE_CHECKING, Any

if TYPE_CHECKING:
    # Type checking only: the entrypoint's annotation names the SDK, but a
    # runtime import here would be paid by every job subprocess re-importing
    # this module, and by any test that merely reads the module.
    from livekit import agents


@dataclass(frozen=True)
class _TimedChunk:
    """One synthesized frame and the play time measured from the frame itself.

    Satisfies the AudioChunk protocol the interruption arithmetic reads, so
    the agent owns the shape it depends on rather than borrowing a field on a
    provider's object.
    """

    frame: Any
    duration_ms: int


logger = logging.getLogger(__name__)

CONTROLLER_TOPIC = "controller"
"""The room data topic the browser's controls publish on."""

INTERVIEWER_IDENTITY = "interviewer"
"""The identity the agent joins under, which three other things depend on.

The browser anchors the interviewer's audio element and speaking state on it,
egress records one track per named identity, and this module's own reader of
the data channel tells the interviewer's packets from the candidate's by it.
LiveKit names an agent agent-<job id> unless the job is accepted with an
identity, and under that name all three quietly find nobody.
"""


async def request_fnc(request: Any) -> None:
    """Accept every dispatched job as the interviewer.

    The worker is dispatched by name, so there is no job here it should
    decline; what it must not do is accept anonymously and join under a name
    nothing else in the product is looking for.
    """
    await request.accept(identity=INTERVIEWER_IDENTITY, name=INTERVIEWER_IDENTITY)


async def await_audio_track(
    participant: Any,
    is_audio: Any,
    *,
    attempts: int = 100,
    delay_s: float = 0.1,
    sleep: Any = None,
) -> Any:
    """Wait for one of the participant's audio publications to be subscribed.

    A publication exists the moment the candidate publishes, but its track is
    set only once subscription completes, which is a further round trip. The
    listening path used to read the publications once, the instant the
    participant appeared, which is a race it usually lost: it saw no track,
    returned, and the recogniser never started, so nothing the candidate said
    was heard and no caption of their own ever appeared.

    Answers None rather than waiting forever, because a candidate whose
    microphone never arrives is an interview that should say so.
    """
    import asyncio

    waiting = sleep or asyncio.sleep
    for _ in range(attempts):
        for publication in participant.track_publications.values():
            if publication.track is not None and is_audio(publication):
                return publication.track
        await waiting(delay_s)
    return None


def deliberate_unmute(participant: Any, publication: Any, is_audio: Any) -> bool:
    """Whether one unmute is the candidate's deliberate press.

    The argument order is LiveKit's own: room.py emits this event as
    (participant, publication). Taking them the other way round asks a
    publication for an identity, and the AttributeError is raised inside the
    SDK's event emitter, which logs and swallows it. Push-to-talk then does
    nothing at all, silently, and the candidate whose accommodation switches
    automatic interruption off is left with no way to interrupt.
    """
    if participant.identity == INTERVIEWER_IDENTITY:
        return False
    return bool(is_audio(publication))


def qualified(config: Any) -> bool:
    """Whether a route's qualification record exists, names it, and verifies.

    Every check or none, by the same rule Go applies. A record for a
    different route is not this route's: the file says which model it was
    written for.
    """
    from pathlib import Path

    from prepeet_ai.evals.qualify import verify_record

    if not getattr(config, "qualification", ""):
        return False
    try:
        document = json.loads(Path(config.qualification).read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return False
    if not isinstance(document, dict) or document.get("model_revision") != config.model:
        return False
    return not verify_record(document)


def speech_rate_of(context: dict[str, object]) -> float:
    """The voice rate the projection resolved, or one where it resolved none."""
    speech = context.get("speech")
    if not isinstance(speech, dict):
        return 1.0
    rate = speech.get("rate")
    if isinstance(rate, bool) or not isinstance(rate, int | float) or rate <= 0:
        return 1.0
    return float(rate)


async def entrypoint(ctx: agents.JobContext) -> None:
    """Run one interview in one room, as its own job process.

    Defined at module level because LiveKit pickles this function by
    qualified name to hand it to the job subprocess. As a closure inside
    main() it could not be pickled, so every dispatched job failed to spawn
    and no interviewer ever joined.
    """
    # Imported here rather than at module scope because the job subprocess
    # re-imports this module to find the entrypoint by name, and the SDK and
    # provider packages are heavy enough that paying for them at import time
    # would slow every spawn and every test collection that touches the module.
    from livekit import agents, rtc

    from prepeet_ai.agent.barge_in import BargeInPolicy
    from prepeet_ai.agent.clock import RoomClock
    from prepeet_ai.agent.conversation import Conversation
    from prepeet_ai.agent.end_of_turn import end_of_turn_from_env
    from prepeet_ai.agent.model import ModelConfig, ModelInterviewer, completer_from_config
    from prepeet_ai.agent.ports import Interviewer
    from prepeet_ai.agent.providers import ProviderConfig
    from prepeet_ai.agent.startup import NativeReady, StartupFailure, prepare
    from prepeet_ai.agent.timeline import (
        Brief,
        ContextUnavailableError,
        PlatformTimeline,
        TimelineTarget,
        fetch_brief,
        fetch_context,
    )

    await ctx.connect(auto_subscribe=agents.AutoSubscribe.AUDIO_ONLY)
    clock = RoomClock()
    room: rtc.Room = ctx.room

    # The candidate joined as their user id (SES-02's grant); the room
    # name is the session id. Both are what the timeline needs.
    candidate_id = next(
        (
            p.identity
            for p in room.remote_participants.values()
            if p.identity != INTERVIEWER_IDENTITY
        ),
        "",
    )
    if not candidate_id:
        logger.warning("no candidate in room %s yet; waiting", room.name)
        participant = await ctx.wait_for_participant()
        candidate_id = participant.identity

    timeline_target = TimelineTarget(
        api_url=os.environ.get("PREPEET_API_URL", "http://localhost:8080"),
        service_token=os.environ.get("PREPEET_AGENT_TOKEN", ""),
        session_id=room.name,
        candidate_id=candidate_id,
    )
    timeline = PlatformTimeline(timeline_target)

    # The projection is fetched before the providers are built, because it
    # carries the interaction policy the speaker enforces. It used to be
    # fetched only when a model was configured, which made interruption
    # behaviour depend on which interviewer was running: the same candidate
    # with the same accommodation would have been interruptible or not
    # according to whether an unrelated environment variable was set.
    gathered_context: dict[str, object] | Exception
    try:
        gathered_context = await fetch_context(timeline_target)
    except ContextUnavailableError as error:
        gathered_context = error
    context = gathered_context if isinstance(gathered_context, dict) else {}

    # The brief is read whether or not a model runs, because it also says
    # whether this is a retake. A retake's seal has to say so, and it used to
    # say "interviewer" for every session because the only reader of the
    # brief was the model branch.
    brief: Brief | Exception
    try:
        brief = await fetch_brief(timeline_target)
    except Exception as error:
        brief = error

    def build(brief: Brief, config: ModelConfig, context: dict[str, object]) -> Interviewer:
        """The model interviewer, with the fallback route only if qualified.

        Capability enforcement at the dispatch point. A primary route with no
        verified qualification record is said out loud rather than refused,
        because the rollout stage is what decides whether an unqualified route
        may run practice interviews; the fallback route is refused outright,
        since equivalence that was not measured is not equivalence.
        """
        if not qualified(config):
            logger.warning(
                "the primary route has no verified qualification record",
                extra={"model_version": config.version},
            )
        fallback = ModelConfig.fallback_from_env(os.environ)
        complete_fallback = None
        if fallback is not None and qualified(fallback):
            complete_fallback = completer_from_config(fallback)
        elif fallback is not None:
            logger.warning(
                "a fallback route is named and has no verified qualification "
                "record; it will not be used",
                extra={"model_version": fallback.version},
            )
        return ModelInterviewer(
            brief=brief,
            complete=completer_from_config(config),
            complete_fallback=complete_fallback,
            fallback_version=fallback.version if fallback is not None else "",
            context=context,
            version=config.version,
            timeout_seconds=config.timeout_seconds,
        )

    providers = ProviderConfig.from_env()
    outcome = prepare(
        env=os.environ,
        context=gathered_context,
        brief=brief,
        speech_configured=providers.complete,
        build_model=build,
    )
    if isinstance(outcome, StartupFailure):
        # Sealed as what it is. The candidate is in the room and nothing will
        # speak to them; an ordinary ending here was a broken interview
        # recorded as a finished one.
        logger.error("the interview cannot start: %s", outcome.reason)
        await timeline.end("provider_failure")
        return
    if isinstance(outcome, NativeReady):
        # ICT-21's native arm: a second entry point rather than a branch in
        # Conversation, so the composed loop grows no conditions for a study.
        logger.info(
            "running the engine comparison's native arm",
            extra={"model_version": outcome.config.version},
        )
        await _run_native(room, clock, timeline, outcome, candidate_id)
        return

    barge_in = BargeInPolicy.from_context(context)
    logger.info(
        "interruption policy resolved",
        extra={
            "mode": barge_in.mode,
            "from_accommodation": barge_in.from_accommodation,
            "policy_version": barge_in.version,
        },
    )
    stt, tts = _live_providers(ctx, room, clock, providers, barge_in, speech_rate_of(context))

    conversation = Conversation(
        interviewer=outcome.interviewer,
        stt=stt,
        tts=tts,
        timeline=timeline,
        clock=clock,
        # With a projection every utterance goes through validation and a
        # durable directive before it is spoken. Without one the loop runs
        # exactly as it did, which is what makes the rollout in ICT-14 a
        # per-boundary switch rather than a flag day.
        context=outcome.context,
        ending=outcome.ending,
        # The deployment's end-of-turn classifier, if it configured one
        # (ICT-18). Consulted only where the pacing policy turns the semantic
        # close on; otherwise silence closes every answer as it always has.
        end_of_turn=end_of_turn_from_env(os.environ),
    )

    @room.on("data_received")
    def _on_data(packet: Any) -> None:
        """The candidate's explicit endings, over the room's data channel."""
        signal = controller_signal(packet)
        if signal == "done_answering":
            conversation.done_answering()
        elif signal == "push_to_talk_released":
            conversation.push_to_talk_released()

    try:
        await conversation.run()
    finally:
        # The conversation's kept-alive connection to the platform (ICT-17).
        await timeline.aclose()


async def _run_native(  # pragma: no cover - SDK glue; native.py is proven against fakes
    room: Any, clock: Any, timeline: Any, outcome: Any, candidate_id: str
) -> None:
    """Run one native-arm session: the vendor's model in the room, recorded as it goes.

    The model hears and speaks through LiveKit's AgentSession with nothing
    between it and the candidate, which is what the comparison measures. What
    this adds is the record: every finished utterance is written in order, by
    one writer, so the timeline reads in the order things were said.

    How it ends decides the seal. The model asking (request_end) seals as the
    interviewer, after its closing words have played. The plan's hard deadline
    seals as the deadline, the same instant Go's own deadline seal targets; the
    two race by design and the server answers whichever lost with the seal that
    won. A vendor failure seals as provider_failure. The candidate leaving
    seals nothing here, exactly as in the composed loop: their own completion
    or the grace window says what happened.
    """
    import asyncio
    import time

    from livekit.agents import Agent, AgentSession
    from livekit.agents.voice import room_io

    from prepeet_ai.agent.native import (
        NativeRecord,
        hard_deadline_seconds,
        heard_from_message,
        native_instructions,
        native_tools,
        realtime_model,
    )

    record = NativeRecord(
        timeline=timeline, version=outcome.config.version, context=outcome.context
    )
    heard_queue: asyncio.Queue[Any] = asyncio.Queue()
    closed = asyncio.Event()
    vendor_failure: list[str] = []

    async def write_in_order() -> None:
        while True:
            heard = await heard_queue.get()
            try:
                await record.heard(heard)
            except Exception:
                # One lost turn is logged and the session goes on: the
                # comparison counts it as missing rather than ending a
                # candidate's interview over a write.
                logger.exception("a native turn could not be recorded")
            finally:
                heard_queue.task_done()

    writer = asyncio.create_task(write_in_order())
    session: Any = AgentSession(llm=realtime_model(outcome.config))

    def _added(event: Any) -> None:
        heard = heard_from_message(event.item, now_ms=clock.now_ms(), now_wall=time.time())
        if heard is not None:
            heard_queue.put_nowait(heard)

    def _closed(event: Any) -> None:
        if getattr(event, "error", None) is not None:
            vendor_failure.append(str(event.error))
        closed.set()

    session.on("conversation_item_added", _added)
    session.on("close", _closed)

    ending = ""
    try:
        await session.start(
            agent=Agent(
                instructions=native_instructions(outcome.brief, outcome.context),
                tools=native_tools(record),
            ),
            room=room,
            room_options=room_io.RoomOptions(participant_identity=candidate_id),
        )
        session.generate_reply(instructions="Greet the candidate and begin the interview.")
        remaining = max(hard_deadline_seconds(outcome.brief) - clock.now_ms() / 1000, 0)
        endings = {
            asyncio.ensure_future(record.end_requested.wait()): "interviewer",
            asyncio.ensure_future(asyncio.sleep(remaining)): "deadline",
            asyncio.ensure_future(closed.wait()): "",
        }
        finished, pending = await asyncio.wait(endings, return_when=asyncio.FIRST_COMPLETED)
        for waiting in pending:
            waiting.cancel()
        ending = endings[next(iter(finished))]
        if ending == "interviewer" and session.current_speech is not None:
            await session.current_speech.wait_for_playout()
        elif ending == "deadline":
            await session.interrupt(force=True)
    except Exception:
        logger.exception("the native session failed")
        ending = "provider_failure"
    finally:
        with contextlib.suppress(Exception):
            await session.aclose()
        # What the session said while closing is still part of the record.
        with contextlib.suppress(TimeoutError):
            await asyncio.wait_for(heard_queue.join(), timeout=5)
        writer.cancel()
        if vendor_failure and not ending:
            logger.error("the native engine closed the session: %s", vendor_failure[0])
            ending = "provider_failure"
        if ending:
            await timeline.end(ending)
        await timeline.aclose()


_CONTROLLER_SIGNALS = frozenset({"done_answering", "push_to_talk_released"})


def controller_signal(packet: object) -> str | None:
    """The explicit ending a data packet carries, or None.

    The browser publishes a small packet on the controller topic when the
    candidate presses done or lets go of the talk key. These are the only
    endings for somebody whose turn mode does not close on silence, and the
    accessible ones the specification names: a control they can reach,
    rather than a threshold over their audio.

    Anything not from the candidate's controls is ignored, including a
    packet from the interviewer's own identity: the agent cannot end the
    answer it is waiting for.
    """
    try:
        if getattr(packet, "topic", None) != CONTROLLER_TOPIC:
            return None
        participant = getattr(packet, "participant", None)
        if participant is not None and participant.identity == INTERVIEWER_IDENTITY:
            return None
        message = json.loads(bytes(packet.data).decode())  # type: ignore[attr-defined]
    except (ValueError, UnicodeDecodeError, AttributeError, TypeError):
        return None
    if not isinstance(message, dict):
        return None
    kind = message.get("type")
    return kind if kind in _CONTROLLER_SIGNALS else None


def main() -> None:  # pragma: no cover - LiveKit process entrypoint
    """Start the agent worker against the configured SFU."""
    from livekit import agents

    agents.cli.run_app(
        agents.WorkerOptions(
            entrypoint_fnc=entrypoint,
            agent_name=INTERVIEWER_IDENTITY,
            request_fnc=request_fnc,
        )
    )


def _live_providers(  # pragma: no cover
    ctx: Any, room: Any, clock: Any, providers: Any, barge_in: Any, speech_rate: float = 1.0
) -> tuple[Any, Any]:
    """Deepgram and Cartesia through LiveKit's plugins, mapped onto our ports.

    The candidate's audio is pumped once and read twice: into the recogniser,
    and into the speech meter that decides whether the interviewer is being
    interrupted. Reading it twice from two subscriptions would give the two a
    different view of the same microphone, and the one that matters here is
    whether somebody is speaking over a question they cannot stop.
    """
    from livekit import rtc
    from livekit.agents import stt as agents_stt
    from livekit.plugins import cartesia, deepgram

    from prepeet_ai.agent.barge_in import InterviewerSpeech, SpeechMeter
    from prepeet_ai.agent.ports import SpeechActivity
    from prepeet_ai.agent.providers import segment_from_recognition, span_of, words_of

    stt_plugin = deepgram.STT(api_key=providers.deepgram_api_key, model="nova-3")
    # The voice's rate is the projection's, for a candidate reading captions
    # alongside or needing slower speech. Bounded to what the voice can do;
    # a rate the projection did not set is one, and one is unchanged.
    rate = float(speech_rate)
    tts_options: dict[str, Any] = {"api_key": providers.cartesia_api_key}
    if providers.cartesia_voice:
        tts_options["voice"] = providers.cartesia_voice
    if rate != 1.0:
        tts_options["speed"] = max(0.6, min(2.0, rate))
    tts_plugin = cartesia.TTS(**tts_options)

    meter = SpeechMeter()

    class Hearing:
        async def segments(self):  # type: ignore[no-untyped-def]
            participant = await ctx.wait_for_participant()
            track = await await_audio_track(
                participant,
                lambda publication: publication.kind == rtc.TrackKind.KIND_AUDIO,
            )
            if track is None:
                logger.error(
                    "no audio track from %s; nothing they say can be heard",
                    participant.identity,
                )
                return
            logger.info("listening to %s", participant.identity)
            offset_ms = clock.now_ms()
            stream = stt_plugin.stream()
            audio = rtc.AudioStream(track)

            async def pump() -> None:
                """Feed the candidate's audio to the recogniser.

                Everything in here used to fail in silence. This runs as a
                task nobody awaits, so an exception ends the audio without
                raising anywhere a person would see it, and the loop above
                reads that ending as the candidate having stopped talking.
                The interview then ends, correctly as far as every layer
                below can tell, having heard nothing and said why to nobody.
                """
                frames = 0
                try:
                    async for frame in audio:
                        frames += 1
                        if frames == 1:
                            logger.info("first audio frame from the candidate")
                        stream.push_frame(frame.frame)
                        _watch_for_barge_in(frame.frame)
                except Exception:
                    logger.exception(
                        "the candidate's audio stopped after %d frames; "
                        "nothing further they say can be heard",
                        frames,
                    )
                    raise
                finally:
                    logger.info("candidate audio ended after %d frames", frames)
                    # end_input closes the recogniser, which ends the
                    # interview. It has to happen however the loop above
                    # left, or an interview whose audio failed would hang
                    # open instead of ending.
                    with contextlib.suppress(Exception):
                        stream.end_input()

            def _watch_for_barge_in(frame: Any) -> None:
                """Fold one frame into the meter and offer it to the policy.

                Only while the interviewer is speaking. Measuring the
                candidate's audio the rest of the time would accumulate their
                answer into a run that then interrupted the next question
                before its first word.

                A run that has been acted on is forgotten, so one interruption
                does not become an interruption of everything after it.
                """
                if speaker.heard_ms == 0:
                    meter.reset()
                    return
                meter.heard(bytes(frame.data), sample_rate=frame.sample_rate)
                observed = meter.observation()
                if observed.spoken_for_ms == 0:
                    return
                decision = speaker.heard_candidate(
                    spoken_for_ms=observed.spoken_for_ms, energy=observed.energy
                )
                if decision.interrupt:
                    meter.reset()

            import asyncio

            pumping = asyncio.create_task(pump())
            heard = 0
            try:
                async for event in stream:
                    if event.type in (
                        agents_stt.SpeechEventType.START_OF_SPEECH,
                        agents_stt.SpeechEventType.INTERIM_TRANSCRIPT,
                    ):
                        # Speech not final yet: the candidate is still
                        # talking, which silence has to be measured from.
                        yield SpeechActivity(at_ms=clock.now_ms())
                        continue
                    if event.type != agents_stt.SpeechEventType.FINAL_TRANSCRIPT:
                        continue
                    alternative = event.alternatives[0]
                    segment = segment_from_recognition(
                        alternative.text,
                        words_of(alternative),
                        offset_ms=offset_ms,
                        confidence=alternative.confidence,
                        span=span_of(alternative),
                        heard_at_ms=clock.now_ms(),
                    )
                    if segment is None:
                        continue
                    heard += 1
                    yield segment
            except Exception:
                # Same silence as the pump: this generator is consumed by a
                # task the conversation never awaits, so a recogniser that
                # failed simply looked like a candidate who stopped speaking.
                logger.exception("the recogniser failed after %d recognitions", heard)
                raise
            finally:
                logger.info("recognition ended after %d final transcripts", heard)
                pumping.cancel()

    class Output:
        """The interviewer's own audio track, published on first use."""

        def __init__(self) -> None:
            self.source = rtc.AudioSource(sample_rate=24000, num_channels=1)
            self.track = rtc.LocalAudioTrack.create_audio_track("interviewer", self.source)
            self.published = False

        async def __call__(self, chunk: Any) -> None:
            if not self.published:
                # Published as microphone audio rather than left to default to
                # an unknown source. A source is how every consumer tells one
                # kind of audio from another: the SFU logged this track as
                # UNKNOWN, which is a track nothing can reason about.
                await room.local_participant.publish_track(
                    self.track,
                    rtc.TrackPublishOptions(source=rtc.TrackSource.SOURCE_MICROPHONE),
                )
                self.published = True
            # capture_frame returns once the source has taken the frame, which
            # is what paces playback at realtime and what gives the pump above
            # a chance to run. Without that await nothing could interrupt.
            await self.source.capture_frame(chunk.frame)

    async def synthesize(text: str):  # type: ignore[no-untyped-def]
        """Cartesia's frames, carrying the duration the speaker measures in."""
        async for chunk in tts_plugin.synthesize(text):
            frame = chunk.frame
            # The frame's own length, rather than wall-clock time. It is the
            # audio the candidate hears, so it is what "how much did they hear"
            # has to be counted in: a stall between frames is not speech
            # somebody listened to.
            #
            # Carried on our own chunk rather than written onto the vendor's.
            # Mutating a provider's object makes the agent's own contract
            # depend on that object staying open to it, and the attribute the
            # interruption arithmetic reads would then disappear in a plugin
            # upgrade rather than at a type check.
            yield _TimedChunk(
                frame=frame,
                duration_ms=int(frame.samples_per_channel * 1_000 / max(frame.sample_rate, 1)),
            )

    def quieter(chunk: Any, gain: float) -> Any:
        """The same fragment at a lower volume, as real PCM.

        Ducking means the candidate hears a quieter voice, and the only place
        that can happen is on the provider's own samples. int16 little-endian
        is what LiveKit's frames carry; the arithmetic is a multiply and a
        clamp, and the clamp matters because gains above one would wrap loud
        audio round to the opposite sign and turn a lowered voice into a
        crackle.
        """
        import array

        from livekit import rtc

        samples = array.array("h")
        samples.frombytes(bytes(chunk.frame.data))
        for index, value in enumerate(samples):
            samples[index] = max(-32_768, min(32_767, int(value * gain)))
        return _TimedChunk(
            frame=rtc.AudioFrame(
                data=samples.tobytes(),
                sample_rate=chunk.frame.sample_rate,
                num_channels=chunk.frame.num_channels,
                samples_per_channel=chunk.frame.samples_per_channel,
            ),
            duration_ms=chunk.duration_ms,
        )

    speaker = InterviewerSpeech(
        synthesize=synthesize, play=Output(), policy=barge_in, attenuate=quieter
    )

    @room.on("track_unmuted")  # type: ignore[untyped-decorator]
    def _on_unmuted(participant: Any, publication: Any) -> None:
        """An unmute during a question is the deliberate press.

        The candidate's push-to-talk control calls setMicrophoneEnabled as it
        is held, so holding it unmutes the track and the agent can see that.
        There is no data channel between the browser and this process, and
        without this the deliberate signal would never arrive.

        That gap is not cosmetic. A push-to-talk accommodation switches
        automatic interruption off, so the one candidate who most needs a way
        to stop the interviewer would have had none at all: the threshold path
        is disabled for them by design, and the press path would not exist.

        Nobody unmutes their microphone mid-question by accident, so this holds
        whether or not push-to-talk is on, and it needs no knowledge of which
        accommodations this session carries.
        """
        if not deliberate_unmute(
            participant,
            publication,
            lambda pub: pub.kind == rtc.TrackKind.KIND_AUDIO,
        ):
            return
        if speaker.heard_ms == 0:
            # Nothing is being said, so there is nothing to interrupt. Acting
            # here would leave a stop set against whatever is asked next.
            return
        decision = speaker.push_to_talk()
        meter.reset()
        logger.info(
            "the candidate interrupted deliberately",
            extra={"reason": decision.reason, "heard_ms": speaker.heard_ms},
        )

    return Hearing(), speaker


if __name__ == "__main__":  # pragma: no cover
    main()
