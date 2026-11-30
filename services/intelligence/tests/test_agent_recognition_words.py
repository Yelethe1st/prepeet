"""Turning a recogniser's words into the tuples the segment mapping takes.

This is the step that lost a whole answer. The plugin hands back TimedString,
a str subclass that carries its own timings: the word is the string itself,
and each timing is absent rather than zero when the provider did not supply
one. The listening path asked each word for a `.word` attribute, which raised
AttributeError inside a task nobody awaited, so a recognised answer vanished
and the interview ended as though the candidate had never spoken.
"""

from __future__ import annotations

from typing import Any

from prepeet_ai.agent.providers import words_of


class _TimedString(str):
    """The plugin's own shape: a string that knows when it was said."""

    start_time: Any
    end_time: Any
    confidence: Any

    def __new__(
        cls,
        text: str,
        start: Any = None,
        end: Any = None,
        confidence: Any = None,
    ) -> _TimedString:
        word = super().__new__(cls, text)
        word.start_time = start
        word.end_time = end
        word.confidence = confidence
        return word


class _Alternative:
    def __init__(self, words: list[Any], confidence: float = 0.9) -> None:
        self.words = words
        self.confidence = confidence


def test_the_word_is_the_string_itself() -> None:
    alternative = _Alternative([_TimedString("migrated", 1.5, 2.0, 0.97)])

    assert words_of(alternative) == [("migrated", 1.5, 2.0, 0.97)]


def test_every_word_of_an_answer_survives_in_order() -> None:
    alternative = _Alternative(
        [
            _TimedString("we", 0.0, 0.2, 0.9),
            _TimedString("migrated", 0.2, 0.8, 0.95),
            _TimedString("payments", 0.8, 1.4, 0.8),
        ]
    )

    assert [word for word, _, _, _ in words_of(alternative)] == [
        "we",
        "migrated",
        "payments",
    ]


def test_a_word_without_timings_does_not_take_the_answer_down_with_it() -> None:
    # The timings are NOT_GIVEN, not zero, when a provider omits them, and a
    # sentinel multiplied by a thousand is a TypeError that costs the whole
    # answer. Missing stays missing: zero placed the word at the start of the
    # audio stream, outside its own segment, and the platform refused the
    # sentence for it. segment_from_recognition estimates it instead.
    alternative = _Alternative([_TimedString("unaligned")], confidence=0.42)

    assert words_of(alternative) == [("unaligned", None, None, 0.42)]


def test_an_alternative_with_no_words_is_empty_rather_than_an_error() -> None:
    assert words_of(_Alternative([])) == []
    assert words_of(object()) == []
