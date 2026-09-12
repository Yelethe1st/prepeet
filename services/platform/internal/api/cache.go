package api

// The cacheability values the contract declares.
//
// Named here rather than typed at each call site so that the value a handler
// sends and the value the contract promises are the same string, and so the
// test that compares the two has something to compare against.
//
// Every value in this file comes from the caching conventions in ADR-0004.
const (
	// NoStore is for anything derived from a person's own data: a session, a
	// profile, an evaluation. It must not be written to disk by an
	// intermediary, and a failure must not be cached either, because a cached
	// failure outlives the thing that caused it.
	NoStore = "no-store"

	// PublicShort is for what the deployment tells everyone: the sign-in
	// provider list, and the catalogue when it lands. ADR-0004's rule for
	// server-provided data that is the same for every caller, where removing
	// the request beats serving it faster.
	//
	// Sixty seconds, chosen against the thing it can be wrong about. A
	// provider that stops answering is dropped from the list within the
	// health checker's five minutes, and this adds at most one more to how
	// long a browser keeps offering it. A minute of a button that fails at
	// the provider is the cost; a round trip on every visit to the sign-in
	// screen, before anybody can see which options they have, is what it buys.
	//
	// Public rather than private, because the answer contains nothing about
	// the caller. It is the same bytes for a signed-out stranger as for
	// anybody else, which is the test for whether a shared cache may hold it.
	PublicShort = "public, max-age=60"
)
