"""The native speech-to-speech engine a deployment offers (ICT-21).

The composed loop (Deepgram, a configured model, Cartesia, governed by the
controller) is the default and needs nothing from this module. A native engine
is one vendor realtime model that hears and speaks for itself inside the same
LiveKit room. It exists for the engine comparison only, and runs a session only
when the server assigned that session to the comparison's native arm under
DEC-41: the agent is mode-blind by design, so whether a session is practice,
and whether its candidate consented, are never decided here.

Read by the same rules as ADR-0019's model route: an incomplete choice is
refused at start, by name, rather than failing in front of a candidate.
"""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass

__all__ = [
    "COMPOSED",
    "ENGINE_VARIABLE",
    "NATIVE",
    "NATIVE_ENGINES",
    "EngineConfigError",
    "NativeEngineConfig",
    "validate_native",
]

ENGINE_VARIABLE = "PREPEET_INTERVIEW_ENGINE"
"""Which native engine this deployment can run, or "composed" (the default) for none."""

COMPOSED = "composed"
"""The arm every session runs unless the server assigned it to the native one."""

NATIVE = "native"
"""The arm the server assigns a consenting study participant's session to."""

NATIVE_ENGINES = ("openai-realtime", "gemini-live")
"""The vendor engines the comparison names, each through its livekit-agents plugin."""


class EngineConfigError(ValueError):
    """The deployment named a native engine it did not configure completely."""


@dataclass(frozen=True)
class NativeEngineConfig:
    """The deployment's native engine, all from the environment."""

    engine: str
    model: str
    api_key: str
    # The vendor's own voice name. Voices cannot be matched across arms; the
    # comparison records that as a limit rather than pretending otherwise.
    voice: str = ""
    # The vendor's regional endpoint, for an EU-residency project (OpenAI's
    # eu.api.openai.com). Empty is the vendor's default endpoint.
    base_url: str = ""

    @classmethod
    def from_env(cls, env: Mapping[str, str]) -> NativeEngineConfig | None:
        """Read the offer; None when the deployment offers only the composed loop.

        Kept as written so validate_native can name what was wrong with it.
        """
        engine = env.get(ENGINE_VARIABLE, "").strip().lower()
        if not engine or engine == COMPOSED:
            return None
        return cls(
            engine=engine,
            model=env.get("PREPEET_NATIVE_MODEL", "").strip(),
            api_key=env.get("PREPEET_NATIVE_API_KEY", "").strip(),
            voice=env.get("PREPEET_NATIVE_VOICE", "").strip(),
            base_url=env.get("PREPEET_NATIVE_BASE_URL", "").strip(),
        )

    @property
    def version(self) -> str:
        """The provenance recorded on every native turn: arm, vendor and model.

        Prefixed with the arm so no reader of a turn's model_version can take a
        native turn for one the controller approved before it was spoken.
        """
        return f"{NATIVE}:{self.engine}:{self.model}"


def validate_native(config: NativeEngineConfig) -> NativeEngineConfig:
    """Refuse an incomplete native engine before the interview starts."""
    if config.engine not in NATIVE_ENGINES:
        raise EngineConfigError(
            f"{ENGINE_VARIABLE}={config.engine!r} is not one of "
            f"{COMPOSED}, {', '.join(NATIVE_ENGINES)}"
        )
    if not config.model:
        raise EngineConfigError(f"PREPEET_NATIVE_MODEL is required for {config.engine}")
    if not config.api_key:
        raise EngineConfigError(f"PREPEET_NATIVE_API_KEY is required for {config.engine}")
    return config
