"""assessor-model-1: the model recommends against anchors, or abstains.

Go's law is what decides, and it is tested there. What is tested here is
the asking: the schema admits only stored evidence identifiers and only
the rubric's own criteria and bands, the prompt carries the anchors and
the quotes, an answer outside the rubric falls back rather than being
sent back for justification, and an unrouted deployment never calls
anything.
"""

from __future__ import annotations

import json
import pathlib
from typing import Any

import pytest

from prepeet_ai.evaluation.assessment import (
    ASSESSMENT_SCHEMA_VERSION,
    ASSESSOR_VERSION,
    STATUSES,
    StoredEvidence,
    assess,
    assessment_schema,
)
from prepeet_ai.evaluation.pins import Pins
from prepeet_ai.gateway.contract import FailureClass, GatewayError, ModelRequest, ModelResponse
from prepeet_ai.gateway.structured import schema_problems
from test_model_evidence import ScriptedGateway, pins

REPO = pathlib.Path(__file__).resolve().parents[3]

COMPETENCIES = [{"id": "systems-design", "name": "Systems design"}]

EVIDENCE = [
    StoredEvidence(
        id="ev-1",
        competency_id="systems-design",
        kind="supporting",
        segment_sequence=3,
        quote="I redesigned the checkout to shard by region.",
    ),
    StoredEvidence(
        id="ev-2",
        competency_id="systems-design",
        kind="supporting",
        segment_sequence=3,
        quote="Latency dropped 40 percent in three months.",
    ),
    StoredEvidence(
        id="ev-3",
        competency_id="systems-design",
        kind="claim_unverified",
        segment_sequence=5,
        quote="I am good at design.",
    ),
]

CRITERIA = ("specific_example", "ownership", "reasoning", "outcome", "reflection")


def finding(criterion: str, **overrides: Any) -> dict[str, Any]:
    """One criterion finding, demonstrated on two cited passages."""
    base: dict[str, Any] = {
        "criterion_id": criterion,
        "status": "demonstrated",
        "recommended_band": "solid",
        "supporting_evidence_ids": ["ev-1", "ev-2"],
        "limiting_evidence_ids": [],
        "assessment_basis": "Named the redesign and the 40 percent it produced.",
        "higher_anchor_gap": "The alternative considered was not described.",
    }
    base.update(overrides)
    return base


def good_assessment(**overrides: Any) -> dict[str, Any]:
    """A whole assessment, one competency, every criterion found on."""
    competency: dict[str, Any] = {
        "competency_id": "systems-design",
        "criterion_assessments": [finding(c) for c in CRITERIA],
        "recommended_band": "solid",
        "band_basis": "Meets the solid anchors across the criteria.",
        "unresolved_questions": ["How was the sharding tested before release?"],
        "confidence_features": {
            "independent_examples": 2,
            "required_criteria_covered": 2,
            "required_criteria_total": 2,
            "unresolved_contradictions": 0,
            "ownership_clarity": "explicit",
        },
    }
    competency.update(overrides)
    return {"schema_version": ASSESSMENT_SCHEMA_VERSION, "competencies": [competency]}


def run(gateway: Any, *, evidence: list[StoredEvidence] | None = None) -> Any:
    """Run the stage under the proposed 2.0 pins."""
    return assess(
        COMPETENCIES,
        EVIDENCE if evidence is None else evidence,
        pins(),
        gateway,
        request_id="ses-1",
        purpose="practice",
        input_digest="sha256:input",
    )


class TestTheAssessorIsAsked:
    """What the request carries and what comes back."""

    def test_a_valid_assessment_is_returned_with_its_provenance(self) -> None:
        """The document rides back with the route and model that produced it."""
        outcome = run(ScriptedGateway(good_assessment()))
        assert outcome.assessment is not None
        assert outcome.assessor_version == ASSESSOR_VERSION
        assert outcome.route == "deployment-default"
        assert not outcome.fallback_used
        assert outcome.model_version.startswith("anthropic:claude-sonnet-5@")
        assert outcome.prompt_version == "cognitive-assessment-prompt-1"
        assert outcome.cost_units == 2 and outcome.provider_calls == 1

    def test_the_prompt_carries_the_anchors_and_the_evidence(self) -> None:
        """A model asked to place evidence against anchors is given both."""
        gateway = ScriptedGateway(good_assessment())
        run(gateway)
        prompt = gateway.requests[0].messages[0].content
        assert "criterion specific_example (required)" in prompt
        assert "Names one real situation and what happened in it." in prompt
        assert 'ev-2 [supporting, turn 3]: "Latency dropped 40 percent in three months."' in prompt
        assert "developing, solid, strong" in prompt
        assert gateway.requests[0].stage == "assessment"
        assert gateway.requests[0].timeout_seconds == 60
        assert gateway.requests[0].max_output_tokens == 4000

    def test_the_system_prompt_forbids_reasoning_about_the_person(self) -> None:
        """Every prohibited inference the rubric names is stated to the model."""
        gateway = ScriptedGateway(good_assessment())
        run(gateway)
        system = gateway.requests[0].system
        for forbidden in ("honesty", "protected characteristic", "personality"):
            assert forbidden in system
        assert "Abstaining is a correct answer" in system


class TestTheSchemaBoundsTheAnswer:
    """The model cannot name what the server did not offer."""

    def test_evidence_identifiers_are_an_enum_of_what_is_stored(self) -> None:
        """A minted identifier fails the schema before any validation runs."""
        schema = assessment_schema(
            ["systems-design"], list(CRITERIA), ["developing", "solid"], ["ev-1"]
        )
        rendered = json.dumps(schema)
        assert '"ev-1"' in rendered
        invented = good_assessment()
        invented["competencies"][0]["criterion_assessments"][0]["supporting_evidence_ids"] = [
            "ev-9"
        ]
        assert schema_problems(schema, invented)

    def test_only_the_rubrics_bands_and_criteria_are_offered(self) -> None:
        """A band or criterion the rubric lacks is not in the vocabulary."""
        schema = assessment_schema(
            ["systems-design"], ["specific_example"], ["developing", "solid"], ["ev-1"]
        )
        rendered = json.dumps(schema)
        assert "excellent" not in rendered and "charm" not in rendered
        assert set(STATUSES) <= set(
            json.loads(rendered)["properties"]["competencies"]["items"]["properties"][
                "criterion_assessments"
            ]["items"]["properties"]["status"]["enum"]
        )

    def test_a_malformed_answer_is_repaired_once_then_falls_back(self) -> None:
        """One syntactic repair, then the floor."""
        broken = good_assessment()
        broken["competencies"][0]["criterion_assessments"][0]["status"] = "excellent"
        gateway = ScriptedGateway(broken, broken)
        outcome = run(gateway)
        assert outcome.assessment is None and outcome.fallback_used
        assert outcome.failure_class == "invalid_structured_output"
        assert len(gateway.requests) == 2

    def test_a_repaired_answer_is_accepted(self) -> None:
        """The second attempt, when it matches, stands."""
        broken = good_assessment()
        broken["competencies"][0]["criterion_assessments"][0]["status"] = "excellent"
        outcome = run(ScriptedGateway(broken, good_assessment()))
        assert outcome.assessment is not None and outcome.provider_calls == 2


class TestAnAnswerOutsideTheRubricFallsBack:
    """The pre-check that saves a round trip; Go's law is the boundary."""

    def _refused(self, document: dict[str, Any]) -> Any:
        gateway = ScriptedGateway(document)
        outcome = run(gateway)
        assert len(gateway.requests) == 1, "an ungrounded judgement is never sent back"
        return outcome

    def test_a_missing_criterion_falls_back(self) -> None:
        """Every criterion in scope gets a finding, or the floor stands."""
        document = good_assessment()
        document["competencies"][0]["criterion_assessments"] = [finding("outcome")]
        outcome = self._refused(document)
        assert outcome.assessment is None and outcome.failure_class == "ungrounded_output"

    def test_a_missing_competency_falls_back(self) -> None:
        """A competency nobody assessed is not silently unassessed by the model."""
        document = good_assessment()
        document["competencies"] = []
        assert self._refused(document).assessment is None

    def test_a_number_the_cited_evidence_does_not_state_falls_back(self) -> None:
        """An explanation may not introduce a fact."""
        document = good_assessment()
        document["competencies"][0]["criterion_assessments"][0]["assessment_basis"] = (
            "Cut latency 90 percent."
        )
        assert self._refused(document).assessment is None

    def test_a_prohibited_inference_falls_back(self) -> None:
        """Nothing about the person, in any of the three places it could appear."""
        for edit in (
            lambda d: d["competencies"][0].update(band_basis="An honest, confident account."),
            lambda d: d["competencies"][0].update(
                unresolved_questions=["How old were they when they led this?"]
            ),
            lambda d: d["competencies"][0]["criterion_assessments"][0].update(
                higher_anchor_gap="Their personality did not come across."
            ),
        ):
            document = good_assessment()
            edit(document)
            assert self._refused(document).assessment is None

    def test_demonstrated_with_nothing_cited_falls_back(self) -> None:
        """A finding must rest on evidence."""
        document = good_assessment()
        document["competencies"][0]["criterion_assessments"][0]["supporting_evidence_ids"] = []
        assert self._refused(document).assessment is None

    def test_a_band_on_a_criterion_found_not_demonstrated_falls_back(self) -> None:
        """A criterion that was not demonstrated recommends nothing."""
        document = good_assessment()
        document["competencies"][0]["criterion_assessments"][0].update(
            status="not_demonstrated", supporting_evidence_ids=["ev-1"]
        )
        assert self._refused(document).assessment is None

    def test_an_abstention_is_a_valid_answer(self) -> None:
        """No recommended band is a judgement, not a failure."""
        document = good_assessment()
        del document["competencies"][0]["recommended_band"]
        document["competencies"][0]["band_basis"] = (
            "The evidence cannot be placed against the anchors."
        )
        for one in document["competencies"][0]["criterion_assessments"]:
            one.update(
                status="not_assessable",
                supporting_evidence_ids=[],
                # Nothing is cited, so nothing may be stated: the basis
                # says what is missing rather than what was measured.
                assessment_basis="The evidence does not reach this criterion.",
                higher_anchor_gap="Nothing to place against the anchors.",
            )
            del one["recommended_band"]
        outcome = run(ScriptedGateway(document))
        assert outcome.assessment is not None and not outcome.fallback_used


class TestTheRouteFailing:
    """Every way the route can fail leaves the floor standing, labelled."""

    @pytest.mark.parametrize(
        "failure_class",
        [
            FailureClass.TIMEOUT,
            FailureClass.PROVIDER_UNAVAILABLE,
            FailureClass.SAFETY_REFUSAL,
            FailureClass.CONTEXT_OVERFLOW,
            FailureClass.ROUTE_NOT_CONFIGURED,
        ],
    )
    def test_a_failure_falls_back_with_its_class(self, failure_class: FailureClass) -> None:
        """The class is recorded so an operator can tell a timeout from a refusal."""
        outcome = run(ScriptedGateway(GatewayError(failure_class, "scripted")))
        assert outcome.assessment is None
        assert outcome.fallback_used and outcome.failure_class == failure_class.value
        assert outcome.route == "aggregate-1"

    def test_missing_usage_is_a_warning(self) -> None:
        """A route that will not say what it spent is recorded as not saying."""
        outcome = run(ScriptedGateway(good_assessment(), usage=False))
        assert "USAGE_UNREPORTED" in outcome.warnings and outcome.cost_units == 0


class TestNothingToAssess:
    """Cases where the stage answers without calling anything."""

    def _exploding(self) -> Any:
        class Exploding:
            async def generate(self, request: ModelRequest) -> ModelResponse:
                raise AssertionError("the gateway was consulted")

        return Exploding()

    def test_an_unrouted_policy_never_calls(self) -> None:
        """A 1.0 policy is the floor and costs nothing."""
        outcome = assess(
            COMPETENCIES,
            EVIDENCE,
            Pins(rubric=pins().rubric, policy=None),
            self._exploding(),
            request_id="s",
            purpose="practice",
            input_digest="d",
        )
        assert outcome.assessment is None and outcome.failure_class == "not_routed"
        assert not outcome.fallback_used and outcome.cost_units == 0

    def test_a_count_threshold_rubric_has_no_anchors_to_assess_against(self) -> None:
        """A session pinned to a 1.x rubric is judged by the floor, as always."""
        outcome = assess(
            COMPETENCIES,
            EVIDENCE,
            Pins(rubric=None, policy=pins().policy),
            self._exploding(),
            request_id="s",
            purpose="practice",
            input_digest="d",
        )
        assert outcome.assessment is None and outcome.failure_class == "no_anchors"

    def test_no_stored_evidence_is_nothing_to_reason_over(self) -> None:
        """The floor already calls every competency unassessed."""
        outcome = run(self._exploding(), evidence=[])
        assert outcome.assessment is None and outcome.failure_class == "no_evidence"
