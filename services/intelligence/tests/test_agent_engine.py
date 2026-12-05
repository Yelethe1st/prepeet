"""Which engine runs an interview, decided before anyone speaks (ICT-21).

The composed loop is the default and the only engine a candidate meets outside
the engine comparison. The server assigns a session to the comparison's native
arm under DEC-41, because only the server knows the session's mode and who
consented; the deployment names which native engine it can run. These tests
hold the two to one rule: a session the server assigned to the native arm runs
natively or is refused at start, by name. It is never quietly run on the other
arm, because a study session recorded under the wrong arm is a wrong result,
not a working interview.
"""

from __future__ import annotations

import dataclasses

import pytest

from prepeet_ai.agent.engine import (
    ENGINE_VARIABLE,
    EngineConfigError,
    NativeEngineConfig,
    validate_native,
)
from prepeet_ai.agent.startup import NativeReady, Ready, StartupFailure
from test_agent_startup import MODEL_ENV, start
from test_model_interviewer import BRIEF

NATIVE_ENV = {
    ENGINE_VARIABLE: "openai-realtime",
    "PREPEET_NATIVE_MODEL": "realtime-test",
    "PREPEET_NATIVE_API_KEY": "key",
}

NATIVE_BRIEF = dataclasses.replace(BRIEF, engine="native")


class TestReadingTheDeploymentsNativeEngine:
    """What the deployment offers, read by the same rules as the model route."""

    def test_nothing_named_offers_no_native_engine(self) -> None:
        """The composed loop needs no configuration of its own here."""
        assert NativeEngineConfig.from_env({}) is None

    def test_composed_named_explicitly_offers_none_either(self) -> None:
        """Writing the default down is not a request for something else."""
        assert NativeEngineConfig.from_env({ENGINE_VARIABLE: " Composed "}) is None

    def test_a_named_engine_is_read_whole(self) -> None:
        """Engine, model, key and voice, trimmed and lowercased where names are."""
        config = NativeEngineConfig.from_env(
            {**NATIVE_ENV, ENGINE_VARIABLE: " OpenAI-Realtime ", "PREPEET_NATIVE_VOICE": " ash "}
        )

        assert config == NativeEngineConfig(
            engine="openai-realtime", model="realtime-test", api_key="key", voice="ash"
        )

    def test_the_version_names_the_arm_vendor_and_model(self) -> None:
        """Recorded on every turn, so no native turn passes for a controller turn."""
        config = NativeEngineConfig(engine="gemini-live", model="live-test", api_key="k")

        assert config.version == "native:gemini-live:live-test"


class TestValidatingTheNativeEngine:
    """An incomplete choice is refused at start, by name, never mid-interview."""

    def test_a_complete_choice_is_accepted(self) -> None:
        """Both vendors the ticket names are runnable choices."""
        for engine in ("openai-realtime", "gemini-live"):
            config = NativeEngineConfig(engine=engine, model="m", api_key="k")
            assert validate_native(config) is config

    def test_an_unknown_engine_is_named(self) -> None:
        """A typo is not a request for a vendor."""
        with pytest.raises(EngineConfigError, match="openai-realtme"):
            validate_native(NativeEngineConfig(engine="openai-realtme", model="m", api_key="k"))

    def test_a_missing_model_is_named(self) -> None:
        """A vendor without a model is not a choice."""
        with pytest.raises(EngineConfigError, match="PREPEET_NATIVE_MODEL"):
            validate_native(NativeEngineConfig(engine="gemini-live", model="", api_key="k"))

    def test_a_missing_key_is_named(self) -> None:
        """Both vendors are hosted; neither runs without a key."""
        with pytest.raises(EngineConfigError, match="PREPEET_NATIVE_API_KEY"):
            validate_native(NativeEngineConfig(engine="openai-realtime", model="m", api_key=""))


class TestStartingANativeArmSession:
    """What startup decides once the server has assigned the session an arm."""

    def test_an_unassigned_session_runs_the_composed_loop(self) -> None:
        """A deployment offering a native engine changes nothing by itself."""
        outcome = start(env={**MODEL_ENV, **NATIVE_ENV})

        assert isinstance(outcome, Ready)

    def test_a_native_assignment_runs_the_deployments_engine(self) -> None:
        """The arm the server chose, with the engine the deployment offers."""
        outcome = start(env=NATIVE_ENV, brief=NATIVE_BRIEF, context={"phase": "x"})

        assert isinstance(outcome, NativeReady)
        assert outcome.config.version == "native:openai-realtime:realtime-test"
        assert outcome.brief is NATIVE_BRIEF
        assert outcome.context == {"phase": "x"}
        assert outcome.ending == "interviewer"

    def test_the_native_arm_does_not_need_the_composed_speech_providers(self) -> None:
        """The vendor hears and speaks; Deepgram and Cartesia are not in its loop."""
        outcome = start(env=NATIVE_ENV, brief=NATIVE_BRIEF, speech=False)

        assert isinstance(outcome, NativeReady)

    def test_a_native_assignment_without_a_native_engine_is_refused(self) -> None:
        """Never run on the composed arm instead: the study would record the wrong arm."""
        outcome = start(env=MODEL_ENV, brief=NATIVE_BRIEF)

        assert isinstance(outcome, StartupFailure)
        assert ENGINE_VARIABLE in outcome.reason

    def test_a_native_assignment_with_an_incomplete_engine_is_refused_by_name(self) -> None:
        """The operator reads which variable is missing, not a stack trace mid-interview."""
        env = {**NATIVE_ENV, "PREPEET_NATIVE_API_KEY": ""}

        outcome = start(env=env, brief=NATIVE_BRIEF)

        assert isinstance(outcome, StartupFailure)
        assert "PREPEET_NATIVE_API_KEY" in outcome.reason

    def test_an_arm_the_agent_does_not_know_is_refused(self) -> None:
        """A newer server's arm is not this worker's composed loop."""
        outcome = start(brief=dataclasses.replace(BRIEF, engine="hybrid"))

        assert isinstance(outcome, StartupFailure)
        assert "hybrid" in outcome.reason

    def test_a_native_retake_is_refused(self) -> None:
        """A retake asks one pinned question once, which only the controller enforces."""
        brief = dataclasses.replace(NATIVE_BRIEF, redo_question="Tell me again.")

        outcome = start(env=NATIVE_ENV, brief=brief)

        assert isinstance(outcome, StartupFailure)
        assert "retake" in outcome.reason

    def test_an_unreadable_controller_still_fails_a_native_session(self) -> None:
        """The projection carries the accommodations; neither arm runs without them."""
        from prepeet_ai.agent.startup import ContextUnavailableError

        outcome = start(env=NATIVE_ENV, brief=NATIVE_BRIEF, context=ContextUnavailableError("503"))

        assert isinstance(outcome, StartupFailure)
        assert "controller" in outcome.reason

    def test_a_native_session_already_under_way_is_not_started_again(self) -> None:
        """A restarted worker cannot hand the vendor a conversation it never heard.

        The composed loop restores the history into its interviewer; a native
        model would greet the candidate and ask everything again.
        """
        under_way = {"phase": "listening", "conversation": [{"speaker": "interviewer"}]}

        outcome = start(env=NATIVE_ENV, brief=NATIVE_BRIEF, context=under_way)

        assert isinstance(outcome, StartupFailure)
        assert "under way" in outcome.reason

    def test_a_native_session_awaiting_its_opening_starts(self) -> None:
        """No conversation yet: nothing to take up."""
        outcome = start(env=NATIVE_ENV, brief=NATIVE_BRIEF, context={"conversation": []})

        assert isinstance(outcome, NativeReady)


class TestReadingTheAssignedArm:
    """The brief carries the arm; a brief that does not say is the composed arm."""

    @staticmethod
    def _document(**extra: object) -> dict[str, object]:
        return {
            "session_id": "00000000-0000-0000-0000-000000000001",
            "minutes": 25,
            "persona": {"name": "Ama", "style": "Warm", "description": "Gentle."},
            "role": {"title": "Engineer", "competencies": ["Debugging"]},
            "plan": {},
            **extra,
        }

    def test_an_absent_arm_is_the_composed_arm(self) -> None:
        """Every brief written before the comparison existed."""
        from prepeet_ai.agent.timeline import brief_from_document

        assert brief_from_document(self._document()).engine == "composed"

    def test_the_assigned_arm_is_read_as_written(self) -> None:
        """Validation is startup's, so an unknown arm reaches it and is named there."""
        from prepeet_ai.agent.timeline import brief_from_document

        assert brief_from_document(self._document(engine="native")).engine == "native"
        assert brief_from_document(self._document(engine="hybrid")).engine == "hybrid"
