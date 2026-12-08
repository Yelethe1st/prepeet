"""The scripted interviewer: the walking skeleton's voice.

Asks a fixed sequence and stops. It exists so the whole pipe - room, speech,
timeline, egress, evaluation - is proven end to end before a model sits
here; the model-backed interviewer (DEC-10, Claude) replaces it behind the
same port.
"""

from __future__ import annotations

from collections.abc import Sequence

from prepeet_ai.agent.ports import (
    ACTION_GIVE_DISCLOSURE,
    REASON_REFUSAL_RECOVERY,
    ROUTE_RECOVERY,
    Refusal,
    Turn,
)


class ScriptedInterviewer:
    """Asks the given questions in order, then ends the interview."""

    def __init__(self, opening: str, questions: Sequence[str]) -> None:
        """Remember the opening line and the questions to ask after it."""
        self._opening = opening
        self._questions = list(questions)
        self._asked = 0
        # The line last offered, which is the answer to deciding again.
        self._last: Turn | None = None

    async def opening(self) -> Turn:
        """The first thing said in the room."""
        self._last = Turn(text=self._opening, latency_ms=0)
        return self._last

    async def next_question(self, candidate_said: str) -> Turn | None:
        """The next scripted question, ignoring the answer; None at the end."""
        if self._asked >= len(self._questions):
            return None
        question = self._questions[self._asked]
        self._asked += 1
        self._last = Turn(text=question, latency_ms=0)
        return self._last

    def heard(self, text: str, action: str) -> None:
        """Nothing to record: the script's position is all it keeps."""
        return None

    async def reconsider(self, refusal: Refusal) -> Turn | None:
        """The same line: a script's answer does not depend on the state.

        A model deciding again against a session that moved may decide
        differently, which is why its words are not simply resubmitted. A
        script would decide exactly what it decided before, so offering that
        line against the fresh state is deciding again, not relabelling.
        """
        return self._last

    def recovery(self) -> Turn | None:
        """The next line, marked as a recovery (ADR-0030); None at the end.

        A script has no templates, and its next line is the only approved
        question it has. Taking it advances the script, as asking it would.
        """
        if self._asked >= len(self._questions):
            return None
        question = self._questions[self._asked]
        self._asked += 1
        self._last = Turn(
            text=question,
            latency_ms=0,
            route=ROUTE_RECOVERY,
            reason_code=REASON_REFUSAL_RECOVERY,
        )
        return self._last

    def restore(self, conversation: list[dict[str, object]]) -> None:
        """Pick the script up where the interview is.

        The first question heard was the opening, which is not in the list,
        so the script has asked one fewer than the interviewer has said.
        Disclosures are not the script's and do not count.
        """
        questions = sum(
            1
            for entry in conversation
            if entry.get("speaker") == "interviewer"
            and entry.get("action", "ask_question") != ACTION_GIVE_DISCLOSURE
        )
        self._asked = min(max(questions - 1, 0), len(self._questions))

    def context_changed(self, context: dict[str, object]) -> None:
        """Nothing to take: a fixed script does not read the projection.

        Present so the conversation can tell every interviewer the same thing
        without asking which kind it has.
        """
        return None
