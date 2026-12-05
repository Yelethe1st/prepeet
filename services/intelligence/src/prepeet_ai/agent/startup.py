"""What a worker runs, decided from what it could gather before anyone spoke.

Pure, so every way startup can fail is testable without a room. The worker
gathers the projection, the brief and the environment, hands them here, and
either runs the interview this answers or seals the session as a provider
failure with the reason this gives.

Two outcomes and nothing in between. Startup used to absorb every failure into
something that still ran: a brief or model that could not be had became a
three-question script, a controller that could not be reached became a session
with no controller, and missing speech keys became a voice that said nothing.
Each looked like an interview and recorded an ordinary ending.
"""

from __future__ import annotations

from collections.abc import Callable, Mapping
from dataclasses import dataclass

from prepeet_ai.agent.engine import (
    COMPOSED,
    ENGINE_VARIABLE,
    NATIVE,
    EngineConfigError,
    NativeEngineConfig,
    validate_native,
)
from prepeet_ai.agent.model import ModelConfig
from prepeet_ai.agent.ports import Interviewer
from prepeet_ai.agent.scripted import ScriptedInterviewer
from prepeet_ai.agent.timeline import Brief, ContextUnavailableError

__all__ = [
    "INTERVIEWER_VARIABLE",
    "ContextUnavailableError",
    "NativeReady",
    "Ready",
    "StartupFailure",
    "prepare",
]

INTERVIEWER_VARIABLE = "PREPEET_INTERVIEWER"
"""Which interviewer to run: "model", the default, or "scripted"."""

SCRIPTED_OPENING = (
    "Welcome to your practice interview. When you are ready, tell me about a piece "
    "of work you led recently."
)
SCRIPTED_QUESTIONS = (
    "What was the hardest decision in that work, and what did you weigh?",
    "What would you do differently next time?",
)


@dataclass(frozen=True)
class Ready:
    """An interview that can run as configured."""

    interviewer: Interviewer
    context: dict[str, object]
    # The ending this conversation seals with when it finishes normally.
    ending: str


@dataclass(frozen=True)
class NativeReady:
    """A session the server assigned to the engine comparison's native arm.

    Not a Ready: there is no Interviewer behind the controller here. The
    vendor's model hears and speaks for itself, which is exactly what the
    comparison measures, so the worker runs it through its own entry point
    rather than through Conversation.
    """

    config: NativeEngineConfig
    brief: Brief
    context: dict[str, object]
    ending: str


@dataclass(frozen=True)
class StartupFailure:
    """An interview that cannot run, and why, in words an operator can act on."""

    reason: str


BuildModel = Callable[[Brief, ModelConfig, dict[str, object]], Interviewer]


def prepare(
    *,
    env: Mapping[str, str],
    context: dict[str, object] | Exception,
    brief: Brief | Exception | None,
    speech_configured: bool,
    build_model: BuildModel,
) -> Ready | NativeReady | StartupFailure:
    """Decide what runs, or why nothing can.

    context is the projection, an empty dict for a session the platform runs
    without a controller, or the error a failed read raised. brief is the
    session's brief, the error reading it raised, or None when it was not
    read because the scripted interviewer does not need one.

    The server's arm assignment is read first, because the native arm does
    not run the composed loop's speech providers and must not fail for their
    absence.
    """
    if isinstance(brief, Brief) and brief.engine != COMPOSED:
        return _prepare_native(env, context, brief)
    if not speech_configured:
        return StartupFailure(
            "speech providers are not configured (PREPEET_DEEPGRAM_API_KEY, "
            "PREPEET_CARTESIA_API_KEY): the interviewer could neither speak nor hear"
        )
    if isinstance(context, Exception):
        return StartupFailure(f"the controller context could not be read: {context}")

    choice = env.get(INTERVIEWER_VARIABLE, "model").strip().lower() or "model"
    if choice == "scripted":
        return Ready(
            interviewer=ScriptedInterviewer(SCRIPTED_OPENING, list(SCRIPTED_QUESTIONS)),
            context=context,
            ending="interviewer",
        )
    if choice != "model":
        return StartupFailure(
            f'{INTERVIEWER_VARIABLE}="{choice}" is not an interviewer; use "model" or "scripted"'
        )

    if isinstance(brief, Exception) or brief is None:
        detail = f": {brief}" if isinstance(brief, Exception) else ""
        return StartupFailure(f"the session's brief could not be read{detail}")

    config = ModelConfig.from_env(env)
    if config is None:
        return StartupFailure(
            "no interviewer model is configured (PREPEET_LLM_PROVIDER); set "
            f"{INTERVIEWER_VARIABLE}=scripted to run the scripted interviewer on purpose"
        )
    try:
        interviewer = build_model(brief, config, context)
    except Exception as error:
        return StartupFailure(f"the interviewer model could not be built: {error}")
    return Ready(
        interviewer=interviewer,
        context=context,
        ending="retake" if brief.redo_question else "interviewer",
    )


def _prepare_native(
    env: Mapping[str, str], context: dict[str, object] | Exception, brief: Brief
) -> NativeReady | StartupFailure:
    """Run the native arm the server assigned, or refuse it by name.

    Never the composed loop instead. A study session recorded under the arm
    it did not run is a wrong result in the comparison, which is worse than
    an interview that did not start and said why.
    """
    if brief.engine != NATIVE:
        return StartupFailure(
            f'the brief assigns engine "{brief.engine}", which this worker does not run; '
            f'it runs "{COMPOSED}" and "{NATIVE}"'
        )
    if isinstance(context, Exception):
        return StartupFailure(f"the controller context could not be read: {context}")
    if brief.redo_question:
        # A retake asks one pinned question once, and only the controller can
        # hold a model to that. DEC-41 keeps study sessions out of progression,
        # so there is nothing of a native session's to retake either.
        return StartupFailure("a retake cannot run on the native arm; it is composed only")
    if context.get("conversation"):
        # A worker taking over mid-interview. The composed loop restores the
        # history into its interviewer; a vendor model has no way to take up
        # a conversation it did not hear, and would greet the candidate and
        # start again. Refused by name instead, and counted as a failed study
        # session rather than a second interview inside the first.
        return StartupFailure(
            "the native session is already under way and the native arm cannot resume one"
        )
    config = NativeEngineConfig.from_env(env)
    if config is None:
        return StartupFailure(
            f"the session is assigned to the native arm and {ENGINE_VARIABLE} "
            "names no native engine on this deployment"
        )
    try:
        validate_native(config)
    except EngineConfigError as error:
        return StartupFailure(f"the native engine is not configured: {error}")
    return NativeReady(config=config, brief=brief, context=context, ending="interviewer")
