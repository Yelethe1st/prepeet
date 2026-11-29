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

from prepeet_ai.agent.model import ModelConfig
from prepeet_ai.agent.ports import Interviewer
from prepeet_ai.agent.scripted import ScriptedInterviewer
from prepeet_ai.agent.timeline import Brief, ContextUnavailableError

__all__ = [
    "INTERVIEWER_VARIABLE",
    "ContextUnavailableError",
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
) -> Ready | StartupFailure:
    """Decide what runs, or why nothing can.

    context is the projection, an empty dict for a session the platform runs
    without a controller, or the error a failed read raised. brief is the
    session's brief, the error reading it raised, or None when it was not
    read because the scripted interviewer does not need one.
    """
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
