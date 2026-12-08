"""Generating the next question during the pause (ICT-19, ADR-0023 decision 4).

At the first pause in an answer the conversation may start the next question
from the answer so far. If the candidate speaks again it is thrown away; if the
answer closes with exactly those words it is proposed with the answer's digest,
and Go admits it under the compatible-advance rule. This module holds the two
pieces that are not the conversation's own logic: the digest, which Go computes
too, and the per-answer tally MeasureLoop reports.
"""

from __future__ import annotations

import asyncio
import hashlib
from dataclasses import dataclass

from prepeet_ai.agent.ports import Turn

# The actions a speculative turn may propose. A plain question or follow-up
# only: a speculated topic change, wrap-up or ending would commit more on a
# guess and save no more time, so any other action falls back to deciding
# after the answer closes.
SPECULABLE_ACTIONS = frozenset({"ask_question", "follow_up"})


def turn_digest(text: str) -> str:
    """SHA-256, lowercase hex, of a finalized answer's text as assembled.

    Go's TurnDigest computes the same thing from the turn it assembles; both
    are tested against packages/test-fixtures/interaction/turn-digest.json, so
    an agent and a server that disagree fail a test rather than every
    speculation.
    """
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


@dataclass
class Speculation:
    """One generation in flight, and the words it was started from."""

    text: str
    task: asyncio.Task[Turn | None]


@dataclass
class SpeculationTally:
    """What speculation did for one answer, posted with the reply to it.

    Every generation started ends exactly one way: thrown away, admitted, or
    refused. The cap is checked against started, so it counts what was paid
    for rather than what was used.
    """

    started: int = 0
    discarded: int = 0
    hit: bool = False
    refused: bool = False

    def facts(self) -> dict[str, object]:
        """The reply boundary's speculation line, absent when none started.

        Absent rather than zero, so a session with speculation off posts
        exactly the boundary it always did.
        """
        if self.started == 0:
            return {}
        return {
            "speculation": {
                "started": self.started,
                "discarded": self.discarded,
                "hit": self.hit,
                "refused": self.refused,
            }
        }
