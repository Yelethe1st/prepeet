package catalog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
)

// The service over the registry: what it caches, what it does not, and
// what it refuses to serve.
//
// The cache is keyed by digest, which is what makes it safe to never
// invalidate: a newly published catalogue has a new digest and misses by
// construction. A published catalogue that does not parse is surfaced
// rather than served empty, because an empty catalogue offers the wizard
// nothing and says nothing about why.

type fakeSource struct {
	body   json.RawMessage
	digest string
	err    error
	reads  int
	tenant string

	// byDigest is what the registry holds under each digest, which is what
	// a session's pinned read asks for.
	byDigest map[string]json.RawMessage
}

func (f *fakeSource) ResolveBody(_ context.Context, _, tenantID string) (json.RawMessage, string, error) {
	f.reads++
	f.tenant = tenantID
	return f.body, f.digest, f.err
}

func (f *fakeSource) BodyByDigest(_ context.Context, digest, tenantID string) (json.RawMessage, error) {
	f.reads++
	f.tenant = tenantID
	if f.err != nil {
		return nil, f.err
	}
	found, ok := f.byDigest[digest]
	if !ok {
		return nil, errors.New("no artifact at that digest")
	}
	return found, nil
}

// ICT-02: a session reads the catalogue it was composed against.
//
// Catalogue answers what is published now, which is right for the wizard
// and wrong for a session already in flight: a role edited mid-campaign
// would brief later candidates differently while every session's bundle
// asserted identical configuration. ByDigest is the session's read.
func TestAPinnedCatalogueIsTheOneComposedAgainst(t *testing.T) {
	ctx := context.Background()
	edited := json.RawMessage(strings.Replace(body, "Senior Backend Engineer", "Staff Engineer", 1))
	if bytes.Equal(edited, json.RawMessage(body)) {
		t.Fatal("the fixture no longer contains the title this test edits")
	}
	source := &fakeSource{
		body: edited, digest: "sha256:current",
		byDigest: map[string]json.RawMessage{
			"sha256:composed": json.RawMessage(body),
			"sha256:current":  edited,
		},
	}
	service := catalog.NewService(source)

	pinned, err := service.ByDigest(ctx, "sha256:composed", "tn_1")
	if err != nil {
		t.Fatalf("reading the pinned catalogue: %v", err)
	}
	current, err := service.Catalogue(ctx, "tn_1")
	if err != nil {
		t.Fatalf("reading the current catalogue: %v", err)
	}

	// The point of the whole ticket: the two disagree, and the session's
	// read is the one it was composed against.
	if titleOf(t, pinned, "rl_swe") == titleOf(t, current, "rl_swe") {
		t.Fatal("the fixture did not actually change the role, so this proves nothing")
	}
	if got := titleOf(t, pinned, "rl_swe"); got != "Senior Backend Engineer" {
		t.Fatalf("the pinned catalogue reads %q, want the composed title", got)
	}
}

func TestAPinnedCatalogueTheRegistryNoLongerHoldsIsSurfaced(t *testing.T) {
	// Never a silent fall back to the current catalogue: a session whose
	// pin cannot be resolved has to say so, because answering with today's
	// content is exactly the drift the pin exists to prevent.
	service := catalog.NewService(&fakeSource{
		body: json.RawMessage(body), digest: "sha256:current",
		byDigest: map[string]json.RawMessage{"sha256:current": json.RawMessage(body)},
	})
	if _, err := service.ByDigest(context.Background(), "sha256:gone", "tn_1"); err == nil {
		t.Fatal("an unresolvable pin was answered rather than surfaced")
	}
}

// titleOf reads one role's title, failing the test when the role is absent.
func titleOf(t *testing.T, catalogue catalog.Catalogue, roleID string) string {
	t.Helper()
	for _, role := range catalogue.Roles {
		if role.ID == roleID {
			return role.Title
		}
	}
	t.Fatalf("the catalogue has no role %q", roleID)
	return ""
}

func TestTheCatalogueIsParsedOncePerDigest(t *testing.T) {
	ctx := context.Background()
	source := &fakeSource{body: json.RawMessage(body), digest: "sha256:one"}
	service := catalog.NewService(source)

	first, err := service.Catalogue(ctx, "")
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	if len(first.Roles) == 0 {
		t.Fatal("the catalogue served no roles")
	}

	// A second ask still resolves (the registry is the authority on which
	// digest is current) but does not re-parse.
	if _, err := service.Catalogue(ctx, ""); err != nil {
		t.Fatalf("second: %v", err)
	}
	if source.reads != 2 {
		t.Fatalf("%d registry reads for two asks", source.reads)
	}

	// A newly published catalogue has a new digest and misses the cache,
	// which is how a publication reaches the wizard without invalidation.
	source.digest = "sha256:two"
	if _, err := service.Catalogue(ctx, ""); err != nil {
		t.Fatalf("after publication: %v", err)
	}
}

func TestTheTenantsOwnViewIsAskedFor(t *testing.T) {
	source := &fakeSource{body: json.RawMessage(body), digest: "sha256:one"}
	service := catalog.NewService(source)

	if _, err := service.Catalogue(context.Background(), "tn_1"); err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	if source.tenant != "tn_1" {
		t.Fatalf("the registry was asked for %q", source.tenant)
	}
}

func TestAnUnresolvableOrIncoherentCatalogueIsSurfaced(t *testing.T) {
	ctx := context.Background()

	missing := catalog.NewService(&fakeSource{err: errors.New("no such artifact")})
	if _, err := missing.Catalogue(ctx, ""); err == nil {
		t.Fatal("an unresolvable catalogue was served")
	}

	// A published document that does not parse is a publication bug, and
	// serving an empty catalogue instead would hide it.
	broken := catalog.NewService(&fakeSource{
		body: json.RawMessage(`{"disciplines":[],"shapes":[{"id":"s","name":"S",` +
			`"description":"d","minutes":[15]}],"personas":[],"roles":[{"id":"r",` +
			`"discipline":"ghost","title":"T","organisation":"O","competencies":[],` +
			`"shapes":["s"]}]}`),
		digest: "sha256:broken",
	})
	if _, err := broken.Catalogue(ctx, ""); err == nil {
		t.Fatal("an incoherent catalogue was served as if it were fine")
	}
}

func TestCompetencyIDIsAStableSlug(t *testing.T) {
	// Evidence links to competencies by this identifier, so the same name
	// must always produce the same one, and two names that differ only in
	// punctuation must not collide silently with something else.
	for name, want := range map[string]string{
		"Systems design":                "systems-design",
		"Debugging & incident response": "debugging-incident-response",
		"  Leading   teams  ":           "leading-teams",
		"Clinical Reasoning":            "clinical-reasoning",
		"C++ fluency":                   "c-fluency",
		"":                              "",
	} {
		if got := catalog.CompetencyID(name); got != want {
			t.Fatalf("CompetencyID(%q) = %q, want %q", name, got, want)
		}
	}
	// Stable across calls, which is what makes stored evidence resolvable.
	if catalog.CompetencyID("Systems design") != catalog.CompetencyID("systems design") {
		t.Fatal("the same words produced two identifiers")
	}
}
