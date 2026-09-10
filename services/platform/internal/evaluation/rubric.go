package evaluation

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Rubric aggregation: EVL-02's pure half.
//
// aggregate-1 is a deterministic function from evidence spans and a pinned
// rubric to competency results, which is what makes "reconstruct an old
// session" a property instead of a project: the same spans and the same
// pinned rubric body produce the same result bytes, whatever the registry
// currently publishes.
//
// The rules are the spec's: eligible evidence only, coverage and evidence
// count per competency, a sufficiency threshold BEFORE any scoring, and
// unassessed kept strictly apart from poor - silence about a competency is
// a fact about coverage, never a low band.

// AggregationVersion names this calculation on every result.
const AggregationVersion = "aggregate-1"

// ErrRubricIncoherent refuses a rubric that cannot judge.
var ErrRubricIncoherent = errors.New("evaluation: the rubric document is incoherent")

// RubricSchemaVersion is the schema the reader implements today: the rich
// rubric an evaluation stage can read an anchor from. A 1.x body still
// parses, because a session composed before the migration resolves its
// pinned rubric by digest and is judged by the floor exactly as it was.
const RubricSchemaVersion = "2.0"

// Rubric is one parsed, coherent rubric body.
//
// The first three fields are what aggregate-1 reads and are present in
// every schema. The rest arrive with 2.0 and are what a cognitive assessor
// reasons against: which criteria a competency is judged on, what each
// band looks like for each criterion, how much evidence is enough, what the
// rubric is for, and what it may never infer.
type Rubric struct {
	SchemaVersion string `json:"schema_version"`
	Sufficiency   struct {
		// MinSupporting is how much supporting evidence a competency needs
		// before any band may be assigned.
		MinSupporting int `json:"min_supporting"`
	} `json:"sufficiency"`
	// Bands in ascending order of the supporting ratio that earns them.
	Bands []Band `json:"bands"`
	// Confidence rules travel inside the rubric (ADR-0015), so the label
	// a session was given is reconstructable from its pin forever. The
	// rules are floors and ceilings, never a model's assertion.
	Confidence struct {
		High   ConfidenceRule `json:"high"`
		Medium ConfidenceRule `json:"medium"`
	} `json:"confidence"`

	// Scope says what the rubric is for: role family, seniority, the modes
	// it may judge and the languages it was written against.
	Scope RubricScope `json:"scope"`
	// Competencies the rubric names explicitly, with their own criteria.
	Competencies []RubricCompetency `json:"competencies"`
	// DefaultCriteria judge any competency the rubric does not name. The
	// platform default has to judge every role in the catalogue without
	// enumerating them, and generic criteria (a specific example, personal
	// ownership, reasoning, an outcome, reflection) are what an interview
	// answer is read against whatever the competency.
	DefaultCriteria []Criterion `json:"default_criteria"`
	// ProhibitedInferences the assessor may never make, from a closed
	// vocabulary. Two are non-negotiable and a rubric omitting them refuses.
	ProhibitedInferences []string `json:"prohibited_inferences"`
	// Compatibility says what this version supersedes and whether results
	// under the prior version are comparable with results under this one.
	Compatibility Compatibility `json:"compatibility"`
}

// RubricScope is what a rubric is for.
type RubricScope struct {
	RoleFamily string   `json:"role_family"`
	Seniority  string   `json:"seniority"`
	Modes      []string `json:"modes"`
	Languages  []string `json:"languages"`
}

// RubricCompetency is one competency the rubric names explicitly.
type RubricCompetency struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Required    bool        `json:"required"`
	Priority    int         `json:"priority"`
	Criteria    []Criterion `json:"criteria"`
	// Sufficiency overrides the platform default for this competency.
	// nil means the default applies.
	Sufficiency *CompetencySufficiency `json:"sufficiency"`
}

// Criterion is one thing a competency is judged on, with an anchor per
// band describing what that band looks like for it.
type Criterion struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	// Required criteria must be covered before a band may be recommended;
	// the assessor cannot waive them and the validator holds it to that.
	Required bool `json:"required"`
	// AllowedEvidenceKinds a span may have to bear on this criterion.
	// Empty on the wire means every kind, and the parser fills it in so a
	// reader never has to know that.
	AllowedEvidenceKinds []string `json:"allowed_evidence_kinds"`
	Anchors              []Anchor `json:"anchors"`
}

// Anchor is what one band looks like for one criterion.
type Anchor struct {
	Band        string `json:"band"`
	Description string `json:"description"`
}

// CompetencySufficiency is how much evidence a competency needs before a
// band may be recommended for it.
type CompetencySufficiency struct {
	MinIndependentSupportingSpans int  `json:"min_independent_supporting_spans"`
	MinCriteriaCovered            int  `json:"min_criteria_covered"`
	AllowSingleExtendedExample    bool `json:"allow_single_extended_example"`
}

// Compatibility is what a version supersedes and whether the two compare.
type Compatibility struct {
	Supersedes          []string `json:"supersedes"`
	ComparableWithPrior bool     `json:"comparable_with_prior"`
}

// EvidenceKinds is the closed vocabulary a span may be.
var EvidenceKinds = []string{"supporting", "contradictory", "claim_unverified", "gap"}

// The modes a rubric may judge.
var rubricModes = map[string]bool{"practice": true, "screening": true}

// ConfidenceRule is one label's floor and ceiling.
type ConfidenceRule struct {
	MinSupporting    int `json:"min_supporting"`
	MaxContradictory int `json:"max_contradictory"`
}

// Band is one qualitative level and the ratio floor that earns it.
type Band struct {
	ID       string  `json:"id"`
	MinRatio float64 `json:"min_ratio"`
	// Order is the band's rank from the lowest, one-based. Optional in 1.x,
	// where the array order is the rank; a 2.0 rubric that states it must
	// agree with the floors.
	Order int `json:"order"`
}

// ParseRubric decodes and coheres a rubric document. The loader runs this
// as the artifact's validating step, so an incoherent rubric never
// publishes.
func ParseRubric(body []byte) (Rubric, error) {
	var rubric Rubric
	if err := json.Unmarshal(body, &rubric); err != nil {
		return Rubric{}, fmt.Errorf("%w: %v", ErrRubricIncoherent, err)
	}
	if rubric.Sufficiency.MinSupporting < 1 {
		return Rubric{}, fmt.Errorf("%w: a sufficiency threshold below one scores silence", ErrRubricIncoherent)
	}
	if len(rubric.Bands) == 0 {
		return Rubric{}, fmt.Errorf("%w: a rubric with no bands judges nothing", ErrRubricIncoherent)
	}
	previous := -1.0
	for _, band := range rubric.Bands {
		if band.ID == "" {
			return Rubric{}, fmt.Errorf("%w: a band without a name", ErrRubricIncoherent)
		}
		if band.MinRatio < 0 || band.MinRatio > 1 {
			return Rubric{}, fmt.Errorf("%w: band %q's ratio floor is outside [0,1]", ErrRubricIncoherent, band.ID)
		}
		if band.MinRatio <= previous {
			return Rubric{}, fmt.Errorf("%w: bands must ascend strictly; %q does not", ErrRubricIncoherent, band.ID)
		}
		previous = band.MinRatio
	}
	if rubric.Bands[0].MinRatio != 0 {
		return Rubric{}, fmt.Errorf("%w: the lowest band must start at zero or sufficient evidence could earn no band", ErrRubricIncoherent)
	}
	if rubric.Confidence.Medium.MinSupporting < rubric.Sufficiency.MinSupporting {
		return Rubric{}, fmt.Errorf("%w: medium confidence below the sufficiency threshold labels the unassessable", ErrRubricIncoherent)
	}
	if rubric.Confidence.High.MinSupporting < rubric.Confidence.Medium.MinSupporting {
		return Rubric{}, fmt.Errorf("%w: high confidence must demand at least what medium does", ErrRubricIncoherent)
	}
	if rubric.Confidence.High.MaxContradictory > rubric.Confidence.Medium.MaxContradictory {
		return Rubric{}, fmt.Errorf("%w: high confidence must tolerate at most what medium does", ErrRubricIncoherent)
	}
	switch rubric.SchemaVersion {
	case "", "1.0", "1.1":
		// The count-threshold rubric: nothing more to cohere.
	case RubricSchemaVersion:
		if err := cohereRich(&rubric); err != nil {
			return Rubric{}, err
		}
	default:
		return Rubric{}, fmt.Errorf("%w: schema %q has no reader", ErrRubricIncoherent, rubric.SchemaVersion)
	}
	return rubric, nil
}

// cohereRich holds a 2.0 rubric to what an assessor needs of it: every
// anchor on a band that exists, every criterion identifiable, sufficiency
// that cannot score silence, a scope the platform runs, and the
// prohibitions the platform does not negotiate.
func cohereRich(rubric *Rubric) error {
	for i := range rubric.Bands {
		if rubric.Bands[i].Order == 0 {
			rubric.Bands[i].Order = i + 1
		}
		if i > 0 && rubric.Bands[i].Order <= rubric.Bands[i-1].Order {
			return fmt.Errorf("%w: band %q's order does not ascend with its floor", ErrRubricIncoherent, rubric.Bands[i].ID)
		}
	}
	if len(rubric.Scope.Modes) == 0 {
		return fmt.Errorf("%w: a rubric must say which modes it judges", ErrRubricIncoherent)
	}
	for _, mode := range rubric.Scope.Modes {
		if !rubricModes[mode] {
			return fmt.Errorf("%w: %q is not a mode the platform runs", ErrRubricIncoherent, mode)
		}
	}
	if len(rubric.DefaultCriteria) == 0 && len(rubric.Competencies) == 0 {
		return fmt.Errorf("%w: a rich rubric with no criteria judges nothing", ErrRubricIncoherent)
	}
	if err := cohereCriteria(rubric, "default", rubric.DefaultCriteria); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range rubric.Competencies {
		competency := &rubric.Competencies[i]
		if competency.ID == "" || competency.Name == "" {
			return fmt.Errorf("%w: a competency without an id and a name", ErrRubricIncoherent)
		}
		if seen[competency.ID] {
			return fmt.Errorf("%w: competency %q appears twice", ErrRubricIncoherent, competency.ID)
		}
		seen[competency.ID] = true
		if err := cohereCriteria(rubric, competency.ID, competency.Criteria); err != nil {
			return err
		}
		if competency.Sufficiency != nil {
			available := len(competency.Criteria)
			if available == 0 {
				available = len(rubric.DefaultCriteria)
			}
			if competency.Sufficiency.MinIndependentSupportingSpans < 1 {
				return fmt.Errorf("%w: competency %q's sufficiency scores silence", ErrRubricIncoherent, competency.ID)
			}
			if competency.Sufficiency.MinCriteriaCovered < 0 || competency.Sufficiency.MinCriteriaCovered > available {
				return fmt.Errorf("%w: competency %q demands %d criteria covered of %d", ErrRubricIncoherent,
					competency.ID, competency.Sufficiency.MinCriteriaCovered, available)
			}
		}
	}
	if len(rubric.ProhibitedInferences) == 0 {
		return fmt.Errorf("%w: a rich rubric must say what it never infers", ErrRubricIncoherent)
	}
	prohibited := map[string]bool{}
	for _, inference := range rubric.ProhibitedInferences {
		if _, known := prohibitedVocabulary[inference]; !known {
			return fmt.Errorf("%w: %q is not an inference the platform knows how to refuse", ErrRubricIncoherent, inference)
		}
		prohibited[inference] = true
	}
	for _, required := range NonNegotiableProhibitions() {
		if !prohibited[required] {
			return fmt.Errorf("%w: prohibiting %s is not optional", ErrRubricIncoherent, required)
		}
	}
	return nil
}

// cohereCriteria checks one criteria set and fills in the defaults a
// reader should not have to know about.
func cohereCriteria(rubric *Rubric, owner string, criteria []Criterion) error {
	bands := map[string]bool{}
	for _, band := range rubric.Bands {
		bands[band.ID] = true
	}
	kinds := map[string]bool{}
	for _, kind := range EvidenceKinds {
		kinds[kind] = true
	}
	seen := map[string]bool{}
	for i := range criteria {
		criterion := &criteria[i]
		if criterion.ID == "" {
			return fmt.Errorf("%w: a criterion of %s without an id", ErrRubricIncoherent, owner)
		}
		if seen[criterion.ID] {
			return fmt.Errorf("%w: criterion %q of %s appears twice", ErrRubricIncoherent, criterion.ID, owner)
		}
		seen[criterion.ID] = true
		if criterion.Description == "" {
			return fmt.Errorf("%w: criterion %q of %s describes nothing", ErrRubricIncoherent, criterion.ID, owner)
		}
		if len(criterion.Anchors) == 0 {
			return fmt.Errorf("%w: criterion %q of %s has no anchors to judge against", ErrRubricIncoherent, criterion.ID, owner)
		}
		anchored := map[string]bool{}
		for _, anchor := range criterion.Anchors {
			if !bands[anchor.Band] {
				return fmt.Errorf("%w: criterion %q anchors band %q, which the rubric does not have", ErrRubricIncoherent, criterion.ID, anchor.Band)
			}
			if anchored[anchor.Band] {
				return fmt.Errorf("%w: criterion %q anchors band %q twice", ErrRubricIncoherent, criterion.ID, anchor.Band)
			}
			anchored[anchor.Band] = true
			if anchor.Description == "" {
				return fmt.Errorf("%w: criterion %q's %s anchor describes nothing", ErrRubricIncoherent, criterion.ID, anchor.Band)
			}
		}
		if len(criterion.AllowedEvidenceKinds) == 0 {
			criterion.AllowedEvidenceKinds = append([]string(nil), EvidenceKinds...)
		}
		for _, kind := range criterion.AllowedEvidenceKinds {
			if !kinds[kind] {
				return fmt.Errorf("%w: criterion %q allows evidence kind %q, which does not exist", ErrRubricIncoherent, criterion.ID, kind)
			}
		}
	}
	return nil
}

// Rich reports whether this rubric carries criteria and anchors, which is
// what a cognitive assessor needs and a count-threshold rubric lacks.
func (r Rubric) Rich() bool {
	return r.SchemaVersion == RubricSchemaVersion
}

// CriteriaFor answers the criteria a competency is judged on: its own when
// the rubric names it, the defaults otherwise, nothing for a 1.x rubric.
func (r Rubric) CriteriaFor(competencyID string) []Criterion {
	if !r.Rich() {
		return nil
	}
	if rule, found := r.CompetencyRule(competencyID); found && len(rule.Criteria) > 0 {
		return rule.Criteria
	}
	return r.DefaultCriteria
}

// CompetencyRule answers the rubric's own entry for a competency, if any.
func (r Rubric) CompetencyRule(competencyID string) (RubricCompetency, bool) {
	for _, competency := range r.Competencies {
		if competency.ID == competencyID {
			return competency, true
		}
	}
	return RubricCompetency{}, false
}

// SufficiencyFor answers how much evidence a competency needs before a
// band may be recommended: its own rule, or the platform default derived
// from the floor's threshold.
func (r Rubric) SufficiencyFor(competencyID string) CompetencySufficiency {
	if rule, found := r.CompetencyRule(competencyID); found && rule.Sufficiency != nil {
		return *rule.Sufficiency
	}
	return CompetencySufficiency{MinIndependentSupportingSpans: r.Sufficiency.MinSupporting}
}

// BandRank answers a band's position from the lowest, zero-based, and
// whether the rubric has it at all.
func (r Rubric) BandRank(id string) (int, bool) {
	for i, band := range r.Bands {
		if band.ID == id {
			return i, true
		}
	}
	return 0, false
}

// Prohibits reports whether the rubric forbids one inference.
func (r Rubric) Prohibits(inference string) bool {
	for _, prohibited := range r.ProhibitedInferences {
		if prohibited == inference {
			return true
		}
	}
	return false
}

// The closed vocabulary of inferences a rubric may prohibit, each with the
// words that betray it in an explanation. Shared with Python through
// packages/contracts/interaction/prohibited-inferences.json, which a test
// generates from this map, so the two validators refuse the same words.
var prohibitedVocabulary = map[string][]string{
	"personality":              {"personality", "introvert", "introverted", "extrovert", "extroverted", "neurotic", "temperament", "charismatic", "charisma"},
	"honesty":                  {"honest", "honesty", "dishonest", "dishonesty", "lying", "liar", "lied", "truthful", "untruthful", "credible", "credibility", "integrity", "deceptive", "deceit", "fabricated", "fabricating"},
	"culture_fit":              {"culture fit", "cultural fit", "fit in", "one of us", "team fit"},
	"protected_characteristic": {"age", "aged", "old", "young", "elderly", "gender", "woman", "man", "female", "male", "race", "racial", "ethnic", "ethnicity", "religion", "religious", "disability", "disabled", "pregnant", "pregnancy", "nationality", "accent", "sexual orientation", "gay", "lesbian", "transgender", "married", "marital"},
	"future_job_performance":   {"will perform", "will succeed", "will fail", "would succeed", "would fail", "will be a good", "will be a bad", "hire", "hireable", "hiring", "employable", "employability", "promotion"},
	"emotion":                  {"nervous", "nervousness", "anxious", "anxiety", "confident", "confidence", "enthusiastic", "enthusiasm", "passionate", "passion", "excited", "bored"},
	"health":                   {"health", "healthy", "unhealthy", "illness", "ill", "sick", "medical", "mental health", "depressed", "depression"},
	"intelligence":             {"intelligent", "intelligence", "smart", "clever", "stupid", "bright", "genius", "iq"},
}

// ProhibitedInferences answers the closed vocabulary, in a stable order.
func ProhibitedInferences() []string {
	names := make([]string, 0, len(prohibitedVocabulary))
	for name := range prohibitedVocabulary {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ProhibitedVocabulary answers the words that betray one inference.
func ProhibitedVocabulary(inference string) []string {
	return append([]string(nil), prohibitedVocabulary[inference]...)
}

// NonNegotiableProhibitions are the inferences every rich rubric must
// prohibit. A rubric is a tenant's to author within the schema, and the
// schema does not offer these as choices.
func NonNegotiableProhibitions() []string {
	return []string{"honesty", "protected_characteristic"}
}

// ProhibitedInferenceIn answers the first prohibited inference an
// explanation betrays, or the empty string. Word-bounded, so "agent" is
// not "age" and "management" is not "man"; case-insensitive, because a
// model's capitalisation says nothing about its meaning.
func ProhibitedInferenceIn(rubric Rubric, text string) string {
	words := " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '\'')
	}), " ") + " "
	for _, inference := range ProhibitedInferences() {
		if !rubric.Prohibits(inference) {
			continue
		}
		for _, word := range prohibitedVocabulary[inference] {
			if strings.Contains(words, " "+word+" ") {
				return inference
			}
		}
	}
	return ""
}

// CompetencyResult is one competency's aggregation.
type CompetencyResult struct {
	CompetencyID string `json:"competency_id"`
	// Status is assessed or unassessed; Band is set only when assessed.
	// The separation is the rule: unknown is never a low score.
	Status string `json:"status"`
	Band   string `json:"band,omitempty"`

	EvidenceCount int `json:"evidence_count"`
	Supporting    int `json:"supporting"`
	Contradictory int `json:"contradictory"`
	Unverified    int `json:"unverified"`
	Gaps          int `json:"gaps"`

	// Confidence is the rubric's rule applied to the counts above:
	// high, medium, low, or not_assessable. Never asserted, always
	// derived (ADR-0015).
	Confidence string `json:"confidence"`

	// BandSource says who placed the band: aggregate-1's arithmetic, or an
	// assessor version reasoning against the rubric's anchors. A result
	// the floor produced is labelled as its own and never presented as
	// equivalent to an assessed one (ADR-0022).
	BandSource string `json:"band_source,omitempty"`
	// Criteria are the assessor's findings, one per rubric criterion, kept
	// even when the law lowered the band: they say what would resolve it.
	Criteria []CriterionFinding `json:"criteria,omitempty"`
	// BandBasis is the assessor's one-paragraph reason for the band.
	BandBasis string `json:"band_basis,omitempty"`
	// UnresolvedQuestions are what the assessor could not settle from the
	// evidence: the follow-ups a practice candidate prepares for next.
	UnresolvedQuestions []string `json:"unresolved_questions,omitempty"`

	// EvidenceIDs are the stored spans this result aggregated, so a
	// published result always resolves back to its evidence and a
	// dangling reference is detectable before publication.
	EvidenceIDs []string `json:"evidence_ids"`

	ReasonCodes []string `json:"reason_codes"`
}

// Coverage names what the conversation reached and what it did not, by
// competency id. The names matter: a count alone cannot tell a candidate
// or reviewer WHICH competency went undiscussed.
type Coverage struct {
	Reached    []string `json:"reached"`
	NotReached []string `json:"not_reached"`
}

// Aggregation is the whole result's content. There is deliberately no
// overall band or score across competencies: any such average would need
// a rule for unassessed, and every candidate rule (zero, exclusion,
// imputation) misrepresents silence one way or another.
type Aggregation struct {
	Competencies []CompetencyResult `json:"competencies"`
	Coverage     Coverage           `json:"coverage"`
	// The counts restate the named lists for cheap display.
	CoveredCompetencies int `json:"covered_competencies"`
	TotalCompetencies   int `json:"total_competencies"`
}

// Aggregate runs aggregate-1: spans and a rubric in, competency results
// out, deterministically.
func Aggregate(rubric Rubric, competencies []Competency, spans []StoredSpan) Aggregation {
	byCompetency := map[string][]StoredSpan{}
	for _, span := range spans {
		byCompetency[span.CompetencyID] = append(byCompetency[span.CompetencyID], span)
	}

	results := make([]CompetencyResult, 0, len(competencies))
	for _, competency := range competencies {
		evidence := byCompetency[competency.ID]
		result := CompetencyResult{
			CompetencyID:  competency.ID,
			EvidenceCount: len(evidence),
			EvidenceIDs:   []string{},
			ReasonCodes:   []string{},
		}
		for _, span := range evidence {
			result.EvidenceIDs = append(result.EvidenceIDs, span.ID)
			switch span.Kind {
			case "supporting":
				result.Supporting++
			case "contradictory":
				result.Contradictory++
			case "claim_unverified":
				result.Unverified++
			case "gap":
				result.Gaps++
			}
		}
		// Sufficiency before scoring: below the threshold there is no
		// band. The reason distinguishes the two ways evidence falls
		// short, because they call for different remedies: a competency
		// the conversation never reached is the plan's problem, thin
		// evidence on one it did reach is the answer's.
		sort.Strings(result.EvidenceIDs)

		if result.Supporting < rubric.Sufficiency.MinSupporting {
			result.Status = "unassessed"
			result.Confidence = "not_assessable"
			if result.EvidenceCount == 0 {
				result.ReasonCodes = append(result.ReasonCodes, "NOT_DISCUSSED")
			} else {
				result.ReasonCodes = append(result.ReasonCodes, "INSUFFICIENT_EVIDENCE")
			}
			if result.Gaps > 0 {
				result.ReasonCodes = append(result.ReasonCodes, "GAPS_ACKNOWLEDGED")
			}
			results = append(results, result)
			continue
		}

		// The band is earned by the supporting share of eligible evidence.
		// Unverified claims count against the ratio without being treated
		// as contradiction: a claim nobody verified is weaker support, not
		// evidence of absence.
		eligible := result.Supporting + result.Contradictory + result.Unverified
		ratio := float64(result.Supporting) / float64(eligible)
		result.Status = "assessed"
		result.BandSource = AggregationVersion
		for _, band := range rubric.Bands {
			if ratio >= band.MinRatio {
				result.Band = band.ID
			}
		}
		result.Confidence = confidenceOf(rubric, result)
		if result.Contradictory > 0 {
			result.ReasonCodes = append(result.ReasonCodes, "CONTRADICTIONS_PRESENT")
		}
		results = append(results, result)
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].CompetencyID < results[j].CompetencyID
	})
	coverage := CoverageOf(results)
	return Aggregation{
		Competencies:        results,
		Coverage:            coverage,
		CoveredCompetencies: len(coverage.Reached),
		TotalCompetencies:   len(competencies),
	}
}

// CoverageOf derives the named coverage from competency results. It is a
// pure function of the results so a stored result reconstructs the same
// coverage it was computed with - nothing extra to persist, nothing to
// drift.
func CoverageOf(results []CompetencyResult) Coverage {
	coverage := Coverage{Reached: []string{}, NotReached: []string{}}
	for _, result := range results {
		if result.EvidenceCount > 0 {
			coverage.Reached = append(coverage.Reached, result.CompetencyID)
		} else {
			coverage.NotReached = append(coverage.NotReached, result.CompetencyID)
		}
	}
	sort.Strings(coverage.Reached)
	sort.Strings(coverage.NotReached)
	return coverage
}

// confidenceOf applies the rubric's rules to an assessed result's counts.
func confidenceOf(rubric Rubric, result CompetencyResult) string {
	high, medium := rubric.Confidence.High, rubric.Confidence.Medium
	if result.Supporting >= high.MinSupporting && result.Contradictory <= high.MaxContradictory {
		return "high"
	}
	if result.Supporting >= medium.MinSupporting && result.Contradictory <= medium.MaxContradictory {
		return "medium"
	}
	return "low"
}

// ErrUnpublishable refuses a result the stored evidence does not support.
var ErrUnpublishable = errors.New("evaluation: RESULT_UNPUBLISHABLE: the result does not match its stored evidence")

// ValidatePublication is EVL-05's gate: it recomputes the aggregation
// from the STORED spans and the pinned rubric, and refuses publication on
// any difference - a dangling evidence reference, an inflated count, a
// band the ratio did not earn, a confidence the rules did not produce.
// Independent of the aggregator on purpose: when a model replaces
// aggregate-1 behind the same contract, this arithmetic still stands.
func ValidatePublication(rubric Rubric, competencies []Competency, stored []StoredSpan, aggregation Aggregation) error {
	return compareAggregations(Aggregate(rubric, competencies, stored), aggregation)
}

// compareAggregations refuses on any difference between what the stored
// inputs recompute to and what is about to be published.
func compareAggregations(recomputed, aggregation Aggregation) error {
	if len(aggregation.Competencies) != len(recomputed.Competencies) {
		return fmt.Errorf("%w: %d competency results for %d competencies asked",
			ErrUnpublishable, len(aggregation.Competencies), len(recomputed.Competencies))
	}
	for i, expected := range recomputed.Competencies {
		got := aggregation.Competencies[i]
		if !reflect.DeepEqual(got, expected) {
			return fmt.Errorf("%w: competency %q does not recompute from the stored evidence",
				ErrUnpublishable, got.CompetencyID)
		}
	}
	if !reflect.DeepEqual(aggregation.Coverage, recomputed.Coverage) ||
		aggregation.CoveredCompetencies != recomputed.CoveredCompetencies ||
		aggregation.TotalCompetencies != recomputed.TotalCompetencies {
		return fmt.Errorf("%w: the coverage does not recompute from the stored evidence", ErrUnpublishable)
	}
	return nil
}
