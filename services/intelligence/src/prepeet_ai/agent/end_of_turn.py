"""The deployment's end-of-turn classifier (ICT-18, ADR-0023).

A language model asked one question about the open answer's words: how likely
is it that the candidate has finished? Its reading lets silence close the
answer at a short floor instead of the whole tolerance, and nothing more.

Why a model call rather than LiveKit's turn detector: livekit-agents 1.9 ships
an audio end-of-turn detector, and reading audio is what this classifier must
never do (responsible-hiring.md: no accent, pace or manner). The older text
plugin runs only inside LiveKit's job inference process, which this loop does
not use. A text prompt behind the `EndOfTurn` port keeps the restriction in
the signature and lets the route be chosen by measurement (ADR-0019).

Every failure reads as "not finished". The classifier can only shorten a wait,
so an answer it cannot judge waits the tolerance it always waited. The words
are the candidate's own speech, so a candidate could talk the model into a
high reading; the worst that buys is their own answer closing at the floor,
which they can resume through barge-in, and the resumption is counted.
"""

from __future__ import annotations

import re
from collections.abc import Callable, Mapping

from prepeet_ai.agent.model import Complete, Completion, ModelConfig, completer_from_config

ENV_PREFIX = "PREPEET_END_OF_TURN_"

SYSTEM_PROMPT = (
    "You read the transcript of a spoken answer in a job interview, as far as "
    "the candidate has got. Judge only whether the words form a finished answer "
    "or whether the speaker is mid-thought (a trailing clause, an unfinished "
    "list, a sentence that stops part way). Do not judge the quality of the "
    "answer. Reply with one number between 0 and 1: the probability that the "
    "answer is finished. Reply with the number only."
)

# The first number in the reply. A model that adds a word or two around the
# number is still answering; one that answers no number has not.
_NUMBER = re.compile(r"-?\d+(?:\.\d+)?")


def probability_from(reply: str) -> float:
    """The reply as a probability, or 0.0 when it is not one.

    Outside 0 to 1 is not clamped into range: a model answering 7 has not
    understood the question, and its answer must not close anybody's turn.
    """
    found = _NUMBER.search(reply)
    if found is None:
        return 0.0
    value = float(found.group())
    return value if 0.0 <= value <= 1.0 else 0.0


class ModelEndOfTurn:
    """The `EndOfTurn` port over one configured model route."""

    def __init__(self, complete: Complete) -> None:
        """Ask through this completer."""
        self._complete = complete

    async def completion(self, answer: str) -> float:
        """The probability, from 0 to 1, that this answer is complete."""
        if not answer.strip():
            return 0.0
        reply = await self._complete(SYSTEM_PROMPT, [{"role": "user", "content": answer}])
        text = reply.text if isinstance(reply, Completion) else reply
        return probability_from(text)


def end_of_turn_from_env(
    env: Mapping[str, str],
    completer: Callable[[ModelConfig], Complete] = completer_from_config,
) -> ModelEndOfTurn | None:
    """The deployment's classifier, or None when it configured none.

    Read under its own prefix, so the route is chosen separately from the
    interviewer's: a fast small model here, whatever wording needs there.
    Absent configuration is not an error; the semantic close stays off and
    silence closes every answer as before.
    """
    config = ModelConfig.from_env(env, prefix=ENV_PREFIX)
    if config is None:
        return None
    return ModelEndOfTurn(completer(config))
