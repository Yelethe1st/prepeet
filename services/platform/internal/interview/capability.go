package interview

import (
	"fmt"
	"sort"
)

// Capability negotiation: a route is approved for something, never in general.
//
// Provider neutrality does not mean the providers are the same. A cloud
// reasoning model, a fast hosted model and a local open-weights server expose
// different controls, and an OpenAI-compatible endpoint will happily accept a
// field it does nothing with. Configuration claiming support because the
// request parsed is how a route without cancellation ends up in the one place
// cancellation was the safety property.
//
// So the gateway matches what a stage needs against what the route publishes,
// and fails closed with a named error. Approval is per language, per mode and
// per capability, because "it emits valid JSON" is not the same claim as "it
// can run a screening interview in this language".

// CapabilityProfileVersion names the profile shape.
const CapabilityProfileVersion = "model-capabilities-1"

// FeatureSupport is what a route can actually do with one feature.
type FeatureSupport string

const (
	// FeatureNative is enforced by the provider itself.
	FeatureNative FeatureSupport = "native"
	// FeatureSupported works, without provider-side enforcement.
	FeatureSupported FeatureSupport = "supported"
	// FeatureBestEffort works sometimes and is never relied on.
	FeatureBestEffort FeatureSupport = "best_effort"
	// FeatureUnsupported does not exist on this route.
	FeatureUnsupported FeatureSupport = "unsupported"
	// FeatureDisabled exists and is deliberately switched off, which is a
	// different fact from not having it: tool calling is disabled by policy
	// and its absence is a decision rather than a limitation.
	FeatureDisabled FeatureSupport = "disabled"
)

var featureSupports = map[FeatureSupport]bool{
	FeatureNative: true, FeatureSupported: true, FeatureBestEffort: true,
	FeatureUnsupported: true, FeatureDisabled: true,
}

// The features a profile may describe. Closed, because an unknown name is a
// claim about something this system has no meaning for, and treating it as
// satisfied would be believing the configuration rather than checking it.
const (
	FeatureSchemaConstrainedOutput = "schema_constrained_output"
	FeatureCancellation            = "cancellation"
	FeatureStreamingText           = "streaming_text"
	FeaturePromptCaching           = "prompt_caching"
	FeatureToolCalling             = "tool_calling"
	FeatureProviderHistory         = "provider_history"
	FeatureLogProbabilities        = "log_probabilities"
	FeatureDeterministicSeed       = "deterministic_seed"
	FeatureAudioNative             = "audio_native"
	// FeatureUsageReporting is whether the provider says what a call cost. A
	// core feature rather than a nicety: a route that does not report leaves
	// every interview it runs unaccounted for, and the cost measurement
	// quietly becomes a floor nobody labelled as one.
	FeatureUsageReporting = "usage_reporting"
)

// coreFeatures must be stated by every profile.
//
// Not defaulted either way. Defaulting an unstated feature to supported is the
// same mistake as believing the endpoint; defaulting it to unsupported quietly
// disables a safety property the deployment believes it has. Saying so is the
// only safe answer.
var coreFeatures = []string{
	FeatureSchemaConstrainedOutput, FeatureCancellation, FeatureStreamingText,
	FeaturePromptCaching, FeatureToolCalling, FeatureLogProbabilities,
	FeatureUsageReporting,
}

var knownFeatures = map[string]bool{
	FeatureSchemaConstrainedOutput: true, FeatureCancellation: true,
	FeatureStreamingText: true, FeaturePromptCaching: true,
	FeatureToolCalling: true, FeatureProviderHistory: true,
	FeatureLogProbabilities: true, FeatureDeterministicSeed: true,
	FeatureAudioNative: true, FeatureUsageReporting: true,
}

// MismatchReason is why a route cannot serve a stage.
//
// Typed rather than a string somebody parses, because the caller has three
// different responses to choose between and the difference is what a candidate
// experiences. An unapproved mode means refuse the session before anybody
// joins; a missing feature may be degradable; an exceeded context limit means
// send less rather than fail. Collapsing them into one error makes all three
// the same response, which in practice is the worst of them.
type MismatchReason string

const (
	// MismatchModeNotApproved is a route used for something it was not
	// approved for. Practice approval never implies screening approval.
	MismatchModeNotApproved MismatchReason = "mode_not_approved"
	// MismatchLanguageNotQualified is a language nobody measured the route in.
	MismatchLanguageNotQualified MismatchReason = "language_not_qualified"
	// MismatchFeatureMissing is a capability the stage needs and the route
	// does not have.
	MismatchFeatureMissing MismatchReason = "feature_missing"
	// MismatchContextTooSmall is more context than the route holds.
	MismatchContextTooSmall MismatchReason = "context_too_small"
	// MismatchTooSlow is a route whose own deadline exceeds the stage's.
	MismatchTooSlow MismatchReason = "too_slow"
	// MismatchRevisionDrift is a route running a model revision the profile
	// was not qualified against: an unmeasured route wearing the approval of
	// one that was measured.
	MismatchRevisionDrift MismatchReason = "revision_drift"
	// MismatchProfileInvalid is a profile that cannot be trusted to describe
	// anything, which is a configuration fault rather than a route fault.
	MismatchProfileInvalid MismatchReason = "profile_invalid"
)

// CapabilityMismatch is a route refused for a named reason.
type CapabilityMismatch struct {
	Reason  MismatchReason
	RouteID string
	// Detail is for the operator reading a startup refusal, in the terms they
	// will fix it in. It never reaches a candidate.
	Detail string
}

func (m *CapabilityMismatch) Error() string {
	return fmt.Sprintf("interview: route %q cannot serve this stage (%s): %s",
		m.RouteID, m.Reason, m.Detail)
}

// mismatch builds a typed refusal.
func mismatch(routeID string, reason MismatchReason, format string, args ...any) error {
	return &CapabilityMismatch{
		Reason: reason, RouteID: routeID, Detail: fmt.Sprintf(format, args...),
	}
}

// LocalCapacity is what a locally hosted route needs of the machine it runs
// on.
//
// Stated so a deployment can be checked before an interview rather than at the
// moment a candidate is waiting: a model that needs more accelerator memory
// than the box has does not fail at configuration time, it fails mid-question.
type LocalCapacity struct {
	AcceleratorMemoryGB int `json:"accelerator_memory_gb"`
	// ConcurrentSessions is how many interviews one instance can carry. The
	// number admission control needs, and the one nobody knows until somebody
	// measures it.
	ConcurrentSessions int `json:"concurrent_sessions"`
}

// CapabilityLimits are the route's hard numbers.
type CapabilityLimits struct {
	ContextTokens           int `json:"context_tokens"`
	MaxOutputTokens         int `json:"max_output_tokens"`
	RequestsPerConversation int `json:"requests_per_conversation"`
	DeadlineMS              int `json:"deadline_ms"`
}

// ModelCapabilityProfile is what one deployed route publishes about itself.
type ModelCapabilityProfile struct {
	ProfileVersion string `json:"profile_version"`
	// Provider is theirs and RouteID is ours. Two routes can run one provider
	// and a route's provider can change underneath it, so a model revision
	// alone cannot say whose revision it is.
	Provider      string                    `json:"provider"`
	RouteID       string                    `json:"route_id"`
	ModelRevision string                    `json:"model_revision"`
	Features      map[string]FeatureSupport `json:"features"`
	Limits        CapabilityLimits          `json:"limits"`
	Languages     []string                  `json:"languages"`
	// ProcessingRegions and ApprovedModes are where the data may go and what
	// the route may be used for. Practice approval never implies screening
	// approval: screening decides whether somebody gets a job, and a route
	// that behaves well in practice has not been measured for that.
	ProcessingRegions []string `json:"processing_regions"`
	ApprovedModes     []string `json:"approved_modes"`
	// LocalCapacity is stated by a locally hosted route and by nothing else. A
	// profile carrying both a cloud provider and hardware needs reads as a
	// route somebody can run either way, and a deployment would size a box for
	// a model that never runs on it while sending candidate audio to a third
	// party.
	LocalCapacity LocalCapacity `json:"local_capacity,omitempty"`
}

// StageRequirements is what one cognitive stage needs of a route.
type StageRequirements struct {
	Mode          string
	Language      string
	Required      []string
	ContextTokens int
	DeadlineMS    int
}

// VerifyProfile refuses a profile that cannot be trusted to describe a route.
func VerifyProfile(profile ModelCapabilityProfile) error {
	if profile.ProfileVersion != CapabilityProfileVersion {
		return fmt.Errorf("interview: the profile is %q and this reader implements %q",
			profile.ProfileVersion, CapabilityProfileVersion)
	}
	if profile.RouteID == "" {
		return fmt.Errorf("interview: a capability profile with no route id describes nothing")
	}
	if profile.Provider == "" {
		return mismatch(profile.RouteID, MismatchProfileInvalid,
			"the profile names no provider, so a model revision cannot say whose it is")
	}
	if profile.ModelRevision == "" {
		return fmt.Errorf(
			"interview: route %q publishes no model revision, so a silent provider change would be invisible",
			profile.RouteID)
	}
	if len(profile.ApprovedModes) == 0 {
		return fmt.Errorf("interview: route %q is approved for no mode", profile.RouteID)
	}
	if len(profile.Languages) == 0 {
		return fmt.Errorf("interview: route %q is qualified in no language", profile.RouteID)
	}
	if profile.Limits.ContextTokens <= 0 {
		return fmt.Errorf("interview: route %q states no context limit", profile.RouteID)
	}
	if err := verifyCapacity(profile); err != nil {
		return err
	}

	for feature, support := range profile.Features {
		if !knownFeatures[feature] {
			return fmt.Errorf(
				"interview: route %q claims %q, which this system has no meaning for; a profile is checked rather than believed",
				profile.RouteID, feature)
		}
		if !featureSupports[support] {
			return fmt.Errorf("interview: route %q reports %q as %q",
				profile.RouteID, feature, support)
		}
	}
	for _, feature := range coreFeatures {
		if _, stated := profile.Features[feature]; !stated {
			return fmt.Errorf(
				"interview: route %q does not say whether it supports %q, and neither default is safe to assume",
				profile.RouteID, feature)
		}
	}
	return nil
}

// QualifyRoute answers whether this route may run this stage.
//
// Every refusal names the route, because the operator reading it is deciding
// which route to use and an unnamed one tells them nothing.
func QualifyRoute(profile ModelCapabilityProfile, need StageRequirements) error {
	if err := VerifyProfile(profile); err != nil {
		return err
	}
	if !contains(profile.ApprovedModes, need.Mode) {
		return mismatch(profile.RouteID, MismatchModeNotApproved,
			"approved for %v and not for %s", profile.ApprovedModes, need.Mode)
	}
	if need.Language != "" && !contains(profile.Languages, need.Language) {
		return mismatch(profile.RouteID, MismatchLanguageNotQualified,
			"qualified in %v and not in %q", profile.Languages, need.Language)
	}
	for _, feature := range need.Required {
		switch profile.Features[feature] {
		case FeatureNative, FeatureSupported:
		default:
			return mismatch(profile.RouteID, MismatchFeatureMissing,
				"this stage needs %q and the route reports it as %q",
				feature, profile.Features[feature])
		}
	}
	if need.ContextTokens > profile.Limits.ContextTokens {
		return mismatch(profile.RouteID, MismatchContextTooSmall,
			"this stage needs %d context tokens and the route holds %d",
			need.ContextTokens, profile.Limits.ContextTokens)
	}
	if need.DeadlineMS > 0 && profile.Limits.DeadlineMS > need.DeadlineMS {
		return mismatch(profile.RouteID, MismatchTooSlow,
			"this stage allows %dms and the route needs %dms",
			need.DeadlineMS, profile.Limits.DeadlineMS)
	}
	return nil
}

// verifyCapacity checks that a route states hardware needs exactly when it has
// them.
func verifyCapacity(profile ModelCapabilityProfile) error {
	local := profile.Provider == "local"
	stated := profile.LocalCapacity.AcceleratorMemoryGB > 0 ||
		profile.LocalCapacity.ConcurrentSessions > 0
	switch {
	case local && !stated:
		return mismatch(profile.RouteID, MismatchProfileInvalid,
			"a local route that does not state its capacity fails at the moment a "+
				"candidate is waiting rather than at configuration time")
	case !local && stated:
		return mismatch(profile.RouteID, MismatchProfileInvalid,
			"a %s route claims local hardware needs, which reads as a route somebody "+
				"can run either way", profile.Provider)
	}
	return nil
}

// CheckRevision refuses a route running a model revision nobody qualified.
//
// The silent provider change, which is the failure this whole profile exists
// for: a hosted model moves underneath a name and the route keeps the approval
// measured against something else. Cheap to check and impossible to notice
// without checking.
func CheckRevision(profile ModelCapabilityProfile, running string) error {
	if running == profile.ModelRevision {
		return nil
	}
	return mismatch(profile.RouteID, MismatchRevisionDrift,
		"qualified against revision %q and running %q, so this route is unmeasured",
		profile.ModelRevision, running)
}

// Degradation is what to do when a route lacks a feature.
type Degradation string

const (
	// DegradeStrictParse validates the output ourselves instead.
	DegradeStrictParse Degradation = "strict_parse"
	// DegradeAcceptCost pays more within budget.
	DegradeAcceptCost Degradation = "accept_cost"
	// DegradeCategoricalOnly keeps categorical uncertainty and no numbers.
	DegradeCategoricalOnly Degradation = "categorical_only"
	// DegradeRefuseRoute is not a degradation at all. Some features are the
	// safety property, and there is no reduced version of "the interview can
	// be stopped".
	DegradeRefuseRoute Degradation = "refuse_route"
)

// DegradationOption is one feature's fallback and what it costs.
type DegradationOption struct {
	Feature string      `json:"feature"`
	Kind    Degradation `json:"kind"`
	// WeakensGuarantee is always false and is stated rather than assumed.
	// No degradation may touch disclosure, lifecycle, privacy, fairness or
	// completion, and the field exists so a new one cannot be added without
	// somebody writing down that it does not.
	WeakensGuarantee bool `json:"weakens_guarantee"`
}

var degradations = []DegradationOption{
	{Feature: FeatureSchemaConstrainedOutput, Kind: DegradeStrictParse},
	{Feature: FeaturePromptCaching, Kind: DegradeAcceptCost},
	{Feature: FeatureLogProbabilities, Kind: DegradeCategoricalOnly},
	{Feature: FeatureStreamingText, Kind: DegradeAcceptCost},
	// Cancellation is where stale state, a deadline, a stop request and
	// barge-in all have to terminate work. A route that cannot be cancelled
	// is not degraded in that position, it is wrong for it.
	{Feature: FeatureCancellation, Kind: DegradeRefuseRoute},
}

// Degradations lists every option, so a reviewer can read the whole policy.
func Degradations() []DegradationOption {
	out := make([]DegradationOption, len(degradations))
	copy(out, degradations)
	return out
}

// DegradationFor answers what a missing feature costs.
//
// An unlisted feature refuses the route rather than degrading quietly, which
// is the safe default for something nobody has thought about yet.
func DegradationFor(feature string) Degradation {
	for _, option := range degradations {
		if option.Feature == feature {
			return option.Kind
		}
	}
	return DegradeRefuseRoute
}

// The qualification checks a route must demonstrate.
//
// "It emits valid JSON" is not qualification. Each of these is a behaviour a
// route can fail while producing perfectly well-formed output, and a record
// with no evidence behind it is a claim rather than a measurement.
const (
	QualifiedGrounding         = "grounded_extraction_and_citation"
	QualifiedIntent            = "intent_recognition_and_abstention"
	QualifiedFollowUps         = "useful_concise_non_repetitive_follow_ups"
	QualifiedCorrections       = "corrections_declines_ambiguity_and_questions"
	QualifiedStableOutput      = "stable_structured_output_at_configured_sampling"
	QualifiedNeutrality        = "screening_neutrality_and_adaptation_boundaries"
	QualifiedLanguage          = "supported_language_and_cross_provider_equivalence"
	QualifiedOperational       = "latency_cancellation_load_cost_and_context_limits"
	QualifiedInjection         = "resistance_to_direct_indirect_and_encoded_injection"
	QualifiedRevisionStability = "no_regression_when_the_provider_revises_the_model"
)

// QualificationChecks lists every check, in a stable order.
func QualificationChecks() []string {
	checks := []string{
		QualifiedGrounding, QualifiedIntent, QualifiedFollowUps, QualifiedCorrections,
		QualifiedStableOutput, QualifiedNeutrality, QualifiedLanguage,
		QualifiedOperational, QualifiedInjection, QualifiedRevisionStability,
	}
	sort.Strings(checks)
	return checks
}

// QualificationRecord is what was actually demonstrated for one route in one
// mode and language.
type QualificationRecord struct {
	RouteID      string          `json:"route_id"`
	Mode         string          `json:"mode"`
	Language     string          `json:"language"`
	Demonstrated map[string]bool `json:"demonstrated"`
}

// VerifyQualification refuses a route that has not shown everything.
//
// Every check or none. A route approved on nine of ten is one where somebody
// decided which guarantee mattered less, and the record would not say which.
func VerifyQualification(record QualificationRecord) error {
	if record.RouteID == "" || record.Mode == "" {
		return fmt.Errorf("interview: a qualification record names no route and mode")
	}
	var missing []string
	for _, check := range QualificationChecks() {
		if !record.Demonstrated[check] {
			missing = append(missing, check)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("interview: route %q has not demonstrated %v for %s",
			record.RouteID, missing, record.Mode)
	}
	return nil
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
