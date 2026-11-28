"""What the worker has to get right about the room to be an interview at all.

Two properties, both invisible to every other test in this suite because the
conversation is proven against fakes that already agree about who is who and
when audio exists. Live, neither held.
"""

from __future__ import annotations

import asyncio
from typing import Any

from prepeet_ai.agent import worker


class _Request:
    """A job request that records how it was accepted."""

    def __init__(self) -> None:
        self.accepted_as: dict[str, Any] | None = None

    async def accept(self, **kwargs: Any) -> None:
        self.accepted_as = kwargs


def test_the_agent_joins_under_the_name_everything_else_looks_for() -> None:
    # The browser anchors the interviewer's audio and speaking state on this
    # identity, and egress records one track per named identity. LiveKit's
    # default is agent-<job id>, which both read as a stranger: the candidate
    # hears nothing and the recording names a participant nobody looks for.
    request = _Request()

    asyncio.run(worker.request_fnc(request))

    assert request.accepted_as is not None
    assert request.accepted_as["identity"] == worker.INTERVIEWER_IDENTITY
    assert worker.INTERVIEWER_IDENTITY == "interviewer"


class _Publication:
    def __init__(self, kind: str, track: Any = None) -> None:
        self.kind = kind
        self.track = track


class _Participant:
    """A participant whose audio track is subscribed some polls after joining."""

    def __init__(self, subscribes_after: int) -> None:
        self._remaining = subscribes_after
        self._publication = _Publication("audio")
        self.track_publications = {"pub": self._publication}

    def tick(self) -> None:
        self._remaining -= 1
        if self._remaining <= 0:
            self._publication.track = "the-audio-track"


def test_the_candidates_audio_is_waited_for_not_sampled_once() -> None:
    # A publication exists the moment the candidate publishes, but its track
    # is set only once subscription completes, which is a further round trip.
    # Reading the publications once, the instant the participant appears, is
    # a race the agent loses: it saw no track, gave up, and the recogniser
    # never started, so nothing the candidate said was ever heard.
    participant = _Participant(subscribes_after=3)

    async def sleep(_: float) -> None:
        participant.tick()

    track = asyncio.run(
        worker.await_audio_track(
            participant, lambda pub: pub.kind == "audio", attempts=10, sleep=sleep
        )
    )

    assert track == "the-audio-track"


def test_a_candidate_who_never_publishes_gives_up_rather_than_hanging() -> None:
    participant = _Participant(subscribes_after=99)

    async def sleep(_: float) -> None:
        participant.tick()

    track = asyncio.run(
        worker.await_audio_track(
            participant, lambda pub: pub.kind == "audio", attempts=3, sleep=sleep
        )
    )

    assert track is None


class _Speaker:
    def __init__(self, identity: str) -> None:
        self.identity = identity


def test_the_deliberate_unmute_is_read_in_the_order_livekit_sends_it() -> None:
    # room.py emits ("track_unmuted", participant, publication), in that
    # order. Reading them the other way round asks a publication for an
    # identity, which raises inside the event emitter; the SDK logs and
    # swallows it, so push-to-talk silently did nothing and the candidate
    # whose accommodation disables automatic interruption had no way to
    # interrupt at all.
    candidate = _Speaker("01a06ea7-candidate")
    audio = _Publication("audio", track="t")

    assert worker.deliberate_unmute(candidate, audio, lambda pub: pub.kind == "audio")


def test_the_interviewer_unmuting_itself_is_not_an_interruption() -> None:
    interviewer = _Speaker(worker.INTERVIEWER_IDENTITY)
    audio = _Publication("audio", track="t")

    assert not worker.deliberate_unmute(interviewer, audio, lambda pub: pub.kind == "audio")


def test_an_unmuted_video_track_is_not_a_press() -> None:
    candidate = _Speaker("01a06ea7-candidate")
    video = _Publication("video", track="t")

    assert not worker.deliberate_unmute(candidate, video, lambda pub: pub.kind == "audio")
