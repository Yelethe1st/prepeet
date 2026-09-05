"""What one interview cost, captured where it is actually known.

Criterion 20 names cost among the things that must be monitored, and nothing
measured it. The provider tells us on every reply and the agent threw it away:
the completion port answered a bare string, so the token counts were discarded
one function call after they arrived.

That has a consequence beyond a missing dashboard. The rollout in ICT-14
switches one boundary at a time and compares the controller against the loop it
replaces, and cost is one of the axes that decision turns on. Without a number
the comparison is about latency and quality only, and a controller that is
better on both and four times the price would ship without anybody choosing
that.

A provider that reports nothing is still a provider. The port takes both
shapes for the same reason the speech port does: refusing a provider that will
not tell us what it spent would be choosing accounting over the interview.
"""

from __future__ import annotations

import asyncio

from prepeet_ai.agent.model import Completion, ModelInterviewer
from prepeet_ai.agent.timeline import Brief


def brief() -> Brief:
    """A brief with nothing unusual in it."""
    return Brief(
        minutes=25,
        persona_name="Ama",
        persona_style="Warm and structured",
        persona_description="Gentle, never rushes.",
        role_title="Senior Backend Engineer",
        competencies=("Systems design", "Debugging"),
        plan={"stages": ["intro", "core", "close"]},
    )


def interviewer(complete) -> ModelInterviewer:
    """An interviewer over a scripted completion."""
    return ModelInterviewer(brief=brief(), complete=complete, version="test:model")


class TestCapturingWhatAReplyCost:
    """The counts survive the trip from the provider to the turn."""

    def test_a_completion_reporting_usage_puts_it_on_the_turn(self) -> None:
        """The numbers reach the turn, which is what carries them onward."""

        async def complete(system: str, messages: list) -> Completion:
            return Completion(text="What did you weigh?", input_tokens=1200, output_tokens=18)

        turn = asyncio.run(interviewer(complete).opening())

        assert turn is not None
        assert turn.input_tokens == 1200
        assert turn.output_tokens == 18

    def test_a_provider_that_reports_nothing_still_asks_questions(self) -> None:
        """A bare string is still a valid reply, and the interview goes on.

        Refusing a provider that will not say what it spent would be choosing
        accounting over the interview, and a local model behind an
        OpenAI-compatible server is exactly the route this has to keep working
        for.
        """

        async def complete(system: str, messages: list) -> str:
            return "What did you weigh?"

        turn = asyncio.run(interviewer(complete).opening())

        assert turn is not None
        assert turn.text == "What did you weigh?"
        # Zero rather than a guess. An estimated token count would be summed
        # with real ones and the total would read as measured.
        assert turn.input_tokens == 0
        assert turn.output_tokens == 0

    def test_a_fallback_question_cost_nothing_and_says_so(self) -> None:
        """A question the plan supplied did not go to a provider.

        Counting a fallback as though it had been generated would make an
        outage look cheap and a healthy interview look expensive by
        comparison, which is the opposite of what the number is for.
        """

        async def broken(system: str, messages: list) -> str:
            raise RuntimeError("the provider is down")

        turn = asyncio.run(interviewer(broken).opening())

        assert turn is not None
        assert "fallback" in turn.model_version
        assert turn.input_tokens == 0
        assert turn.output_tokens == 0

    def test_the_counts_are_whole_numbers_a_ledger_can_add_up(self) -> None:
        """A provider answering a float or a string does not corrupt the sum.

        These are summed across an interview and across a campaign, and one
        provider answering "1200" as text would either raise inside a live
        interview or silently concatenate.
        """

        async def complete(system: str, messages: list) -> Completion:
            return Completion(text="Go on.", input_tokens="1200", output_tokens=18.0)

        turn = asyncio.run(interviewer(complete).opening())

        assert turn is not None
        assert turn.input_tokens == 1200
        assert isinstance(turn.input_tokens, int)
        assert turn.output_tokens == 18
        assert isinstance(turn.output_tokens, int)

    def test_a_negative_count_is_refused_rather_than_summed(self) -> None:
        """Nothing costs less than nothing.

        A provider bug that reported -1 would quietly reduce a campaign's
        measured spend, and the number would still look plausible.
        """

        async def complete(system: str, messages: list) -> Completion:
            return Completion(text="Go on.", input_tokens=-1, output_tokens=-5)

        turn = asyncio.run(interviewer(complete).opening())

        assert turn is not None
        assert turn.input_tokens == 0
        assert turn.output_tokens == 0
