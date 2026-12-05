"""The model-backed interviewer, proven against a fake completion.

What is asserted is what a prompt cannot promise: the brief reaches the
model, the loop keeps the whole exchange, an explicit end marker ends the
interview, a runaway reply is cut to its one question, the question cap
holds however talkative the model is, and latency is measured on every
turn and reaches the timeline.
"""

from __future__ import annotations

import asyncio
import json
from typing import ClassVar

from prepeet_ai.agent.model import (
    END_MARKER,
    MAX_QUESTION_TOKENS,
    Completion,
    ModelConfig,
    ModelConfigError,
    ModelInterviewer,
    system_prompt,
    validate,
)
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

# The plan artifact as ICT-05 publishes it: stages are objects carrying the
# budgets the controller enforces, not a list of names.
PLAN_V2 = {
    "schema_version": "2.0",
    "shape": "shape_technical",
    "time": {"target_minutes": 25, "close_reserve_seconds": 120, "max_overrun_seconds": 300},
    "stages": [
        {"id": "intro", "kind": "opening", "min_questions": 1, "max_questions": 1},
        {
            "id": "technical_depth",
            "kind": "coverage",
            "min_questions": 2,
            "max_questions": 7,
            "max_follow_ups_per_topic": 3,
        },
        {
            "id": "their_questions",
            "kind": "candidate_questions",
            "min_questions": 0,
            "max_questions": 1,
        },
        {"id": "close", "kind": "closing", "min_questions": 0, "max_questions": 0},
    ],
}


def _v2_brief() -> Brief:
    """The shared brief, carrying a v2 plan."""
    return Brief(
        minutes=BRIEF.minutes,
        persona_name=BRIEF.persona_name,
        persona_style=BRIEF.persona_style,
        persona_description=BRIEF.persona_description,
        role_title=BRIEF.role_title,
        competencies=BRIEF.competencies,
        plan=PLAN_V2,
    )


# ICT-13: the controller context, as the platform projects it.
CONTEXT = {
    "schema_version": "controller-context-1",
    "stage_id": "technical_depth",
    "stage_kind": "coverage",
    "allowed_actions": ["ask_question", "end_session", "follow_up", "wait"],
    "questions_remaining_in_stage": 4,
    "follow_ups_per_topic": 3,
    "remaining_ms": 900_000,
    "threshold": "running",
    "coverage": [
        {
            "id": "systems-design",
            "required": True,
            "priority": 1,
            "status": "opportunity_offered",
            "dimensions": ["specific_example", "tradeoffs", "outcome"],
        },
        {
            "id": "collaboration",
            "required": True,
            "priority": 2,
            "status": "not_started",
            "dimensions": ["specific_example", "candidate_action"],
        },
    ],
    "next_required": "collaboration",
    "recent_questions": ["Tell me about a system you designed."],
    "fallbacks": {
        "specific_example": "Could you ground that in one specific example?",
        "tradeoffs": "What alternatives did you weigh?",
        "outcome": "What happened as a result?",
        "close": "Thank you. Your interview is complete.",
    },
    "rules": [
        "Ask exactly one question.",
        "Never evaluate, score, praise or criticise an answer during the interview.",
    ],
}


class TestTheModelReasonsFromStateRatherThanProse:
    """ICT-13: what Go computed reaches the prompt as numbers and names.

    The prompt used to say "follow this plan in order" and list some stage
    names. A model told about a budget in prose believes it has one, which is
    a different thing from an interview that has one, and the difference
    arrives as a candidate asked a question the stage had no room for.
    """

    def test_the_state_reaches_the_prompt(self) -> None:
        """Stage, coverage, budgets and time, as the controller computed them."""
        prompt = system_prompt(_v2_brief(), context=CONTEXT)

        assert "technical_depth" in prompt
        assert "collaboration" in prompt, "the model was not told what is still owed"
        assert "4" in prompt, "the model was not told how many questions remain"
        assert "15 minutes" in prompt or "900" in prompt

    def test_the_model_is_told_when_it_owes_a_closing(self) -> None:
        """The obligation, not the threshold's name.

        The controller computes that the asking time is spent and refuses
        everything that is not a closing from there. That fact had no reader
        at all: `must_wrap_up` was set on every standing past the reserve and
        nothing was ever told, so the only way an interview wrapped up was the
        model deciding to on its own, and one that kept asking proposed into
        refusals while the candidate sat in silence.
        """
        wrapping = {**CONTEXT, "threshold": "close_reserve", "must_wrap_up": True}

        prompt = system_prompt(_v2_brief(), context=wrapping)

        assert "Wrap up" in prompt or "wrap up" in prompt
        assert "refused" in prompt, "the model was not told a new question fails"

    def test_a_running_interview_is_not_told_to_wrap_up(self) -> None:
        """The other half, and the one that matters more.

        A model told to close an interview with twenty minutes left would
        close it. This line has to appear exactly when the clock says so.
        """
        prompt = system_prompt(_v2_brief(), context=CONTEXT)

        assert "Wrap up" not in prompt

    def test_the_model_is_told_which_actions_it_may_actually_take(self) -> None:
        """Narrower than the vocabulary, and the difference is a wasted turn.

        The projection computes exactly what is admissible now, agreeing with
        the validator by construction. Leaving the model to guess from the
        full set of actions means proposing one that will be refused, and the
        candidate waits through the round trip.
        """
        prompt = system_prompt(_v2_brief(), context=CONTEXT)

        assert "ask_question" in prompt
        assert "wait" in prompt

    def test_the_rules_are_the_platforms_rather_than_the_prompts(self) -> None:
        """A rule in two places is a rule that will disagree with itself."""
        prompt = system_prompt(_v2_brief(), context=CONTEXT)

        for rule in CONTEXT["rules"]:
            assert rule in prompt

    def test_a_question_already_asked_is_named_so_it_can_be_avoided(self) -> None:
        """Being refused for a repeat costs a turn the candidate sat through."""
        prompt = system_prompt(_v2_brief(), context=CONTEXT)

        assert "Tell me about a system you designed." in prompt

    def test_without_a_context_the_prompt_still_works(self) -> None:
        """A session projected before this existed still runs.

        The controller rolls out per boundary (ICT-14), so for a while some
        sessions have a projection and some do not, and the one without must
        not be an interview that fails to start.
        """
        prompt = system_prompt(_v2_brief())

        assert "Senior Backend Engineer" in prompt
        assert "intro" in prompt


class TestTheModelIsAskedForAGroundedReading:
    """The cognitive layer's output, produced rather than merely permitted.

    Go validates an AnswerInterpretation and bounds the proposal by its
    uncertainty. That is worth nothing if nothing produces one, which is the
    shape of every gap the audit found: a contract with no producer.
    """

    def test_the_prompt_asks_for_the_reading_and_names_what_may_be_cited(self) -> None:
        """A model told to cite must be told what citing means here."""
        prompt = system_prompt(_v2_brief(), context=CONTEXT, segments=["seg-1", "seg-2"])

        assert "seg-1" in prompt, "the model was not told which segments it may cite"
        assert "answer-interpretation-1" in prompt
        # And what it must never report, in the prompt as well as in the
        # validator: being refused after the fact costs a turn the candidate
        # sat through.
        lowered = prompt.lower()
        assert "nervous" in lowered or "personality" in lowered

    def test_a_reading_the_model_returns_is_parsed_and_carried(self) -> None:
        """The interpretation rides the turn to Go, or it never gets there."""
        reply = json.dumps(
            {
                "question": "What did you weigh?",
                "action": "follow_up",
                "reason_code": "EXPLORE_TRADEOFF",
                "interpretation": {
                    "schema_version": "answer-interpretation-1",
                    "intent": "answer",
                    "language": {"primary": "en", "code_switched": False, "supported": True},
                    "observations": [
                        {
                            "id": "obs-1",
                            "kind": "candidate_action",
                            "normalized_text": "led the migration",
                            "source_segment_ids": ["seg-1"],
                            "support": "explicit",
                        }
                    ],
                    "uncertainty": {"level": "well_supported"},
                },
            }
        )
        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=FakeModel([reply]), context=CONTEXT, max_questions=4
        )

        turn = asyncio.run(interviewer.next_question("I led the migration."))

        assert turn is not None
        assert turn.text == "What did you weigh?"
        assert turn.action == "follow_up"
        assert turn.reason_code == "EXPLORE_TRADEOFF"
        assert turn.interpretation is not None
        assert turn.interpretation["uncertainty"]["level"] == "well_supported"
        assert turn.source_segment_ids == ("seg-1",)

    def test_a_reply_that_is_not_the_shape_asked_for_falls_back(self) -> None:
        """No permissive guessing.

        A model that answered with prose when structure was asked for has not
        done what it was told, and reading a question out of it anyway is the
        permissive parsing the spec forbids by name: the reading that came
        with it would be absent and nothing would notice.
        """
        interviewer = ModelInterviewer(
            brief=_v2_brief(),
            complete=FakeModel(["Just some prose, no JSON here."]),
            context=CONTEXT,
            max_questions=4,
        )

        turn = asyncio.run(interviewer.next_question("I led the migration."))

        assert turn is not None
        assert turn.model_version.endswith("/fallback")
        assert turn.interpretation is None

    def test_without_a_context_no_reading_is_asked_for(self) -> None:
        """An uncontrolled session runs on prose, as it always did."""
        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=FakeModel(["What did you weigh?"]), max_questions=4
        )

        turn = asyncio.run(interviewer.next_question("I led the migration."))

        assert turn is not None
        assert turn.text == "What did you weigh?"
        assert turn.interpretation is None


class BrokenModel:
    """A provider that raises, which is what makes a fallback happen.

    An empty reply is an ending rather than a failure, so it never reaches
    the fallback path; only a provider that errors or hangs does.
    """

    async def __call__(self, system: str, messages: list[dict[str, str]]) -> str:
        """Fail the way a rate-limited provider fails."""
        raise RuntimeError("429 rate limited")


class TestTheFallbackIsPlanAware:
    """ICT-13: approved words for this moment, not a generic question.

    A generic question asked at a moment the plan had a specific obligation
    for is how a provider outage quietly costs a candidate their coverage, and
    afterwards it looks like nothing worse than a slightly odd interview.
    """

    def test_the_fallback_comes_from_the_plans_own_templates(self) -> None:
        """The words the plan published for the dimension being explored."""
        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=BrokenModel(), context=CONTEXT, max_questions=4
        )

        turn = asyncio.run(interviewer.next_question("I led the migration."))

        assert turn is not None
        assert turn.text in CONTEXT["fallbacks"].values(), (
            f"{turn.text!r} is not one of the plan's approved fallbacks"
        )
        assert turn.model_version.endswith("/fallback")

    def test_the_closing_fallback_is_not_used_mid_interview(self) -> None:
        """Ending the interview because a provider blinked is not a fallback."""
        interviewer = ModelInterviewer(
            brief=_v2_brief(), complete=BrokenModel(), context=CONTEXT, max_questions=4
        )

        turn = asyncio.run(interviewer.next_question("I led the migration."))

        assert turn is not None
        assert turn.text != CONTEXT["fallbacks"]["close"]

    def test_with_no_context_the_built_in_fallbacks_still_answer(self) -> None:
        """A degraded interview is better than a silent one."""
        interviewer = ModelInterviewer(brief=_v2_brief(), complete=BrokenModel(), max_questions=4)

        turn = asyncio.run(interviewer.next_question("I led the migration."))

        assert turn is not None
        assert turn.text


class TestThePlanReachesTheModelAsStages:
    """ICT-05 changed the plan's shape, so its readers had to follow.

    Stages became objects. Rendering them into the prompt unchanged would
    put Python dict syntax in the interviewer's standing instructions, and
    the old question cap guessed two per stage while the plan now states
    its own maximums outright.
    """

    def test_the_prompt_names_the_stages_rather_than_their_encoding(self) -> None:
        """A stage reaches the prompt by name, never as a rendered object."""
        prompt = system_prompt(_v2_brief())

        assert "intro" in prompt
        assert "technical_depth" in prompt
        assert "close" in prompt
        # The tell that the objects were rendered whole.
        assert "min_questions" not in prompt
        assert "{" not in prompt

    def test_the_question_cap_comes_from_the_plans_own_maximums(self) -> None:
        """The plan states its budget, so nothing guesses it."""
        interviewer = ModelInterviewer(brief=_v2_brief(), complete=FakeModel([]))

        # 1 + 7 + 1 + 0, the sum the plan actually permits.
        assert interviewer.max_questions == 9

    def test_a_plan_with_no_readable_stages_still_yields_a_bounded_interview(self) -> None:
        """An unreadable plan must not mean an unbounded interview.

        A cap of zero would be read as "no limit" by the loop, so the floor
        is what stands between a malformed plan and an interview that never
        stops asking.
        """
        brief = Brief(
            minutes=25,
            persona_name="Ama",
            persona_style="Warm",
            persona_description="Gentle.",
            role_title="Engineer",
            competencies=(),
            plan={},
        )
        assert ModelInterviewer(brief=brief, complete=FakeModel([])).max_questions >= 3


class FakeModel:
    """Answers from a script and records every call."""

    def __init__(self, replies: list[str]) -> None:
        """Queue the replies."""
        self.replies = list(replies)
        self.calls: list[tuple[str, list[dict[str, str]]]] = []

    async def __call__(self, system: str, messages: list[dict[str, str]]) -> str:
        """Record the call and pop the next reply."""
        self.calls.append((system, [dict(m) for m in messages]))
        return self.replies.pop(0) if self.replies else END_MARKER


class TestTheBriefReachesTheModel:
    """Persona, role, competencies, length and plan are all in the prompt."""

    def test_the_system_prompt_carries_the_pins_and_the_rules(self) -> None:
        """Every pinned fact and every rule is stated."""
        prompt = system_prompt(BRIEF)

        for expected in (
            "Ama",
            "Warm and structured",
            "Senior Backend Engineer",
            "Systems design, Debugging",
            "25 minutes",
            "intro, core, close",
            "exactly one question",
            "Never evaluate",
            "Never state a fact about the candidate",
            END_MARKER,
        ):
            assert expected in prompt


class TestTheLoop:
    """History accumulates, the end is explicit, the cap is the code's."""

    def test_the_exchange_is_kept_and_the_end_marker_ends_it(self) -> None:
        """Turn by turn, the model sees everything said so far.

        Said, meaning heard: a turn joins the history when the conversation
        reports the candidate heard it, so each one is reported here as the
        loop would after speaking it.
        """
        model = FakeModel(
            ["Welcome. What did you build last year?", "What was hardest?", END_MARKER]
        )
        interviewer = ModelInterviewer(brief=BRIEF, complete=model)

        async def run() -> list[str | None]:
            first = await interviewer.opening()
            interviewer.heard(first.text, first.action)
            second = await interviewer.next_question("I built a payments migration.")
            assert second is not None
            interviewer.heard(second.text, second.action)
            third = await interviewer.next_question("Cutting over with zero downtime.")
            return [first.text, second.text if second else None, third.text if third else None]

        texts = asyncio.run(run())

        assert texts == ["Welcome. What did you build last year?", "What was hardest?", None]
        # The third call saw the whole exchange: both questions and both answers.
        _, messages = model.calls[2]
        assert [m["role"] for m in messages] == ["user", "assistant", "user", "assistant", "user"]
        assert messages[2]["content"] == "I built a payments migration."

    def test_a_runaway_reply_is_cut_to_its_first_paragraph(self) -> None:
        """One question per turn is enforced, not merely requested."""
        model = FakeModel(["What did you build?\n\nAlso, great answer, you seem very capable."])
        interviewer = ModelInterviewer(brief=BRIEF, complete=model)

        turn = asyncio.run(interviewer.opening())

        assert turn.text == "What did you build?"

    def test_the_question_cap_ends_the_interview_whatever_the_model_says(self) -> None:
        """A model that never sends the marker is stopped by the plan's budget.

        The budget counts questions the candidate heard, so each is reported
        heard as the conversation would.
        """
        model = FakeModel(["Q?"] * 50)
        interviewer = ModelInterviewer(brief=BRIEF, complete=model, max_questions=3)

        async def run() -> int:
            opening = await interviewer.opening()
            interviewer.heard(opening.text, opening.action)
            asked = 1
            while (turn := await interviewer.next_question("an answer")) is not None:
                interviewer.heard(turn.text, turn.action)
                asked += 1
            return asked

        assert asyncio.run(run()) == 3

    def test_latency_is_measured_on_every_turn(self) -> None:
        """A slow model shows up in the number the timeline will keep."""

        async def slow(system: str, messages: list[dict[str, str]]) -> str:
            await asyncio.sleep(0.05)
            return "What did you build?"

        interviewer = ModelInterviewer(brief=BRIEF, complete=slow)
        turn = asyncio.run(interviewer.opening())

        assert turn.latency_ms >= 40

    def test_an_immediate_end_still_opens_the_interview(self) -> None:
        """A model that ends before greeting is overridden: the room is not left silent."""
        interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel([END_MARKER]))

        turn = asyncio.run(interviewer.opening())

        assert turn.text


class TestTheProviderIsADeploymentChoice:
    """Any provider, named in the environment, refused loudly when incomplete."""

    def test_no_provider_means_the_scripted_floor(self) -> None:
        """An empty environment names nothing, so nothing model-backed runs."""
        assert ModelConfig.from_env({}) is None

    def test_each_provider_family_is_admitted_with_what_it_needs(self) -> None:
        """Cloud needs a key; local and hosted-compatible need a base URL; all need a model."""
        cases = {
            "anthropic": {"PREPEET_LLM_MODEL": "claude-sonnet-5", "PREPEET_LLM_API_KEY": "k"},
            "openai": {"PREPEET_LLM_MODEL": "gpt-5", "PREPEET_LLM_API_KEY": "k"},
            "openai-compatible": {
                "PREPEET_LLM_MODEL": "llama3.1:8b",
                "PREPEET_LLM_BASE_URL": "http://localhost:11434/v1",
            },
            "huggingface": {
                "PREPEET_LLM_MODEL": "meta-llama/Llama-3.1-8B-Instruct",
                "PREPEET_LLM_BASE_URL": "https://router.huggingface.co/v1",
                "PREPEET_LLM_API_KEY": "hf_k",
            },
        }
        for provider, env in cases.items():
            config = ModelConfig.from_env({"PREPEET_LLM_PROVIDER": provider, **env})
            assert config is not None
            assert validate(config).version.startswith(provider + ":")

    def test_a_local_open_weights_server_needs_no_key(self) -> None:
        """Nothing leaves the machine, so there is nothing to authorise."""
        config = ModelConfig.from_env(
            {
                "PREPEET_LLM_PROVIDER": "openai-compatible",
                "PREPEET_LLM_MODEL": "qwen2.5:7b",
                "PREPEET_LLM_BASE_URL": "http://localhost:11434/v1",
            }
        )
        assert config is not None
        assert validate(config).api_key == ""

    def test_incomplete_choices_are_refused_by_name(self) -> None:
        """Failing at start beats failing mid-interview."""
        refused = [
            {"PREPEET_LLM_PROVIDER": "anthropic", "PREPEET_LLM_MODEL": "claude-sonnet-5"},
            {"PREPEET_LLM_PROVIDER": "openai-compatible", "PREPEET_LLM_MODEL": "llama3"},
            {"PREPEET_LLM_PROVIDER": "openai", "PREPEET_LLM_API_KEY": "k"},
            {"PREPEET_LLM_PROVIDER": "bard", "PREPEET_LLM_MODEL": "x", "PREPEET_LLM_API_KEY": "k"},
        ]
        for env in refused:
            config = ModelConfig.from_env(env)
            assert config is not None
            try:
                validate(config)
            except ModelConfigError:
                continue
            raise AssertionError(f"{env} was admitted")

    def test_the_turn_names_the_provider_and_model_that_asked(self) -> None:
        """Provenance: which model asked rides every turn boundary."""
        interviewer = ModelInterviewer(
            brief=BRIEF,
            complete=FakeModel(["What did you build?"]),
            version="openai-compatible:llama3.1:8b",
        )
        turn = asyncio.run(interviewer.opening())
        assert turn.model_version == "openai-compatible:llama3.1:8b"


class TestARetakeAsksExactlyTheOriginalQuestion:
    """PRC-03: one question, the original, then the interview ends."""

    def test_the_redo_question_is_asked_verbatim_and_nothing_follows(self) -> None:
        """The model is not consulted for the question and gets no second turn."""
        import dataclasses

        brief = dataclasses.replace(BRIEF, redo_question="Tell me about a migration you led.")
        model = FakeModel(["Some other question?"] * 3)
        interviewer = ModelInterviewer(brief=brief, complete=model)

        async def run() -> tuple[str, object]:
            first = await interviewer.opening()
            interviewer.heard(first.text, first.action)
            second = await interviewer.next_question("I led the payments migration.")
            return first.text, second

        first, second = asyncio.run(run())

        assert "Tell me about a migration you led." in first
        assert second is None
        assert model.calls == []


class TestAnEmptyReplyIsAFailureRatherThanAnEnding:
    """Silence from a provider is not the interviewer deciding it is finished.

    An empty completion was read as an ending, so a provider returning
    nothing sealed the session. The two are indistinguishable to the
    conversation loop, which gets None for both, and the candidate is told
    the interview is over either way. Only one of them is true.
    """

    def test_an_empty_reply_asks_a_fallback_question(self) -> None:
        """Nothing said is a route that failed, so the candidate still gets a question."""
        interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel([""]))

        turn = asyncio.run(interviewer.next_question("I led the payments migration."))

        assert turn is not None, "an empty completion ended the interview"
        assert turn.text

    def test_a_reply_of_only_whitespace_is_the_same_failure(self) -> None:
        """Whitespace is emptiness with extra characters."""
        interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel(["   \n  "]))

        turn = asyncio.run(interviewer.next_question("I led the payments migration."))

        assert turn is not None

    def test_the_end_marker_still_ends_the_interview(self) -> None:
        """The deliberate ending is unaffected."""
        # The deliberate ending has to keep working: this change is about
        # telling silence apart from a decision, not about refusing to stop.
        interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel([END_MARKER]))

        assert asyncio.run(interviewer.next_question("I led the migration.")) is None


class TestAReplyTruncatedBeforeItStartedSaysSo:
    """A reasoning model can spend its whole budget before writing anything.

    max_completion_tokens counts reasoning tokens, so a cap sized for the
    length of a question is spent on thinking and the reply comes back empty
    with finish_reason "length". Every question in a live session was a
    fallback for this reason, and nothing said so: the interview read as an
    interviewer with no memory asking from a list, which is exactly what a
    plan-template fallback is.
    """

    def test_the_cap_leaves_room_to_answer_after_reasoning(self) -> None:
        """A budget spent entirely on thinking produces no question."""
        # Measured, not guessed: the structured reply the prompt asks for ran
        # to 221 completion tokens including 72 of reasoning, and reasoning
        # varies upwards. A cap under that cannot produce a question at all.
        assert MAX_QUESTION_TOKENS >= 1000

    def test_a_truncated_reply_is_reported_as_one(self) -> None:
        """Cut off is a configuration fault, not a provider having a bad minute."""
        truncated = Completion(text="", finish_reason="length")
        interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel([truncated]))

        turn = asyncio.run(interviewer.next_question("I led the payments migration."))

        # It still degrades to a fallback question rather than silence, but
        # the route is named so the cause is visible in the record.
        assert turn is not None
        assert interviewer.truncated_replies == 1

    def test_a_complete_reply_is_not_counted_as_truncated(self) -> None:
        """A reply that finished normally is not a truncation."""
        answered = Completion(
            text='{"action":"ask_question","question":"What did you trade off?",'
            '"reason_code":"NEXT_PLANNED_QUESTION"}',
            finish_reason="stop",
        )
        interviewer = ModelInterviewer(brief=BRIEF, complete=FakeModel([answered]))

        turn = asyncio.run(interviewer.next_question("I led the payments migration."))

        assert turn is not None
        assert interviewer.truncated_replies == 0


class TestDisclosuresAreNotTheModelsToGive:
    """The agent speaks pinned disclosures; the model is never asked to.

    conversation.py says it plainly: when a question is refused because the
    stage owes a disclosure, "the agent gives them without asking a model,
    which is also what makes the disclosure survive a provider outage".

    The prompt disagreed with that, telling the model to propose
    give_obliged_disclosure itself, and the reply schema had no field for the
    obligation id, so a model that did as it was told named no obligation and
    was refused UNKNOWN_OBLIGATION. Nothing recovered it either: the retry
    that gives owed disclosures deliberately skips a turn that is already a
    disclosure, to avoid looping. The interviewer went silent from the first
    question and stayed that way.

    Invisible until the model could answer at all: while every reply came back
    truncated and empty, the model never got to choose an action.
    """

    CONTEXT: ClassVar[dict[str, object]] = {
        "stage_id": "intro",
        "allowed_actions": ["ask_question", "give_obliged_disclosure", "end_session"],
        "obligations_owed": [
            {"id": "recording-reminder", "due": "now", "text": "This is recorded."}
        ],
    }

    def test_the_model_is_not_offered_the_disclosure_action(self) -> None:
        """An action the agent owns is not in the model's vocabulary."""
        prompt = system_prompt(BRIEF, self.CONTEXT)

        actions = [line for line in prompt.splitlines() if "Actions you may take now" in line]
        assert actions, "the prompt stopped listing allowed actions"
        assert "give_obliged_disclosure" not in actions[0]
        assert "ask_question" in actions[0]

    def test_the_model_is_not_told_to_speak_the_pinned_words(self) -> None:
        """Nothing instructs the model to propose a disclosure."""
        prompt = system_prompt(BRIEF, self.CONTEXT)

        assert "give_obliged_disclosure" not in prompt

    def test_the_model_is_still_told_what_the_interview_owes(self) -> None:
        """It has to know one is outstanding, or it cannot plan around it."""
        prompt = system_prompt(BRIEF, self.CONTEXT)

        assert "recording-reminder" in prompt


class TestTheModelIsToldWhichTopicsItMayName:
    """Coverage targets are judged against the stage the question enters.

    The ledger the projection carries spans the whole plan, so the model is
    shown every topic the interview owes. Only the ones the next stage owns
    may be named in a proposal, and naming any other is refused
    UNKNOWN_COVERAGE_ITEM, terminally, with nothing retrying it.

    A live interview opened, gave its disclosure, and then lost three
    consecutive opening questions to exactly that: the opening stage owns no
    coverage items, the model had no way to know which of the four it was
    shown belonged there, and the candidate heard the recording notice and
    then nothing at all.
    """

    LEDGER: ClassVar[list[dict[str, object]]] = [
        {"id": "systems-design", "stage_id": "competency_questions", "status": "not_started"},
        {"id": "collaboration", "stage_id": "competency_questions", "status": "not_started"},
        {"id": "wrap-topic", "stage_id": "close", "status": "not_started"},
    ]

    def test_an_opening_question_is_told_to_name_no_topic(self) -> None:
        """The opening stage owns none, so naming any is refused."""
        prompt = system_prompt(
            BRIEF,
            {"stage_id": "intro", "coverage": self.LEDGER, "allowed_actions": ["ask_question"]},
        )

        line = [
            one for one in prompt.splitlines() if one.startswith("- ") and "coverage_targets" in one
        ]
        assert line, "the model is not told what it may name"
        assert "name no topic" in line[0].lower() or "no coverage" in line[0].lower()

    def test_a_coverage_stage_is_told_only_its_own_topics(self) -> None:
        """The other stage's topic is not offered as a target."""
        prompt = system_prompt(
            BRIEF,
            {
                "stage_id": "competency_questions",
                "coverage": self.LEDGER,
                "allowed_actions": ["ask_question"],
            },
        )

        line = [
            one for one in prompt.splitlines() if one.startswith("- ") and "coverage_targets" in one
        ]
        assert line, "the model is not told what it may name"
        assert "systems-design" in line[0]
        assert "collaboration" in line[0]
        assert "wrap-topic" not in line[0], "a topic from another stage was offered as a target"
