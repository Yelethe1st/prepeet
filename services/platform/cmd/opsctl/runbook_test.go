package main

import (
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"strings"
	"testing"
)

// The readiness check's refusals, without a database.
//
// What matters about this command is what it will not do. Every prerequisite
// it reports is somebody's decision, and the failure it exists to prevent is
// somebody reading a green line that a tool produced for itself.

func TestAnAvailableCredentialIsNotAProviderSelection(t *testing.T) {
	// The specific confusion this wording exists for. An API key sitting in an
	// environment is the thing somebody reaches for, and choosing a route
	// commits cost and data processing under terms that have to be signed. The
	// refusal says so rather than reporting a bare "unset".
	detail := routeDetail("", "")

	if !strings.Contains(detail, "not a provider selection") {
		t.Fatalf("the refusal does not say what a key is not: %q", detail)
	}
	for _, must := range []string{"PREPEET_LLM_PROVIDER", "PREPEET_LLM_MODEL"} {
		if !strings.Contains(detail, must) {
			t.Errorf("the refusal does not name %s", must)
		}
	}
}

func TestHalfASelectionIsNotASelection(t *testing.T) {
	// A provider with no model, or a model with no provider, is a deployment
	// somebody started configuring and stopped. Reporting either as ready
	// would fail later, with a candidate waiting.
	if strings.Contains(routeDetail("openai", ""), "provider \"openai\", model") {
		t.Fatal("a provider with no model read as a selection")
	}
	if !strings.Contains(routeDetail("", "gpt-x"), "PREPEET_LLM_PROVIDER is not") {
		t.Fatalf("a model with no provider: %q", routeDetail("", "gpt-x"))
	}
}

func TestAMissingProfileSaysWhatGoesUncheckedWithoutIt(t *testing.T) {
	detail := profileDetail("")

	if !strings.Contains(detail, "unchecked") {
		t.Fatalf("the refusal does not say what is lost: %q", detail)
	}
}

func TestAProfileThatDoesNotVerifyIsNotAcceptedAsOne(t *testing.T) {
	// A file that exists is not a profile. One that decodes and fails
	// verification is the more dangerous case, because a deployment would
	// otherwise see a path in the output and read it as configured.
	path := writeTemp(t, `{"profile_version":"capability-profile-1","route_id":"r"}`)

	detail := profileDetail(path)

	if !strings.Contains(detail, "not usable") {
		t.Fatalf("an unverifiable profile was accepted: %q", detail)
	}
}

func TestAProfileThatIsNotJsonSaysSoRatherThanBeingSilent(t *testing.T) {
	path := writeTemp(t, `not json at all`)

	detail := profileDetail(path)

	if !strings.Contains(detail, "does not decode") {
		t.Fatalf("detail = %q", detail)
	}
}

func writeTemp(t *testing.T, body string) string {
	t.Helper()
	path := t.TempDir() + "/profile.json"
	if err := writeFile(path, body); err != nil {
		t.Fatalf("writing: %v", err)
	}
	return path
}

func TestAMissingQualificationRecordSaysWhatGoesUndemonstrated(t *testing.T) {
	detail := qualificationDetail("", "claude-sonnet-5")

	if !strings.Contains(detail, "injection") || !strings.Contains(detail, "qualify") {
		t.Fatalf("the refusal neither says what is lost nor how to get it: %q", detail)
	}
	if qualificationVerified("", "claude-sonnet-5") {
		t.Fatal("no record verified as one")
	}
}

func TestARecordMissingOneCheckDoesNotQualifyTheRoute(t *testing.T) {
	// Nine of ten is a route where somebody decided which guarantee mattered
	// less, and the record would not say which.
	path := writeTemp(t, `{"route_id":"r","mode":"practice","language":"en","model_revision":"m",
		"demonstrated":{"grounded_extraction_and_citation":true}}`)

	if qualificationVerified(path, "m") {
		t.Fatal("a partial record qualified the route")
	}
	if !strings.Contains(qualificationDetail(path, "m"), "does not qualify") {
		t.Fatalf("detail = %q", qualificationDetail(path, "m"))
	}
}

func TestARecordForAnotherRevisionIsNotThisRoutes(t *testing.T) {
	// The provider aliased the model under the same name, or somebody
	// pointed the deployment at a record written for a different one.
	body := `{"route_id":"r","mode":"practice","language":"en","model_revision":"m-old","demonstrated":{`
	for i, check := range interview.QualificationChecks() {
		if i > 0 {
			body += ","
		}
		body += `"` + check + `":true`
	}
	body += `}}`
	path := writeTemp(t, body)

	if qualificationVerified(path, "m-new") {
		t.Fatal("a record for another revision qualified this one")
	}
	if !strings.Contains(qualificationDetail(path, "m-new"), "revision") {
		t.Fatalf("detail = %q", qualificationDetail(path, "m-new"))
	}
	if !qualificationVerified(path, "m-old") {
		t.Fatal("the record does not qualify the revision it was written for")
	}
}
