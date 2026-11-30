"""Provider adapters (ADR-0019), constructed only from configuration.

Deepgram hears, Cartesia speaks, both through LiveKit's plugin interfaces
so the audio plumbing is the SDK's and the mapping onto our ports is the
only code here. Keys are deployment secrets and the plugins never run under
test; the mapping is pure, and is tested against the payloads the platform
validates (`packages/contracts/interaction/recognized-segments.json`).
"""

from __future__ import annotations

import os
from dataclasses import dataclass

from prepeet_ai.agent.ports import TranscriptSegment, TranscriptWord


@dataclass(frozen=True)
class ProviderConfig:
    """What the deployment supplies. Missing keys mean the adapter is absent."""

    deepgram_api_key: str
    cartesia_api_key: str
    cartesia_voice: str

    @classmethod
    def from_env(cls) -> ProviderConfig:
        """Read the keys the deployment set."""
        return cls(
            deepgram_api_key=os.environ.get("PREPEET_DEEPGRAM_API_KEY", ""),
            cartesia_api_key=os.environ.get("PREPEET_CARTESIA_API_KEY", ""),
            cartesia_voice=os.environ.get("PREPEET_CARTESIA_VOICE", ""),
        )

    @property
    def complete(self) -> bool:
        """Whether every provider the loop needs is configured."""
        return bool(self.deepgram_api_key and self.cartesia_api_key)


# How long an estimated word is taken to last when nothing bounds it. A
# typical spoken word; used only to place words the provider did not align,
# and every word placed this way is marked estimated.
ESTIMATED_WORD_MS = 300

# One recognised word: its text, its start and end in seconds from the start
# of the audio stream (None where the provider gave none), and its confidence.
RecognizedWord = tuple[str, float | None, float | None, float]


def _timing(value: object) -> float | None:
    """One timing, or None where the provider gave none.

    The plugin writes NOT_GIVEN rather than zero for a timing it does not
    have, so the test is whether a real number arrived, not whether the
    attribute exists. bool is excluded because it is an int and a word
    starting at "True" is nonsense.
    """
    if isinstance(value, bool) or not isinstance(value, int | float):
        return None
    return float(value)


def words_of(alternative: object) -> list[RecognizedWord]:
    """Map one alternative's words onto what segment_from_recognition takes.

    Each word arrives as TimedString, a str subclass carrying its own
    alignment: the word is the string itself rather than a `.word` attribute,
    and its timings are absent rather than zero when the provider omitted
    them. Reading `.word` raised AttributeError inside a task nobody awaited,
    which cost the entire answer and ended the interview as though the
    candidate had said nothing at all.

    A missing timing stays missing here. It used to become zero, which put
    the word at the start of the audio stream, outside its own segment, and
    the platform refused the whole sentence for it.
    """
    spoken = getattr(alternative, "words", None) or []
    overall = _timing(getattr(alternative, "confidence", None)) or 0.0
    words: list[RecognizedWord] = []
    for word in spoken:
        confidence = _timing(getattr(word, "confidence", None))
        words.append(
            (
                str(word),
                _timing(getattr(word, "start_time", None)),
                _timing(getattr(word, "end_time", None)),
                overall if confidence is None else confidence,
            )
        )
    return words


def span_of(alternative: object) -> tuple[float, float] | None:
    """The alternative's own start and end, when it gave a real span.

    SpeechData defaults both to zero, which means "not given" rather than an
    utterance that took no time, so only a span that runs forwards counts.
    """
    start = _timing(getattr(alternative, "start_time", None))
    end = _timing(getattr(alternative, "end_time", None))
    if start is None or end is None or end <= start:
        return None
    return (start, end)


def _unit(value: float) -> float:
    """A confidence inside [0, 1], which is all the platform accepts."""
    return min(1.0, max(0.0, value))


def segment_from_recognition(
    text: str,
    words: list[RecognizedWord],
    *,
    offset_ms: int,
    confidence: float,
    span: tuple[float, float] | None,
    heard_at_ms: int,
) -> TranscriptSegment | None:
    """Map one final recognition onto a segment the platform will accept.

    The provider times words from the start of the audio stream; offset_ms
    is where that stream began on the room clock, so an aligned word is
    placed by addition, never reconstruction.

    The platform refuses a final unless every word has a span of its own
    inside the segment. Whatever the provider left out is estimated so the
    sentence is kept, and every estimated word says it is one:
    - a word with no alignment is spread across the room between its aligned
      neighbours, or the alternative's span, or, with neither, the moment the
      final arrived;
    - a word with no width is given one millisecond, which is not an
      estimate, because where it was said is still the provider's;
    - a final with text and no words becomes its text's words, all estimated.

    None for a final with no text: there is nothing to record.
    """
    text = text.strip()
    if not text:
        return None
    if not words:
        words = [(token, None, None, confidence) for token in text.split()]

    def on_clock(seconds: float) -> int:
        return max(0, offset_ms + round(seconds * 1000))

    placed: list[tuple[int, int] | None] = []
    for _, start, end, _ in words:
        if start is None or end is None or end < start:
            placed.append(None)
            continue
        begins = on_clock(start)
        placed.append((begins, max(on_clock(end), begins + 1)))

    aligned = [timing for timing in placed if timing is not None]
    if span is not None:
        low, high = on_clock(span[0]), on_clock(span[1])
    elif aligned:
        low, high = aligned[0][0], max(heard_at_ms, aligned[-1][1])
    else:
        high = max(heard_at_ms, 1)
        low = max(0, high - ESTIMATED_WORD_MS * len(words))
    if aligned:
        low = min(low, min(begins for begins, _ in aligned))
        high = max(high, max(ends for _, ends in aligned))
    high = max(high, low + len(words))

    timed: list[TranscriptWord] = []
    index = 0
    while index < len(words):
        if placed[index] is not None:
            begins, ends = placed[index]  # type: ignore[misc]
            timed.append(_word(words[index], begins, ends, estimated=False))
            index += 1
            continue
        # A run of unaligned words, placed evenly between whatever bounds it.
        run_end = index
        while run_end < len(words) and placed[run_end] is None:
            run_end += 1
        left = timed[-1].end_ms if timed else low
        following = placed[run_end] if run_end < len(words) else None
        right = following[0] if following is not None else high
        count = run_end - index
        width = max(1, (right - left) // count)
        for offset, word in enumerate(words[index:run_end]):
            begins = left + offset * width
            timed.append(_word(word, begins, begins + width, estimated=True))
        index = run_end

    return TranscriptSegment(
        speaker="candidate",
        text=text,
        start_ms=min(word.start_ms for word in timed),
        end_ms=max(word.end_ms for word in timed),
        confidence=_unit(confidence),
        words=tuple(timed),
    )


def _word(word: RecognizedWord, start_ms: int, end_ms: int, *, estimated: bool) -> TranscriptWord:
    """One placed word on the room clock."""
    return TranscriptWord(
        text=word[0],
        start_ms=start_ms,
        end_ms=end_ms,
        confidence=_unit(word[3]),
        estimated=estimated,
    )
