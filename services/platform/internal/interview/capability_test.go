package interview_test

import (
	"errors"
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
		Provider:       "local",
		RouteID:        "local-vllm-a",
		ModelRevision:  "sha256:pinned",
		Features: map[string]interview.FeatureSupport{
			interview.FeatureSchemaConstrainedOutput: interview.FeatureNative,
			interview.FeatureCancellation:            interview.FeatureSupported,
			interview.FeatureStreamingText:           interview.FeatureSupported,
			interview.FeaturePromptCaching:           interview.FeatureUnsupported,
			interview.FeatureToolCalling:             interview.FeatureDisabled,
			interview.FeatureLogProbabilities:        interview.FeatureUnsupported,
			interview.FeatureUsageReporting:          interview.FeatureSupported,
		},
		Limits: interview.CapabilityLimits{
			ContextTokens: 32768, MaxOutputTokens: 900,
			RequestsPerConversation: 1, DeadlineMS: 1400,
		},
		Languages:         []string{"en"},
		ProcessingRegions: []string{"local"},
		ApprovedModes:     []string{"practice"},
		LocalCapacity: interview.LocalCapacity{
			AcceleratorMemoryGB: 24, ConcurrentSessions: 2,
		},
	}
}

// qualifiedProfile is a cloud route that passes verification, for the tests
// that break one thing about it at a time.
func qualifiedProfile() interview.ModelCapabilityProfile {
	return interview.ModelCapabilityProfile{
		ProfileVersion: interview.CapabilityProfileVersion,
		Provider:       "anthropic",
		RouteID:        "interviewer-primary",
		ModelRevision:  "claude-x-20260101",
		Features: map[string]interview.FeatureSupport{
			interview.FeatureSchemaConstrainedOutput: interview.FeatureNative,
			interview.FeatureCancellation:            interview.FeatureSupported,
			interview.FeatureStreamingText:           interview.FeatureSupported,
			interview.FeaturePromptCaching:           interview.FeatureUnsupported,
			interview.FeatureToolCalling:             interview.FeatureSupported,
			interview.FeatureLogProbabilities:        interview.FeatureUnsupported,
			interview.FeatureUsageReporting:          interview.FeatureNative,
		},
		Limits: interview.CapabilityLimits{
			ContextTokens: 100_000, MaxOutputTokens: 900,
			RequestsPerConversation: 1, DeadlineMS: 1_200,
		},
		Languages:         []string{"en-GB"},
		ProcessingRegions: []string{"eu-west-2"},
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

func TestARouteThatCannotMeetAStageFailsWithATypedMismatch(t *testing.T) {
	// A plain error is not enough here. The caller has to decide between three
	// different responses, and the difference between them is what a candidate
	// experiences: an unapproved mode means refuse the session before anybody
	// joins, a missing feature may be degradable, and an exceeded context
	// limit means send less rather than fail.
	//
	// A string somebody parses is how those become the same response.
	profile := qualifiedProfile()

	for _, testCase := range []struct {
		name string
		need interview.StageRequirements
		want interview.MismatchReason
	}{
		{
			"screening on a practice-only route",
			interview.StageRequirements{Mode: "screening", Language: "en-GB"},
			interview.MismatchModeNotApproved,
		},
		{
			"a language nobody qualified it in",
			interview.StageRequirements{Mode: "practice", Language: "cy-GB"},
			interview.MismatchLanguageNotQualified,
		},
		{
			"a feature the route does not have",
			interview.StageRequirements{
				Mode: "practice", Language: "en-GB",
				Required: []string{interview.FeaturePromptCaching},
			},
			interview.MismatchFeatureMissing,
		},
		{
			"more context than the route holds",
			interview.StageRequirements{Mode: "practice", Language: "en-GB", ContextTokens: 400_000},
			interview.MismatchContextTooSmall,
		},
		{
			"slower than the stage allows",
			interview.StageRequirements{Mode: "practice", Language: "en-GB", DeadlineMS: 500},
			interview.MismatchTooSlow,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			err := interview.QualifyRoute(profile, testCase.need)
			if err == nil {
				t.Fatal("an incompatible route qualified")
			}
			var mismatch *interview.CapabilityMismatch
			if !errors.As(err, &mismatch) {
				t.Fatalf("the refusal is not a typed mismatch: %v", err)
			}
			if mismatch.Reason != testCase.want {
				t.Fatalf("reason = %q, want %q", mismatch.Reason, testCase.want)
			}
			// The route is named on every one of them, because a deployment
			// with three routes gets one of these and has to know which.
			if mismatch.RouteID != "interviewer-primary" {
				t.Fatalf("route = %q", mismatch.RouteID)
			}
			if mismatch.Error() == "" {
				t.Fatal("the mismatch renders as nothing")
			}
		})
	}
}

func TestAProfileMustSayWhetherItReportsUsage(t *testing.T) {
	// Usage reporting is a core feature rather than a nice-to-have, because a
	// route that does not report leaves every interview it runs unaccounted
	// for, and the cost measurement quietly becomes a floor nobody labelled.
	//
	// Unstated is refused rather than assumed either way: assuming it reports
	// makes the gap invisible, and assuming it does not disables accounting a
	// deployment may actually have.
	profile := qualifiedProfile()
	delete(profile.Features, interview.FeatureUsageReporting)

	if err := interview.VerifyProfile(profile); err == nil {
		t.Fatal("a profile silent about usage reporting was accepted")
	}
}

func TestALocalRouteMustStateWhatItNeedsToRun(t *testing.T) {
	// A local model that needs more memory than the box has does not fail at
	// configuration time, it fails at the moment a candidate is waiting. The
	// requirement is stated so a deployment can be checked before that.
	profile := qualifiedProfile()
	profile.Provider = "local"
	profile.LocalCapacity = interview.LocalCapacity{}

	if err := interview.VerifyProfile(profile); err == nil {
		t.Fatal("a local route with no stated capacity was accepted")
	}

	profile.LocalCapacity = interview.LocalCapacity{
		AcceleratorMemoryGB: 24, ConcurrentSessions: 2,
	}
	if err := interview.VerifyProfile(profile); err != nil {
		t.Fatalf("a local route stating its needs was refused: %v", err)
	}
}

func TestACloudRouteStatingLocalCapacityIsRefused(t *testing.T) {
	// Not pedantry. A profile that carries both reads as a route somebody can
	// run either way, and a deployment would size a box for a model that never
	// runs on it while sending candidate audio to a third party.
	profile := qualifiedProfile()
	profile.LocalCapacity = interview.LocalCapacity{AcceleratorMemoryGB: 24}

	if err := interview.VerifyProfile(profile); err == nil {
		t.Fatal("a cloud route claiming local hardware needs was accepted")
	}
}

func TestAProfileMustNameItsProviderSeparatelyFromItsRoute(t *testing.T) {
	// The route id is ours and the provider is theirs. Two routes can run the
	// same provider and one route's provider can change underneath it, which
	// is exactly the drift the model revision exists to catch: without the
	// provider named, a revision string alone cannot say whose it is.
	profile := qualifiedProfile()
	profile.Provider = ""

	if err := interview.VerifyProfile(profile); err == nil {
		t.Fatal("a profile with no provider was accepted")
	}
}

func TestARevisionThatMovedUnderneathTheProfileIsRefused(t *testing.T) {
	// The silent provider change. A profile qualified against one revision and
	// running another is a route nobody has measured, wearing the approval of
	// one that was.
	profile := qualifiedProfile()

	if err := interview.CheckRevision(profile, "claude-x-20260101"); err != nil {
		t.Fatalf("the qualified revision was refused: %v", err)
	}

	err := interview.CheckRevision(profile, "claude-x-20260401")
	if err == nil {
		t.Fatal("a route running an unqualified revision was accepted")
	}
	var mismatch *interview.CapabilityMismatch
	if !errors.As(err, &mismatch) {
		t.Fatalf("revision drift is not a typed mismatch: %v", err)
	}
	if mismatch.Reason != interview.MismatchRevisionDrift {
		t.Fatalf("reason = %q", mismatch.Reason)
	}
}
