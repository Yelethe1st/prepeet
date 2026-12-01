package evaluation_test

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// Per-stage routing: policy schema 2.0. A stage's route, its fallback, its
// time and its output bound are pinned in the artifact a session composed
// with, so which model judged a session is the session's own answer and
// never the deployment's current one. Credentials stay in deployment
// configuration, referenced by route name; the artifact never carries a
// key or a host.

func routedPolicyBody(edit string) string {
	body := `{"schema_version":"2.0","stages":[
		{"id":"evidence","required":true,"budget_units":100},
		{"id":"assessment","required":false,"budget_units":80},
		{"id":"aggregation","required":true,"budget_units":20},
		{"id":"articulation","required":false,"budget_units":60},
		{"id":"coaching","required":false,"budget_units":40}
	],"routes":{
		"evidence":{"primary":"deployment-default","fallback":"evidence-1",
			"timeout_seconds":45,"max_output_tokens":6000,"prompt_version":"evidence-extraction-prompt-1"},
		"assessment":{"primary":"deployment-default","fallback":"aggregate-1",
			"timeout_seconds":60,"max_output_tokens":4000,"prompt_version":"cognitive-assessment-prompt-1"}
	}}`
	if edit != "" {
		body = edit
	}
	return body
}

func TestARoutedPolicyAnswersEachStagesRoute(t *testing.T) {
	policy, err := evaluation.ParsePolicy([]byte(routedPolicyBody("")))
	if err != nil {
		t.Fatalf("a coherent routed policy refused: %v", err)
	}
	route, found := policy.Route("evidence")
	if !found || route.Primary != "deployment-default" || route.Fallback != "evidence-1" ||
		route.TimeoutSeconds != 45 || route.MaxOutputTokens != 6000 ||
		route.PromptVersion != "evidence-extraction-prompt-1" {
		t.Fatalf("evidence route = %+v (%v)", route, found)
	}
	// A stage with no route runs deterministically: known, unrouted.
	if _, found := policy.Route("aggregation"); found {
		t.Fatal("an unrouted stage answered a route")
	}
	if !policy.Routed() {
		t.Fatal("a 2.0 policy with routes did not read as routed")
	}
}

func TestAOnePointOhPolicyIsUnroutedAndStillParses(t *testing.T) {
	policy := policyFixture(t)
	if policy.Routed() {
		t.Fatal("a 1.0 policy read as routed")
	}
	if _, found := policy.Route("evidence"); found {
		t.Fatal("a 1.0 policy answered a route")
	}
}

func TestAnIncoherentRoutedPolicyIsRefusedAtParse(t *testing.T) {
	stages := `"stages":[{"id":"evidence","required":true,"budget_units":100},{"id":"assessment","required":false,"budget_units":80}]`
	cases := map[string]string{
		"a route for a stage the policy does not budget": `{"schema_version":"2.0",` + stages + `,"routes":{"coaching":{"primary":"x","fallback":"coaching-2","timeout_seconds":10,"max_output_tokens":100,"prompt_version":"p"}}}`,
		"a route with no primary":                        `{"schema_version":"2.0",` + stages + `,"routes":{"evidence":{"primary":"","fallback":"evidence-1","timeout_seconds":10,"max_output_tokens":100,"prompt_version":"p"}}}`,
		"a route with no fallback":                       `{"schema_version":"2.0",` + stages + `,"routes":{"evidence":{"primary":"x","fallback":"","timeout_seconds":10,"max_output_tokens":100,"prompt_version":"p"}}}`,
		"a route with no time":                           `{"schema_version":"2.0",` + stages + `,"routes":{"evidence":{"primary":"x","fallback":"evidence-1","timeout_seconds":0,"max_output_tokens":100,"prompt_version":"p"}}}`,
		"a route with no output bound":                   `{"schema_version":"2.0",` + stages + `,"routes":{"evidence":{"primary":"x","fallback":"evidence-1","timeout_seconds":10,"max_output_tokens":0,"prompt_version":"p"}}}`,
		"a route with no prompt version":                 `{"schema_version":"2.0",` + stages + `,"routes":{"evidence":{"primary":"x","fallback":"evidence-1","timeout_seconds":10,"max_output_tokens":100,"prompt_version":""}}}`,
		"a route carrying a secret":                      `{"schema_version":"2.0",` + stages + `,"routes":{"evidence":{"primary":"x","fallback":"evidence-1","timeout_seconds":10,"max_output_tokens":100,"prompt_version":"p","api_key":"sk-live"}}}`,
		"a route carrying a host":                        `{"schema_version":"2.0",` + stages + `,"routes":{"evidence":{"primary":"x","fallback":"evidence-1","timeout_seconds":10,"max_output_tokens":100,"prompt_version":"p","base_url":"https://example"}}}`,
		"a schema nobody reads":                          `{"schema_version":"9.0",` + stages + `}`,
		"an evidence fallback that is not the floor":     `{"schema_version":"2.0",` + stages + `,"routes":{"evidence":{"primary":"x","fallback":"aggregate-1","timeout_seconds":10,"max_output_tokens":100,"prompt_version":"p"}}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := evaluation.ParsePolicy([]byte(body)); !errors.Is(err, evaluation.ErrPolicyIncoherent) {
				t.Fatalf("%s = %v, want ErrPolicyIncoherent", name, err)
			}
		})
	}
}

func TestThePublishedRoutedPolicyParses(t *testing.T) {
	body, err := os.ReadFile("../../../intelligence/artifacts/policy/practice-default@2.0.0.json")
	if err != nil {
		t.Fatalf("reading the artifact: %v", err)
	}
	var artifactType string
	if err := unmarshalEnvelope(body, &artifactType); err != nil || artifactType != "model_policy" {
		t.Fatalf("envelope: %v (%s)", err, artifactType)
	}
	policy, err := evaluation.ParsePolicy(shippedPolicyBody(t, body))
	if err != nil {
		t.Fatalf("the shipped policy does not parse: %v", err)
	}
	for _, stage := range []string{"evidence", "assessment", "aggregation", "articulation", "coaching"} {
		if _, _, known := policy.Stage(stage); !known {
			t.Fatalf("the shipped policy does not budget %q", stage)
		}
	}
	// The two model stages are routed and fall back to the floors, so a
	// deployment with no route configured runs exactly as before.
	if route, found := policy.Route(evaluation.StageEvidence); !found || route.Fallback != evaluation.FloorEvidence {
		t.Fatalf("evidence route = %+v (%v)", route, found)
	}
	if route, found := policy.Route(evaluation.StageAssessment); !found || route.Fallback != evaluation.FloorAggregation {
		t.Fatalf("assessment route = %+v (%v)", route, found)
	}
	// Assessment is optional: a session must still produce a result when
	// the assessor is unaffordable, unavailable or refused.
	if required, _, _ := policy.Stage(evaluation.StageAssessment); required {
		t.Fatal("assessment is required; an unreachable assessor would fail every evaluation")
	}
}

// The coaching-routed policy DEC-30 describes, held as a fixture until it is
// proposed, routes coaching with coaching-2 beneath it: the floor that
// actually runs. The parser named coaching-1 until a policy first routed the
// stage, so this is the case that refused a coherent policy.
func TestACoachingRouteFallsBackToTheFloorThatRuns(t *testing.T) {
	body, err := os.ReadFile("../../../intelligence/tests/fixtures/policy/practice-default@2.1.0.json")
	if err != nil {
		t.Fatalf("reading the routed policy fixture: %v", err)
	}
	var envelope struct {
		Body json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	policy, err := evaluation.ParsePolicy(envelope.Body)
	if err != nil {
		t.Fatalf("the routed policy was refused: %v", err)
	}
	route, found := policy.Route(evaluation.StageCoaching)
	if !found || route.Fallback != evaluation.CoachingVersion || route.PromptVersion != "coaching-rewrite-prompt-1" {
		t.Fatalf("coaching route = %+v (%v)", route, found)
	}
}
