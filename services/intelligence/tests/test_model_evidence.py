"""evidence-model-1: the model proposes, the grounding gate decides.

The stage is driven with a scripted gateway rather than a provider, so
every case here is a behaviour a route can exhibit and the stage's answer
to it. The properties that matter: an ungrounded proposal refuses the
whole attempt and falls back to the floor with the reason recorded; the
schema admits no judgement; a syntactic failure gets one repair and a
grounding failure gets none; and with no route configured the stage is
the floor, spending nothing.
"""

from __future__ import annotations

import json
from dataclasses import dataclass
from typing import Any

import pytest

from prepeet_ai.composition.canonical import canonical_digest
from prepeet_ai.evaluation import model_evidence
from prepeet_ai.evaluation.evidence import EXTRACTION_VERSION as FLOOR_VERSION
from prepeet_ai.evaluation.evidence import extract_evidence
from prepeet_ai.evaluation.model_evidence import (
    EXTRACTION_VERSION,
    GroundingError,
    extract,
    ground,
    observation_schema,
)
from prepeet_ai.evaluation.pins import Pins, StageRoute, read_pins
from prepeet_ai.gateway.contract import (
    FailureClass,
    GatewayError,
    ModelRequest,
    ModelResponse,
)
from prepeet_ai.gateway.structured import schema_problems

REPO = __import__("pathlib").Path(__file__).resolve().parents[3]
RUBRIC_PATH = REPO / "services/intelligence/artifacts-proposed/rubric/practice-default@2.0.0.json"
POLICY_PATH = REPO / "services/intelligence/artifacts-proposed/policy/practice-default@2.0.0.json"

COMPETENCIES = [
    {"id": "systems-design", "name": "Systems design"},
    {"id": "debugging", "name": "Debugging & incident response"},
]

TURNS = [
    {
        "sequence": 2,
        "speaker": "interviewer",
        "text": "Tell me about a systems design decision you made.",
        "start_ms": 1000,
        "end_ms": 4000,
    },
    {
        "sequence": 3,
        "speaker": "candidate",
        "text": (
            "I redesigned the checkout to shard by region. "
            "Latency dropped 40 percent in three months. "
            "For debugging I am not sure I have a strong example."
        ),
        "start_ms": 5000,
        "end_ms": 20000,
    },
]


@dataclass
class Pin:
    """A pinned artifact as the request carries it."""

    artifact_type: str
    reference: str
    version: str
    schema_version: str
    digest: str
    body: bytes


def pin_from(path: Any) -> Pin:
    """Pin a shipped artifact by its canonical digest."""
    envelope = json.loads(path.read_text())
    body = json.dumps(envelope["body"]).encode()
    return Pin(
        artifact_type=envelope["type"],
        reference=envelope["reference"],
        version=envelope["version"],
        schema_version=envelope["schema_version"],
        digest=canonical_digest(body),
        body=body,
    )


def pins() -> Pins:
    """The shipped 2.0 rubric and 2.0 policy, verified."""
    return read_pins([pin_from(RUBRIC_PATH), pin_from(POLICY_PATH)])


ROUTE = StageRoute(
    primary="deployment-default",
    fallback="evidence-1",
    timeout_seconds=5,
    max_output_tokens=1000,
    prompt_version="evidence-extraction-prompt-1",
)


def good_reply() -> dict[str, Any]:
    """A grounded reply: exact words, a named criterion, no judgement."""
    return {
        "observations": [
            {
                "competency_id": "systems-design",
                "criterion_id": "outcome",
                "kind": "supporting",
                "segment_sequence": 3,
                "quote": "Latency dropped 40 percent in three months.",
                "anchor_relevance": "A measured result of 40 percent attributed to the redesign.",
            },
            {
                "competency_id": "systems-design",
                "criterion_id": "specific_example",
                "kind": "supporting",
                "segment_sequence": 3,
                "quote": "I redesigned the checkout to shard by region.",
                "anchor_relevance": "Names a real situation and the decision taken in it.",
            },
            {
                "competency_id": "debugging",
                "criterion_id": "specific_example",
                "kind": "gap",
                "segment_sequence": 3,
                "quote": "For debugging I am not sure I have a strong example.",
                "anchor_relevance": "The candidate names the limit of their experience.",
            },
        ]
    }


class ScriptedGateway:
    """Answers, or raises, in the order scripted."""

    def __init__(self, *steps: dict[str, Any] | GatewayError, usage: bool = True) -> None:
        """Queue the replies."""
        self.steps = list(steps)
        self.requests: list[ModelRequest] = []
        self.usage = usage

    async def generate(self, request: ModelRequest) -> ModelResponse:
        """Pop the next scripted step."""
        self.requests.append(request)
        step = self.steps.pop(0)
        if isinstance(step, GatewayError):
            raise step
        return ModelResponse(
            structured_output=step,
            provider="anthropic",
            model="claude-sonnet-5",
            model_revision="claude-sonnet-5-20260101",
            route_version="anthropic:claude-sonnet-5",
            latency_ms=120,
            input_tokens=1500 if self.usage else None,
            output_tokens=300 if self.usage else None,
            finish_reason="end_turn",
            provider_request_id="req-1",
            usage_reported=self.usage,
        )


def run(gateway: Any, *, competencies: list[dict[str, Any]] | None = None) -> Any:
    """Run the stage under the shipped pins."""
    return extract(
        TURNS,
        competencies or COMPETENCIES,
        pins(),
        gateway,
        request_id="ses-1",
        purpose="practice",
        input_digest="sha256:input",
    )


class TestTheModelProposesAndTheGateDecides:
    """The happy path and what it records."""

    def test_a_grounded_reply_becomes_spans_with_provenance(self) -> None:
        """Exact quotes become spans at the offsets where they were found."""
        gateway = ScriptedGateway(good_reply())
        outcome = run(gateway)

        assert outcome.extraction_version == EXTRACTION_VERSION
        assert outcome.route == "deployment-default"
        assert not outcome.fallback_used
        assert outcome.model_version == "anthropic:claude-sonnet-5@claude-sonnet-5-20260101"
        assert outcome.prompt_version == "evidence-extraction-prompt-1"
        assert outcome.cost_units == 2 and outcome.provider_calls == 1
        assert len(outcome.spans) == 3
        text = TURNS[1]["text"]
        for span in outcome.spans:
            assert text[span.char_start : span.char_end] == span.quote
            assert 5000 <= span.start_ms < span.end_ms <= 20000
            assert span.extraction_version == EXTRACTION_VERSION
            assert span.criterion_id
        kinds = {(s.competency_id, s.kind) for s in outcome.spans}
        assert ("debugging", "gap") in kinds

    def test_the_request_carries_the_pinned_route_and_prompt(self) -> None:
        """What was asked is provenance: route, prompt version, policy version, bound."""
        gateway = ScriptedGateway(good_reply())
        run(gateway)
        request = gateway.requests[0]
        assert request.stage == "evidence"
        assert request.provider_route == "deployment-default"
        assert request.prompt_version == "evidence-extraction-prompt-1"
        assert request.policy_version == "2.0.0"
        assert request.timeout_seconds == 45 and request.max_output_tokens == 6000
        assert request.input_digest == "sha256:input"
        # The prompt carries the rubric's criteria and anchors, and the turns verbatim.
        assert "criterion specific_example" in request.messages[0].content
        assert "strong:" in request.messages[0].content
        assert TURNS[1]["text"] in request.messages[0].content

    def test_contradictions_stay_with_the_deterministic_detector(self) -> None:
        """Whichever route extracted the spans, pairs are the floor's."""
        turns = [
            *TURNS,
            {
                "sequence": 5,
                "speaker": "candidate",
                "text": "The checkout redesign cut latency 60 percent in three months.",
                "start_ms": 21000,
                "end_ms": 25000,
            },
        ]
        gateway = ScriptedGateway(good_reply())
        outcome = extract(
            turns,
            COMPETENCIES,
            pins(),
            gateway,
            request_id="s",
            purpose="practice",
            input_digest="d",
        )
        assert outcome.contradictions
        assert outcome.contradictions[0].extraction_version == FLOOR_VERSION

    def test_missing_usage_is_a_warning_not_a_zero(self) -> None:
        """A route that will not say what it spent is recorded as not saying."""
        outcome = run(ScriptedGateway(good_reply(), usage=False))
        assert "USAGE_UNREPORTED" in outcome.warnings
        assert outcome.cost_units == 0 and outcome.provider_calls == 1


class TestTheSchemaAdmitsNoJudgement:
    """A band, score or confidence in an extraction reply is malformed."""

    def test_the_schema_has_no_field_a_judgement_could_live_in(self) -> None:
        """No band, score, confidence, recommendation or rating anywhere."""
        rendered = json.dumps(observation_schema(["a"], ["c"])).lower()
        for word in ("band", "score", "confidence", "recommend", "rating", "grade"):
            assert word not in rendered

    def test_a_reply_carrying_a_band_fails_the_schema(self) -> None:
        """With additionalProperties false, a judgement is a schema failure."""
        reply = good_reply()
        reply["observations"][0]["band"] = "strong"
        assert schema_problems(observation_schema(["systems-design", "debugging"], None), reply)

    def test_a_judging_reply_is_repaired_once_then_falls_back(self) -> None:
        """One syntactic repair is allowed; a second failure is the floor."""
        judging = good_reply()
        judging["observations"][0]["score"] = 9
        gateway = ScriptedGateway(judging, judging)
        outcome = run(gateway)
        assert outcome.fallback_used
        assert outcome.failure_class == "invalid_structured_output"
        assert outcome.extraction_version == FLOOR_VERSION
        assert len(gateway.requests) == 2
        # The repair carries the validator's problems and the same input, nothing more.
        repair = gateway.requests[1].messages[-1].content
        assert "did not match the schema" in repair and "score" in repair

    def test_a_repaired_reply_is_accepted(self) -> None:
        """The second answer, when it matches, is used."""
        judging = good_reply()
        judging["observations"][0]["score"] = 9
        outcome = run(ScriptedGateway(judging, good_reply()))
        assert not outcome.fallback_used and outcome.provider_calls == 2


class TestGrounding:
    """The gate, attacked one lie at a time."""

    def _refused(self, edit: Any) -> str:
        reply = good_reply()
        edit(reply["observations"][0])
        with pytest.raises(GroundingError) as refused:
            ground(reply["observations"], TURNS, COMPETENCIES, pins().rubric)
        return "; ".join(refused.value.problems)

    def test_a_paraphrase_is_refused(self) -> None:
        """Only the exact words count."""
        why = self._refused(lambda o: o.update(quote="Latency fell by forty percent."))
        assert "not the exact text" in why

    def test_the_interviewers_words_are_refused(self) -> None:
        """Nothing the interviewer said is evidence about the candidate."""
        why = self._refused(
            lambda o: o.update(segment_sequence=2, quote="Tell me about a systems design")
        )
        assert "not the candidate's" in why

    def test_a_turn_not_in_the_input_is_refused(self) -> None:
        """A cited turn must exist."""
        assert "not in the sealed input" in self._refused(lambda o: o.update(segment_sequence=99))

    def test_a_competency_nobody_asked_about_is_refused(self) -> None:
        """The allowlist is the server's."""
        assert "nobody asked about" in self._refused(lambda o: o.update(competency_id="leadership"))

    def test_a_criterion_the_competency_lacks_is_refused(self) -> None:
        """Criteria come from the pinned rubric, not the model."""
        assert "lacks" in self._refused(lambda o: o.update(criterion_id="charm"))

    def test_an_unknown_kind_is_refused(self) -> None:
        """Four kinds, no fifth."""
        assert "kind" in self._refused(lambda o: o.update(kind="impressive"))

    def test_a_number_the_quote_does_not_state_is_refused(self) -> None:
        """An explanation may not introduce a fact."""
        why = self._refused(lambda o: o.update(anchor_relevance="Cut latency by 90 percent."))
        assert "states 90" in why

    def test_a_prohibited_inference_in_the_explanation_is_refused(self) -> None:
        """Nothing about the person, whatever the quote."""
        why = self._refused(
            lambda o: o.update(anchor_relevance="An honest account of a confident engineer.")
        )
        assert "infers" in why

    def test_one_lie_refuses_the_whole_batch(self) -> None:
        """Two grounded observations and one invented one is zero stored."""
        reply = good_reply()
        reply["observations"][2]["quote"] = "I fixed every incident in under a minute."
        with pytest.raises(GroundingError):
            ground(reply["observations"], TURNS, COMPETENCIES, pins().rubric)

    def test_a_duplicate_passage_counts_once(self) -> None:
        """One quote proposed twice cannot inflate sufficiency."""
        reply = good_reply()
        reply["observations"].append(dict(reply["observations"][0]))
        spans = ground(reply["observations"], TURNS, COMPETENCIES, pins().rubric)
        assert len(spans) == 3

    def test_an_empty_quote_is_refused(self) -> None:
        """Nothing is not evidence."""
        assert "quotes nothing" in self._refused(lambda o: o.update(quote="  "))

    def test_offsets_are_derived_not_trusted(self) -> None:
        """Where the quote was found is the offset, whatever the model said."""
        reply = good_reply()
        reply["observations"][0]["char_start"] = 0
        spans = ground(reply["observations"], TURNS, COMPETENCIES, pins().rubric)
        latency = next(s for s in spans if s.quote.startswith("Latency"))
        assert latency.char_start == TURNS[1]["text"].index("Latency")

    def test_the_floor_rubric_grounds_without_criteria(self) -> None:
        """Under a 1.x rubric there are no criteria to check and nothing to refuse for."""
        reply = good_reply()
        for observation in reply["observations"]:
            observation.pop("criterion_id")
        spans = ground(reply["observations"], TURNS, COMPETENCIES, None)
        assert len(spans) == 3 and all(not s.criterion_id for s in spans)


class TestFallbackIsHonest:
    """Every way the route can fail, and what the record says."""

    def test_an_ungrounded_reply_falls_back_to_the_floor_and_says_why(self) -> None:
        """No self-repair for a lie: the floor, labelled."""
        reply = good_reply()
        reply["observations"][0]["quote"] = "Latency fell by forty percent."
        gateway = ScriptedGateway(reply)
        outcome = run(gateway)
        assert outcome.fallback_used
        assert outcome.failure_class == "ungrounded_output"
        assert outcome.attempted_route == "deployment-default"
        assert outcome.route == "evidence-1"
        assert outcome.extraction_version == FLOOR_VERSION
        assert len(gateway.requests) == 1, (
            "an ungrounded reply is never sent back for justification"
        )
        # The floor's spans are exactly evidence-1's.
        assert outcome.spans == extract_evidence(TURNS, COMPETENCIES)

    @pytest.mark.parametrize(
        "failure_class",
        [
            FailureClass.TIMEOUT,
            FailureClass.PROVIDER_UNAVAILABLE,
            FailureClass.AUTHENTICATION,
            FailureClass.SAFETY_REFUSAL,
            FailureClass.CONTEXT_OVERFLOW,
            FailureClass.ROUTE_NOT_CONFIGURED,
            FailureClass.RATE_LIMIT,
        ],
    )
    def test_a_route_failure_falls_back_with_its_class(self, failure_class: FailureClass) -> None:
        """The class rides the record so an operator can tell a timeout from a refusal."""
        outcome = run(ScriptedGateway(GatewayError(failure_class, "scripted")))
        assert outcome.fallback_used and outcome.failure_class == failure_class.value
        assert outcome.spans == extract_evidence(TURNS, COMPETENCIES)
        # A route nobody configured was never called; every other failure
        # is a call that reached the provider and is counted as one.
        reached = failure_class is not FailureClass.ROUTE_NOT_CONFIGURED
        assert outcome.provider_calls == (1 if reached else 0)

    def test_a_non_object_reply_gets_one_repair(self) -> None:
        """Prose first, then the object, is accepted; prose twice is the floor."""
        prose = GatewayError(FailureClass.INVALID_STRUCTURED_OUTPUT, "prose")
        recovered = run(ScriptedGateway(prose, good_reply()))
        # Both calls reached the provider, and both are counted.
        assert not recovered.fallback_used and recovered.provider_calls == 2

        twice = run(
            ScriptedGateway(prose, GatewayError(FailureClass.INVALID_STRUCTURED_OUTPUT, "prose"))
        )
        assert twice.fallback_used and twice.failure_class == "invalid_structured_output"

    def test_spend_before_a_fallback_is_still_counted(self) -> None:
        """A call that was made and then refused still cost what it cost."""
        reply = good_reply()
        reply["observations"][0]["quote"] = "invented"
        outcome = run(ScriptedGateway(reply))
        assert outcome.cost_units == 2 and outcome.provider_calls == 1


class TestNoRouteIsTheFloor:
    """The deployment that configured nothing evaluates as it always did."""

    def test_an_unrouted_policy_never_touches_the_gateway(self) -> None:
        """A 1.0 policy runs the floor and the gateway is not consulted."""

        class Exploding:
            async def generate(self, request: ModelRequest) -> ModelResponse:
                raise AssertionError("the gateway was consulted")

        unrouted = Pins(rubric=pins().rubric, policy=None)
        outcome = extract(
            TURNS,
            COMPETENCIES,
            unrouted,
            Exploding(),
            request_id="s",
            purpose="practice",
            input_digest="d",
        )
        assert outcome.extraction_version == FLOOR_VERSION
        assert outcome.route == FLOOR_VERSION
        assert not outcome.fallback_used and outcome.cost_units == 0

    def test_no_gateway_is_the_floor(self) -> None:
        """A server started without routes is the floor for every stage."""
        outcome = run(None)
        assert outcome.extraction_version == FLOOR_VERSION
        assert outcome.spans == extract_evidence(TURNS, COMPETENCIES)


class TestPins:
    """The pinned bodies are verified before they are read."""

    def test_a_tampered_body_is_refused(self) -> None:
        """A body that does not match its digest cannot be evaluated against."""
        from prepeet_ai.transport.envelope import FailureError

        tampered = pin_from(RUBRIC_PATH)
        tampered.body = tampered.body.replace(b"developing", b"weak")
        with pytest.raises(FailureError) as refused:
            read_pins([tampered])
        assert "does not match its digest" in str(refused.value)

    def test_the_shipped_pins_read(self) -> None:
        """Route, criteria, bands and prohibitions come off the shipped artifacts."""
        read = pins()
        assert read.policy is not None and read.rubric is not None
        route = read.policy.route("evidence")
        assert route is not None and route.fallback == "evidence-1"
        assert read.policy.route("aggregation") is None
        assert read.rubric.rich
        assert [c["id"] for c in read.rubric.criteria_for("anything")][:2] == [
            "specific_example",
            "ownership",
        ]
        assert read.rubric.bands == ("developing", "solid", "strong")
        assert "honesty" in read.rubric.prohibited
        assert read.rubric.sufficiency_for("anything") == (2, 0)

    def test_other_artifact_types_are_ignored(self) -> None:
        """A plan on the request is not the evaluation's business."""
        plan = Pin("plan", "plan/x", "1", "2.0", "sha256:whatever", b"{}")
        assert read_pins([plan]) == Pins()


def test_the_prohibited_vocabulary_mirrors_the_shared_table() -> None:
    """Go generates the table; Python's copy must equal it, word for word."""
    from prepeet_ai.evaluation.prohibited import NON_NEGOTIABLE, VOCABULARY

    table = json.loads(
        (REPO / "packages/contracts/interaction/prohibited-inferences.json").read_text()
    )
    assert tuple(table["non_negotiable"]) == NON_NEGOTIABLE
    assert {k: list(v) for k, v in VOCABULARY.items()} == table["vocabulary"]


def test_model_evidence_never_imports_a_provider() -> None:
    """The stage depends on the gateway contract and nothing below it."""
    import inspect

    source = inspect.getsource(model_evidence)
    for forbidden in ("import anthropic", "import openai", "from anthropic", "from openai"):
        assert forbidden not in source
