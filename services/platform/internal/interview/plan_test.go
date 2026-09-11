package interview_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-05: a plan the controller can execute, refused at publication when it
// cannot be.
//
// The plan was a shape and a list of stage names, which is a label for a
// structure rather than the structure. The controller needs to know how many
// questions a stage may ask, which coverage it owes, how long it has, and
// what to say when the provider fails. None of that can be a prompt: a
// prompt cannot enforce a limit and a model cannot be asked to respect a
// budget it is also allowed to compute.
//
// Every refusal below is a plan that would run badly rather than one that
// looks wrong, which is the test of whether the validation earns its place.

// planBody is a feasible plan, and the base every refusal below mutates.
// Written as a value rather than a string so a case can change one field
// without restating the document, which is how the cases stay readable.
func planBody() map[string]any {
	return map[string]any{
		"schema_version": "2.0",
		"shape":          "shape_technical",
		"time": map[string]any{
			"target_minutes":        25,
			"close_reserve_seconds": 120,
			"max_overrun_seconds":   300,
		},
		"stages": []any{
			map[string]any{
				"id": "intro", "kind": "opening",
				"min_questions": 1, "max_questions": 1,
				"required_obligations": []any{"recording-reminder"},
			},
			map[string]any{
				"id": "competencies", "kind": "coverage",
				"min_questions": 2, "max_questions": 6,
				"max_follow_ups_per_topic": 2,
				"coverage_items": []any{
					map[string]any{
						"id": "systems-design", "required": true, "priority": 1,
						"minimum_opportunities": 1,
						"exploration_dimensions": []any{
							"specific_example", "candidate_action", "reasoning", "tradeoffs", "outcome",
						},
					},
				},
			},
			map[string]any{
				"id": "their_questions", "kind": "candidate_questions",
				"min_questions": 0, "max_questions": 1,
			},
			map[string]any{
				"id": "close", "kind": "closing",
				"min_questions": 0, "max_questions": 0,
				"required_obligations": []any{"completion-explanation"},
			},
		},
		"fallback_templates": map[string]any{
			// An obligation's words are its template: the validator holds a
			// disclosure to them verbatim.
			"recording-reminder":     "Before we begin: this interview is being recorded and transcribed.",
			"completion-explanation": "That is the end of the interview. What happens next is on the page you return to.",
			"opening":                "Welcome. Tell me about a relevant piece of work you led.",
			"specific_example":       "Could you ground that in one specific example?",
			"candidate_action":       "What part did you personally own?",
			"reasoning":              "What led you to that decision?",
			"tradeoffs":              "What alternatives did you consider, and what did you trade off?",
			"outcome":                "What happened as a result?",
			"close":                  "Thank you. Your interview is complete.",
		},
	}
}

// encode renders a plan body, applying each mutation in turn.
func encode(t *testing.T, mutate ...func(map[string]any)) json.RawMessage {
	t.Helper()
	body := planBody()
	for _, apply := range mutate {
		apply(body)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encoding the plan: %v", err)
	}
	return raw
}

// stage answers one stage of a body by id, for a mutation to edit.
func stage(body map[string]any, id string) map[string]any {
	for _, entry := range body["stages"].([]any) {
		found := entry.(map[string]any)
		if found["id"] == id {
			return found
		}
	}
	panic("no stage " + id)
}

func TestAFeasiblePlanParsesIntoWhatTheControllerNeeds(t *testing.T) {
	plan, err := interview.ParsePlan(encode(t))
	if err != nil {
		t.Fatalf("a feasible plan was refused: %v", err)
	}

	if plan.Shape != "shape_technical" || len(plan.Stages) != 4 {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Time.TargetMinutes != 25 || plan.Time.CloseReserveSeconds != 120 {
		t.Fatalf("time = %+v", plan.Time)
	}

	coverage := plan.Stages[1]
	if coverage.Kind != interview.StageCoverage {
		t.Fatalf("the coverage stage = %+v", coverage)
	}
	if coverage.MaxFollowUpsPerTopic == nil || *coverage.MaxFollowUpsPerTopic != 2 {
		t.Fatalf("the follow-up limit = %v", coverage.MaxFollowUpsPerTopic)
	}
	if len(coverage.CoverageItems) != 1 {
		t.Fatalf("coverage items = %d", len(coverage.CoverageItems))
	}
	item := coverage.CoverageItems[0]
	if item.ID != "systems-design" || !item.Required || item.MinimumOpportunities != 1 {
		t.Fatalf("item = %+v", item)
	}
	if len(item.ExplorationDimensions) != 5 {
		t.Fatalf("dimensions = %v", item.ExplorationDimensions)
	}

	// The closing stage is the one the controller must be able to reach,
	// so the plan answers which it is rather than making every caller
	// search for it.
	if plan.Closing().ID != "close" {
		t.Fatalf("closing = %+v", plan.Closing())
	}
	if plan.RequiredQuestions() != 3 {
		t.Fatalf("required questions = %d, want the opening plus the coverage minimum",
			plan.RequiredQuestions())
	}
}

func TestAPlanThatCannotBeRunIsRefusedAtPublication(t *testing.T) {
	// Each case is a plan that would run badly, and the message has to name
	// which one, because a plan is authored by a person who needs to know
	// what to change.
	cases := map[string]struct {
		mutate func(map[string]any)
		says   string
	}{
		"two stages sharing an id": {
			mutate: func(body map[string]any) { stage(body, "close")["id"] = "intro" },
			says:   "intro",
		},
		"a stage kind nothing implements": {
			mutate: func(body map[string]any) { stage(body, "intro")["kind"] = "warmup" },
			says:   "warmup",
		},
		"a minimum above its own maximum": {
			mutate: func(body map[string]any) { stage(body, "competencies")["min_questions"] = 9 },
			says:   "min_questions",
		},
		"no closing stage to reach": {
			mutate: func(body map[string]any) { stage(body, "close")["kind"] = "candidate_questions" },
			says:   "closing",
		},
		"a closing stage that is not last": {
			mutate: func(body map[string]any) {
				stages := body["stages"].([]any)
				stages[0], stages[3] = stages[3], stages[0]
			},
			says: "last",
		},
		"unbounded follow-ups": {
			mutate: func(body map[string]any) { delete(stage(body, "competencies"), "max_follow_ups_per_topic") },
			says:   "max_follow_ups_per_topic",
		},
		"negative follow-ups": {
			mutate: func(body map[string]any) { stage(body, "competencies")["max_follow_ups_per_topic"] = -1 },
			says:   "max_follow_ups_per_topic",
		},
		"coverage on a stage that does not cover": {
			mutate: func(body map[string]any) {
				stage(body, "intro")["coverage_items"] = stage(body, "competencies")["coverage_items"]
			},
			says: "coverage_items",
		},
		"a coverage stage covering nothing": {
			mutate: func(body map[string]any) { stage(body, "competencies")["coverage_items"] = []any{} },
			says:   "coverage_items",
		},
		"one competency required twice": {
			mutate: func(body map[string]any) {
				items := stage(body, "competencies")["coverage_items"].([]any)
				stage(body, "competencies")["coverage_items"] = append(items, items[0])
			},
			says: "systems-design",
		},
		"an exploration dimension nothing can propose": {
			mutate: func(body map[string]any) {
				item := stage(body, "competencies")["coverage_items"].([]any)[0].(map[string]any)
				item["exploration_dimensions"] = []any{"vibes"}
			},
			says: "vibes",
		},
		"a required item with no opportunity": {
			mutate: func(body map[string]any) {
				item := stage(body, "competencies")["coverage_items"].([]any)[0].(map[string]any)
				item["minimum_opportunities"] = 0
			},
			says: "minimum_opportunities",
		},
		"required coverage the stage has no room for": {
			mutate: func(body map[string]any) {
				item := stage(body, "competencies")["coverage_items"].([]any)[0].(map[string]any)
				item["minimum_opportunities"] = 7 // the stage's maximum is 6
			},
			says: "competencies",
		},
		"required coverage that cannot fit the clock": {
			mutate: func(body map[string]any) {
				body["time"].(map[string]any)["target_minutes"] = 3
			},
			says: "minutes",
		},
		"a closing reserve longer than the interview": {
			mutate: func(body map[string]any) {
				body["time"].(map[string]any)["close_reserve_seconds"] = 3000
			},
			says: "close_reserve_seconds",
		},
		"no closing reserve at all": {
			mutate: func(body map[string]any) {
				body["time"].(map[string]any)["close_reserve_seconds"] = 0
			},
			says: "close_reserve_seconds",
		},
		"a missing fallback for a dimension it may explore": {
			mutate: func(body map[string]any) {
				delete(body["fallback_templates"].(map[string]any), "tradeoffs")
			},
			says: "tradeoffs",
		},
		"a missing opening fallback": {
			mutate: func(body map[string]any) {
				delete(body["fallback_templates"].(map[string]any), "opening")
			},
			says: "opening",
		},
		"a schema version this reader does not implement": {
			mutate: func(body map[string]any) { body["schema_version"] = "1.0" },
			says:   "schema_version",
		},
	}

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := interview.ParsePlan(encode(t, test.mutate))
			if err == nil {
				t.Fatalf("%s was published", name)
			}
			if !strings.Contains(err.Error(), test.says) {
				t.Fatalf("the refusal for %s does not name %q: %v", name, test.says, err)
			}
		})
	}
}

// roleSourced turns the fixture's coverage stage into one that owes the
// role's competencies, which is how a shape plan expresses coverage without
// knowing the role it will be run for.
func roleSourced(body map[string]any) {
	coverage := stage(body, "competencies")
	delete(coverage, "coverage_items")
	coverage["coverage_from_role"] = map[string]any{
		"required": true, "minimum_opportunities_each": 1, "max_items": 4,
		"exploration_dimensions": []any{
			"specific_example", "candidate_action", "reasoning", "tradeoffs", "outcome",
		},
	}
	coverage["max_questions"] = 8
}

func TestAShapePlanCoversTheRolesCompetenciesWithoutNamingThem(t *testing.T) {
	// A shape is run for eight roles, so its plan cannot list competencies.
	// The alternative, a plan per role and shape, makes adding a role a
	// content project rather than the data change CAT-03 made it.
	plan, err := interview.ParsePlan(encode(t, roleSourced))
	if err != nil {
		t.Fatalf("a role-sourced plan was refused: %v", err)
	}

	// Publication judges it at its worst case: four competencies each owed
	// one opportunity, plus the opening.
	if plan.RequiredQuestions() != 5 {
		t.Fatalf("required questions = %d, want the worst case the plan permits",
			plan.RequiredQuestions())
	}

	bound, err := plan.BindRole([]string{"systems-design", "debugging-incident-response", "collaboration"})
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	items := bound.Stages[1].CoverageItems
	if len(items) != 3 {
		t.Fatalf("bound %d items, want the role's three", len(items))
	}
	if bound.Stages[1].CoverageFromRole != nil {
		t.Fatal("the bound stage still owes the role, so the binding did not resolve")
	}
	if items[0].ID != "systems-design" || items[0].Priority != 1 || !items[0].Required {
		t.Fatalf("first item = %+v", items[0])
	}
	// The catalogue's order is the priority order, so two sessions on one
	// role bind identically rather than by whatever a map yielded.
	if items[2].ID != "collaboration" || items[2].Priority != 3 {
		t.Fatalf("last item = %+v", items[2])
	}
	// The parsed plan is untouched: a bound plan is a value, so one parsed
	// plan can be bound for many sessions.
	if plan.Stages[1].CoverageFromRole == nil {
		t.Fatal("binding mutated the plan it was called on")
	}
}

func TestBindingTakesAtMostWhatTheStageBoundedItselfTo(t *testing.T) {
	plan, err := interview.ParsePlan(encode(t, roleSourced))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	bound, err := plan.BindRole([]string{"a", "b", "c", "d", "e", "f"})
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	// Six competencies against a stage bounded at four. Taking all six
	// would make the plan's published feasibility a fiction.
	if got := len(bound.Stages[1].CoverageItems); got != 4 {
		t.Fatalf("bound %d items against max_items 4", got)
	}
}

func TestARoleWithNoCompetenciesCannotBeBound(t *testing.T) {
	plan, err := interview.ParsePlan(encode(t, roleSourced))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// Binding nothing would produce a coverage stage owing nothing, which
	// is a silently pointless interview rather than a refused one.
	if _, err := plan.BindRole(nil); err == nil {
		t.Fatal("a role with no competencies bound to a coverage stage")
	}
}

func TestARoleSourcedStageThatCannotBeJudgedIsRefused(t *testing.T) {
	cases := map[string]struct {
		mutate func(map[string]any)
		says   string
	}{
		"unbounded role coverage": {
			mutate: func(body map[string]any) {
				roleSourced(body)
				delete(stage(body, "competencies")["coverage_from_role"].(map[string]any), "max_items")
			},
			says: "max_items",
		},
		"both forms at once": {
			mutate: func(body map[string]any) {
				items := stage(body, "competencies")["coverage_items"]
				roleSourced(body)
				stage(body, "competencies")["coverage_items"] = items
			},
			says: "one or the other",
		},
		"more required coverage than the stage can ask": {
			mutate: func(body map[string]any) {
				roleSourced(body)
				stage(body, "competencies")["max_questions"] = 3
			},
			says: "competencies",
		},
		"a dimension with no fallback": {
			mutate: func(body map[string]any) {
				roleSourced(body)
				delete(body["fallback_templates"].(map[string]any), "outcome")
			},
			says: "outcome",
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := interview.ParsePlan(encode(t, test.mutate)); err == nil {
				t.Fatalf("%s was published", name)
			} else if !strings.Contains(err.Error(), test.says) {
				t.Fatalf("the refusal does not name %q: %v", test.says, err)
			}
		})
	}
}

func TestATightPlanIsWarnedAboutRatherThanRefused(t *testing.T) {
	// The estimate cannot know how long a person will answer, so it blocks
	// the impossible and says so about the tight. Refusing here would mean
	// the validator claiming a certainty it does not have.
	plan, err := interview.ParsePlan(encode(t, func(body map[string]any) {
		stage(body, "competencies")["min_questions"] = 6
		body["time"].(map[string]any)["target_minutes"] = 15
	}))
	if err != nil {
		t.Fatalf("a tight plan was refused rather than flagged: %v", err)
	}
	if len(plan.Warnings) == 0 {
		t.Fatal("a plan whose required questions nearly fill its budget carried no warning")
	}
	if !strings.Contains(strings.Join(plan.Warnings, " "), "minutes") {
		t.Fatalf("the warning does not say what is tight: %v", plan.Warnings)
	}
}

func TestTheFeasibilityEstimateIsVersionedRatherThanImplied(t *testing.T) {
	// A plan that publishes today and one that publishes after the estimate
	// changes were judged by different arithmetic, so the plan records
	// which. Without it, "this plan was feasible" is a claim nothing can
	// check later.
	plan, err := interview.ParsePlan(encode(t))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if plan.FeasibilityVersion != interview.PlanFeasibilityVersion {
		t.Fatalf("feasibility version = %q", plan.FeasibilityVersion)
	}
	if interview.PlanFeasibilityVersion == "" {
		t.Fatal("the feasibility estimate has no version")
	}
}

func TestAPlanThatIsNotAnObjectIsRefusedRatherThanRead(t *testing.T) {
	for _, body := range []string{``, `null`, `[]`, `"a plan"`, `{`} {
		if _, err := interview.ParsePlan(json.RawMessage(body)); err == nil {
			t.Fatalf("%q was accepted as a plan", body)
		}
	}
}

func TestEveryMigratedPlanArtifactPublishes(t *testing.T) {
	// ICT-05's migration of the five shipped shapes. A plan its own validator
	// rejects would break a deployment rather than a test, so the suite reads
	// the real files, from whichever tree they currently sit in.
	for _, path := range shippedPlans(t) {
		t.Run(path, func(t *testing.T) {
			var envelope struct {
				SchemaVersion string          `json:"schema_version"`
				Body          json.RawMessage `json:"body"`
			}
			if err := json.Unmarshal(readFile(t, path), &envelope); err != nil {
				t.Fatalf("the envelope does not decode: %v", err)
			}
			plan, err := interview.ParsePlan(envelope.Body)
			if err != nil {
				t.Fatalf("the migrated plan does not publish: %v", err)
			}
			if envelope.SchemaVersion != plan.SchemaVersion {
				t.Fatalf("the envelope says schema %s and the body says %s",
					envelope.SchemaVersion, plan.SchemaVersion)
			}
			for _, warning := range plan.Warnings {
				t.Logf("warning: %s", warning)
			}
		})
	}
}

func TestTheMigratedPlansCoverEveryShapeTheCatalogueOffers(t *testing.T) {
	// A shape a candidate can choose whose plan does not exist composes into
	// nothing at the moment the candidate starts, which is the worst place
	// to find out.
	plans := map[string]bool{}
	for _, path := range shippedPlans(t) {
		var envelope struct {
			Body struct {
				Shape string `json:"shape"`
			} `json:"body"`
		}
		if err := json.Unmarshal(readFile(t, path), &envelope); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		plans[envelope.Body.Shape] = true
	}
	if len(plans) == 0 {
		t.Fatal("no shipped plans were found, so this test proves nothing")
	}
	for _, shape := range shippedShapes(t) {
		if !plans[shape] {
			t.Fatalf("the catalogue offers %s and no plan runs it", shape)
		}
	}
}

const (
	// artifactsDir is where contentctl reads the platform's published
	// content from, relative to this package.
	artifactsDir = "../../../intelligence/artifacts"
	// proposedDir holds artifacts written but not yet approved for
	// publication. The migrated plans live here until a person approves
	// them under QUA-04's gate, which is why this suite reads them from a
	// second place rather than from the published tree.
	proposedDir = "../../../intelligence/artifacts-proposed"
)

// shippedPlans lists the migrated plan artifact files.
func shippedPlans(t *testing.T) []string {
	t.Helper()
	// Both trees, because a plan crosses from one to the other when it is
	// approved and this suite is asking the same question either side: does
	// the file its own validator will meet actually parse. Reading only the
	// proposed tree made every one of these tests pass vacuously the moment
	// the migration landed, which is exactly when they stop being free.
	paths := make([]string, 0, 8)
	for _, root := range []string{artifactsDir, proposedDir} {
		entries, err := os.ReadDir(filepath.Join(root, "plan"))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			path := filepath.Join(root, "plan", entry.Name())
			if schemaVersionOf(t, path) != PlanSchemaVersionUnderTest {
				// A superseded plan stays in the tree so a rollback plan
				// resolves; it is not what this suite is about.
				continue
			}
			paths = append(paths, path)
		}
	}
	return paths
}

// PlanSchemaVersionUnderTest is the schema these tests speak for.
const PlanSchemaVersionUnderTest = "2.0"

// schemaVersionOf reads an artifact envelope's declared schema version.
func schemaVersionOf(t *testing.T, path string) string {
	t.Helper()
	var envelope struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(readFile(t, path), &envelope); err != nil {
		t.Fatalf("%s: the envelope does not decode: %v", path, err)
	}
	return envelope.SchemaVersion
}

// shippedShapes lists the shape ids the published catalogue offers.
func shippedShapes(t *testing.T) []string {
	t.Helper()
	var envelope struct {
		Body struct {
			Shapes []struct {
				ID string `json:"id"`
			} `json:"shapes"`
		} `json:"body"`
	}
	path := filepath.Join(artifactsDir, "catalogue", "catalog@1.0.0.json")
	if err := json.Unmarshal(readFile(t, path), &envelope); err != nil {
		t.Fatalf("reading the shipped catalogue: %v", err)
	}
	shapes := make([]string, 0, len(envelope.Body.Shapes))
	for _, shape := range envelope.Body.Shapes {
		shapes = append(shapes, shape.ID)
	}
	return shapes
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return raw
}
