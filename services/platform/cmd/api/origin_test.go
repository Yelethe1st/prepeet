package main

import "testing"

/*
Reducing a configured base URL to the origin a browser sends.

An Origin header is scheme, host and port and never a path, so comparing it
against a base URL that carries one would refuse every write on a deployment
whose application sits under a path. The value is the same one emailed links are
built from, so there is one answer to where this deployment lives.
*/

func TestTheOriginIsTheSchemeAndHostAndNothingElse(t *testing.T) {
	for _, given := range []struct {
		baseURL string
		want    string
	}{
		{"https://app.prepeet.com", "https://app.prepeet.com"},
		{"https://app.prepeet.com/", "https://app.prepeet.com"},
		{"https://app.prepeet.com/practice", "https://app.prepeet.com"},
		{"http://localhost:3000", "http://localhost:3000"},
		{"  https://app.prepeet.com  ", "https://app.prepeet.com"},
	} {
		if got := originOf(given.baseURL); got != given.want {
			t.Errorf("originOf(%q) = %q, want %q", given.baseURL, got, given.want)
		}
	}
}

func TestAnUnusableBaseURLDisablesTheCheckRatherThanRefusingEverything(t *testing.T) {
	// A mistyped URL must not take the deployment down. The check is off and
	// the misconfiguration is visible in what the process serves, which is a
	// better failure than every write returning 403.
	for _, given := range []string{"", "   ", "app.prepeet.com", "/practice", "::::"} {
		if got := originOf(given); got != "" {
			t.Errorf("originOf(%q) = %q, want empty", given, got)
		}
	}
}
