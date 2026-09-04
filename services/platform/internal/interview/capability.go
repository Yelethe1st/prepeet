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
}

var knownFeatures = map[string]bool{
	FeatureSchemaConstrainedOutput: true, FeatureCancellation: true,
	FeatureStreamingText: true, FeaturePromptCaching: true,
	FeatureToolCalling: true, FeatureProviderHistory: true,
	FeatureLogProbabilities: true, FeatureDeterministicSeed: true,
	FeatureAudioNative: true,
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
	ProfileVersion string                    `json:"profile_version"`
	RouteID        string                    `json:"route_id"`
	ModelRevision  string                    `json:"model_revision"`
	Features       map[string]FeatureSupport `json:"features"`
	Limits         CapabilityLimits          `json:"limits"`
	Languages      []string                  `json:"languages"`
	// ProcessingRegions and ApprovedModes are where the data may go and what
	// the route may be used for. Practice approval never implies screening
	// approval: screening decides whether somebody gets a job, and a route
	// that behaves well in practice has not been measured for that.
	ProcessingRegions []string `json:"processing_regions"`
	ApprovedModes     []string `json:"approved_modes"`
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
		return fmt.Errorf("interview: route %q is approved for %v and not for %s",
			profile.RouteID, profile.ApprovedModes, need.Mode)
	}
	if need.Language != "" && !contains(profile.Languages, need.Language) {
		return fmt.Errorf("interview: route %q is qualified in %v and not in %q",
			profile.RouteID, profile.Languages, need.Language)
	}
	for _, feature := range need.Required {
		switch profile.Features[feature] {
		case FeatureNative, FeatureSupported:
		default:
			return fmt.Errorf(
				"interview: this stage needs %q and route %q reports it as %q",
				feature, profile.RouteID, profile.Features[feature])
		}
	}
	if need.ContextTokens > profile.Limits.ContextTokens {
		return fmt.Errorf("interview: this stage needs %d context tokens and route %q holds %d",
			need.ContextTokens, profile.RouteID, profile.Limits.ContextTokens)
	}
	if need.DeadlineMS > 0 && profile.Limits.DeadlineMS > need.DeadlineMS {
		return fmt.Errorf("interview: this stage allows %dms and route %q needs %dms",
			need.DeadlineMS, profile.RouteID, profile.Limits.DeadlineMS)
	}
	return nil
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
