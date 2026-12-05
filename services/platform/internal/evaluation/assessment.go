package evaluation

// The cognitive assessment and the law it is held to (ADR-0022,
// model-backed-evaluation.md stages 6 and 7).
//
// The model reads the stored evidence against the pinned rubric's anchors
// and recommends: a finding per criterion, a band per competency, what
// limits it, what would resolve it. Deterministic code does not redo that
// reasoning with arithmetic. It checks that the judgement stayed inside
// the rubric (every criterion, band and evidence identifier is one the
// rubric and the store have), that it rests on admissible evidence, that
// its explanations introduce no fact and infer nothing about the person,
// and that sufficiency and required criteria were not waived. A judgement
// that breaks a structural rule is refused whole. A judgement that meets
// the rules but not the sufficiency floor is lowered to unassessed, never
// raised, never promoted or demoted between valid bands by a count.
//
// aggregate-1 remains the fallback, and a result it produced is labelled
// as its own: never presented as equivalent to an assessed one.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// AssessmentSchemaVersion is the document shape the assessor answers.
const AssessmentSchemaVersion = "assessment-1"

// The finding a criterion may carry.
const (
	CriterionDemonstrated          = "demonstrated"
	CriterionPartiallyDemonstrated = "partially_demonstrated"
	CriterionNotDemonstrated       = "not_demonstrated"
	CriterionNotAssessable         = "not_assessable"
)

var criterionStatuses = map[string]bool{
	CriterionDemonstrated: true, CriterionPartiallyDemonstrated: true,
	CriterionNotDemonstrated: true, CriterionNotAssessable: true,
}

// Reason codes the law adds when it lowers a recommendation.
const (
	ReasonAssessorAbstained           = "ASSESSOR_ABSTAINED"
	ReasonSufficiencyNotMet           = "SUFFICIENCY_NOT_MET"
	ReasonRequiredCriterionNotCovered = "REQUIRED_CRITERION_NOT_COVERED"
	ReasonBandFromAnchors             = "BAND_FROM_ANCHORS"
)

// ErrAssessmentInvalid refuses an assessment that stepped outside the
// rubric, the evidence, or the rules about the person.
var ErrAssessmentInvalid = errors.New("evaluation: ASSESSMENT_INVALID: the assessment does not stay within the rubric and the evidence")

// CriterionAssessment is the model's finding for one criterion.
type CriterionAssessment struct {
	CriterionID           string   `json:"criterion_id"`
	Status                string   `json:"status"`
	RecommendedBand       string   `json:"recommended_band,omitempty"`
	SupportingEvidenceIDs []string `json:"supporting_evidence_ids"`
	LimitingEvidenceIDs   []string `json:"limiting_evidence_ids"`
	AssessmentBasis       string   `json:"assessment_basis"`
	HigherAnchorGap       string   `json:"higher_anchor_gap"`
}

// ConfidenceFeatures are measurable features the assessor emits for a
// calibrated confidence layer. Not a confidence: ADR-0015's label is
// still computed by the rubric's rule from the evidence counts.
type ConfidenceFeatures struct {
	IndependentExamples      int    `json:"independent_examples"`
	RequiredCriteriaCovered  int    `json:"required_criteria_covered"`
	RequiredCriteriaTotal    int    `json:"required_criteria_total"`
	UnresolvedContradictions int    `json:"unresolved_contradictions"`
	OwnershipClarity         string `json:"ownership_clarity"`
}

// CompetencyAssessment is the model's judgement of one competency.
type CompetencyAssessment struct {
	CompetencyID         string                `json:"competency_id"`
	CriterionAssessments []CriterionAssessment `json:"criterion_assessments"`
	// RecommendedBand empty means the assessor abstained: it could not
	// place the evidence against the anchors. An abstention is a lowering
	// and the law honours it.
	RecommendedBand     string             `json:"recommended_band,omitempty"`
	BandBasis           string             `json:"band_basis"`
	UnresolvedQuestions []string           `json:"unresolved_questions"`
	ConfidenceFeatures  ConfidenceFeatures `json:"confidence_features"`
}

// Assessment is the whole document the assessor answered.
type Assessment struct {
	SchemaVersion string                 `json:"schema_version"`
	Competencies  []CompetencyAssessment `json:"competencies"`
}

// DecodeAssessment parses the assessor's document.
func DecodeAssessment(body []byte) (Assessment, error) {
	var assessment Assessment
	if err := json.Unmarshal(body, &assessment); err != nil {
		return Assessment{}, fmt.Errorf("%w: the document does not decode: %v", ErrAssessmentInvalid, err)
	}
	if assessment.SchemaVersion != AssessmentSchemaVersion {
		return Assessment{}, fmt.Errorf("%w: schema %q, want %s", ErrAssessmentInvalid, assessment.SchemaVersion, AssessmentSchemaVersion)
	}
	return assessment, nil
}

// CriterionFinding is one criterion's finding as the result carries it.
type CriterionFinding struct {
	CriterionID           string   `json:"criterion_id"`
	Status                string   `json:"status"`
	Band                  string   `json:"band,omitempty"`
	SupportingEvidenceIDs []string `json:"supporting_evidence_ids"`
	LimitingEvidenceIDs   []string `json:"limiting_evidence_ids"`
	Basis                 string   `json:"basis"`
	HigherAnchorGap       string   `json:"higher_anchor_gap"`
}

var digits = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

// ValidateAssessment holds the assessment to the rubric and the stored
// evidence. Structural: what it refuses cannot be lowered into something
// admissible, so the whole document is refused and the floor stands.
func ValidateAssessment(rubric Rubric, competencies []Competency, stored []StoredSpan, assessment Assessment) error {
	if !rubric.Rich() {
		return fmt.Errorf("%w: the pinned rubric has no anchors to assess against", ErrAssessmentInvalid)
	}
	if assessment.SchemaVersion != AssessmentSchemaVersion {
		return fmt.Errorf("%w: schema %q", ErrAssessmentInvalid, assessment.SchemaVersion)
	}
	byID := map[string]StoredSpan{}
	for _, span := range stored {
		byID[span.ID] = span
	}
	asked := map[string]bool{}
	for _, competency := range competencies {
		asked[competency.ID] = true
	}

	seen := map[string]bool{}
	for _, judged := range assessment.Competencies {
		if !asked[judged.CompetencyID] {
			return fmt.Errorf("%w: competency %q was not asked about", ErrAssessmentInvalid, judged.CompetencyID)
		}
		if seen[judged.CompetencyID] {
			return fmt.Errorf("%w: competency %q is assessed twice", ErrAssessmentInvalid, judged.CompetencyID)
		}
		seen[judged.CompetencyID] = true
		if err := validateCompetency(rubric, byID, judged); err != nil {
			return err
		}
	}
	for _, competency := range competencies {
		if !seen[competency.ID] {
			return fmt.Errorf("%w: competency %q was not assessed", ErrAssessmentInvalid, competency.ID)
		}
	}
	return nil
}

// The checks below were one 154-line function nested six deep, split by what
// each checks (T-13). They run in the order they always did, so the first
// problem an assessment has is still the one reported.

// validateCompetency checks one competency's judgement and every finding in it.
func validateCompetency(rubric Rubric, byID map[string]StoredSpan, judged CompetencyAssessment) error {
	if judged.RecommendedBand != "" {
		if _, known := rubric.BandRank(judged.RecommendedBand); !known {
			return fmt.Errorf("%w: competency %q recommends band %q, which the rubric does not have", ErrAssessmentInvalid, judged.CompetencyID, judged.RecommendedBand)
		}
	}
	for _, text := range append([]string{judged.BandBasis}, judged.UnresolvedQuestions...) {
		if inference := ProhibitedInferenceIn(rubric, text); inference != "" {
			return fmt.Errorf("%w: competency %q's explanation infers %s", ErrAssessmentInvalid, judged.CompetencyID, inference)
		}
	}

	expected := rubric.CriteriaFor(judged.CompetencyID)
	if len(judged.CriterionAssessments) != len(expected) {
		return fmt.Errorf("%w: competency %q has %d findings for %d criteria", ErrAssessmentInvalid, judged.CompetencyID, len(judged.CriterionAssessments), len(expected))
	}
	byCriterion := map[string]Criterion{}
	for _, criterion := range expected {
		byCriterion[criterion.ID] = criterion
	}
	found := map[string]bool{}
	anySupport := false
	strongest := -1
	for _, finding := range judged.CriterionAssessments {
		criterion, known := byCriterion[finding.CriterionID]
		if !known {
			return fmt.Errorf("%w: competency %q finds on criterion %q, which it lacks", ErrAssessmentInvalid, judged.CompetencyID, finding.CriterionID)
		}
		if found[finding.CriterionID] {
			return fmt.Errorf("%w: criterion %q is found on twice", ErrAssessmentInvalid, finding.CriterionID)
		}
		found[finding.CriterionID] = true
		supported, rank, err := validateFinding(rubric, criterion, judged.CompetencyID, byID, finding)
		if err != nil {
			return err
		}
		anySupport = anySupport || supported
		strongest = max(strongest, rank)
	}
	if judged.RecommendedBand == "" {
		return nil
	}
	if !anySupport {
		return fmt.Errorf("%w: competency %q recommends a band with no supporting evidence cited", ErrAssessmentInvalid, judged.CompetencyID)
	}
	rank, _ := rubric.BandRank(judged.RecommendedBand)
	if strongest >= 0 && rank > strongest {
		return fmt.Errorf("%w: competency %q recommends a band above its strongest criterion", ErrAssessmentInvalid, judged.CompetencyID)
	}
	return nil
}

// validateFinding checks one criterion finding, answering whether it cited
// supporting evidence and the rank of the band it recommends (-1 for none).
func validateFinding(rubric Rubric, criterion Criterion, competencyID string, byID map[string]StoredSpan, finding CriterionAssessment) (bool, int, error) {
	if !criterionStatuses[finding.Status] {
		return false, -1, fmt.Errorf("%w: criterion %q has status %q", ErrAssessmentInvalid, finding.CriterionID, finding.Status)
	}
	supported, err := validateCitations(criterion, competencyID, byID, finding)
	if err != nil {
		return false, -1, err
	}
	rank, err := validateFindingBand(rubric, criterion, finding)
	if err != nil {
		return false, -1, err
	}
	if err := validateExplanation(rubric, byID, finding); err != nil {
		return false, -1, err
	}
	return supported, rank, nil
}

// validateCitations checks that every cited span is stored, belongs to this
// competency, and, when supporting, is a kind the criterion admits.
func validateCitations(criterion Criterion, competencyID string, byID map[string]StoredSpan, finding CriterionAssessment) (bool, error) {
	allowed := map[string]bool{}
	for _, kind := range criterion.AllowedEvidenceKinds {
		allowed[kind] = true
	}
	supported := false
	for _, id := range finding.SupportingEvidenceIDs {
		span, exists := byID[id]
		if !exists {
			return false, fmt.Errorf("%w: criterion %q cites evidence %q, which is not stored", ErrAssessmentInvalid, finding.CriterionID, id)
		}
		if span.CompetencyID != competencyID {
			return false, fmt.Errorf("%w: criterion %q cites evidence of another competency", ErrAssessmentInvalid, finding.CriterionID)
		}
		if !allowed[span.Kind] {
			return false, fmt.Errorf("%w: criterion %q is supported by %s evidence, which it does not admit", ErrAssessmentInvalid, finding.CriterionID, span.Kind)
		}
		supported = supported || span.Kind == "supporting"
	}
	for _, id := range finding.LimitingEvidenceIDs {
		span, exists := byID[id]
		if !exists {
			return false, fmt.Errorf("%w: criterion %q cites limiting evidence %q, which is not stored", ErrAssessmentInvalid, finding.CriterionID, id)
		}
		if span.CompetencyID != competencyID {
			return false, fmt.Errorf("%w: criterion %q cites limiting evidence of another competency", ErrAssessmentInvalid, finding.CriterionID)
		}
	}
	return supported, nil
}

// validateFindingBand checks a finding's band against its status and the
// criterion's anchors, answering its rank (-1 for none).
func validateFindingBand(rubric Rubric, criterion Criterion, finding CriterionAssessment) (int, error) {
	demonstrated := finding.Status == CriterionDemonstrated || finding.Status == CriterionPartiallyDemonstrated
	if !demonstrated {
		if finding.RecommendedBand != "" {
			return -1, fmt.Errorf("%w: criterion %q is %s and still recommends a band", ErrAssessmentInvalid, finding.CriterionID, finding.Status)
		}
		return -1, nil
	}
	if len(finding.SupportingEvidenceIDs) == 0 {
		return -1, fmt.Errorf("%w: criterion %q is %s with nothing cited", ErrAssessmentInvalid, finding.CriterionID, finding.Status)
	}
	if finding.RecommendedBand == "" {
		return -1, nil
	}
	rank, known := rubric.BandRank(finding.RecommendedBand)
	if !known {
		return -1, fmt.Errorf("%w: criterion %q recommends band %q, which the rubric does not have", ErrAssessmentInvalid, finding.CriterionID, finding.RecommendedBand)
	}
	anchored := slices.ContainsFunc(criterion.Anchors, func(anchor Anchor) bool {
		return anchor.Band == finding.RecommendedBand
	})
	if !anchored {
		return -1, fmt.Errorf("%w: criterion %q has no anchor at band %q", ErrAssessmentInvalid, finding.CriterionID, finding.RecommendedBand)
	}
	return rank, nil
}

// validateExplanation checks that an explanation introduces no fact: every
// number in it must be in a quote it cites, and it may infer nothing the
// rubric prohibits.
func validateExplanation(rubric Rubric, byID map[string]StoredSpan, finding CriterionAssessment) error {
	quoted := map[string]bool{}
	for _, id := range append(append([]string{}, finding.SupportingEvidenceIDs...), finding.LimitingEvidenceIDs...) {
		for _, n := range digits.FindAllString(byID[id].Quote, -1) {
			quoted[n] = true
		}
	}
	for _, text := range []string{finding.AssessmentBasis, finding.HigherAnchorGap} {
		for _, n := range digits.FindAllString(text, -1) {
			if !quoted[n] {
				return fmt.Errorf("%w: criterion %q's explanation states %s, which no cited evidence does", ErrAssessmentInvalid, finding.CriterionID, n)
			}
		}
		if inference := ProhibitedInferenceIn(rubric, text); inference != "" {
			return fmt.Errorf("%w: criterion %q's explanation infers %s", ErrAssessmentInvalid, finding.CriterionID, inference)
		}
	}
	return nil
}

// Finalize applies the law to a validated assessment over the deterministic
// aggregation: counts, coverage and confidence stay the floor's; the band
// is the assessor's where sufficiency holds, and unassessed where it does
// not. A nil assessment is the floor, labelled.
func Finalize(rubric Rubric, competencies []Competency, stored []StoredSpan, assessment *Assessment, assessmentVersion string) Aggregation {
	aggregation := Aggregate(rubric, competencies, stored)
	if assessment == nil {
		return aggregation
	}
	judged := map[string]CompetencyAssessment{}
	for _, competency := range assessment.Competencies {
		judged[competency.CompetencyID] = competency
	}
	for i := range aggregation.Competencies {
		result := &aggregation.Competencies[i]
		competency, present := judged[result.CompetencyID]
		if !present {
			continue
		}
		result.Criteria = findings(competency)
		result.BandBasis = competency.BandBasis
		result.UnresolvedQuestions = append([]string{}, competency.UnresolvedQuestions...)
		if result.UnresolvedQuestions == nil {
			result.UnresolvedQuestions = []string{}
		}
		if result.Status != "assessed" {
			// The floor already found too little; the findings are kept
			// because they say what would resolve it, and the band stays
			// absent.
			continue
		}
		lower := func(reason string) {
			result.Status = "unassessed"
			result.Band = ""
			result.BandSource = ""
			result.Confidence = "not_assessable"
			result.ReasonCodes = append(result.ReasonCodes, reason)
		}
		if competency.RecommendedBand == "" {
			lower(ReasonAssessorAbstained)
			continue
		}
		sufficiency := rubric.SufficiencyFor(result.CompetencyID)
		independent := map[string]bool{}
		covered := 0
		requiredUncovered := false
		for _, finding := range competency.CriterionAssessments {
			if finding.Status == CriterionDemonstrated || finding.Status == CriterionPartiallyDemonstrated {
				covered++
				for _, id := range finding.SupportingEvidenceIDs {
					independent[id] = true
				}
			} else if isRequired(rubric, result.CompetencyID, finding.CriterionID) {
				requiredUncovered = true
			}
		}
		if requiredUncovered {
			lower(ReasonRequiredCriterionNotCovered)
			continue
		}
		if len(independent) < sufficiency.MinIndependentSupportingSpans || covered < sufficiency.MinCriteriaCovered {
			lower(ReasonSufficiencyNotMet)
			continue
		}
		result.Band = competency.RecommendedBand
		result.BandSource = assessmentVersion
		result.ReasonCodes = append(result.ReasonCodes, ReasonBandFromAnchors)
	}
	aggregation.Coverage = CoverageOf(aggregation.Competencies)
	aggregation.CoveredCompetencies = len(aggregation.Coverage.Reached)
	return aggregation
}

func isRequired(rubric Rubric, competencyID, criterionID string) bool {
	for _, criterion := range rubric.CriteriaFor(competencyID) {
		if criterion.ID == criterionID {
			return criterion.Required
		}
	}
	return false
}

func findings(competency CompetencyAssessment) []CriterionFinding {
	out := make([]CriterionFinding, 0, len(competency.CriterionAssessments))
	for _, finding := range competency.CriterionAssessments {
		supporting := append([]string{}, finding.SupportingEvidenceIDs...)
		limiting := append([]string{}, finding.LimitingEvidenceIDs...)
		sort.Strings(supporting)
		sort.Strings(limiting)
		out = append(out, CriterionFinding{
			CriterionID:           finding.CriterionID,
			Status:                finding.Status,
			Band:                  finding.RecommendedBand,
			SupportingEvidenceIDs: supporting,
			LimitingEvidenceIDs:   limiting,
			Basis:                 strings.TrimSpace(finding.AssessmentBasis),
			HigherAnchorGap:       strings.TrimSpace(finding.HigherAnchorGap),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CriterionID < out[j].CriterionID })
	return out
}

// ValidateAssessedPublication is the publication gate for a result the
// assessor took part in: the assessment is validated again against the
// FRESH store, the whole result is recomputed through the law, and any
// difference refuses. The gate recomputes rather than trusts, so a band
// can only ever be published when the stored evidence and the stored
// assessment produce it together.
func ValidateAssessedPublication(rubric Rubric, competencies []Competency, stored []StoredSpan, assessment Assessment, assessmentVersion string, aggregation Aggregation) error {
	if err := ValidateAssessment(rubric, competencies, stored, assessment); err != nil {
		return fmt.Errorf("%w: %v", ErrUnpublishable, err)
	}
	recomputed := Finalize(rubric, competencies, stored, &assessment, assessmentVersion)
	return compareAggregations(recomputed, aggregation)
}
