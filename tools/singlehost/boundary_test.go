package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ADR-0031: the Next server presents and holds nothing, and in production the
// network makes that so rather than trusting the code to keep it. The web
// container is on one network, shared with Caddy alone and with no route out,
// so a server-side fetch to the API, the database or anywhere on the internet
// fails rather than quietly working. apps/web/src/server-boundary.test.ts is
// the other half: it keeps the code from trying.

func TestTheWebIsOnTheEdgeNetworkAlone(t *testing.T) {
	t.Parallel()

	web := loadProduction(t).Services["web"]
	if !slices.Equal(web.Networks, []string{edgeNetwork}) {
		t.Fatalf("web is on %v, want only %q", web.Networks, edgeNetwork)
	}
}

func TestCaddyReachesTheWebAndEverythingElse(t *testing.T) {
	t.Parallel()

	caddy := loadProduction(t).Services["caddy"]
	for _, want := range []string{"default", edgeNetwork} {
		if !slices.Contains(caddy.Networks, want) {
			t.Errorf("caddy is on %v, and needs %q", caddy.Networks, want)
		}
	}
}

func TestNothingButCaddyJoinsTheWebOnTheEdge(t *testing.T) {
	t.Parallel()

	for name, service := range loadProduction(t).Services {
		if name == "caddy" || name == "web" {
			continue
		}
		if slices.Contains(service.Networks, edgeNetwork) {
			t.Errorf("%s joins %q, where it could reach the web and the web could reach it", name, edgeNetwork)
		}
	}
}

// Internal: Docker gives the network no gateway, so the web has no way out.
// It needs none: fonts are fetched at build, telemetry is off and no page
// loads a remote image.
func TestTheEdgeNetworkHasNoRouteOut(t *testing.T) {
	t.Parallel()

	network, ok := loadProduction(t).Networks[edgeNetwork]
	if !ok {
		t.Fatalf("the compose file does not declare the %q network", edgeNetwork)
	}
	if !network.Internal {
		t.Fatalf("the %q network is not internal, so the web could reach the internet", edgeNetwork)
	}
}

// HSTS is set once, at the edge, for the whole name: pages and /api alike.
// The Next server does not set it, because over plain HTTP in development it
// means nothing and a page-level header would miss the API.
func TestTheEdgeSetsTransportSecurity(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join(repoRoot, singleHostDir, "Caddyfile"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `Strict-Transport-Security "max-age=31536000"`) {
		t.Fatal("the Caddyfile does not set Strict-Transport-Security for a year")
	}
}
