"""The interviewer's stable prompt is cached, and what that saved is counted (ICT-20).

Every turn sent the whole prompt again: persona, rules, grounding and the
reply format, then the controller's state. The first four do not change within
a session, so they come first and are marked for caching where the provider
supports it, and the state comes last. A cache hit is a prefix match, so a
stable part that varied by one byte would silently never hit; the first test
holds it byte for byte.
"""

from __future__ import annotations

import asyncio
import dataclasses
from types import SimpleNamespace

from prepeet_ai.agent.conversation import Conversation
from prepeet_ai.agent.model import (
    Completion,
    ModelInterviewer,
    SystemPrompt,
    anthropic_system,
    cache_counts,
    system_prompt,
)
from prepeet_ai.agent.ports import Turn
from test_agent import CountingInterviewer, FakeClock, FakeSTT, FakeTimeline, FakeTTS, boundaries_of
from test_model_cost import brief

GROUNDING = {
    "rules": ["Never check the candidate's account against their CV."],
    "may_ask_about": ["The ledger migration"],
    "job_asks_for": ["Postgres at scale"],
}


def _context(**state: object) -> dict[str, object]:
    return {
        "grounding": GROUNDING,
        "stage_id": "competencies",
        "questions_remaining_in_stage": 3,
        "remaining_ms": 900_000,
        "allowed_actions": ["ask_question", "end_session"],
        "coverage": [{"id": "design", "stage_id": "competencies", "status": "not_started"}],
        **state,
    }


FIRST = system_prompt(brief(), _context(), ["seg-1"])
LATER = system_prompt(
    brief(),
    _context(
        questions_remaining_in_stage=1,
        remaining_ms=240_000,
        recent_questions=["What did you weigh?"],
        last_candidate_turn={"text": "We sharded by tenant."},
    ),
    ["seg-1", "seg-2", "seg-3"],
)


class TestTheStablePrefix:
    """What is cached is exactly what does not change within a session."""

    def test_the_stable_part_is_byte_identical_across_turns(self) -> None:
        """The prefix match a cache hit depends on."""
        assert isinstance(FIRST, SystemPrompt)
        assert FIRST.stable == LATER.stable
        assert FIRST != LATER

    def test_the_whole_prompt_starts_with_the_stable_part(self) -> None:
        """Pinned content first, per-turn state last."""
        assert str(FIRST).startswith(FIRST.stable)
        assert str(FIRST).endswith(FIRST.turn)

    def test_nothing_that_changes_per_turn_is_in_the_stable_part(self) -> None:
        """Time, budgets, citable segments and the latest answer are all state."""
        for varying in ("minutes of asking time", "room for", "seg-1", "We sharded"):
            assert varying not in LATER.stable, varying
        assert "We sharded" in LATER.turn

    def test_persona_grounding_and_the_reply_format_are_stable(self) -> None:
        """The long, unchanging part is what earns the cache."""
        assert "You are Ama" in FIRST.stable
        assert "The ledger migration" in FIRST.stable
        assert "Answer with one JSON object" in FIRST.stable

    def test_without_a_controller_the_prompt_is_all_stable(self) -> None:
        """The uncontrolled loop has no state to put last."""
        prompt = system_prompt(brief())
        assert prompt.turn == ""
        assert str(prompt) == prompt.stable


class TestTheAnthropicRequest:
    """Where the cache breakpoint goes."""

    def test_the_stable_part_is_its_own_cached_block(self) -> None:
        """One breakpoint, after the stable prefix and before the state."""
        assert anthropic_system(FIRST) == [
            {"type": "text", "text": FIRST.stable, "cache_control": {"type": "ephemeral"}},
            {"type": "text", "text": FIRST.turn},
        ]

    def test_a_prompt_with_no_state_is_one_cached_block(self) -> None:
        """No empty second block."""
        prompt = system_prompt(brief())
        assert anthropic_system(prompt) == [
            {"type": "text", "text": prompt.stable, "cache_control": {"type": "ephemeral"}}
        ]

    def test_a_plain_string_is_sent_as_it_was(self) -> None:
        """A caller that built its own prompt is not second-guessed."""
        assert anthropic_system("Answer briefly.") == "Answer briefly."


class TestCountingTheCache:
    """Counts only, absent where the provider said nothing."""

    def test_anthropic_reports_reads_and_writes(self) -> None:
        """Both fields of the Messages API usage."""
        usage = SimpleNamespace(cache_read_input_tokens=1800, cache_creation_input_tokens=0)
        assert cache_counts(usage) == (1800, 0)

    def test_openai_reports_reads_only(self) -> None:
        """Automatic prefix caching says what it read and writes nothing it reports."""
        usage = SimpleNamespace(prompt_tokens_details=SimpleNamespace(cached_tokens=1024))
        assert cache_counts(usage) == (1024, None)

    def test_a_provider_that_reports_nothing_is_unknown(self) -> None:
        """Not zero: zero would claim a measured miss."""
        assert cache_counts(None) == (None, None)
        assert cache_counts(SimpleNamespace()) == (None, None)

    def test_the_counts_reach_the_turn(self) -> None:
        """Carried with the turn, as the token counts already are."""

        async def complete(system: str, messages: list[dict[str, str]]) -> Completion:
            return Completion(
                text="What did you weigh?",
                input_tokens=200,
                output_tokens=10,
                cache_read_tokens=1800,
                cache_write_tokens=0,
            )

        turn = asyncio.run(ModelInterviewer(brief=brief(), complete=complete).opening())

        assert turn is not None
        assert (turn.cache_read_tokens, turn.cache_write_tokens) == (1800, 0)


class CachedInterviewer(CountingInterviewer):
    """Every question reports a cache read, as a warm Anthropic route would."""

    async def next_question(self, candidate_said: str) -> Turn | None:
        """The scripted question, with cache counts on it."""
        turn = await super().next_question(candidate_said)
        if turn is None:
            return None
        return dataclasses.replace(turn, cache_read_tokens=1800, cache_write_tokens=0)


def _replies(interviewer: CountingInterviewer) -> list[dict[str, object]]:
    clock = FakeClock()
    timeline = FakeTimeline()
    conversation = Conversation(
        interviewer=interviewer,
        # Two answers: the pause before the second closes the first, which
        # is what gets a reply.
        stt=FakeSTT(clock, ["I build payment systems", "A ledger"], falls_silent=True),
        tts=FakeTTS(clock),
        timeline=timeline,
        clock=clock,
    )
    asyncio.run(conversation.run())
    return [b for b in boundaries_of(timeline, "interviewer") if "timings" in b]


class TestTheReplyCarriesItsCacheCounts:
    """The turn's own metrics record the counts, beside its timings (ICT-16)."""

    def test_a_reply_says_what_the_cache_served(self) -> None:
        """Counts, never text."""
        replies = _replies(CachedInterviewer("Tell me about yourself.", ["What did you build?"]))

        assert replies[0]["prompt_cache"] == {"read_tokens": 1800, "write_tokens": 0}

    def test_a_reply_with_no_counts_carries_none(self) -> None:
        """Absent rather than zero, so an unmeasured route is not a miss."""
        replies = _replies(CountingInterviewer("Tell me about yourself.", ["What did you build?"]))

        assert replies and "prompt_cache" not in replies[0]
