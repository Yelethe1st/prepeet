"""The voice agent's conversation, proven against fakes.

The agent is the transcript's source of truth: everything said becomes a
final segment with words on the room clock, in order, with turn
boundaries the agent decided. The room, providers and network are ports;
what is asserted here is the orchestration and the timeline client's
request shape.
"""

from __future__ import annotations

import asyncio
import http.server
import json
import threading
from collections.abc import AsyncIterator, Callable
from typing import ClassVar

from prepeet_ai.agent.clock import RoomClock
from prepeet_ai.agent.conversation import Conversation, spoken_segment
from prepeet_ai.agent.ports import Spoken, TranscriptSegment, TranscriptWord, Turn
from prepeet_ai.agent.scripted import ScriptedInterviewer
from prepeet_ai.agent.timeline import PlatformTimeline, TimelineRefusedError, TimelineTarget


class FakeTTS:
    """Records what was spoken; each utterance takes 100 ms per word."""

    def __init__(self, clock: FakeClock) -> None:
        """Advance the shared clock as if speaking took time."""
        self.spoken: list[str] = []
        self._clock = clock

    async def speak(self, text: str) -> int:
        """Pretend to speak, advancing the clock."""
        self.spoken.append(text)
        duration = 100 * len(text.split())
        self._clock.advance(duration)
        return duration


class FakeClock(RoomClock):
    """A room clock the test advances by hand."""

    def __init__(self) -> None:
        """Start at zero."""
        self._ms = 0

    def advance(self, ms: int) -> None:
        """Move time forward."""
        self._ms += ms

    def now_ms(self, now: float | None = None) -> int:
        """The hand-advanced time."""
        return self._ms


# How long the candidate is quiet before starting each scripted answer.
#
# Longer than the default silence tolerance on purpose. These answers are
# replies to separate questions, so the assembler has to see them as separate
# answers; at the old 500ms they were one long answer with a pause in it, which
# is what that gap actually means now that the agent assembles turns rather
# than treating every recognition as one.
ANSWER_PAUSE_MS = 2_500


class FakeSTT:
    """Yields the candidate's scripted answers, each after a pause."""

    def __init__(self, clock: FakeClock, answers: list[str], falls_silent: bool = False) -> None:
        """Remember the answers and the clock to stamp them on.

        falls_silent models the ordinary case that the plain fake cannot: a
        candidate who finishes their last answer and waits for the next
        question. Without it the stream ends the instant they stop talking,
        which is a candidate who left the room mid-interview, and an agent
        tested only against that never has to notice an answer ending while
        somebody is still sitting there.
        """
        self._clock = clock
        self._answers = answers
        self._falls_silent = falls_silent

    async def segments(self) -> AsyncIterator[TranscriptSegment]:
        """Yield one final segment per answer, timed on the room clock."""
        for answer in self._answers:
            self._clock.advance(ANSWER_PAUSE_MS)
            start = self._clock.now_ms()
            words = answer.split()
            timed = tuple(
                TranscriptWord(
                    text=word,
                    start_ms=start + i * 300,
                    end_ms=start + i * 300 + 250,
                    confidence=0.9,
                )
                for i, word in enumerate(words)
            )
            end = timed[-1].end_ms if timed else start + 1
            self._clock.advance(end - start)
            yield TranscriptSegment(
                speaker="candidate",
                text=answer,
                start_ms=start,
                end_ms=end,
                confidence=0.9,
                words=timed,
            )
        if self._falls_silent:
            # The room clock moves because the candidate spent that time not
            # speaking; the real sleep is what lets the agent's own idle wait
            # actually elapse. Both are needed: the assembler measures silence
            # on the room clock and the agent notices it on the wall clock.
            self._clock.advance(ANSWER_PAUSE_MS)
            await asyncio.sleep(0.35)


class FakeTimeline:
    """Records every batch posted, proposal submitted and ending requested."""

    def __init__(self, outcome: dict[str, object] | None = None) -> None:
        """Start empty, answering the given outcome to every proposal."""
        self.batches: list[list[dict[str, object]]] = []
        self.endings: list[str] = []
        self.proposals: list[dict[str, object]] = []
        self.speech: list[tuple[str, str, str]] = []
        self._outcome = outcome or {}
        self.claims_refused = False

    async def post(self, events: list[dict[str, object]], *, return_context: bool = False) -> None:
        """Keep the batch."""
        self.batches.append(events)

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Keep the proposal and answer what the platform decided."""
        self.proposals.append(proposal)
        return self._outcome

    async def context(self) -> dict[str, object]:
        """Serve the same projection every time.

        A session whose state never moves, which is what the single-turn
        tests below are about: they assert what authorization does, and the
        staleness they would otherwise trip over is FakeController's subject.
        """
        return dict(LIVE_CONTEXT)

    async def report_speech(
        self, directive_id: str, event: str, heard_text: str = ""
    ) -> dict[str, object]:
        """Keep the report; refuse the claim when the test asked for that."""
        self.speech.append((directive_id, event, heard_text))
        if event == "started" and self.claims_refused:
            return {"claimed": False, "status": "speaking"}
        return {"claimed": True, "status": "speaking"}

    async def end(self, reason: str) -> None:
        """Keep the ending."""
        self.endings.append(reason)


def run_conversation(answers: list[str]) -> tuple[FakeTTS, FakeTimeline]:
    """Run a scripted interview end to end against the fakes."""
    clock = FakeClock()
    tts = FakeTTS(clock)
    timeline = FakeTimeline()
    conversation = Conversation(
        interviewer=ScriptedInterviewer(
            "Welcome. Tell me about yourself.",
            ["What did you build last year?", "What would you change?"],
        ),
        stt=FakeSTT(clock, answers),
        tts=tts,
        timeline=timeline,
        clock=clock,
    )
    asyncio.run(conversation.run())
    return tts, timeline


class TestTheConversationIsTheTranscriptsSourceOfTruth:
    """Everything said lands, in order, with words on one clock."""

    def test_the_agent_speaks_the_opening_and_posts_it_before_listening(self) -> None:
        """The first batch is the agent's own words as a final segment."""
        tts, timeline = run_conversation(["I built a payments migration"])

        assert tts.spoken[0] == "Welcome. Tell me about yourself."
        first = timeline.batches[0]
        assert first[0]["type"] == "transcript.segment.final"
        payload = first[0]["payload"]
        assert isinstance(payload, dict)
        assert payload["speaker"] == "interviewer"
        assert payload["text"] == "Welcome. Tell me about yourself."
        assert first[1]["type"] == "turn.boundary"
        boundary = first[1]["payload"]
        assert isinstance(boundary, dict)
        assert boundary["speaker"] == "interviewer"
        # Measured, stored: ADR-0012's budget is checked against numbers.
        assert "latency_ms" in boundary
        assert boundary["model_version"] == "scripted"

    def test_every_segment_has_words_inside_its_span_on_a_monotonic_clock(self) -> None:
        """The contract's rule, held here before the server ever sees it."""
        _, timeline = run_conversation(["I built a payments migration", "Less coupling"])

        last_end = -1
        for batch in timeline.batches:
            for event in batch:
                if event["type"] != "transcript.segment.final":
                    continue
                payload = event["payload"]
                assert isinstance(payload, dict)
                assert payload["start_ms"] >= last_end
                assert payload["end_ms"] > payload["start_ms"]
                words = payload["words"]
                assert isinstance(words, list) and words
                for word in words:
                    assert (
                        payload["start_ms"]
                        <= word["start_ms"]
                        < word["end_ms"]
                        <= payload["end_ms"]
                    )
                last_end = int(payload["end_ms"])

    def test_the_candidates_words_are_posted_verbatim(self) -> None:
        """What the candidate said is what the timeline gets, unedited."""
        _, timeline = run_conversation(["I built a payments migration"])

        candidate = [
            event["payload"]
            for batch in timeline.batches
            for event in batch
            if event["type"] == "transcript.segment.final"
            and isinstance(event["payload"], dict)
            and event["payload"]["speaker"] == "candidate"
        ]
        assert len(candidate) == 1
        assert candidate[0]["text"] == "I built a payments migration"

    def test_the_script_ends_the_interview_after_the_last_answer(self) -> None:
        """Two questions, two answers, then silence: no filler question."""
        tts, _ = run_conversation(["one", "two", "three"])

        assert tts.spoken == [
            "Welcome. Tell me about yourself.",
            "What did you build last year?",
            "What would you change?",
        ]

    def test_the_interviewer_asks_the_platform_to_seal_when_it_is_finished(self) -> None:
        """ICT-10: the interviewer's own ending reaches the server.

        This used to return out of the loop and stop. The interview then sat
        in progress until a grace window or a timeout closed it, so a
        transcript the interviewer had finished with was sealed later by
        something that only knew the candidate had gone quiet, and the record
        said the wrong thing about how it ended.
        """
        _, timeline = run_conversation(["one", "two", "three"])

        assert timeline.endings == ["interviewer"], (
            "the interviewer stopped without asking the platform to seal"
        )

    def test_the_interview_is_ended_once_however_the_loop_leaves(self) -> None:
        """A second request would be a second ending for one interview.

        The server is idempotent, so a duplicate would converge rather than
        corrupt anything, but sending one means the agent does not know
        whether it has ended the interview, and that is the state where it
        starts speaking into a sealed session.
        """
        _, timeline = run_conversation(["one", "two", "three", "four", "five"])

        assert len(timeline.endings) == 1


# What the platform answers when a proposal is accepted.
ACCEPTED = {
    "result": "accepted",
    "directive": {
        "directive_id": "11111111-1111-7000-8000-000000000001",
        "action": "ask_question",
        "content": "The words Go actually authorized.",
        "stage_id": "intro",
        "status": "accepted",
    },
}

# The projection that turns the loop into a controller. Without it the agent
# runs as it did, which is what makes the rollout per boundary possible.
LIVE_CONTEXT: dict[str, object] = {
    "schema_version": "controller-context-1",
    "connection_epoch": 1,
    "based_on_cursor": 4,
    "expected_state_digest": "sha256:abc",
    "stage_id": "intro",
    # A real pacing policy, with a tolerance small enough that a test can
    # actually wait it out. The numbers differ from the platform's; what is
    # under test here is that the agent applies whatever the projection says,
    # and turn-assembly.json is where the platform's own numbers are held.
    "pacing": {
        "version": "turn-pacing-1",
        "silence_tolerance_ms": 100,
        "maximum_answer_ms": 180_000,
        "flush_after_done_ms": 1_500,
        "accommodation_factor": 1,
        "persona_patience_scale": 1,
    },
}


def _controlled(outcome: dict[str, object], answers: list[str]) -> tuple[FakeTTS, FakeTimeline]:
    """Run a conversation with a controller context and a scripted platform."""
    clock = FakeClock()
    tts = FakeTTS(clock)
    timeline = FakeTimeline(outcome)
    conversation = Conversation(
        interviewer=ScriptedInterviewer("Welcome. Tell me about yourself.", []),
        stt=FakeSTT(clock, answers),
        tts=tts,
        timeline=timeline,
        clock=clock,
        context=LIVE_CONTEXT,
    )
    asyncio.run(conversation.run())
    return tts, timeline


class FakeController(FakeTimeline):
    """A platform that folds what it is told and refuses stale proposals.

    The fake that matters, and the one whose absence hid a defect that would
    have silenced every controlled interview after its opening question.

    A timeline answering one canned outcome cannot distinguish an agent
    tracking the session's state from an agent frozen at room-join, because
    for exactly one turn the two are identical, and one turn is all the
    scripted tests ever ran. This one advances a cursor as Go's fold does and
    refuses on the same comparison `checkIdentity` makes, so a proposal
    computed against a state the session has left is refused here for the
    reason it would be refused in production.
    """

    def __init__(self, cursor: int = 4) -> None:
        """Start at a cursor, as a session mid-interview would be."""
        super().__init__(ACCEPTED)
        self.cursor = cursor
        self.refused_stale = 0

    def _digest(self) -> str:
        # Any function of the cursor will do. The point is that it moves when
        # the state moves, so an agent replaying a remembered digest is caught
        # by the digest check even if it somehow guessed the cursor.
        return f"sha256:state-{self.cursor}"

    async def post(self, events: list[dict[str, object]], *, return_context: bool = False) -> None:
        """Fold the batch, advancing the cursor per event as the server does."""
        await super().post(events)
        self.cursor += len(events)

    async def context(self) -> dict[str, object]:
        """Serve the projection as it stands now."""
        return {
            **LIVE_CONTEXT,
            "based_on_cursor": self.cursor,
            "expected_state_digest": self._digest(),
        }

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Judge the proposal against the state as it now stands."""
        self.proposals.append(proposal)
        if (
            proposal["based_on_cursor"] != self.cursor
            or proposal["expected_state_digest"] != self._digest()
        ):
            self.refused_stale += 1
            return {"result": "refused_stale_recompute", "reason_code": "STALE_CURSOR"}
        # Accepting a directive is itself a folded event.
        self.cursor += 1
        return ACCEPTED


class FakeRacingController(FakeController):
    """A platform something else writes to, once, while a proposal is in flight.

    The narrow case refreshing cannot close: the agent reads a state that is
    true, and it stops being true before the proposal arrives.
    """

    def __init__(self) -> None:
        """Fold one foreign event during the first proposal, then behave."""
        super().__init__()
        self.raced = False

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Let a pause land between the agent's read and its proposal."""
        if not self.raced:
            self.raced = True
            self.cursor += 1
        return await super().propose(proposal)


def _controlled_multi_turn(answers: list[str]) -> tuple[FakeTTS, FakeController]:
    """Run a controlled interview long enough for the state to move under it."""
    clock = FakeClock()
    tts = FakeTTS(clock)
    timeline = FakeController()
    conversation = Conversation(
        interviewer=ScriptedInterviewer(
            "Welcome. Tell me about yourself.",
            ["What did you build last year?", "What would you change?"],
        ),
        stt=FakeSTT(clock, answers, falls_silent=True),
        tts=tts,
        timeline=timeline,
        clock=clock,
        context=asyncio.run(timeline.context()),
    )
    asyncio.run(conversation.run())
    return tts, timeline


class CountingInterviewer(ScriptedInterviewer):
    """A scripted interviewer that remembers what it was asked to respond to."""

    def __init__(self, opening: str, questions: list[str]) -> None:
        """Start with nothing heard."""
        super().__init__(opening, questions)
        self.answers: list[str] = []

    async def next_question(self, candidate_said: str) -> Turn | None:
        """Keep the answer, then behave as the script says."""
        self.answers.append(candidate_said)
        return await super().next_question(candidate_said)


class FragmentedSTT:
    """One answer arriving as several recognitions, as recognisers deliver it.

    The shape the old loop got wrong. A candidate says one sentence and the
    provider finalizes it in pieces, so an agent that treated each final as an
    answer asked the model to respond to half a thought.
    """

    def __init__(self, clock: FakeClock, fragments: list[str]) -> None:
        """Deliver the fragments back to back, then fall silent."""
        self._clock = clock
        self._fragments = fragments

    async def segments(self) -> AsyncIterator[TranscriptSegment]:
        """Yield each fragment 50ms after the last, inside any real tolerance."""
        for fragment in self._fragments:
            self._clock.advance(50)
            start = self._clock.now_ms()
            self._clock.advance(400)
            yield TranscriptSegment(
                speaker="candidate",
                text=fragment,
                start_ms=start,
                end_ms=self._clock.now_ms(),
                confidence=0.9,
                words=(
                    TranscriptWord(
                        text=fragment,
                        start_ms=start,
                        end_ms=self._clock.now_ms(),
                        confidence=0.9,
                    ),
                ),
            )
        self._clock.advance(5_000)
        await asyncio.sleep(0.35)


def boundaries_of(timeline: FakeTimeline, speaker: str) -> list[dict[str, object]]:
    """Every turn boundary posted for one speaker."""
    found = []
    for batch in timeline.batches:
        for event in batch:
            if event["type"] != "turn.boundary":
                continue
            payload = event["payload"]
            assert isinstance(payload, dict)
            if payload.get("speaker") == speaker:
                found.append(payload)
    return found


class TestTheAgentAsksAboutAnswersRatherThanFragments:
    """Assembly, where it has to happen: before the question is asked.

    A recogniser finalizes mid-sentence. The candidate says "we migrated the
    payments service", draws breath, and says "over about four months"; the
    old loop posted a candidate boundary after each and called the model
    twice, so the interviewer followed up on a noun phrase while they were
    still talking. The server assembles the same turns from the events
    afterwards, which makes the record right and arrives far too late.

    Worse, the boundary per fragment collapsed the server's assembler too. Its
    chunking-invariance property held only for event streams the agent never
    produced.
    """

    def _run(self, fragments: list[str]) -> tuple[CountingInterviewer, FakeTimeline]:
        # Run controlled, because the projection is where the pacing comes
        # from and pacing is the whole subject here. LIVE_CONTEXT carries a
        # tolerance a test can wait out; the platform's own numbers are held
        # in turn-assembly.json and asserted against Go.
        clock = FakeClock()
        timeline = FakeTimeline(ACCEPTED)
        interviewer = CountingInterviewer("Tell me about a project.", ["And then?"])
        conversation = Conversation(
            interviewer=interviewer,
            stt=FragmentedSTT(clock, fragments),
            tts=FakeTTS(clock),
            timeline=timeline,
            clock=clock,
            context=LIVE_CONTEXT,
        )
        asyncio.run(conversation.run())
        return interviewer, timeline

    def test_one_answer_in_three_pieces_is_asked_about_once(self) -> None:
        """Three recognitions, one answer, one question."""
        interviewer, _ = self._run(
            ["we migrated the payments service", "over about four months", "with two people"]
        )

        assert len(interviewer.answers) == 1, (
            f"the model was asked {len(interviewer.answers)} times about one answer: "
            f"{interviewer.answers}"
        )

    def test_the_model_is_given_the_whole_answer(self) -> None:
        """Joined from the accepted finals, in order, and nothing else."""
        interviewer, _ = self._run(["we migrated the payments service", "over about four months"])

        assert interviewer.answers[0] == "we migrated the payments service over about four months"

    def test_one_boundary_is_posted_per_answer(self) -> None:
        """The server's assembler reads these, and one per fragment defeats it."""
        _, timeline = self._run(
            ["we migrated the payments service", "over about four months", "with two people"]
        )

        candidate = boundaries_of(timeline, "candidate")
        assert len(candidate) == 1, f"{len(candidate)} boundaries for one answer"

    def test_the_boundary_says_why_the_answer_ended(self) -> None:
        """A reviewer cannot recover this from the offsets.

        Finishing and being cut off by a length policy look identical in the
        timings, and they are not the same thing to explain.
        """
        _, timeline = self._run(["we migrated the payments service"])

        candidate = boundaries_of(timeline, "candidate")
        assert candidate[0]["completion_kind"] == "silence_timeout"
        assert candidate[0]["pacing_version"] == "turn-pacing-1"

    def test_the_boundary_cites_the_segments_the_timeline_holds(self) -> None:
        """Citations that name nothing are worse than no citations.

        Evaluation reads the original segments at their exact offsets, and
        these ids are what connects an assembled answer to them. An id
        generated separately from the one the segment was posted under would
        resolve to no row at all.
        """
        _, timeline = self._run(["we migrated the payments service", "over about four months"])

        posted = {
            str(event["event_id"])
            for batch in timeline.batches
            for event in batch
            if event["type"] == "transcript.segment.final"
            and isinstance(event["payload"], dict)
            and event["payload"].get("speaker") == "candidate"
        }
        cited = boundaries_of(timeline, "candidate")[0]["segment_ids"]
        assert isinstance(cited, list)
        assert set(cited) <= posted, f"cited segments nobody posted: {set(cited) - posted}"
        assert len(cited) == 2

    def test_every_fragment_still_reaches_the_transcript(self) -> None:
        """Assembly must not hold recognitions back.

        The transcript is the record of what was said, and a fragment held
        while the agent waits to see whether more is coming is a fragment
        missing from it if the connection drops. What waits is the boundary,
        which is a claim about the answer being over.
        """
        _, timeline = self._run(
            ["we migrated the payments service", "over about four months", "with two people"]
        )

        candidate_segments = [
            event
            for batch in timeline.batches
            for event in batch
            if event["type"] == "transcript.segment.final"
            and isinstance(event["payload"], dict)
            and event["payload"].get("speaker") == "candidate"
        ]
        assert len(candidate_segments) == 3


class TestAControlledInterviewKeepsSpeakingPastItsOpening:
    """The state moves under a live conversation, and the agent moves with it.

    Every proposal is bound to the cursor and digest it was computed from, so
    an agent that remembers the projection it joined with is correct exactly
    once. Speaking the opening advances the fold; from then on every proposal
    it makes describes a state the session has left, is refused stale, and
    reaches the candidate as silence. The interview would ask one question and
    then sit there.
    """

    def test_every_question_is_spoken_and_none_is_refused_as_stale(self) -> None:
        """Three questions asked means three questions reached the candidate."""
        tts, timeline = _controlled_multi_turn(["I build things.", "Not much."])

        assert timeline.refused_stale == 0, (
            f"{timeline.refused_stale} proposals were computed against a state "
            "the session had already left"
        )
        assert len(tts.spoken) == 3, f"the interview went quiet after {len(tts.spoken)}"

    def test_each_proposal_carries_the_cursor_the_session_is_actually_at(self) -> None:
        """The binding is only worth having if it tracks something."""
        _, timeline = _controlled_multi_turn(["I build things.", "Not much."])

        cursors = [proposal["based_on_cursor"] for proposal in timeline.proposals]
        assert cursors == sorted(set(cursors)), (
            f"the agent reused or went back on a cursor: {cursors}"
        )

    def test_a_stale_refusal_is_answered_by_reading_the_state_again(self) -> None:
        """What `refused_stale_recompute` exists to ask for.

        Refreshing before proposing removes the systematic staleness but not
        the race: a pause, a reconnect or another worker can fold something
        between the read and the proposal landing. Go separates recomputable
        refusals from terminal ones so that this case is recovered rather
        than dropped, and an agent that logged it and moved on would turn
        every such race into a question the candidate never hears.
        """
        clock = FakeClock()
        tts = FakeTTS(clock)
        timeline = FakeRacingController()
        conversation = Conversation(
            interviewer=ScriptedInterviewer("Welcome.", []),
            stt=FakeSTT(clock, []),
            tts=tts,
            timeline=timeline,
            clock=clock,
            context=asyncio.run(timeline.context()),
        )
        asyncio.run(conversation.run())

        assert timeline.refused_stale == 1, "the race did not happen"
        assert len(timeline.proposals) == 2, "the agent did not recompute"
        assert tts.spoken, "a recoverable refusal was dropped and nothing was said"

    def test_the_client_the_worker_actually_builds_can_serve_the_refresh(self) -> None:
        """The fake having the method proves nothing about production.

        `_refresh_context` asks the timeline whether it can re-read, and a
        client without the method answers no and refreshes nothing. Every
        test above would still pass while the deployed agent went silent
        after its opening question, which is the shape of defect this whole
        class exists to catch. Assert against the class the worker wires.
        """
        from prepeet_ai.agent.timeline import PlatformTimeline

        for method in ("post", "propose", "report_speech", "context", "end"):
            assert callable(getattr(PlatformTimeline, method, None)), (
                f"the production timeline cannot {method}, so the agent will "
                "silently run without it"
            )

    def test_a_projection_that_cannot_be_read_leaves_the_session_controlled(self) -> None:
        """The dangerous half of refreshing.

        `_controlled` is "there is a context". If a failed read overwrote the
        projection with its empty answer, the session would quietly stop
        being controlled and the next thing the candidate heard would be a
        model's words that nothing had authorized. A stale projection costs a
        refused proposal; an absent one costs the guarantee.
        """
        clock = FakeClock()
        tts = FakeTTS(clock)
        timeline = FakeController()

        async def unreadable() -> dict[str, object]:
            return {}

        timeline.context = unreadable  # type: ignore[method-assign]
        conversation = Conversation(
            interviewer=ScriptedInterviewer("Welcome.", ["And then?"]),
            stt=FakeSTT(clock, ["I build things."]),
            tts=tts,
            timeline=timeline,
            clock=clock,
            context=LIVE_CONTEXT,
        )
        asyncio.run(conversation.run())

        assert timeline.proposals, "the session stopped proposing altogether"
        assert tts.spoken == [], f"unauthorized words reached the candidate: {tts.spoken}"


class TestNothingIsSpokenWithoutAnAcceptedDirective:
    """The rule the whole controller rests on.

    A model's reply is a suggestion until Go has validated it against the
    state it was computed from and committed a record of what the interviewer
    may say. Treating plain text as a command means a control signal a model
    can emit by accident reaches a person sitting in a live interview.
    """

    def test_an_accepted_directive_is_what_gets_spoken(self) -> None:
        """The authorized words, not the model's own.

        They are usually the same. When they are not, speaking the model's
        version would say something that had been validated and then edited.
        """
        tts, timeline = _controlled(ACCEPTED, [])

        assert timeline.proposals, "nothing was proposed"
        assert tts.spoken == ["The words Go actually authorized."]

    def test_a_refused_proposal_is_never_spoken(self) -> None:
        """A refusal reaches the candidate as silence, not as the question."""
        refused = {"result": "refused_terminal", "reason_code": "PROHIBITED_CONTENT"}
        tts, timeline = _controlled(refused, [])

        assert timeline.proposals, "nothing was proposed"
        assert tts.spoken == [], f"a refused proposal was spoken: {tts.spoken}"

    def test_the_proposal_carries_what_binds_it_to_the_state(self) -> None:
        """Without these three, a stale proposal cannot be detected at all."""
        _, timeline = _controlled(ACCEPTED, [])

        proposal = timeline.proposals[0]
        assert proposal["based_on_cursor"] == 4
        assert proposal["expected_state_digest"] == "sha256:abc"
        assert proposal["connection_epoch"] == 1
        assert proposal["schema_version"] == "action-proposal-2"
        assert proposal["reason_code"], "a proposal with no reason cannot be explained later"

    def test_speech_is_claimed_before_it_starts_and_reported_when_it_ends(self) -> None:
        """Start and completion are facts, not inferences from timing."""
        _, timeline = _controlled(ACCEPTED, [])

        events = [event for _, event, _ in timeline.speech]
        assert events == ["started", "completed"]
        assert timeline.speech[1][2], "nothing was recorded as heard"

    def test_a_worker_that_did_not_claim_stays_silent(self) -> None:
        """Otherwise a redelivered directive reaches the candidate twice."""
        clock = FakeClock()
        tts = FakeTTS(clock)
        timeline = FakeTimeline(ACCEPTED)
        timeline.claims_refused = True
        conversation = Conversation(
            interviewer=ScriptedInterviewer("Welcome.", []),
            stt=FakeSTT(clock, []),
            tts=tts,
            timeline=timeline,
            clock=clock,
            context=LIVE_CONTEXT,
        )
        asyncio.run(conversation.run())

        assert tts.spoken == [], "a worker spoke a directive it had not claimed"

    def test_without_a_context_the_loop_runs_unchanged(self) -> None:
        """The controller rolls out per boundary.

        A session with no projection is still an interview somebody is
        sitting in, and it must not be one that fails to start.
        """
        tts, timeline = run_conversation(["one"])

        assert timeline.proposals == []
        assert tts.spoken[0] == "Welcome. Tell me about yourself."


class InterruptedTTS:
    """A speaker the candidate talks over partway through (ICT-11)."""

    def __init__(self, clock: FakeClock, after_fraction: float) -> None:
        """Cut every utterance off at the given fraction of its length."""
        self.spoken: list[str] = []
        self._clock = clock
        self._fraction = after_fraction

    async def speak(self, text: str) -> Spoken:
        """Play part of the utterance and report how much."""
        self.spoken.append(text)
        whole = 100 * len(text.split())
        played = int(whole * self._fraction)
        self._clock.advance(played)
        return Spoken(played_ms=played, whole_ms=whole)


class TestAnInterruptedQuestionIsRecordedAsHeard:
    """The provenance question barge-in creates.

    Once speech can be cut short, what the interviewer was authorized to say
    and what the candidate actually heard are different strings. A transcript
    showing the first would show somebody answering a question nobody finished
    asking, and every reader afterwards would take the answer as a response to
    the whole thing.
    """

    def _run(self, fraction: float) -> FakeTimeline:
        clock = FakeClock()
        tts = InterruptedTTS(clock, fraction)
        timeline = FakeTimeline()
        conversation = Conversation(
            interviewer=ScriptedInterviewer(
                "Welcome. Tell me about a piece of work you led recently.", []
            ),
            stt=FakeSTT(clock, []),
            tts=tts,
            timeline=timeline,
            clock=clock,
        )
        asyncio.run(conversation.run())
        return timeline

    def test_the_transcript_carries_what_was_heard(self) -> None:
        """Half the audio played is about half the words in the record."""
        timeline = self._run(0.5)

        segment = timeline.batches[0][0]
        payload = segment["payload"]
        assert isinstance(payload, dict)
        heard = str(payload["text"])

        authorized = "Welcome. Tell me about a piece of work you led recently."
        assert heard != authorized, "an interrupted question was recorded as though it finished"
        assert authorized.startswith(heard), f"{heard!r} is not the opening of what was authorized"
        assert heard, "nothing at all was recorded from half an utterance"

    def test_the_interruption_and_the_authorized_text_are_both_durable(self) -> None:
        """A reviewer sees an interruption rather than inferring one."""
        timeline = self._run(0.5)

        boundary = timeline.batches[0][1]
        payload = boundary["payload"]
        assert isinstance(payload, dict)
        assert payload["interrupted"] is True
        assert payload["authorized_text"] == (
            "Welcome. Tell me about a piece of work you led recently."
        )

    def test_an_uninterrupted_question_carries_no_difference(self) -> None:
        """Nothing to explain, so nothing recorded to explain it."""
        timeline = self._run(1.0)

        boundary = timeline.batches[0][1]
        payload = boundary["payload"]
        assert isinstance(payload, dict)
        assert payload["interrupted"] is False
        assert payload["authorized_text"] == ""

    def test_words_stay_inside_the_span_that_actually_played(self) -> None:
        """The segment's clock describes the audio, not the plan."""
        timeline = self._run(0.5)

        payload = timeline.batches[0][0]["payload"]
        assert isinstance(payload, dict)
        words = payload["words"]
        assert isinstance(words, list)
        for word in words:
            assert isinstance(word, dict)
            assert int(word["start_ms"]) >= int(payload["start_ms"])
            assert int(word["end_ms"]) <= int(payload["end_ms"])


class TestSpokenSegments:
    """The interviewer's own words become an honest, approximate segment."""

    def test_words_spread_evenly_and_stay_inside_the_span(self) -> None:
        """Even spacing over the measured duration, never outside it."""
        segment = spoken_segment("Tell me about it", start_ms=1000, duration_ms=2000)

        assert segment.start_ms == 1000
        assert segment.end_ms == 3000
        assert [w.text for w in segment.words] == ["Tell", "me", "about", "it"]
        for word in segment.words:
            assert 1000 <= word.start_ms < word.end_ms <= 3000


class TestTheTimelineClient:
    """The request the platform's internal surface expects, exactly."""

    def test_posts_with_the_bearer_and_the_candidate_and_no_sequences(self) -> None:
        """Token, body shape, and the URL, observed by a real HTTP server."""
        received: dict[str, object] = {}

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self) -> None:
                length = int(self.headers.get("Content-Length", "0"))
                received["path"] = self.path
                received["authorization"] = self.headers.get("Authorization")
                received["body"] = json.loads(self.rfile.read(length))
                self.send_response(200)
                self.send_header("Content-Length", "2")
                self.end_headers()
                self.wfile.write(b"{}")

            def log_message(self, *args: object) -> None:
                """Quiet."""

        httpd = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        try:
            timeline = PlatformTimeline(
                TimelineTarget(
                    api_url=f"http://127.0.0.1:{httpd.server_port}",
                    service_token="agent-secret",
                    session_id="ses-1",
                    candidate_id="cand-1",
                )
            )
            asyncio.run(timeline.post([{"event_id": "e1", "type": "turn.boundary"}]))
        finally:
            httpd.shutdown()

        assert received["path"] == "/api/v1/internal/interviews/ses-1/events"
        assert received["authorization"] == "Bearer agent-secret"
        body = received["body"]
        assert isinstance(body, dict)
        assert body["candidate_id"] == "cand-1"
        # The agent states only what it observed. Asserting a mode is what
        # let a screening session be written as practice.
        assert "mode" not in body
        assert "sequence" not in body["events"][0]

    def test_the_ending_reaches_the_internal_end_surface(self) -> None:
        """ICT-10 on the wire: the reason, the candidate, and no cursor.

        No cursor because the agent does not have one. Sending a guessed one
        would leave a final segment that landed during the request outside
        the seal, which is the last thing the candidate said.
        """
        received: dict[str, object] = {}

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self) -> None:
                length = int(self.headers.get("Content-Length", "0"))
                received["path"] = self.path
                received["authorization"] = self.headers.get("Authorization")
                received["body"] = json.loads(self.rfile.read(length))
                self.send_response(200)
                self.send_header("Content-Length", "2")
                self.end_headers()
                self.wfile.write(b"{}")

            def log_message(self, *args: object) -> None:
                """Quiet."""

        httpd = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        try:
            timeline = PlatformTimeline(
                TimelineTarget(
                    api_url=f"http://127.0.0.1:{httpd.server_port}",
                    service_token="agent-secret",
                    session_id="ses-1",
                    candidate_id="cand-1",
                )
            )
            asyncio.run(timeline.end("interviewer"))
        finally:
            httpd.shutdown()

        assert received["path"] == "/api/v1/internal/interviews/ses-1/end"
        assert received["authorization"] == "Bearer agent-secret"
        body = received["body"]
        assert isinstance(body, dict)
        assert body == {"candidate_id": "cand-1", "reason": "interviewer"}

    def test_a_refused_ending_is_raised_rather_than_swallowed(self) -> None:
        """An agent that thinks it ended an interview it did not is worse than one that failed."""

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self) -> None:
                body = b'{"error":{}}'
                self.send_response(409)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *args: object) -> None:
                """Quiet."""

        httpd = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        try:
            timeline = PlatformTimeline(
                TimelineTarget(
                    api_url=f"http://127.0.0.1:{httpd.server_port}",
                    service_token="agent-secret",
                    session_id="ses-1",
                    candidate_id="cand-1",
                )
            )
            try:
                asyncio.run(timeline.end("interviewer"))
            except TimelineRefusedError as refused:
                assert refused.status == 409
            else:
                raise AssertionError("a refused ending was swallowed")
        finally:
            httpd.shutdown()

    def test_a_refusal_is_raised_with_the_platforms_answer(self) -> None:
        """A 401 is not swallowed: the agent must know it is not writing."""

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_POST(self) -> None:
                body = b'{"error":{}}'
                self.send_response(401)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *args: object) -> None:
                """Quiet."""

        httpd = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        try:
            timeline = PlatformTimeline(
                TimelineTarget(
                    api_url=f"http://127.0.0.1:{httpd.server_port}",
                    service_token="wrong",
                    session_id="ses-1",
                    candidate_id="cand-1",
                )
            )
            try:
                asyncio.run(timeline.post([]))
            except TimelineRefusedError as refused:
                assert refused.status == 401
            else:
                raise AssertionError("a 401 was swallowed")
        finally:
            httpd.shutdown()


class TestARestartedWorkerSpeaksWhatWasOwed:
    """Criterion 5: a restart loses no position and repeats no heard question.

    The directive was persisted before the previous worker started speaking.
    A new worker that asked the model for an opening would be deciding again
    from a state the interview had already moved past, and would either repeat
    a question the candidate heard or skip the one they were waiting for. The
    projection carries the directive still owed, and the new worker speaks
    that and nothing else.
    """

    OWED: ClassVar[dict[str, object]] = {
        "directive_id": "11111111-1111-7000-8000-000000000009",
        "action": "ask_question",
        "stage_id": "depth",
        "content": "What did you weigh in that decision?",
        "status": "accepted",
    }

    def _resume(self, timeline: FakeTimeline) -> tuple[CountingInterviewer, FakeTTS]:
        """Join a room whose projection says a question is still owed."""
        clock = FakeClock()
        tts = FakeTTS(clock)
        interviewer = CountingInterviewer("Welcome. Tell me about yourself.", ["And then?"])
        conversation = Conversation(
            interviewer=interviewer,
            stt=FakeSTT(clock, []),
            tts=tts,
            timeline=timeline,
            clock=clock,
            context={**LIVE_CONTEXT, "pending_directive": self.OWED},
        )
        asyncio.run(conversation.run())
        return interviewer, tts

    def test_the_owed_directive_is_spoken_instead_of_a_new_opening(self) -> None:
        """The question the candidate was waiting for, and not a fresh one."""
        timeline = FakeTimeline(ACCEPTED)

        _, tts = self._resume(timeline)

        assert tts.spoken == ["What did you weigh in that decision?"]
        assert timeline.proposals == [], "the resuming worker asked the model to decide again"

    def test_the_claim_still_happens_so_two_workers_cannot_both_speak(self) -> None:
        """Resuming goes through the same claim every utterance does."""
        timeline = FakeTimeline(ACCEPTED)

        self._resume(timeline)

        assert timeline.speech[0] == (self.OWED["directive_id"], "started", "")

    def test_a_directive_another_worker_holds_is_left_to_them(self) -> None:
        """Silence, and no opening either.

        A claim refused means somebody else is mid-sentence. Starting the
        owed question again would play it over theirs; asking for an opening
        would open an interview somebody is already running.
        """
        timeline = FakeTimeline(ACCEPTED)
        timeline.claims_refused = True

        _, tts = self._resume(timeline)

        assert tts.spoken == []
        assert timeline.proposals == []


class TestTheEndingSaysWhatHappened:
    """Criterion 14: every ending names itself, so the seal can converge on one.

    The agent used to seal every session as an interviewer ending. A retake's
    single answer landing and an interview run out of time are different
    endings, and a record that filed them all under one name has no way to
    find either afterwards.
    """

    def test_a_retake_seals_as_a_retake(self) -> None:
        """The reason the worker passed is the reason the platform is asked to seal with."""
        clock = FakeClock()
        timeline = FakeTimeline()
        conversation = Conversation(
            interviewer=ScriptedInterviewer("One more time: what would you change?", []),
            stt=FakeSTT(clock, ["I would ship smaller."]),
            tts=FakeTTS(clock),
            timeline=timeline,
            clock=clock,
            ending="retake",
        )
        asyncio.run(conversation.run())

        assert timeline.endings == ["retake"]

    def test_running_out_of_time_seals_as_a_deadline(self) -> None:
        """The refusal that means the interview is over is acted on.

        Past the ceiling the controller refuses everything but ending. An
        agent that logged that and kept listening would leave a candidate who
        has been told nothing sitting in silence until the platform's timer
        sealed for them, with a record saying the interviewer ended it.
        """
        clock = FakeClock()
        tts = FakeTTS(clock)
        timeline = FakeTimeline({"result": "refused_terminal", "reason_code": "PAST_HARD_DEADLINE"})
        conversation = Conversation(
            interviewer=ScriptedInterviewer("Welcome.", ["And then?"]),
            stt=FakeSTT(clock, ["An answer."]),
            tts=tts,
            timeline=timeline,
            clock=clock,
            context=LIVE_CONTEXT,
        )
        asyncio.run(conversation.run())

        assert timeline.endings == ["deadline"]
        assert tts.spoken == [], "something was spoken past the ceiling"


class ObligatedController(FakeController):
    """A platform that owes a disclosure before the first question can leave the opening.

    Refuses a question with OBLIGATION_OWED while the recording reminder has
    not been given, accepts the disclosure only in its pinned words, and
    stops owing it once it has been spoken.
    """

    PINNED = "Before we begin: this interview is being recorded and transcribed."

    def __init__(self) -> None:
        """Start owing the reminder."""
        super().__init__()
        self.given: list[str] = []

    async def context(self) -> dict[str, object]:
        """The projection, with what is still owed."""
        base = await super().context()
        if "recording-reminder" not in self.given:
            base["obligations_owed"] = [
                {
                    "id": "recording-reminder",
                    "stage_id": "intro",
                    "text": self.PINNED,
                    "due": "now",
                }
            ]
        return base

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Judge the proposal against what is owed, then as the controller would."""
        if proposal["action"] == "give_obliged_disclosure":
            self.proposals.append(proposal)
            if proposal.get("obligation_id") != "recording-reminder":
                return {"result": "refused_terminal", "reason_code": "UNKNOWN_OBLIGATION"}
            if proposal["content"] != self.PINNED:
                return {"result": "refused_terminal", "reason_code": "DISCLOSURE_NOT_VERBATIM"}
            self.given.append("recording-reminder")
            self.cursor += 1
            return {
                "result": "accepted",
                "directive": {
                    "directive_id": "11111111-1111-7000-8000-00000000000d",
                    "action": "give_obliged_disclosure",
                    "content": self.PINNED,
                    "stage_id": "intro",
                    "status": "accepted",
                },
            }
        if "recording-reminder" not in self.given:
            self.proposals.append(proposal)
            return {"result": "refused_terminal", "reason_code": "OBLIGATION_OWED"}
        return await super().propose(proposal)


class TestARequiredDisclosureIsGivenByTheAgentInItsPinnedWords:
    """Criterion 17: a disclosure is a controller obligation, not a prompt suggestion.

    The controller refuses to let the interview move on while one is owed.
    That refusal is actionable without a model: the words are in the
    projection, and the agent delivers them itself, which is also what
    makes a disclosure survive a provider that is not answering.
    """

    def _run(self) -> tuple[FakeTTS, ObligatedController]:
        clock = FakeClock()
        tts = FakeTTS(clock)
        timeline = ObligatedController()
        conversation = Conversation(
            interviewer=ScriptedInterviewer("Welcome. Tell me about yourself.", []),
            stt=FakeSTT(clock, []),
            tts=tts,
            timeline=timeline,
            clock=clock,
            context=asyncio.run(timeline.context()),
        )
        asyncio.run(conversation.run())
        return tts, timeline

    def test_the_disclosure_is_spoken_before_the_question_it_was_blocking(self) -> None:
        """First the pinned words, then what the model wanted to say."""
        tts, timeline = self._run()

        assert tts.spoken[0] == ObligatedController.PINNED
        assert len(tts.spoken) == 2, f"the blocked question was never asked: {tts.spoken}"
        assert timeline.given == ["recording-reminder"]

    def test_the_disclosure_is_proposed_as_its_own_action_with_the_obligation_named(self) -> None:
        """Not a question that happens to contain the words."""
        _, timeline = self._run()

        disclosure = next(p for p in timeline.proposals if p["action"] == "give_obliged_disclosure")
        assert disclosure["obligation_id"] == "recording-reminder"
        assert disclosure["content"] == ObligatedController.PINNED
        assert disclosure["model_provenance"]["model"] == "pinned"

    def test_the_words_are_the_projections_and_not_a_models(self) -> None:
        """A paraphrase is refused, so the agent must not compose one."""
        _, timeline = self._run()

        refused = [p for p in timeline.proposals if p.get("reason_code") == "REQUIRED_DISCLOSURE"]
        assert refused and all(p["content"] == ObligatedController.PINNED for p in refused)


class PausingSTT:
    """A candidate who says one thing and then thinks, for longer than any tolerance.

    The stream stays open the whole time. This is the candidate the explicit
    ending exists for: under an explicit turn mode silence never closes the
    answer, so without a control they can reach they would never be asked
    another question.
    """

    def __init__(self, clock: FakeClock, on_pause: Callable[[], None]) -> None:
        """Say one thing, then call back while pausing so a test can press done."""
        self._clock = clock
        self._on_pause = on_pause

    async def segments(self) -> AsyncIterator[TranscriptSegment]:
        """One recognition, then a long think."""
        self._clock.advance(200)
        start = self._clock.now_ms()
        self._clock.advance(900)
        yield TranscriptSegment(
            speaker="candidate",
            text="let me think about that",
            start_ms=start,
            end_ms=self._clock.now_ms(),
            confidence=0.9,
            words=(
                TranscriptWord(
                    text="let", start_ms=start, end_ms=self._clock.now_ms(), confidence=0.9
                ),
            ),
        )
        await asyncio.sleep(0.05)
        self._on_pause()
        await asyncio.sleep(0.3)


class TestTheCandidateCanEndAnAnswerThemselves:
    """Criterion 2: the explicit ending, from a control the candidate can reach.

    It arrives over the room's data channel rather than from recognition, and
    it has to be folded in order with the recognitions: a done that jumped the
    queue would close the answer before the last thing they said had been
    recognised, and that sentence would open the next turn instead of ending
    this one.
    """

    def _run(self, turn_mode: str) -> tuple[CountingInterviewer, FakeTimeline]:
        clock = FakeClock()
        timeline = FakeTimeline(ACCEPTED)
        interviewer = CountingInterviewer("Tell me about a project.", ["And then?"])
        context = {
            **LIVE_CONTEXT,
            "pacing": {**LIVE_CONTEXT["pacing"], "turn_mode": turn_mode},  # type: ignore[dict-item]
        }
        holder: list[Conversation] = []

        def press_done() -> None:
            holder[0].done_answering()

        conversation = Conversation(
            interviewer=interviewer,
            stt=PausingSTT(clock, press_done),
            tts=FakeTTS(clock),
            timeline=timeline,
            clock=clock,
            context=context,
        )
        holder.append(conversation)
        asyncio.run(conversation.run())
        return interviewer, timeline

    def test_pressing_done_closes_the_answer_and_asks_the_next_question(self) -> None:
        """Under explicit mode nothing else would have."""
        interviewer, timeline = self._run("explicit")

        assert interviewer.answers == ["let me think about that"]
        boundaries = boundaries_of(timeline, "candidate")
        assert boundaries and boundaries[0]["completion_kind"] == "explicit_done"

    def test_without_the_press_an_explicit_mode_answer_stays_open(self) -> None:
        """The property that makes the control necessary rather than nice."""
        clock = FakeClock()
        timeline = FakeTimeline(ACCEPTED)
        interviewer = CountingInterviewer("Tell me about a project.", ["And then?"])
        context = {
            **LIVE_CONTEXT,
            "pacing": {**LIVE_CONTEXT["pacing"], "turn_mode": "explicit"},  # type: ignore[dict-item]
        }
        conversation = Conversation(
            interviewer=interviewer,
            stt=PausingSTT(clock, lambda: None),
            tts=FakeTTS(clock),
            timeline=timeline,
            clock=clock,
            context=context,
        )
        asyncio.run(conversation.run())

        # The stream ended with the answer still open, so it closed as end of
        # stream and nobody was asked anything: correct, because they never
        # said they had finished.
        assert interviewer.answers == []
        boundaries = boundaries_of(timeline, "candidate")
        assert boundaries and boundaries[0]["completion_kind"] == "end_of_stream"


class TestAReconstructionIsRecordedByTheOnlyPartyThatKnows:
    """Criterion 20 counts reconstructions, and the agent is where they happen."""

    def test_joining_a_session_with_state_posts_the_fact_first(self) -> None:
        """Before anything is spoken, so a second death still leaves the count."""
        clock = FakeClock()
        timeline = FakeTimeline(ACCEPTED)
        conversation = Conversation(
            interviewer=ScriptedInterviewer("Welcome.", []),
            stt=FakeSTT(clock, []),
            tts=FakeTTS(clock),
            timeline=timeline,
            clock=clock,
            context={**LIVE_CONTEXT, "based_on_cursor": 17},
        )
        asyncio.run(conversation.run())

        first = timeline.batches[0][0]
        assert first["type"] == "agent.resumed"
        assert first["payload"] == {"cursor": 17}

    def test_a_fresh_session_is_not_a_reconstruction(self) -> None:
        """Cursor zero means nothing was folded before this process existed."""
        clock = FakeClock()
        timeline = FakeTimeline(ACCEPTED)
        conversation = Conversation(
            interviewer=ScriptedInterviewer("Welcome.", []),
            stt=FakeSTT(clock, []),
            tts=FakeTTS(clock),
            timeline=timeline,
            clock=clock,
            context={**LIVE_CONTEXT, "based_on_cursor": 0},
        )
        asyncio.run(conversation.run())

        assert all(e["type"] != "agent.resumed" for batch in timeline.batches for e in batch)
