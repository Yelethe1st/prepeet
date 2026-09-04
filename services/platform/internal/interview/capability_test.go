package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Capability negotiation: a route is approved for something, not in general.
//
// Provider neutrality does not mean the providers are the same. A cloud
// reasoning model, a fast hosted model and a local open-weights server expose
// different controls, and an OpenAI-compatible endpoint will happily accept a
// field it does nothing with. Configuration claiming support because the JSON
// parsed is how a route without cancellation ends up somewhere cancellation
// was the safety property.
//
// So the gateway matches what the stage needs against what the route publishes
// and fails closed. Approval is per language, per mode and per capability,
// because "it emits valid JSON" is not the same as "it can run a screening
// interview in this language".

func aProfile() interview.ModelCapabilityProfile {
	return interview.ModelCapabilityProfile{
		ProfileVersion: interview.CapabilityProfileVersion,
		RouteID:        "local-vllm-a",
		ModelRevision:  "sha256:pinned",
		Features: map[string]interview.FeatureSupport{
			interview.FeatureSchemaConstrainedOutput: interview.FeatureNative,
			interview.FeatureCancellation:            interview.FeatureSupported,
			interview.FeatureStreamingText:           interview.FeatureSupported,
			interview.FeaturePromptCaching:           interview.FeatureUnsupported,
			interview.FeatureToolCalling:             interview.FeatureDisabled,
			interview.FeatureLogProbabilities:        interview.FeatureUnsupported,
		},
		Limits: interview.CapabilityLimits{
			ContextTokens: 32768, MaxOutputTokens: 900,
			RequestsPerConversation: 1, DeadlineMS: 1400,
		},
		Languages:         []string{"en"},
		ProcessingRegions: []string{"local"},
		ApprovedModes:     []string{"practice"},
	}
}

func TestARouteIsMatchedAgainstWhatTheStageActuallyNeeds(t *testing.T) {
	need := interview.StageRequirements{
		Mode: "practice", Language: "en",
		Required:      []string{interview.FeatureSchemaConstrainedOutput},
		ContextTokens: 8000, DeadlineMS: 1400,
	}

	if err := interview.QualifyRoute(aProfile(), need); err != nil {
		t.Fatalf("a route that meets the stage was refused: %v", err)
	}
}

func TestAMissingCapabilityFailsClosed(t *testing.T) {
	// Fails closed and by name. A route silently used without a feature the
	// stage depends on is a safety property that is simply absent, and
	// nothing downstream would notice.
	for name, need := range map[string]interview.StageRequirements{
		"a feature the route does not have": {
			Mode: "practice", Language: "en",
			Required: []string{interview.FeatureCancellation, interview.FeaturePromptCaching},
		},
		"a mode the route is not approved for": {
			Mode: "screening", Language: "en",
		},
		"a language the route is not qualified in": {
			Mode: "practice", Language: "fr",
		},
		"more context than the route holds": {
			Mode: "practice", Language: "en", ContextTokens: 100_000,
		},
		"a deadline the route cannot meet": {
			Mode: "practice", Language: "en", DeadlineMS: 200,
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := interview.QualifyRoute(aProfile(), need)
			if err == nil {
				t.Fatalf("%s was dispatched anyway", name)
			}
			if !strings.Contains(err.Error(), "local-vllm-a") {
				t.Fatalf("the refusal does not name the route: %v", err)
			}
		})
	}
}

func TestPracticeApprovalNeverImpliesScreeningApproval(t *testing.T) {
	// The rule ADR-0022 states for band authority, applied to routes.
	// Screening decides whether somebody gets a job, and a route that
	// behaves well in practice has not been measured for that.
	practice := aProfile()
	if err := interview.QualifyRoute(practice, interview.StageRequirements{
		Mode: "practice", Language: "en",
	}); err != nil {
		t.Fatalf("practice: %v", err)
	}
	if err := interview.QualifyRoute(practice, interview.StageRequirements{
		Mode: "screening", Language: "en",
	}); err == nil {
		t.Fatal("a practice-approved route ran a screening interview")
	}
}

func TestAProfileClaimingAFeatureItDoesNotNameIsRefused(t *testing.T) {
	// The failure the section warns about: configuration claiming support
	// because an endpoint accepted a similarly named field. An unknown
	// feature name is a claim about something this system does not have a
	// meaning for, and treating it as satisfied would be believing it.
	profile := aProfile()
	profile.Features["reasoning_mode"] = interview.FeatureSupported

	if err := interview.VerifyProfile(profile); err == nil {
		t.Fatal("a profile naming an unknown feature was accepted")
	}
}

func TestAnIncompleteProfileIsRefusedRatherThanDefaulted(t *testing.T) {
	// Defaulting an unstated feature to "supported" is the same mistake as
	// believing the endpoint; defaulting to "unsupported" quietly disables
	// safety properties the deployment thinks it has. Saying so is the only
	// safe answer.
	for name, mutate := range map[string]func(*interview.ModelCapabilityProfile){
		"no route id":       func(p *interview.ModelCapabilityProfile) { p.RouteID = "" },
		"no model revision": func(p *interview.ModelCapabilityProfile) { p.ModelRevision = "" },
		"no approved mode":  func(p *interview.ModelCapabilityProfile) { p.ApprovedModes = nil },
		"no language":       func(p *interview.ModelCapabilityProfile) { p.Languages = nil },
		"no context limit":  func(p *interview.ModelCapabilityProfile) { p.Limits.ContextTokens = 0 },
		"an unstated core feature": func(p *interview.ModelCapabilityProfile) {
			delete(p.Features, interview.FeatureCancellation)
		},
	} {
		t.Run(name, func(t *testing.T) {
			profile := aProfile()
			mutate(&profile)
			if err := interview.VerifyProfile(profile); err == nil {
				t.Fatalf("%s was accepted", name)
			}
		})
	}
}

func TestDegradationIsFeatureSpecificAndNeverWeakensAGuarantee(t *testing.T) {
	// A missing optimization degrades. A missing safety property does not:
	// there is no reduced version of "the interview can be stopped".
	for feature, expected := range map[string]interview.Degradation{
		interview.FeaturePromptCaching:           interview.DegradeAcceptCost,
		interview.FeatureLogProbabilities:        interview.DegradeCategoricalOnly,
		interview.FeatureSchemaConstrainedOutput: interview.DegradeStrictParse,
		interview.FeatureCancellation:            interview.DegradeRefuseRoute,
	} {
		t.Run(feature, func(t *testing.T) {
			if got := interview.DegradationFor(feature); got != expected {
				t.Fatalf("%s degrades to %s, want %s", feature, got, expected)
			}
		})
	}
}

func TestNoDegradationTouchesDisclosureLifecycleOrFairness(t *testing.T) {
	// Stated as a test because it is the boundary a tired engineer crosses
	// at 2am to get a route working. Whatever a provider cannot do, the
	// candidate is still told what they were told, the interview still
	// seals, and nothing about them is inferred differently.
	for _, degradation := range interview.Degradations() {
		if degradation.WeakensGuarantee {
			t.Fatalf("%s weakens a guarantee", degradation.Kind)
		}
	}
}

func TestQualificationNamesWhatWasActuallyDemonstrated(t *testing.T) {
	// "It emits valid JSON" is not qualification. A route is approved for
	// grounding, abstention, neutrality and injection resistance because
	// each was shown, and a record with no evidence behind it is a claim.
	record := interview.QualificationRecord{
		RouteID: "local-vllm-a", Mode: "practice", Language: "en",
		Demonstrated: map[string]bool{},
	}
	if err := interview.VerifyQualification(record); err == nil {
		t.Fatal("a route with nothing demonstrated was approved")
	}

	for _, check := range interview.QualificationChecks() {
		record.Demonstrated[check] = true
	}
	if err := interview.VerifyQualification(record); err != nil {
		t.Fatalf("a fully demonstrated route was refused: %v", err)
	}

	// Dropping any single one refuses, so no check is decorative.
	for _, check := range interview.QualificationChecks() {
		partial := interview.QualificationRecord{
			RouteID: record.RouteID, Mode: record.Mode, Language: record.Language,
			Demonstrated: map[string]bool{},
		}
		for _, other := range interview.QualificationChecks() {
			partial.Demonstrated[other] = other != check
		}
		if err := interview.VerifyQualification(partial); err == nil {
			t.Fatalf("a route was approved without demonstrating %q", check)
		}
	}
}

func TestInjectionResistanceIsOneOfTheChecks(t *testing.T) {
	// Named explicitly because the cognitive layer reads text a candidate
	// wrote, and the whole structural defence is that output is validated
	// rather than that input is trusted. A route nobody tested for this is
	// one where that assumption was never checked.
	var found bool
	for _, check := range interview.QualificationChecks() {
		if strings.Contains(check, "injection") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no injection check among %v", interview.QualificationChecks())
	}
}
