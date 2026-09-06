"""Grounding in the prompt: what the interviewer may raise, and may not conclude.

Go decides what a practice interview may be grounded in and the agent renders
it. The rendering is where the safety property is either kept or quietly lost,
because a prompt that lists somebody's CV without the rule that bounds it is a
prompt inviting the model to check their story against it.

The rule travels with the material or neither travels. That is the whole test
file: everything else here is about not saying something to a model that would
make it treat an extraction as established fact about a person.
"""

from __future__ import annotations

from prepeet_ai.agent.model import system_prompt
from prepeet_ai.agent.timeline import Brief

BRIEF = Brief(
    minutes=25,
    persona_name="Ama",
    persona_style="Warm and structured",
    persona_description="Gentle, never rushes.",
    role_title="Senior Backend Engineer",
    competencies=("Systems design", "Debugging"),
    plan={"stages": ["intro", "core", "close"]},
)


def grounded_context(**overrides) -> dict:
    """A controller context carrying grounding."""
    context = {
        "schema_version": "controller-context-1",
        "stage_id": "depth",
        "allowed_actions": ["ask_question", "follow_up"],
        "grounding": {
            "version": "practice-grounding-1",
            "may_ask_about": [
                "Led the payments migration",
                "Staff Engineer at Northwind",
            ],
            "job_asks_for": ["experience running large database migrations"],
            "rules": [
                "What follows is unverified: it was read out of a document by "
                "software and the candidate may have corrected it.",
                "You may ask about any of it. You may never treat it as "
                "established, and you must never suggest the candidate has "
                "misremembered or misrepresented anything.",
                "If what they say appears to contradict it, follow what they say. "
                "Do not raise the difference, and do not record it.",
                "Nothing here is evidence. It decides what you ask about and never "
                "what you conclude.",
            ],
        },
    }
    context.update(overrides)
    return context


class TestWhatReachesTheModel:
    """The useful half: an interviewer who has read your CV."""

    def test_the_things_to_ask_about_appear_in_the_prompt(self) -> None:
        """Named, so the interviewer can raise the migration by name.

        Most of what makes a rehearsal feel like the real thing is being asked
        about the work you actually did rather than about work in general.
        """
        prompt = system_prompt(BRIEF, grounded_context())

        assert "payments migration" in prompt
        assert "Northwind" in prompt

    def test_what_the_job_asks_for_appears_in_the_prompt(self) -> None:
        """The advert's own words, so the rehearsal is for that job."""
        prompt = system_prompt(BRIEF, grounded_context())

        assert "large database migrations" in prompt


class TestTheRuleTravelsWithTheMaterial:
    """The property this file exists for."""

    def test_the_prohibition_is_in_the_prompt_beside_what_it_bounds(self) -> None:
        """A CV listed without the rule invites the model to check the story.

        The failure is specific and bad: the model reads a claim, hears an
        answer that does not obviously match, and asks the candidate to account
        for the difference. The candidate is then defending a sentence a text
        extractor wrote about them.
        """
        prompt = system_prompt(BRIEF, grounded_context()).lower()

        assert "unverified" in prompt
        assert "never" in prompt
        assert "contradict" in prompt
        assert "evidence" in prompt

    def test_material_without_rules_is_not_rendered_at_all(self) -> None:
        """Rules and material travel together or neither travels.

        A context that somehow carried facts and no rules is a bug upstream,
        and rendering the facts anyway would turn that bug into a prompt with
        no prohibition in it. Silence is the safe reading.
        """
        context = grounded_context()
        context["grounding"]["rules"] = []

        prompt = system_prompt(BRIEF, context)

        assert "payments migration" not in prompt
        assert "Northwind" not in prompt

    def test_a_screening_context_renders_no_grounding(self) -> None:
        """Go refuses to ground screening; the agent must not reinstate it."""
        context = grounded_context()
        context["grounding"] = {
            "version": "practice-grounding-1",
            "reason": "grounding is a practice capability",
        }

        prompt = system_prompt(BRIEF, context)

        assert "payments migration" not in prompt
        assert "unverified" not in prompt.lower()


class TestAnUngroundedSessionIsUnchanged:
    """The rollout property: most sessions carry no grounding at all."""

    def test_a_context_with_no_grounding_renders_as_before(self) -> None:
        """A session without grounding must not be a session that fails."""
        context = grounded_context()
        del context["grounding"]

        prompt = system_prompt(BRIEF, context)

        assert "You are Ama, an interviewer" in prompt
        assert "unverified" not in prompt.lower()

    def test_no_context_at_all_still_produces_a_prompt(self) -> None:
        """The uncontrolled loop, which is still what most sessions run."""
        prompt = system_prompt(BRIEF)

        assert "Senior Backend Engineer" in prompt
        assert "unverified" not in prompt.lower()
