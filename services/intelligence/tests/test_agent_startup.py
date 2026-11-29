"""What the worker runs, decided before anyone speaks.

The worker used to absorb every startup failure into something that still ran:
a brief it could not read or a model it could not build fell back to a
three-question script, a controller it could not reach was treated as a
session with no controller, and missing speech keys installed a voice that
said nothing and an ear that heard nothing. Each produced an interview that
looked like it worked and recorded an ordinary ending.

These tests hold startup to two outcomes: an interview that can run as
configured, or a named failure that seals as one. The scripted interviewer
runs only when it is asked for by name.
"""

from __future__ import annotations

import pytest

from prepeet_ai.agent.model import ModelConfig, ModelInterviewer
from prepeet_ai.agent.ports import Interviewer
from prepeet_ai.agent.scripted import ScriptedInterviewer
from prepeet_ai.agent.startup import ContextUnavailableError, Ready, StartupFailure, prepare
from prepeet_ai.agent.timeline import Brief
from test_model_interviewer import BRIEF

MODEL_ENV = {
    "PREPEET_LLM_PROVIDER": "anthropic",
    "PREPEET_LLM_MODEL": "claude-test",
    "PREPEET_LLM_API_KEY": "key",
}


def built(brief: Brief, config: ModelConfig, context: dict[str, object]) -> Interviewer:
    """A model interviewer, without a network."""

    async def complete(system: str, messages: list[dict[str, str]]) -> str:
        return "Q?"

    return ModelInterviewer(brief=brief, complete=complete, context=context)


def broken(brief: Brief, config: ModelConfig, context: dict[str, object]) -> Interviewer:
    """A model that cannot be built: a bad key, an unknown provider."""
    raise ValueError("unknown provider")


def start(
    env: dict[str, str] | None = None,
    context: dict[str, object] | Exception | None = None,
    brief: Brief | Exception | None = BRIEF,
    speech: bool = True,
    build: object = built,
) -> Ready | StartupFailure:
    """Decide startup from what the worker gathered."""
    return prepare(
        env=MODEL_ENV if env is None else env,
        context={} if context is None else context,
        brief=brief,
        speech_configured=speech,
        build_model=build,  # type: ignore[arg-type]
    )


def test_a_configured_model_runs() -> None:
    """The ordinary case: a model, a brief, speech, a projection."""
    outcome = start(context={"phase": "awaiting_opening"})

    assert isinstance(outcome, Ready)
    assert isinstance(outcome.interviewer, ModelInterviewer)
    assert outcome.context == {"phase": "awaiting_opening"}
    assert outcome.ending == "interviewer"


def test_a_session_without_a_controller_runs_uncontrolled() -> None:
    """Absent on purpose is not a failure: the rollout decides per session."""
    outcome = start(context={})

    assert isinstance(outcome, Ready)
    assert outcome.context == {}


def test_a_controller_that_could_not_be_read_is_a_failure() -> None:
    """Not an uncontrolled session.

    Running it uncontrolled would speak a model's words that nothing had
    authorized, in a session the platform meant to control.
    """
    outcome = start(context=ContextUnavailableError("503 from the platform"))

    assert isinstance(outcome, StartupFailure)
    assert "controller" in outcome.reason


def test_missing_speech_is_a_failure_rather_than_a_silent_interview() -> None:
    """A voice that says nothing and an ear that hears nothing is not an interview."""
    outcome = start(speech=False)

    assert isinstance(outcome, StartupFailure)
    assert "speech" in outcome.reason


def test_a_model_that_cannot_be_built_is_a_failure_not_a_script() -> None:
    """The candidate asked for an interview, not three canned questions."""
    outcome = start(build=broken)

    assert isinstance(outcome, StartupFailure)
    assert "model" in outcome.reason


def test_a_brief_that_cannot_be_read_is_a_failure() -> None:
    """The model has nothing to ask from, and a retake would not know it is one."""
    outcome = start(brief=ConnectionError("the platform did not answer"))

    assert isinstance(outcome, StartupFailure)
    assert "brief" in outcome.reason


def test_no_model_configured_is_a_failure_that_says_how_to_run_the_script() -> None:
    """Nothing named, nothing assumed."""
    outcome = start(env={})

    assert isinstance(outcome, StartupFailure)
    assert "PREPEET_INTERVIEWER=scripted" in outcome.reason


def test_the_script_runs_only_when_asked_for_by_name() -> None:
    """Development's interviewer, chosen rather than fallen into."""
    outcome = start(env={"PREPEET_INTERVIEWER": "scripted"}, brief=None)

    assert isinstance(outcome, Ready)
    assert isinstance(outcome.interviewer, ScriptedInterviewer)


def test_asking_for_the_script_does_not_excuse_missing_speech() -> None:
    """The script still has to be heard."""
    outcome = start(env={"PREPEET_INTERVIEWER": "scripted"}, speech=False)

    assert isinstance(outcome, StartupFailure)


def test_an_unknown_interviewer_is_a_failure() -> None:
    """A typo is not a request for the default."""
    outcome = start(env={**MODEL_ENV, "PREPEET_INTERVIEWER": "scripteed"})

    assert isinstance(outcome, StartupFailure)
    assert "scripteed" in outcome.reason


def test_a_retake_seals_as_one() -> None:
    """The brief says it is a retake, and the seal has to say so too."""
    import dataclasses

    outcome = start(brief=dataclasses.replace(BRIEF, redo_question="Tell me again."))

    assert isinstance(outcome, Ready)
    assert outcome.ending == "retake"


@pytest.mark.parametrize("failure", ["speech", "controller", "model", "brief"])
def test_every_failure_names_what_failed(failure: str) -> None:
    """The reason is logged and is what an operator reads first."""
    cases = {
        "speech": start(speech=False),
        "controller": start(context=ContextUnavailableError("x")),
        "model": start(build=broken),
        "brief": start(brief=OSError("x")),
    }

    outcome = cases[failure]

    assert isinstance(outcome, StartupFailure)
    assert outcome.reason


class TestReadingTheProjection:
    """Absent on purpose and unreadable are different answers on the wire.

    The platform answers a session it runs without a controller with an empty
    projection, and a failure with an error. The client used to flatten both
    into an empty dict, which made every failed read an uncontrolled session.
    """

    @staticmethod
    def _serve(statuses: list[tuple[int, bytes]]) -> tuple[object, list[int]]:
        import http.server
        import threading

        seen: list[int] = []
        answers = list(statuses)

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self) -> None:
                status, body = answers.pop(0) if answers else (500, b"")
                seen.append(status)
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *args: object) -> None:
                """Quiet."""

        httpd = http.server.HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=httpd.serve_forever, daemon=True).start()
        return httpd, seen

    @staticmethod
    def _target(port: int) -> object:
        from prepeet_ai.agent.timeline import TimelineTarget

        return TimelineTarget(
            api_url=f"http://127.0.0.1:{port}",
            service_token="agent-secret",
            session_id="ses-1",
            candidate_id="cand-1",
        )

    def test_no_controller_is_an_empty_projection(self) -> None:
        """A null projection is the platform saying this session has no controller."""
        import asyncio

        from prepeet_ai.agent.timeline import fetch_context

        httpd, _ = self._serve([(200, b"null")])
        try:
            context = asyncio.run(fetch_context(self._target(httpd.server_port)))  # type: ignore[attr-defined]
        finally:
            httpd.shutdown()  # type: ignore[attr-defined]

        assert context == {}

    def test_a_failed_read_is_retried_once_and_then_raised(self) -> None:
        """Two failures in a row are a failure, said as one."""
        import asyncio

        from prepeet_ai.agent.timeline import fetch_context

        httpd, seen = self._serve([(503, b""), (503, b"")])
        try:
            with pytest.raises(ContextUnavailableError):
                asyncio.run(fetch_context(self._target(httpd.server_port)))  # type: ignore[attr-defined]
        finally:
            httpd.shutdown()  # type: ignore[attr-defined]

        assert seen == [503, 503]

    def test_a_blip_is_absorbed_by_the_retry(self) -> None:
        """One failed read is a blip, and the retry is what absorbs it."""
        import asyncio

        from prepeet_ai.agent.timeline import fetch_context

        httpd, _ = self._serve([(503, b""), (200, b'{"phase": "listening"}')])
        try:
            context = asyncio.run(fetch_context(self._target(httpd.server_port)))  # type: ignore[attr-defined]
        finally:
            httpd.shutdown()  # type: ignore[attr-defined]

        assert context == {"phase": "listening"}

    def test_a_refresh_that_fails_still_answers_empty(self) -> None:
        """Mid-interview the conversation keeps the projection it has.

        That protection lives in Conversation._refresh_context and depends on
        an empty answer, so the timeline's refresh does not raise.
        """
        import asyncio

        from prepeet_ai.agent.timeline import PlatformTimeline

        httpd, _ = self._serve([(503, b""), (503, b"")])
        try:
            timeline = PlatformTimeline(self._target(httpd.server_port))  # type: ignore[arg-type,attr-defined]
            context = asyncio.run(timeline.context())
        finally:
            httpd.shutdown()  # type: ignore[attr-defined]

        assert context == {}
