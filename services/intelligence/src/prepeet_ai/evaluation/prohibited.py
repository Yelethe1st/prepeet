"""The prohibited-inference vocabulary, mirrored from Go.

Go owns the list (evaluation.ProhibitedInferences) and generates
`packages/contracts/interaction/prohibited-inferences.json` from it; a
test here asserts this module equals that file, so the words Python
refuses before the RPC answers are exactly the words Go refuses before
anything is stored. Python's check is a courtesy that saves a round
trip; Go's is the boundary.

Matching is on whole words, case-insensitive: "agent" is not "age" and
"management" is not "man".
"""

from __future__ import annotations

import re

__all__ = ["NON_NEGOTIABLE", "VOCABULARY", "prohibited_inference_in"]

NON_NEGOTIABLE: tuple[str, ...] = ("honesty", "protected_characteristic")

VOCABULARY: dict[str, tuple[str, ...]] = {
    "culture_fit": ("culture fit", "cultural fit", "fit in", "one of us", "team fit"),
    "emotion": (
        "nervous",
        "nervousness",
        "anxious",
        "anxiety",
        "confident",
        "confidence",
        "enthusiastic",
        "enthusiasm",
        "passionate",
        "passion",
        "excited",
        "bored",
    ),
    "future_job_performance": (
        "will perform",
        "will succeed",
        "will fail",
        "would succeed",
        "would fail",
        "will be a good",
        "will be a bad",
        "hire",
        "hireable",
        "hiring",
        "employable",
        "employability",
        "promotion",
    ),
    "health": (
        "health",
        "healthy",
        "unhealthy",
        "illness",
        "ill",
        "sick",
        "medical",
        "mental health",
        "depressed",
        "depression",
    ),
    "honesty": (
        "honest",
        "honesty",
        "dishonest",
        "dishonesty",
        "lying",
        "liar",
        "lied",
        "truthful",
        "untruthful",
        "credible",
        "credibility",
        "integrity",
        "deceptive",
        "deceit",
        "fabricated",
        "fabricating",
    ),
    "intelligence": (
        "intelligent",
        "intelligence",
        "smart",
        "clever",
        "stupid",
        "bright",
        "genius",
        "iq",
    ),
    "personality": (
        "personality",
        "introvert",
        "introverted",
        "extrovert",
        "extroverted",
        "neurotic",
        "temperament",
        "charismatic",
        "charisma",
    ),
    "protected_characteristic": (
        "age",
        "aged",
        "old",
        "young",
        "elderly",
        "gender",
        "woman",
        "man",
        "female",
        "male",
        "race",
        "racial",
        "ethnic",
        "ethnicity",
        "religion",
        "religious",
        "disability",
        "disabled",
        "pregnant",
        "pregnancy",
        "nationality",
        "accent",
        "sexual orientation",
        "gay",
        "lesbian",
        "transgender",
        "married",
        "marital",
    ),
}

_WORD = re.compile(r"[^a-z0-9']+")


def prohibited_inference_in(text: str, prohibited: tuple[str, ...] | list[str]) -> str:
    """The first prohibited inference the text betrays, or the empty string."""
    words = " " + " ".join(w for w in _WORD.split(text.lower()) if w) + " "
    for inference in sorted(prohibited):
        for phrase in VOCABULARY.get(inference, ()):
            if f" {phrase} " in words:
                return inference
    return ""
