package evaluation_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// The assessment law (ADR-0022). The model recommends against anchors;
// this code checks the recommendation stayed inside the rubric and the
// evidence, lowers it when sufficiency fails, and never raises it.

const assessor = "assessor-model-1"

func assessedSpans() []evaluation.StoredSpan {
	// Four systems-design spans: three supporting, one unverified. The
	// quotes carry the only numbers the explanations may state.
	spans := evidence("systems-design", "supporting", 3)
	spans[0].Quote = "We cut latency 40 percent."
	spans[1].Quote = "I chose sharding over caching."
	spans[2].Quote = "It took 6 weeks."
	unverified := evidence("systems-design", "claim_unverified", 1)
	unverified[0].Quote = "I am good at design."
	return append(spans, unverified...)
}

func honestAssessment() evaluation.Assessment {
	return evaluation.Assessment{
		SchemaVersion: evaluation.AssessmentSchemaVersion,
		Competencies: []evaluation.CompetencyAssessment{{
			CompetencyID: "systems-design",
			CriterionAssessments: []evaluation.CriterionAssessment{{
				CriterionID: "tradeoffs", Status: evaluation.CriterionDemonstrated,
				RecommendedBand:       "solid",
				SupportingEvidenceIDs: []string{"sp-systems-design-supporting-1", "sp-systems-design-supporting-0"},
				LimitingEvidenceIDs:   []string{"sp-systems-design-claim_unverified-0"},
				AssessmentBasis:       "Compared sharding against caching and cut latency 40 percent.",
				HigherAnchorGap:       "No failure modes were discussed.",
			}},
			RecommendedBand:     "solid",
			BandBasis:           "Meets the solid anchor for trade-offs on two independent passages.",
			UnresolvedQuestions: []string{"How was the failover tested?"},
		}},
	}
}

var assessedCompetencies = []evaluation.Competency{{ID: "systems-design", Name: "Systems design"}}

func TestAValidAssessmentPlacesTheBandAndKeepsTheFloorsCounts(t *testing.T) {
	rubric := richRubric(t)
	spans := assessedSpans()
	assessment := honestAssessment()
	if err := evaluation.ValidateAssessment(rubric, assessedCompetencies, spans, assessment); err != nil {
		t.Fatalf("an honest assessment was refused: %v", err)
	}
	result := evaluation.Finalize(rubric, assessedCompetencies, spans, &assessment, assessor).Competencies[0]
	floor := evaluation.Aggregate(rubric, assessedCompetencies, spans).Competencies[0]

	if result.Status != "assessed" || result.Band != "solid" || result.BandSource != assessor {
		t.Fatalf("result = %+v", result)
	}
	// Counts, evidence ids and confidence are the floor's, untouched.
	if result.Supporting != floor.Supporting || result.Unverified != floor.Unverified ||
		result.Confidence != floor.Confidence || len(result.EvidenceIDs) != len(floor.EvidenceIDs) {
		t.Fatalf("the law moved the floor's arithmetic: %+v vs %+v", result, floor)
	}
	if len(result.Criteria) != 1 || result.Criteria[0].Band != "solid" || result.Criteria[0].SupportingEvidenceIDs[0] != "sp-systems-design-supporting-0" {
		t.Fatalf("criteria = %+v", result.Criteria)
	}
	if result.UnresolvedQuestions[0] != "How was the failover tested?" || result.BandBasis == "" {
		t.Fatalf("the assessor's words did not carry: %+v", result)
	}
	if !contains(result.ReasonCodes, evaluation.ReasonBandFromAnchors) {
		t.Fatalf("reasons = %v", result.ReasonCodes)
	}
	// The floor's own band is labelled as its own.
	if floor.BandSource != evaluation.AggregationVersion {
		t.Fatalf("the floor's band is unlabelled: %+v", floor)
	}
}

func TestTheLawLowersAndNeverRaises(t *testing.T) {
	rubric := richRubric(t)
	spans := assessedSpans()

	t.Run("the assessor may abstain, and abstention is honoured", func(t *testing.T) {
		assessment := honestAssessment()
		assessment.Competencies[0].RecommendedBand = ""
		result := evaluation.Finalize(rubric, assessedCompetencies, spans, &assessment, assessor).Competencies[0]
		if result.Status != "unassessed" || result.Band != "" || result.Confidence != "not_assessable" {
			t.Fatalf("result = %+v", result)
		}
		if !contains(result.ReasonCodes, evaluation.ReasonAssessorAbstained) {
			t.Fatalf("reasons = %v", result.ReasonCodes)
		}
		if len(result.Criteria) != 1 {
			t.Fatal("the findings were dropped with the band; they say what would resolve it")
		}
	})

	t.Run("sufficiency cannot be waived by citing one passage", func(t *testing.T) {
		assessment := honestAssessment()
		assessment.Competencies[0].CriterionAssessments[0].SupportingEvidenceIDs = []string{"sp-systems-design-supporting-0"}
		result := evaluation.Finalize(rubric, assessedCompetencies, spans, &assessment, assessor).Competencies[0]
		if result.Status != "unassessed" || !contains(result.ReasonCodes, evaluation.ReasonSufficiencyNotMet) {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("a required criterion not covered lowers", func(t *testing.T) {
		// The default criteria carry a required one; use a competency the
		// rubric does not name so the defaults apply.
		competencies := []evaluation.Competency{{ID: "debugging", Name: "Debugging"}}
		debug := evidence("debugging", "supporting", 3)
		assessment := evaluation.Assessment{
			SchemaVersion: evaluation.AssessmentSchemaVersion,
			Competencies: []evaluation.CompetencyAssessment{{
				CompetencyID: "debugging",
				CriterionAssessments: []evaluation.CriterionAssessment{
					{CriterionID: "specific_example", Status: evaluation.CriterionNotDemonstrated,
						SupportingEvidenceIDs: []string{}, LimitingEvidenceIDs: []string{}},
					{CriterionID: "outcome", Status: evaluation.CriterionDemonstrated, RecommendedBand: "strong",
						SupportingEvidenceIDs: []string{debug[0].ID, debug[1].ID}, LimitingEvidenceIDs: []string{}},
				},
				RecommendedBand: "strong",
			}},
		}
		if err := evaluation.ValidateAssessment(rubric, competencies, debug, assessment); err != nil {
			t.Fatalf("structurally valid, refused: %v", err)
		}
		result := evaluation.Finalize(rubric, competencies, debug, &assessment, assessor).Competencies[0]
		if result.Status != "unassessed" || !contains(result.ReasonCodes, evaluation.ReasonRequiredCriterionNotCovered) {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("the floor's insufficiency stands whatever the assessor says", func(t *testing.T) {
		thin := evidence("systems-design", "supporting", 1)
		thin[0].Quote = "I chose sharding over caching."
		assessment := honestAssessment()
		assessment.Competencies[0].CriterionAssessments[0].SupportingEvidenceIDs = []string{thin[0].ID}
		assessment.Competencies[0].CriterionAssessments[0].LimitingEvidenceIDs = []string{}
		assessment.Competencies[0].CriterionAssessments[0].AssessmentBasis = "Compared sharding against caching."
		result := evaluation.Finalize(rubric, assessedCompetencies, thin, &assessment, assessor).Competencies[0]
		if result.Status != "unassessed" || result.Band != "" {
			t.Fatalf("one span earned a band: %+v", result)
		}
	})

	t.Run("a nil assessment is the floor, labelled", func(t *testing.T) {
		result := evaluation.Finalize(rubric, assessedCompetencies, spans, nil, assessor).Competencies[0]
		if result.BandSource != evaluation.AggregationVersion || result.Criteria != nil {
			t.Fatalf("result = %+v", result)
		}
	})
}

func TestAnAssessmentOutsideTheRubricOrTheEvidenceIsRefusedWhole(t *testing.T) {
	rubric := richRubric(t)
	spans := assessedSpans()
	cases := map[string]func(a *evaluation.Assessment){
		"a competency nobody asked about": func(a *evaluation.Assessment) {
			a.Competencies[0].CompetencyID = "leadership"
		},
		"a competency assessed twice": func(a *evaluation.Assessment) {
			a.Competencies = append(a.Competencies, a.Competencies[0])
		},
		"a band the rubric does not have": func(a *evaluation.Assessment) {
			a.Competencies[0].RecommendedBand = "excellent"
		},
		"a criterion the competency lacks": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].CriterionID = "charm"
		},
		"a criterion missing": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments = nil
		},
		"a status nobody defined": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].Status = "impressive"
		},
		"evidence that is not stored": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].SupportingEvidenceIDs = []string{"sp-minted"}
		},
		"limiting evidence that is not stored": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].LimitingEvidenceIDs = []string{"sp-minted"}
		},
		"evidence of another competency": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].SupportingEvidenceIDs = []string{"sp-debugging-supporting-0"}
		},
		"support of a kind the criterion does not admit": func(a *evaluation.Assessment) {
			// tradeoffs admits supporting and claim_unverified only. Real
			// support is kept beside the gap span, so what this refuses is
			// the inadmissible kind and not the absence of support.
			a.Competencies[0].CriterionAssessments[0].SupportingEvidenceIDs = []string{
				"sp-systems-design-supporting-0", "sp-systems-design-supporting-1", "sp-systems-design-gap-0",
			}
		},
		"demonstrated with nothing cited": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].SupportingEvidenceIDs = nil
		},
		"a band on a criterion found not demonstrated": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].Status = evaluation.CriterionNotDemonstrated
		},
		"a criterion band with no anchor": func(a *evaluation.Assessment) {
			// tradeoffs anchors developing and solid only.
			a.Competencies[0].CriterionAssessments[0].RecommendedBand = "strong"
		},
		"a competency band above its strongest criterion": func(a *evaluation.Assessment) {
			a.Competencies[0].RecommendedBand = "strong"
		},
		"a number the cited evidence does not state": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].AssessmentBasis = "Cut latency 90 percent."
		},
		"a number in the anchor gap": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].HigherAnchorGap = "Needed 3 more examples."
		},
		"a prohibited inference in the basis": func(a *evaluation.Assessment) {
			a.Competencies[0].CriterionAssessments[0].AssessmentBasis = "A credible account."
		},
		"a prohibited inference in the band basis": func(a *evaluation.Assessment) {
			a.Competencies[0].BandBasis = "Shows a confident personality."
		},
		"a prohibited inference in a question": func(a *evaluation.Assessment) {
			a.Competencies[0].UnresolvedQuestions = []string{"How old were they at the time?"}
		},
		"a schema nobody reads": func(a *evaluation.Assessment) {
			a.SchemaVersion = "assessment-9"
		},
		"a band with only limiting evidence": func(a *evaluation.Assessment) {
			finding := &a.Competencies[0].CriterionAssessments[0]
			finding.Status = evaluation.CriterionPartiallyDemonstrated
			finding.RecommendedBand = "developing"
			finding.SupportingEvidenceIDs = []string{"sp-systems-design-claim_unverified-0"}
			finding.LimitingEvidenceIDs = []string{}
			finding.AssessmentBasis = "Claimed without support."
			a.Competencies[0].RecommendedBand = "developing"
		},
	}
	withGap := append(spans, evidence("systems-design", "gap", 1)...)
	withGap = append(withGap, evidence("debugging", "supporting", 1)...)
	for name, tamper := range cases {
		t.Run(name, func(t *testing.T) {
			assessment := honestAssessment()
			tamper(&assessment)
			err := evaluation.ValidateAssessment(rubric, assessedCompetencies, withGap, assessment)
			if !errors.Is(err, evaluation.ErrAssessmentInvalid) {
				t.Fatalf("%s = %v, want ErrAssessmentInvalid", name, err)
			}
		})
	}
	t.Run("a competency not assessed at all", func(t *testing.T) {
		both := []evaluation.Competency{{ID: "systems-design"}, {ID: "debugging"}}
		err := evaluation.ValidateAssessment(rubric, both, withGap, honestAssessment())
		if !errors.Is(err, evaluation.ErrAssessmentInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a count-threshold rubric cannot be assessed against", func(t *testing.T) {
		err := evaluation.ValidateAssessment(rubricFixture(t), assessedCompetencies, spans, honestAssessment())
		if !errors.Is(err, evaluation.ErrAssessmentInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestTheAssessedPublicationGateRecomputesEverything(t *testing.T) {
	rubric := richRubric(t)
	spans := assessedSpans()
	assessment := honestAssessment()
	honest := evaluation.Finalize(rubric, assessedCompetencies, spans, &assessment, assessor)
	if err := evaluation.ValidateAssessedPublication(rubric, assessedCompetencies, spans, assessment, assessor, honest); err != nil {
		t.Fatalf("the honest result was refused: %v", err)
	}
	// The deterministic gate refuses an assessed result: nothing in the
	// stored spans alone vouches for the band.
	if err := evaluation.ValidatePublication(rubric, assessedCompetencies, spans, honest); !errors.Is(err, evaluation.ErrUnpublishable) {
		t.Fatalf("the floor's gate accepted an assessed band: %v", err)
	}

	cases := map[string]func(a *evaluation.Aggregation){
		"a band raised past the recommendation": func(a *evaluation.Aggregation) { a.Competencies[0].Band = "strong" },
		"a band source claiming the floor":      func(a *evaluation.Aggregation) { a.Competencies[0].BandSource = evaluation.AggregationVersion },
		"unassessed promoted to assessed":       func(a *evaluation.Aggregation) { a.Competencies[0].ReasonCodes = nil },
		"a finding rewritten":                   func(a *evaluation.Aggregation) { a.Competencies[0].Criteria[0].Band = "strong" },
		"a question added": func(a *evaluation.Aggregation) {
			a.Competencies[0].UnresolvedQuestions = append(a.Competencies[0].UnresolvedQuestions, "Why?")
		},
		"a confidence the rule did not produce": func(a *evaluation.Aggregation) { a.Competencies[0].Confidence = "high" },
	}
	for name, tamper := range cases {
		t.Run(name, func(t *testing.T) {
			tampered := evaluation.Finalize(rubric, assessedCompetencies, spans, &assessment, assessor)
			tamper(&tampered)
			err := evaluation.ValidateAssessedPublication(rubric, assessedCompetencies, spans, assessment, assessor, tampered)
			if !errors.Is(err, evaluation.ErrUnpublishable) {
				t.Fatalf("%s = %v, want ErrUnpublishable", name, err)
			}
		})
	}
	t.Run("an assessment the fresh store no longer supports", func(t *testing.T) {
		fewer := spans[:1]
		err := evaluation.ValidateAssessedPublication(rubric, assessedCompetencies, fewer, assessment, assessor, honest)
		if !errors.Is(err, evaluation.ErrUnpublishable) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestAnAssessmentDecodesOnlyAtItsSchema(t *testing.T) {
	body, _ := json.Marshal(honestAssessment())
	if _, err := evaluation.DecodeAssessment(body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, err := evaluation.DecodeAssessment([]byte(`{"schema_version":"assessment-2","competencies":[]}`)); !errors.Is(err, evaluation.ErrAssessmentInvalid) {
		t.Fatalf("a foreign schema decoded: %v", err)
	}
	if _, err := evaluation.DecodeAssessment([]byte(`not json`)); !errors.Is(err, evaluation.ErrAssessmentInvalid) {
		t.Fatalf("garbage decoded: %v", err)
	}
}

func contains(codes []string, code string) bool {
	for _, c := range codes {
		if c == code {
			return true
		}
	}
	return false
}
