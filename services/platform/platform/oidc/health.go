package oidc

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Whether a provider would actually work, rather than whether somebody typed
// its credentials into the configuration.
//
// The sign-in screen is the one place a person has no way to recover. A button
// that fails at the provider looks like the product is broken, and a candidate
// who clicks it has no idea whether their account exists, whether they are
// signed in, or what to try instead. Offering only providers that answer is
// worth a probe.

// probeTimeout bounds one check.
//
// Short on purpose: this runs while somebody is waiting to see whether they can
// sign in at all. A provider that has not answered in two seconds is not one to
// put a button in front of them for, whatever it is doing.
const probeTimeout = 2 * time.Second

// Health answers whether a provider's endpoint is reachable, cached.
//
// Cached because the sign-in screen is the busiest unauthenticated page in the
// product. Probing Google on every load would add their latency to every render
// of ours, and would look like exactly the traffic they are entitled to rate
// limit.
type Health struct {
	ttl    time.Duration
	client *http.Client

	mu      sync.Mutex
	answers map[string]answer
}

type answer struct {
	healthy bool
	at      time.Time
}

// NewHealth builds a checker whose answers expire after ttl.
func NewHealth(ttl time.Duration) *Health {
	return &Health{
		ttl:     ttl,
		client:  &http.Client{Timeout: probeTimeout},
		answers: map[string]answer{},
	}
}

// Healthy reports whether the endpoint answered recently enough to offer.
//
// Any answer counts, including a refusal. An authorize endpoint asked without
// parameters replies 400 or redirects, and both mean it is there; treating a
// 4xx as unhealthy would hide every provider, which is the opposite of what
// this is for. Only a server error or no answer at all is a failure.
func (h *Health) Healthy(ctx context.Context, endpoint string) bool {
	if endpoint == "" {
		return false
	}

	h.mu.Lock()
	cached, found := h.answers[endpoint]
	h.mu.Unlock()
	if found && time.Since(cached.at) < h.ttl {
		return cached.healthy
	}

	healthy := h.probe(ctx, endpoint)

	h.mu.Lock()
	h.answers[endpoint] = answer{healthy: healthy, at: time.Now()}
	h.mu.Unlock()
	return healthy
}

// probe asks the endpoint whether it is there.
//
// GET rather than HEAD: authorization endpoints are not required to implement
// HEAD, and a 405 from one that does not would read as an outage. The response
// body is discarded unread, so the cost is a round trip rather than a download.
//
// Redirects are not followed. A provider answering 302 has answered, and
// following it would mean probing wherever it points, which is not the endpoint
// whose health was asked about.
func (h *Health) probe(ctx context.Context, endpoint string) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false
	}

	client := *h.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer func() { _ = response.Body.Close() }()

	return response.StatusCode < http.StatusInternalServerError
}

// Usable reports whether signing in through this provider would actually work.
//
// Reachability is not the question a sign-in button is asking. A deployment can
// have every endpoint answering and a client the provider has never heard of:
// a placeholder left in an environment file, a client deleted from the
// provider's console, a secret rotated without the deployment following. The
// authorize endpoint belongs to the provider and answers whatever is
// configured here, so a reachability check says yes, and the person is sent to
// Google, signs in, and is shown "Access blocked: the OAuth client was not
// found". They have then handed over their credentials to learn that this
// product is misconfigured.
//
// RFC 6749 section 5.2 makes the difference checkable without a person in the
// loop: a token endpoint answers `invalid_client` when it does not accept the
// credentials, and something else, normally `invalid_grant`, when it accepts
// them and dislikes the rest of the request. So a deliberately doomed exchange
// separates the two, and the answer is cached like every other.
func (h *Health) Usable(ctx context.Context, config Config) bool {
	if !config.Configured() {
		return false
	}
	for _, endpoint := range []string{
		config.AuthorizeURL, config.TokenURL, config.UserInfoURL,
	} {
		if !h.Healthy(ctx, endpoint) {
			return false
		}
	}
	return h.accepted(ctx, config)
}

// accepted asks the token endpoint whether it knows this client.
func (h *Health) accepted(ctx context.Context, config Config) bool {
	// Keyed by the credential as well as the endpoint, so rotating a secret is
	// a different question rather than a cached answer about the old one. The
	// key never leaves this process.
	key := "credentials\x00" + config.TokenURL + "\x00" + config.ClientID + "\x00" + config.ClientSecret

	h.mu.Lock()
	cached, found := h.answers[key]
	h.mu.Unlock()
	if found && time.Since(cached.at) < h.ttl {
		return cached.healthy
	}

	accepted := h.exchange(ctx, config)

	h.mu.Lock()
	h.answers[key] = answer{healthy: accepted, at: time.Now()}
	h.mu.Unlock()
	return accepted
}

// exchange spends one deliberately invalid authorization code.
//
// The code cannot succeed, which is the point: the only thing being read is
// whether the provider objected to the client or to the code. A provider that
// cannot be reached, or that fails outright, is treated as not accepting,
// because the endpoint check above has already passed and this failing on top
// of that is not a state to offer a button for.
func (h *Health) exchange(ctx context.Context, config Config) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {"prepeet-configuration-probe"},
		"client_id":     {config.ClientID},
		"client_secret": {config.ClientSecret},
		"redirect_uri":  {config.RedirectURI},
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, config.TokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	response, err := h.client.Do(request)
	if err != nil {
		return false
	}
	defer func() { _ = response.Body.Close() }()

	// Bounded, because this is an error body from somewhere else and the only
	// thing wanted from it is one short field.
	body, err := io.ReadAll(io.LimitReader(response.Body, 8<<10))
	if err != nil {
		return false
	}

	// Only an explicit `invalid_client` hides a provider, and anything else at
	// all, including a body this cannot parse, leaves it offered.
	//
	// The asymmetry is deliberate. `invalid_client` is the one thing RFC 6749
	// defines for "I do not accept these credentials", so it is the one thing
	// worth acting on; treating every unfamiliar answer as a rejection would
	// hide working providers whenever one of them phrased something in a way
	// this did not expect, and hiding the only way into somebody's account is
	// a worse failure than showing a button that then explains itself.
	var answered struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &answered); err != nil {
		return true
	}
	return answered.Error != "invalid_client"
}
