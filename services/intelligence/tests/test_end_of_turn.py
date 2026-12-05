"""The deployment's end-of-turn classifier (ICT-18).

A language model asked one question about the answer's words: is it
finished? Built only from deployment configuration, and every way it can go
wrong reads as "not finished", which costs the early close and nothing else.
"""

from __future__ import annotations

import asyncio

import pytest

from prepeet_ai.agent.end_of_turn import ModelEndOfTurn, end_of_turn_from_env
from prepeet_ai.agent.model import Completion


class Recording:
    """A completer that answers one reply and keeps what it was asked."""

    def __init__(self, reply: str | Completion) -> None:
        """Hold what the fake answers and record what it is asked."""
        self.reply = reply
        self.asked: list[tuple[str, list[dict[str, str]]]] = []

    async def __call__(self, system: str, messages: list[dict[str, str]]) -> str | Completion:
        """Keep the request and answer the fixed reply."""
        self.asked.append((system, messages))
        return self.reply


def _read(reply: str | Completion, answer: str = "I would ship it behind a flag") -> float:
    return asyncio.run(ModelEndOfTurn(Recording(reply)).completion(answer))


@pytest.mark.parametrize(
    ("reply", "want"),
    [
        ("0.92", 0.92),
        (" 0.3\n", 0.3),
        ("Probability: 0.75", 0.75),
        ("1", 1.0),
        ("0", 0.0),
    ],
)
def test_the_reply_is_read_as_a_probability(reply: str, want: float) -> None:
    """The reply is read as a probability."""
    assert _read(reply) == pytest.approx(want)


@pytest.mark.parametrize("reply", ["", "finished", "maybe?", "-0.4", "7"])
def test_anything_but_a_probability_is_not_finished(reply: str) -> None:
    """Anything but a probability is not finished."""
    # A reply the classifier cannot stand behind must never close an answer.
    assert _read(reply) == 0.0


def test_a_completion_object_is_read_like_text() -> None:
    """A completion object is read like text."""
    assert _read(Completion(text="0.8", finish_reason="stop")) == pytest.approx(0.8)


def test_the_model_is_given_the_words_and_nothing_else() -> None:
    """The model is given the words and nothing else."""
    recording = Recording("0.5")
    asyncio.run(ModelEndOfTurn(recording).completion("we moved the ledger"))

    _, messages = recording.asked[0]
    assert messages == [{"role": "user", "content": "we moved the ledger"}]


def test_an_empty_answer_is_not_asked_about() -> None:
    """An empty answer is not asked about."""
    recording = Recording("1")
    assert asyncio.run(ModelEndOfTurn(recording).completion("   ")) == 0.0
    assert recording.asked == []


def test_no_configuration_means_no_classifier() -> None:
    """No configuration means no classifier."""
    assert end_of_turn_from_env({}) is None


def test_a_configured_route_builds_one() -> None:
    """A configured route builds one."""
    env = {
        "PREPEET_END_OF_TURN_PROVIDER": "anthropic",
        "PREPEET_END_OF_TURN_MODEL": "claude-haiku-5-5",
        "PREPEET_END_OF_TURN_API_KEY": "key",
    }
    built: list[str] = []

    def completer(config: object) -> Recording:
        built.append(getattr(config, "model", ""))
        return Recording("0.5")

    classifier = end_of_turn_from_env(env, completer=completer)

    assert isinstance(classifier, ModelEndOfTurn)
    assert built == ["claude-haiku-5-5"]
