package main

import (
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
