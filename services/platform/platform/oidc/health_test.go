package oidc_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/platform/oidc"
)

// A provider is offered when signing in through it would work, not merely when
// somebody typed its credentials into the configuration.
//
// The distinction matters on the one screen where a person has no way to
// recover: a button that fails at the provider looks like the product is
// broken, and the candidate has no idea whether their account exists.

func TestAReachableProviderIsHealthy(t *testing.T) {
	t.Parallel()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer provider.Close()

	if !oidc.NewHealth(time.Minute).Healthy(context.Background(), provider.URL) {
		t.Fatal("a provider that answers was reported unhealthy")
	}
}

func TestAnUnreachableProviderIsNotOffered(t *testing.T) {
	t.Parallel()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	address := provider.URL
	provider.Close() // nothing is listening now

	if oidc.NewHealth(time.Minute).Healthy(context.Background(), address) {
		t.Fatal("a provider nothing is listening on was offered")
	}
}

func TestAProviderAnsweringAServerErrorIsNotOffered(t *testing.T) {
	t.Parallel()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer provider.Close()

	if oidc.NewHealth(time.Minute).Healthy(context.Background(), provider.URL) {
		t.Fatal("a provider answering 500 was offered")
	}
}

func TestAnAuthorizeEndpointRefusingABareProbeIsStillHealthy(t *testing.T) {
	t.Parallel()
	// An authorize endpoint asked without parameters answers 400 or a redirect,
	// and both mean it is there. Treating a 4xx as unhealthy would hide every
	// provider, which is the opposite of the failure this guards.
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer provider.Close()

	if !oidc.NewHealth(time.Minute).Healthy(context.Background(), provider.URL) {
		t.Fatal("a provider that answered at all was reported unhealthy")
	}
}

func TestTheAnswerIsCachedRatherThanProbedPerRequest(t *testing.T) {
	t.Parallel()
	var probes atomic.Int64
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		probes.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer provider.Close()

	health := oidc.NewHealth(time.Minute)
	for range 5 {
		health.Healthy(context.Background(), provider.URL)
	}

	// The sign-in screen is the busiest unauthenticated page in the product.
	// Probing Google on every load would add their latency to ours and would
	// look like traffic they are entitled to rate limit.
	if probes.Load() != 1 {
		t.Fatalf("the provider was probed %d times for five questions", probes.Load())
	}
}

func TestAStaleAnswerIsProbedAgain(t *testing.T) {
	t.Parallel()
	var probes atomic.Int64
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		probes.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer provider.Close()

	// A cache with no expiry would keep offering a provider that went down an
	// hour ago, which is the same failure the check was added to prevent.
	health := oidc.NewHealth(time.Nanosecond)
	health.Healthy(context.Background(), provider.URL)
	time.Sleep(time.Millisecond)
	health.Healthy(context.Background(), provider.URL)

	if probes.Load() < 2 {
		t.Fatalf("an expired answer was reused: %d probes", probes.Load())
	}
}

// Reachable is not the same as usable, and the difference is what a person
// sees when they press the button.
//
// A deployment can have every endpoint answering and a client id that the
// provider has never heard of: the placeholder left in a local environment
// file, a client deleted from the provider's console, a secret rotated
// without the deployment following. The authorize endpoint is Google's own
// and answers whatever is configured here, so reachability says yes and the
// person is sent to Google, signed in, and shown "Access blocked: the OAuth
// client was not found".
//
// RFC 6749 section 5.2 makes this checkable without a person in the loop. A
// token endpoint answers `invalid_client` when it does not accept the
// credentials, and something else, normally `invalid_grant`, when it accepts
// them and dislikes the rest of the request. So a deliberately doomed
// exchange separates "wrong credentials" from "everything else".
func TestAProviderWhoseCredentialsAreRejectedIsNotUsable(t *testing.T) {
	t.Parallel()

	answering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer answering.Close()
	rejects := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
	}))
	defer rejects.Close()

	health := oidc.NewHealth(time.Minute)

	usable := health.Usable(context.Background(), oidc.Config{
		ClientID: "local-dev-client", ClientSecret: "local-dev-secret",
		AuthorizeURL: answering.URL, TokenURL: rejects.URL,
		UserInfoURL: answering.URL, RedirectURI: "http://localhost:3000/callback",
	})

	if usable {
		t.Fatal("a provider that rejects these credentials was offered anyway")
	}
}

// The other side of the same probe. Credentials the provider accepts produce a
// complaint about the code rather than about the client, and that provider is
// offered.
func TestAProviderThatAcceptsTheCredentialsIsUsable(t *testing.T) {
	t.Parallel()

	answering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer answering.Close()
	accepts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}))
	defer accepts.Close()

	health := oidc.NewHealth(time.Minute)

	usable := health.Usable(context.Background(), oidc.Config{
		ClientID: "real-client", ClientSecret: "real-secret",
		AuthorizeURL: answering.URL, TokenURL: accepts.URL,
		UserInfoURL: answering.URL, RedirectURI: "http://localhost:3000/callback",
	})

	if !usable {
		t.Fatal("a provider whose credentials were accepted was hidden")
	}
}

// An endpoint that is simply not there fails before the credentials are
// considered at all.
func TestAProviderWithADeadEndpointIsNotUsable(t *testing.T) {
	t.Parallel()

	answering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer answering.Close()
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	dead := closed.URL
	closed.Close()

	health := oidc.NewHealth(time.Minute)

	usable := health.Usable(context.Background(), oidc.Config{
		ClientID: "real-client", ClientSecret: "real-secret",
		AuthorizeURL: answering.URL, TokenURL: answering.URL,
		UserInfoURL: dead, RedirectURI: "http://localhost:3000/callback",
	})

	if usable {
		t.Fatal("a provider whose userinfo endpoint is gone was offered")
	}
}

// The probe costs one exchange per provider per interval, not one per person
// arriving at the sign-in screen.
func TestTheCredentialProbeIsCachedLikeEveryOtherAnswer(t *testing.T) {
	t.Parallel()

	var exchanges int32
	answering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer answering.Close()
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only the exchange is counted. The endpoint also receives the
		// reachability probe, which is a GET and is cached separately.
		if r.Method == http.MethodPost {
			atomic.AddInt32(&exchanges, 1)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}))
	defer token.Close()

	health := oidc.NewHealth(time.Minute)
	config := oidc.Config{
		ClientID: "real-client", ClientSecret: "real-secret",
		AuthorizeURL: answering.URL, TokenURL: token.URL,
		UserInfoURL: answering.URL, RedirectURI: "http://localhost:3000/callback",
	}

	for range 5 {
		if !health.Usable(context.Background(), config) {
			t.Fatal("the provider stopped being usable between identical checks")
		}
	}

	if got := atomic.LoadInt32(&exchanges); got != 1 {
		t.Fatalf("the token endpoint was asked %d times, want 1", got)
	}
}

// An answer this cannot read leaves the provider offered.
//
// The asymmetry is the decision: `invalid_client` is the one signal RFC 6749
// defines for credentials a provider will not accept, so it is the one signal
// acted on. Treating everything unfamiliar as a rejection would hide a working
// provider the first time one phrased an error in an unexpected way, and
// hiding the only way into an account is worse than a button that explains
// itself.
func TestAnUnreadableTokenAnswerLeavesTheProviderOffered(t *testing.T) {
	t.Parallel()

	answering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer answering.Close()
	odd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("something that is not json"))
	}))
	defer odd.Close()

	health := oidc.NewHealth(time.Minute)

	usable := health.Usable(context.Background(), oidc.Config{
		ClientID: "real-client", ClientSecret: "real-secret",
		AuthorizeURL: answering.URL, TokenURL: odd.URL,
		UserInfoURL: answering.URL, RedirectURI: "http://localhost:3000/callback",
	})

	if !usable {
		t.Fatal("an unfamiliar answer hid a provider whose credentials were never refused")
	}
}
