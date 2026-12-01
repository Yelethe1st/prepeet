"""rewrite-model-1: the model rearranges the candidate's own words, or abstains.

Go's ValidateCoaching is what decides, and it runs again over every answer
before anyone reads it. What is tested here is the asking and the first
refusal: only evidenced candidate turns are offered, a part that is not the
candidate's exact words or a bracketed question is refused before it
crosses the wire, one bad answer costs that answer and not the rest, and an
unrouted deployment never calls anything.
"""

from __future__ import annotations

import pathlib
from typing import Any

import pytest

from prepeet_ai.coaching.rewrite import (
    COACHING_SCHEMA_VERSION,
    FLOOR,
    REWRITER_VERSION,
    StoredEvidence,
    Turn,
    rewrite,
    rewrite_schema,
)
from prepeet_ai.evaluation.pins import read_pins
from prepeet_ai.gateway.contract import FailureClass, GatewayError, ModelRequest, ModelResponse
from prepeet_ai.gateway.structured import schema_problems
from test_model_evidence import RUBRIC_PATH, ScriptedGateway, pin_from

REPO = pathlib.Path(__file__).resolve().parents[3]
ROUTED_POLICY = REPO / "services/intelligence/tests/fixtures/policy/practice-default@2.1.0.json"
UNROUTED_POLICY = REPO / "services/intelligence/artifacts/policy/practice-default@2.0.0.json"

ANSWER = (
    "I led the move to a new queue. "
    "It was hard because the team disagreed. "
    "In the end we shipped it and things got better."
)

TURNS = [
    Turn(sequence=2, speaker="interviewer", text="Tell me about a decision you owned."),
    Turn(sequence=3, speaker="candidate", text=ANSWER),
    Turn(sequence=4, speaker="interviewer", text="And what about testing?"),
    Turn(sequence=5, speaker="candidate", text="I always test everything carefully."),
    Turn(sequence=7, speaker="candidate", text="Nothing was read from this turn."),
]

EVIDENCE = [
    StoredEvidence(
        id="ev-1",
        competency_id="ownership",
        kind="supporting",
        segment_sequence=3,
        quote="I led the move to a new queue.",
    ),
    StoredEvidence(
        id="ev-2",
        competency_id="ownership",
        kind="claim_unverified",
        segment_sequence=3,
        quote="In the end we shipped it and things got better.",
    ),
    StoredEvidence(
        id="ev-3",
        competency_id="testing",
        kind="claim_unverified",
        segment_sequence=5,
        quote="I always test everything carefully.",
    ),
]


def pins(path: pathlib.Path = ROUTED_POLICY) -> Any:
    """The shipped rubric with the coaching-routed fixture policy."""
    return read_pins([pin_from(RUBRIC_PATH), pin_from(path)])


def good_reply() -> dict[str, Any]:
    """A rewrite built only of exact words and bracketed questions."""
    return {
        "schema_version": COACHING_SCHEMA_VERSION,
        "answers": [
            {
                "sequence": 3,
                "rewrite": [
                    {"kind": "quote", "text": "I led the move to a new queue."},
                    {"kind": "placeholder", "text": "[Why did it need to move?]"},
                    {"kind": "quote", "text": "the team disagreed"},
                    {"kind": "placeholder", "text": "[How did you bring them round?]"},
                    {"kind": "quote", "text": "we shipped it"},
                    {"kind": "placeholder", "text": "[What got better, and by how much?]"},
                ],
            },
            {
                "sequence": 5,
                "rewrite": [
                    {"kind": "placeholder", "text": "[Which project shows this?]"},
                    {"kind": "quote", "text": "I always test everything carefully."},
                ],
            },
        ],
    }


def run(gateway: Any, *, policy: pathlib.Path = ROUTED_POLICY, purpose: str = "practice") -> Any:
    """Run the stage over the fixture."""
    return rewrite(
        TURNS,
        EVIDENCE,
        pins(policy),
        gateway,
        request_id="ses-1",
        purpose=purpose,
        input_digest="sha256:input",
    )


class TestTheRewriterIsAsked:
    """The happy path and what it records."""

    def test_a_grounded_rewrite_is_returned_with_its_provenance(self) -> None:
        """Every part kept, every version named."""
        outcome = run(ScriptedGateway(good_reply()))
        assert outcome.document is not None
        assert [a["sequence"] for a in outcome.document["answers"]] == [3, 5]
        assert outcome.document["schema_version"] == COACHING_SCHEMA_VERSION
        assert outcome.rewriter_version == REWRITER_VERSION
        assert outcome.route == "deployment-default"
        assert outcome.prompt_version == "coaching-rewrite-prompt-1"
        assert outcome.model_version == "anthropic:claude-sonnet-5@claude-sonnet-5-20260101"
        assert not outcome.fallback_used and outcome.provider_calls == 1

    def test_only_evidenced_candidate_turns_are_offered(self) -> None:
        """A turn nothing was read from is not coached, as the floor rules."""
        gateway = ScriptedGateway(good_reply())
        run(gateway)
        request = gateway.requests[0]
        prompt = request.messages[0].content
        assert ANSWER in prompt and "I always test everything carefully." in prompt
        assert "Nothing was read from this turn." not in prompt
        # The question asked is context the model needs to order an answer.
        assert "Tell me about a decision you owned." in prompt
        sequences = request.response_schema["properties"]["answers"]["items"]["properties"][
            "sequence"
        ]["enum"]
        assert sequences == [3, 5]

    def test_the_system_prompt_forbids_inventing_and_judging(self) -> None:
        """The rule the gate enforces is stated to the model first."""
        gateway = ScriptedGateway(good_reply())
        run(gateway)
        system = gateway.requests[0].system.lower()
        assert "exact" in system and "never" in system and "question" in system
        assert "personality" in system

    def test_an_empty_rewrite_is_a_judgement_that_nothing_should_change(self) -> None:
        """Silence for a strong answer is an answer, and is kept."""
        reply = {
            "schema_version": COACHING_SCHEMA_VERSION,
            "answers": [{"sequence": 3, "rewrite": []}],
        }
        outcome = run(ScriptedGateway(reply))
        assert outcome.document is not None
        assert outcome.document["answers"] == [{"sequence": 3, "rewrite": []}]


class TestThePartsAreHeldToTheCandidatesWords:
    """A part that is not theirs costs its answer, and only its answer."""

    @pytest.mark.parametrize(
        "bad_part",
        [
            {"kind": "quote", "text": "I led the migration to Kafka."},
            {"kind": "quote", "text": ""},
            {"kind": "placeholder", "text": "What got better?"},
            {"kind": "placeholder", "text": "[Latency fell by 40 percent?]"},
            {"kind": "placeholder", "text": "[It got better.]"},
            {"kind": "placeholder", "text": "[Does your personality suit leadership?]"},
        ],
    )
    def test_a_bad_part_drops_its_answer_and_keeps_the_others(
        self, bad_part: dict[str, Any]
    ) -> None:
        """Invention, a digit, a statement and a judgement are all refused."""
        reply = good_reply()
        reply["answers"][0]["rewrite"].append(bad_part)
        outcome = run(ScriptedGateway(reply))
        assert outcome.document is not None
        assert [a["sequence"] for a in outcome.document["answers"]] == [5]
        assert "REWRITE_ANSWER_DROPPED" in outcome.warnings

    def test_a_rewrite_of_only_questions_is_not_the_candidates_answer(self) -> None:
        """At least one part must be their own words, or it is not a rewrite."""
        reply = good_reply()
        reply["answers"][1]["rewrite"] = [{"kind": "placeholder", "text": "[What did you test?]"}]
        outcome = run(ScriptedGateway(reply))
        assert outcome.document is not None
        assert [a["sequence"] for a in outcome.document["answers"]] == [3]

    def test_a_quote_from_another_turn_is_refused(self) -> None:
        """Exact words, from this answer: borrowing another answer's is moving a fact."""
        reply = good_reply()
        reply["answers"][1]["rewrite"].append({"kind": "quote", "text": "the team disagreed"})
        outcome = run(ScriptedGateway(reply))
        assert outcome.document is not None
        assert [a["sequence"] for a in outcome.document["answers"]] == [3]

    def test_a_second_answer_for_one_turn_is_refused(self) -> None:
        """One rewrite per answer, or Go cannot say which one it showed."""
        reply = good_reply()
        reply["answers"].append(reply["answers"][1])
        outcome = run(ScriptedGateway(reply))
        assert outcome.document is not None
        assert [a["sequence"] for a in outcome.document["answers"]] == [3]

    def test_when_every_answer_is_refused_the_floor_stands(self) -> None:
        """Nothing kept is no rewrite, recorded as ungrounded."""
        reply = good_reply()
        for answer in reply["answers"]:
            answer["rewrite"].append({"kind": "quote", "text": "words never said"})
        outcome = run(ScriptedGateway(reply))
        assert outcome.document is None
        assert outcome.fallback_used and outcome.failure_class == "ungrounded_output"
        assert outcome.route == FLOOR


class TestTheSchemaBoundsTheAnswer:
    """The shape the model may answer in."""

    def test_the_schema_admits_only_the_offered_turns_and_two_kinds(self) -> None:
        """A sequence never offered is a schema failure, not a validation one."""
        schema = rewrite_schema([3, 5])
        assert not schema_problems(schema, good_reply())
        stray = good_reply()
        stray["answers"][0]["sequence"] = 9
        assert schema_problems(schema, stray)
        odd = good_reply()
        odd["answers"][0]["rewrite"][0]["kind"] = "connective"
        assert schema_problems(schema, odd)

    def test_a_malformed_answer_is_repaired_once_then_falls_back(self) -> None:
        """One repair, then the floor."""
        outcome = run(ScriptedGateway({"answers": "no"}, {"answers": "still no"}))
        assert outcome.document is None
        assert outcome.failure_class == "invalid_structured_output"
        assert outcome.provider_calls == 2

    def test_a_repaired_answer_is_accepted(self) -> None:
        """A second, valid reply stands."""
        outcome = run(ScriptedGateway({"answers": "no"}, good_reply()))
        assert outcome.document is not None and outcome.provider_calls == 2

    def test_a_reply_that_is_not_json_is_asked_once_more(self) -> None:
        """The adapter's invalid-output failure earns one more ask."""
        outcome = run(
            ScriptedGateway(
                GatewayError(FailureClass.INVALID_STRUCTURED_OUTPUT, "prose"), good_reply()
            )
        )
        assert outcome.document is not None and outcome.provider_calls == 2

    def test_a_reply_that_is_never_json_falls_back(self) -> None:
        """Twice unreadable is the floor."""
        outcome = run(
            ScriptedGateway(
                GatewayError(FailureClass.INVALID_STRUCTURED_OUTPUT, "prose"),
                GatewayError(FailureClass.TIMEOUT, "slow"),
            )
        )
        assert outcome.document is None and outcome.failure_class == "timeout"

    def test_a_repair_that_still_misses_the_schema_falls_back(self) -> None:
        """A second reply that is JSON but the wrong shape is the floor."""
        outcome = run(
            ScriptedGateway(
                GatewayError(FailureClass.INVALID_STRUCTURED_OUTPUT, "prose"), {"answers": "no"}
            )
        )
        assert outcome.document is None
        assert outcome.failure_class == "invalid_structured_output"


class TestTheRouteFailing:
    """Every way the route can fail leaves the floor standing, labelled."""

    @pytest.mark.parametrize(
        "failure_class",
        [
            FailureClass.TIMEOUT,
            FailureClass.PROVIDER_UNAVAILABLE,
            FailureClass.SAFETY_REFUSAL,
            FailureClass.ROUTE_NOT_CONFIGURED,
            FailureClass.POLICY_REFUSAL,
        ],
    )
    def test_a_failure_falls_back_with_its_class(self, failure_class: FailureClass) -> None:
        """The class is recorded so an operator can tell a timeout from a refusal."""
        outcome = run(ScriptedGateway(GatewayError(failure_class, "scripted")))
        assert outcome.document is None
        assert outcome.fallback_used and outcome.failure_class == failure_class.value
        assert outcome.route == "coaching-2"
        assert outcome.attempted_route == "deployment-default"

    def test_missing_usage_is_a_warning(self) -> None:
        """A route that will not say what it spent is recorded as not saying."""
        outcome = run(ScriptedGateway(good_reply(), usage=False))
        assert "USAGE_UNREPORTED" in outcome.warnings and outcome.cost_units == 0


class TestNothingToRewrite:
    """The stage never calls when there is nothing it may do."""

    def _exploding(self) -> Any:
        class Exploding:
            async def generate(self, request: ModelRequest) -> ModelResponse:
                raise AssertionError("the route was called")

        return Exploding()

    def test_an_unrouted_policy_never_calls(self) -> None:
        """The shipped policy routes no coaching, so coaching-2 stands."""
        outcome = run(self._exploding(), policy=UNROUTED_POLICY)
        assert outcome.document is None and outcome.failure_class == "not_routed"

    def test_no_gateway_never_calls(self) -> None:
        """A deployment with no model configured runs the floor."""
        outcome = rewrite(
            TURNS, EVIDENCE, pins(), None, request_id="r", purpose="practice", input_digest="d"
        )
        assert outcome.document is None and outcome.failure_class == "not_routed"

    def test_no_evidenced_answer_is_nothing_to_rewrite(self) -> None:
        """Coaching that traces to nothing said is the filler this refuses."""
        outcome = rewrite(
            TURNS,
            [],
            pins(),
            self._exploding(),
            request_id="r",
            purpose="practice",
            input_digest="d",
        )
        assert outcome.document is None and outcome.failure_class == "no_evidence"

    def test_screening_is_never_coached(self) -> None:
        """Coaching a screening candidate would advantage whoever screened last."""
        outcome = run(self._exploding(), purpose="screening")
        assert outcome.document is None and outcome.failure_class == "not_practice"
