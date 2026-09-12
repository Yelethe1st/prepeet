package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/platform/oidc"
)

// A provider that does not answer is not offered.
//
// The sign-in screen is the one place a person has no way to recover: a button
// that fails at the provider looks like the product is broken, and they have no
// idea whether their account exists or whether they are now signed in.
func TestAnUnhealthyProviderIsNotOffered(t *testing.T) {
	t.Parallel()

	reachable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer reachable.Close()
	unreachable := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadAddress := unreachable.URL
	unreachable.Close()

	adapter := identityAdapter{
		service: identity.NewService(nil, time.Now).
			WithOAuth(nil, map[string]identity.Provider{
				"google":    stubProvider{},
				"microsoft": stubProvider{},
			}),
		health: oidc.NewHealth(time.Minute),
		clients: map[string]oidc.Config{
			"google":    probeClient(reachable.URL, reachable.URL, reachable.URL),
			"microsoft": probeClient(deadAddress, reachable.URL, reachable.URL),
		},
	}

	offered := adapter.AvailableOAuthProviders(context.Background())

	if len(offered) != 1 || offered[0] != "google" {
		t.Fatalf("want google alone, got %v", offered)
	}
}

// With no checker wired, configuration is the answer. That is the honest
// default for a deployment that has not asked for probing.
func TestWithoutAHealthCheckerEveryConfiguredProviderIsOffered(t *testing.T) {
	t.Parallel()

	adapter := identityAdapter{
		service: identity.NewService(nil, time.Now).
			WithOAuth(nil, map[string]identity.Provider{"google": stubProvider{}}),
	}

	if offered := adapter.AvailableOAuthProviders(context.Background()); len(offered) != 1 {
		t.Fatalf("want the configured provider, got %v", offered)
	}
}

// Every endpoint the flow needs, not just the first one it touches.
//
// A deployment can be half configured: the authorize URL left at its default,
// which is the provider's real one and answers, and the token or userinfo URL
// pointing somewhere that does not exist. Probing the authorize endpoint alone
// declared that provider healthy, so the button was offered, and pressing it
// sent somebody to Google, had them approve the application, and failed on the
// way back with their credentials already handed over.
func TestAProviderIsOfferedOnlyWhenEveryEndpointAnswers(t *testing.T) {
	t.Parallel()

	reachable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer reachable.Close()
	// A token endpoint that knows this client and refuses the probe's
	// deliberately invalid code, which is what a working provider does.
	accepting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}))
	defer accepting.Close()
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadAddress := closed.URL
	closed.Close()

	adapter := identityAdapter{
		service: identity.NewService(nil, time.Now).
			WithOAuth(nil, map[string]identity.Provider{
				"google":    stubProvider{},
				"microsoft": stubProvider{},
			}),
		health: oidc.NewHealth(time.Minute),
		clients: map[string]oidc.Config{
			// Authorize answers, token does not: exactly the half-configured
			// shape, and not offerable.
			"google": probeClient(reachable.URL, deadAddress, reachable.URL),
			// Every endpoint answers, and the token endpoint accepts the
			// credentials, objecting to the code instead.
			"microsoft": probeClient(reachable.URL, accepting.URL, reachable.URL),
		},
	}

	offered := adapter.AvailableOAuthProviders(context.Background())

	if len(offered) != 1 || offered[0] != "microsoft" {
		t.Fatalf("want microsoft alone, got %v", offered)
	}
}

// A provider with no endpoints recorded is not offered.
//
// That is what a provider missing a credential looks like by the time it
// reaches here: oauthClients skips anything not fully configured, so an
// empty list means "not set up" and must not read as "nothing to check".
func TestAProviderWithNoEndpointsRecordedIsNotOffered(t *testing.T) {
	t.Parallel()

	adapter := identityAdapter{
		service: identity.NewService(nil, time.Now).
			WithOAuth(nil, map[string]identity.Provider{"google": stubProvider{}}),
		health:  oidc.NewHealth(time.Minute),
		clients: map[string]oidc.Config{},
	}

	if offered := adapter.AvailableOAuthProviders(context.Background()); len(offered) != 0 {
		t.Fatalf("want nothing offered, got %v", offered)
	}
}

// probeClient is a fully configured provider pointed at the given endpoints.
func probeClient(authorize, token, userinfo string) oidc.Config {
	return oidc.Config{
		ClientID: "client", ClientSecret: "secret",
		AuthorizeURL: authorize, TokenURL: token, UserInfoURL: userinfo,
		RedirectURI: "http://localhost:3000/callback",
	}
}

type stubProvider struct{}

func (stubProvider) AuthorizationURL(string, string) string { return "https://example.test" }

func (stubProvider) Exchange(context.Context, string, string) (identity.ProviderIdentity, error) {
	return identity.ProviderIdentity{}, nil
}
