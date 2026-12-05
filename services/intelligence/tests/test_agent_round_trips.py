"""Two calls to the platform per turn instead of four (ICT-17, ADR-0023).

The boundary that closes an answer brings back the controller context, so
the agent does not read it separately, and the proposal that authorizes the
reply also claims it, so the agent does not report "started" separately. A
platform that does not answer either way leaves the agent doing exactly what
it did before.
"""

from __future__ import annotations

import asyncio
import http.server
import json
import threading
from typing import ClassVar

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.scripted import ScriptedInterviewer
from prepeet_ai.agent.timeline import PlatformTimeline, TimelineTarget
from test_agent import ACCEPTED, FakeClock, FakeController, FakeSTT, FakeTTS


class MergingController(FakeController):
    """A platform that answers the merged requests ICT-17 adds."""

    def __init__(self, claims: bool | None = True) -> None:
        """Claims is what a claiming proposal is told; None answers as before."""
        super().__init__()
        self.context_reads = 0
        self.claims = claims
        self.asked_for_context: list[bool] = []
        self.asked_to_claim: list[bool] = []

    async def post(
        self, events: list[dict[str, object]], *, return_context: bool = False
    ) -> dict[str, object] | None:
        """Fold, and answer the context after the fold when asked."""
        await super().post(events)
        self.asked_for_context.append(return_context)
        if not return_context:
            return {}
        return {"context": await FakeController.context(self)}

    async def context(self) -> dict[str, object]:
        """Count the separate reads the merged boundary should make unnecessary."""
        self.context_reads += 1
        return await super().context()

    async def propose(
        self, proposal: dict[str, object], *, claim_for_speech: bool = False
    ) -> dict[str, object]:
        """Judge as before, and claim in the same call when asked."""
        self.asked_to_claim.append(claim_for_speech)
        outcome = dict(await super().propose(proposal))
        if claim_for_speech and self.claims is not None and "directive" in outcome:
            outcome["claimed"] = self.claims
        return outcome


def _run(controller: MergingController) -> FakeTTS:
    clock = FakeClock()
    tts = FakeTTS(clock)
    conversation = Conversation(
        interviewer=ScriptedInterviewer(
            "Welcome. Tell me about yourself.",
            ["What did you build last year?", "What would you change?"],
        ),
        stt=FakeSTT(clock, ["I build payment systems", "A ledger"], falls_silent=True),
        tts=tts,
        timeline=controller,
        clock=clock,
        context=asyncio.run(FakeController.context(controller)),
    )
    asyncio.run(conversation.run())
    return tts


def _not_merging() -> MergingController:
    controller = MergingController(claims=None)

    async def no_context(
        events: list[dict[str, object]], *, return_context: bool = False
    ) -> dict[str, object] | None:
        await FakeController.post(controller, events)
        return None

    controller.post = no_context  # type: ignore[method-assign]
    return controller


def test_an_answered_turn_reads_its_context_from_the_boundary_not_separately() -> None:
    merging = MergingController()
    tts = _run(merging)
    separate = _not_merging()
    _run(separate)

    assert True in merging.asked_for_context
    # Reads before the first answer (disclosures owed at the opening) and at
    # the end have no boundary to come from and stay. What goes is the one
    # read per answered turn: two answers, two fewer reads.
    assert merging.context_reads == separate.context_reads - 2, (
        f"merged {merging.context_reads} reads against {separate.context_reads} separate"
    )
    # And the proposals that followed were bound to that context: none was
    # refused as stale, which is what a stale context would have caused.
    assert merging.refused_stale == 0
    assert len(tts.spoken) == 3


def test_a_claiming_proposal_needs_no_separate_started_report() -> None:
    controller = MergingController(claims=True)
    _run(controller)

    assert controller.asked_to_claim and all(controller.asked_to_claim)
    started = [event for _, event, _ in controller.speech if event == "started"]
    assert started == [], "the agent reported started for a directive it had already claimed"
    finished = [event for _, event, _ in controller.speech if event == "completed"]
    assert finished, "speech that was claimed in the proposal must still be reported when it ends"


def test_a_lost_claim_is_not_spoken() -> None:
    # Another worker won the claim. Speaking anyway is the candidate hearing
    # the same question twice.
    controller = MergingController(claims=False)
    tts = _run(controller)

    authorized = ACCEPTED["directive"]["content"]  # type: ignore[index]
    assert authorized not in tts.spoken, "a directive another worker claimed was spoken here too"


def test_a_platform_that_does_not_merge_leaves_the_old_calls_in_place() -> None:
    controller = _not_merging()
    _run(controller)

    assert controller.context_reads > 0, (
        "with no context in the acknowledgment, it must still read one"
    )
    started = [event for _, event, _ in controller.speech if event == "started"]
    assert started, "with no claim in the outcome, it must still claim before speaking"


class _Recorder(http.server.BaseHTTPRequestHandler):
    """Records each request's body and the client port it came from."""

    protocol_version = "HTTP/1.1"
    bodies: ClassVar[list[dict[str, object]]] = []
    ports: ClassVar[list[int]] = []
    answer: ClassVar[bytes] = b"{}"

    def do_POST(self) -> None:
        length = int(self.headers.get("Content-Length", "0"))
        type(self).bodies.append(json.loads(self.rfile.read(length)))
        type(self).ports.append(self.client_address[1])
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(type(self).answer)))
        self.end_headers()
        self.wfile.write(type(self).answer)

    def log_message(self, *args: object) -> None:
        """Quiet."""


def _serving(answer: bytes) -> tuple[http.server.ThreadingHTTPServer, type[_Recorder]]:
    handler = type("Handler", (_Recorder,), {"bodies": [], "ports": [], "answer": answer})
    httpd = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    return httpd, handler


def _timeline(port: int) -> PlatformTimeline:
    return PlatformTimeline(
        TimelineTarget(
            api_url=f"http://127.0.0.1:{port}",
            service_token="agent-secret",
            session_id="ses-1",
            candidate_id="cand-1",
        )
    )


def test_the_client_asks_for_the_context_and_answers_what_came_back() -> None:
    httpd, handler = _serving(b'{"context":{"based_on_cursor":9}}')
    try:
        timeline = _timeline(httpd.server_port)

        async def run() -> dict[str, object] | None:
            try:
                return await timeline.post([{"event_id": "e1"}], return_context=True)
            finally:
                await timeline.aclose()

        ack = asyncio.run(run())
    finally:
        httpd.shutdown()

    assert handler.bodies[0]["return_context"] is True
    assert ack == {"context": {"based_on_cursor": 9}}


def test_the_client_says_nothing_new_unless_asked() -> None:
    httpd, handler = _serving(b"{}")
    try:
        timeline = _timeline(httpd.server_port)

        async def run() -> None:
            try:
                await timeline.post([{"event_id": "e1"}])
                await timeline.propose({"proposal_id": "p1"})
            finally:
                await timeline.aclose()

        asyncio.run(run())
    finally:
        httpd.shutdown()

    assert "return_context" not in handler.bodies[0]
    assert "claim_for_speech" not in handler.bodies[1]


def test_the_client_asks_to_claim_when_told_to() -> None:
    httpd, handler = _serving(b'{"result":"accepted","claimed":true}')
    try:
        timeline = _timeline(httpd.server_port)

        async def run() -> dict[str, object]:
            try:
                return await timeline.propose({"proposal_id": "p1"}, claim_for_speech=True)
            finally:
                await timeline.aclose()

        outcome = asyncio.run(run())
    finally:
        httpd.shutdown()

    assert handler.bodies[0]["claim_for_speech"] is True
    assert outcome["claimed"] is True


def test_one_conversation_reuses_one_connection() -> None:
    # A new TCP connection per call was a handshake on every step of every
    # turn. One kept-alive session pays it once.
    httpd, handler = _serving(b"{}")
    try:
        timeline = _timeline(httpd.server_port)

        async def run() -> None:
            try:
                await timeline.post([{"event_id": "e1"}])
                await timeline.propose({"proposal_id": "p1"})
                await timeline.report_speech("d1", "completed", "heard")
            finally:
                await timeline.aclose()

        asyncio.run(run())
    finally:
        httpd.shutdown()

    assert len(handler.ports) == 3
    assert len(set(handler.ports)) == 1, f"three calls used {len(set(handler.ports))} connections"
