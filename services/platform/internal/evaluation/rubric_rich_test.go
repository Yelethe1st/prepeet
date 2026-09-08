package evaluation_test

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// The rich rubric: schema 2.0, the one an evaluation stage can read an
// anchor from. Everything aggregate-1 needed stays where it was, so a 2.0
// rubric is judged by the deterministic floor exactly as a 1.x one is, and
// what 2.0 adds is what a cognitive assessor reasons against: criteria,
// anchors per band, per-competency sufficiency, scope, prohibited
// inferences, and what this version supersedes.

func richRubricBody(t *testing.T, edit func(doc map[string]any)) []byte {
	t.Helper()
	doc := map[string]any{
		"schema_version": "2.0",
		"scope": map[string]any{
			"role_family": "any", "seniority": "any",
			"modes": []string{"practice"}, "languages": []string{"en"},
		},
		"sufficiency": map[string]any{"min_supporting": 2},
		"bands": []map[string]any{
			{"id": "developing", "order": 1, "min_ratio": 0.0},
			{"id": "solid", "order": 2, "min_ratio": 0.55},
			{"id": "strong", "order": 3, "min_ratio": 0.8},
		},
		"confidence": map[string]any{
			"high":   map[string]any{"min_supporting": 4, "max_contradictory": 0},
			"medium": map[string]any{"min_supporting": 2, "max_contradictory": 1},
		},
		"default_criteria": []map[string]any{
			{
				"id": "specific_example", "description": "Grounds the answer in a specific situation.",
				"required": true,
				"anchors": []map[string]any{
					{"band": "developing", "description": "Speaks in generalities."},
					{"band": "solid", "description": "Names one situation and what happened."},
					{"band": "strong", "description": "Names the situation, the constraint and the decision."},
				},
			},
			{
				"id": "outcome", "description": "States what happened as a result.",
				"anchors": []map[string]any{
					{"band": "developing", "description": "No result stated."},
					{"band": "strong", "description": "A measured result attributed to the work."},
				},
			},
		},
		"competencies": []map[string]any{
			{
				"id": "systems-design", "name": "Systems design", "required": true, "priority": 1,
				"criteria": []map[string]any{
					{
						"id": "tradeoffs", "description": "Evaluates material trade-offs.",
						"allowed_evidence_kinds": []string{"supporting", "claim_unverified"},
						"anchors": []map[string]any{
							{"band": "developing", "description": "Names a choice with limited rationale."},
							{"band": "solid", "description": "Compares alternatives against constraints."},
						},
					},
				},
				"sufficiency": map[string]any{
					"min_independent_supporting_spans": 2, "min_criteria_covered": 1,
				},
			},
		},
		"prohibited_inferences": []string{
			"personality", "honesty", "culture_fit", "protected_characteristic", "future_job_performance",
		},
		"compatibility": map[string]any{
			"supersedes": []string{"rubric/practice-default@1.1.0"}, "comparable_with_prior": false,
		},
	}
	if edit != nil {
		edit(doc)
	}
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	return body
}

func richRubric(t *testing.T) evaluation.Rubric {
	t.Helper()
	rubric, err := evaluation.ParseRubric(richRubricBody(t, nil))
	if err != nil {
		t.Fatalf("the rich fixture does not parse: %v", err)
	}
	return rubric
}

func TestARichRubricIsReadableByAnEvaluationStage(t *testing.T) {
	rubric := richRubric(t)

	if !rubric.Rich() {
		t.Fatal("a 2.0 rubric did not read as rich")
	}
	// A competency the rubric names gets its own criteria.
	own := rubric.CriteriaFor("systems-design")
	if len(own) != 1 || own[0].ID != "tradeoffs" {
		t.Fatalf("systems-design criteria = %+v", own)
	}
	// One the rubric does not name gets the defaults, so a practice rubric
	// can judge any role's competencies without enumerating every role.
	defaults := rubric.CriteriaFor("debugging")
	if len(defaults) != 2 || defaults[0].ID != "specific_example" || defaults[1].ID != "outcome" {
		t.Fatalf("default criteria = %+v", defaults)
	}
	// Anchors resolve to bands the rubric has, in the rubric's own order.
	rank, ok := rubric.BandRank("solid")
	if !ok || rank != 1 {
		t.Fatalf("solid ranks %d (%v), want 1", rank, ok)
	}
	if _, ok := rubric.BandRank("excellent"); ok {
		t.Fatal("a band the rubric never named ranked")
	}
	if !rubric.Prohibits("honesty") || rubric.Prohibits("reasoning") {
		t.Fatal("prohibited inferences did not read back")
	}
	// Per-competency sufficiency, with the platform default where none.
	if got := rubric.SufficiencyFor("systems-design"); got.MinIndependentSupportingSpans != 2 || got.MinCriteriaCovered != 1 {
		t.Fatalf("systems-design sufficiency = %+v", got)
	}
	if got := rubric.SufficiencyFor("debugging"); got.MinIndependentSupportingSpans != 2 || got.MinCriteriaCovered != 0 {
		t.Fatalf("default sufficiency = %+v", got)
	}
	// A criterion that names no evidence kinds accepts every kind.
	if kinds := defaults[0].AllowedEvidenceKinds; len(kinds) != 4 {
		t.Fatalf("an unrestricted criterion allowed %v", kinds)
	}
	if kinds := own[0].AllowedEvidenceKinds; len(kinds) != 2 {
		t.Fatalf("a restricted criterion allowed %v", kinds)
	}
}

func TestTheDeterministicFloorJudgesARichRubricUnchanged(t *testing.T) {
	// aggregate-1 reads the same sufficiency and the same band floors out
	// of a 2.0 rubric as out of a 1.x one: what 2.0 adds is for the
	// assessor, and its arrival must not move the floor.
	competencies := []evaluation.Competency{{ID: "systems-design", Name: "Systems design"}}
	spans := evidence("systems-design", "supporting", 4)
	rich := evaluation.Aggregate(richRubric(t), competencies, spans)
	flat := evaluation.Aggregate(rubricFixture(t), competencies, spans)
	if rich.Competencies[0].Band != flat.Competencies[0].Band ||
		rich.Competencies[0].Confidence != flat.Competencies[0].Confidence {
		t.Fatalf("rich %+v, flat %+v", rich.Competencies[0], flat.Competencies[0])
	}
}

func TestAOnePointXRubricIsNotRichAndNeedsNoCriteria(t *testing.T) {
	rubric := rubricFixture(t)
	if rubric.Rich() {
		t.Fatal("a count-threshold rubric read as rich")
	}
	if got := rubric.CriteriaFor("anything"); len(got) != 0 {
		t.Fatalf("a 1.x rubric answered criteria: %+v", got)
	}
}

func TestAnIncoherentRichRubricIsRefusedAtParse(t *testing.T) {
	cases := map[string]func(doc map[string]any){
		"an anchor on a band the rubric does not have": func(doc map[string]any) {
			criteria := doc["default_criteria"].([]map[string]any)
			criteria[0]["anchors"].([]map[string]any)[0]["band"] = "excellent"
		},
		"a criterion with no anchors": func(doc map[string]any) {
			doc["default_criteria"].([]map[string]any)[0]["anchors"] = []map[string]any{}
		},
		"two criteria with one id": func(doc map[string]any) {
			criteria := doc["default_criteria"].([]map[string]any)
			criteria[1]["id"] = criteria[0]["id"]
		},
		"a criterion with no id": func(doc map[string]any) {
			doc["default_criteria"].([]map[string]any)[0]["id"] = ""
		},
		"two anchors on the same band": func(doc map[string]any) {
			anchors := doc["default_criteria"].([]map[string]any)[0]["anchors"].([]map[string]any)
			anchors[1]["band"] = anchors[0]["band"]
		},
		"an evidence kind nobody defined": func(doc map[string]any) {
			competency := doc["competencies"].([]map[string]any)[0]
			competency["criteria"].([]map[string]any)[0]["allowed_evidence_kinds"] = []string{"vibes"}
		},
		"a competency with no id": func(doc map[string]any) {
			doc["competencies"].([]map[string]any)[0]["id"] = ""
		},
		"the same competency twice": func(doc map[string]any) {
			first := doc["competencies"].([]map[string]any)[0]
			doc["competencies"] = []map[string]any{first, first}
		},
		"nothing to judge any competency by": func(doc map[string]any) {
			doc["default_criteria"] = []map[string]any{}
			doc["competencies"] = []map[string]any{}
		},
		"sufficiency demanding more criteria than exist": func(doc map[string]any) {
			competency := doc["competencies"].([]map[string]any)[0]
			competency["sufficiency"].(map[string]any)["min_criteria_covered"] = 5
		},
		"sufficiency that scores silence": func(doc map[string]any) {
			competency := doc["competencies"].([]map[string]any)[0]
			competency["sufficiency"].(map[string]any)["min_independent_supporting_spans"] = 0
		},
		"a mode the platform does not run": func(doc map[string]any) {
			doc["scope"].(map[string]any)["modes"] = []string{"hiring"}
		},
		"no mode at all": func(doc map[string]any) {
			doc["scope"].(map[string]any)["modes"] = []string{}
		},
		"band orders that do not ascend with their floors": func(doc map[string]any) {
			doc["bands"].([]map[string]any)[2]["order"] = 1
		},
		"a prohibited inference nobody defined": func(doc map[string]any) {
			doc["prohibited_inferences"] = []string{"honesty", "protected_characteristic", "tidiness"}
		},
		"omitting the non-negotiable prohibitions": func(doc map[string]any) {
			doc["prohibited_inferences"] = []string{"personality"}
		},
		"a schema version nobody reads": func(doc map[string]any) {
			doc["schema_version"] = "3.0"
		},
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := evaluation.ParseRubric(richRubricBody(t, edit))
			if !errors.Is(err, evaluation.ErrRubricIncoherent) {
				t.Fatalf("%s = %v, want ErrRubricIncoherent", name, err)
			}
		})
	}
}

func TestTheProhibitedInferenceVocabularyIsClosedAndNamesWords(t *testing.T) {
	// Every inference a rubric may prohibit is known here, with the words
	// that betray it in an explanation, so the validator can refuse an
	// assessment that reasons about the person instead of the answer.
	for _, inference := range evaluation.ProhibitedInferences() {
		words := evaluation.ProhibitedVocabulary(inference)
		if len(words) == 0 {
			t.Errorf("%s names no words", inference)
		}
	}
	for _, required := range evaluation.NonNegotiableProhibitions() {
		found := false
		for _, inference := range evaluation.ProhibitedInferences() {
			if inference == required {
				found = true
			}
		}
		if !found {
			t.Errorf("non-negotiable %s is not in the vocabulary", required)
		}
	}
}

func TestExplanationsAreHeldToTheProhibitedVocabulary(t *testing.T) {
	rubric := richRubric(t)
	cases := map[string]string{
		"a character judgement":      "The candidate seems dishonest about the figure.",
		"a personality read":         "An introverted personality shows in the answer.",
		"a protected characteristic": "Given their age, this is a strong answer.",
		"a prediction":               "They will perform well in the role.",
	}
	for name, text := range cases {
		if inference := evaluation.ProhibitedInferenceIn(rubric, text); inference == "" {
			t.Errorf("%s passed: %q", name, text)
		}
	}
	clean := "Compared two designs against latency and cost and chose the sharded one."
	if inference := evaluation.ProhibitedInferenceIn(rubric, clean); inference != "" {
		t.Fatalf("a clean explanation was refused as %s", inference)
	}
	// Matching is on words, not substrings: "agent" is not "age".
	if inference := evaluation.ProhibitedInferenceIn(rubric, "The agent retried the deploy."); inference != "" {
		t.Fatalf("a substring was refused as %s", inference)
	}
}

func TestTheProposedRichRubricParsesAndCoversEveryCatalogueCompetency(t *testing.T) {
	raw, err := os.ReadFile("../../../intelligence/artifacts-proposed/rubric/practice-default@2.0.0.json")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	var envelope struct {
		Type          string          `json:"type"`
		SchemaVersion string          `json:"schema_version"`
		Body          json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Type != "rubric" {
		t.Fatalf("envelope: %v (%s)", err, envelope.Type)
	}
	if envelope.SchemaVersion != evaluation.RubricSchemaVersion {
		t.Fatalf("the shipped rubric is schema %q; the reader implements %q", envelope.SchemaVersion, evaluation.RubricSchemaVersion)
	}
	rubric, err := evaluation.ParseRubric(envelope.Body)
	if err != nil {
		t.Fatalf("the shipped rubric does not parse: %v", err)
	}
	if !rubric.Rich() {
		t.Fatal("the shipped 2.0 rubric is not rich")
	}
	// The platform default judges any role, so it has default criteria
	// and every one of them has an anchor at every band: an assessor asked
	// to place an answer between anchors needs both ends.
	if len(rubric.DefaultCriteria) == 0 {
		t.Fatal("the platform default names no default criteria")
	}
	for _, criterion := range rubric.DefaultCriteria {
		if len(criterion.Anchors) != len(rubric.Bands) {
			t.Errorf("criterion %s anchors %d of %d bands", criterion.ID, len(criterion.Anchors), len(rubric.Bands))
		}
	}
	if !strings.Contains(strings.Join(rubric.Compatibility.Supersedes, ","), "practice-default@1.1.0") {
		t.Fatal("the 2.0 rubric does not say what it supersedes")
	}
}
