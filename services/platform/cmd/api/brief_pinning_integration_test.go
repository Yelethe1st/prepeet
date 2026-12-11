//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-02: the interviewer is briefed with what the session was composed
// against, not with what is published when the agent asks.
//
// The plan was already pinned by digest. Persona and role were looked up in
// the catalogue's current head beside it, so editing a role while a campaign
// was open briefed later candidates differently while every session's bundle
// asserted identical configuration: candidates on one campaign interviewed
// to different briefs under one pinned record, with nothing in the record
// able to say so.
//
// Proving that needs a real registry, because the claim is about two
// published versions of one reference and which digest a session reaches.

const (
	briefAuthor   = "00000000-0000-7000-8000-00000000b001"
	briefReviewer = "00000000-0000-7000-8000-00000000b002"
)

// catalogueBody is one published catalogue, with the role title as a
// parameter so a test can publish a second version that differs in exactly
// the field it then reads back.
func catalogueBody(roleTitle string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{
	  "disciplines": [{"id": "software-engineering", "name": "Software engineering"}],
	  "shapes": [{"id": "shape_technical", "name": "Technical deep-dive", "description": "Verbal reasoning.", "minutes": [25, 40]}],
	  "personas": [{"id": "per_ama", "name": "Ama", "style": "Warm and structured", "voice": "Mid-tone", "description": "Opens with context.", "best_for": "First sessions", "shapes": []}],
	  "roles": [{"id": "rl_swe", "discipline": "software-engineering", "title": %q, "organisation": "Product company", "competencies": ["Systems design"], "shapes": ["shape_technical"]}]
	}`, roleTitle))
}

// publishCatalogue publishes one catalogue version through the registry's
// real lifecycle and answers its digest.
func publishCatalogue(t *testing.T, version, roleTitle string) string {
	t.Helper()
	ctx := context.Background()
	registry := content.NewStore(usagePool)
	seedBriefAuthors(t)

	draft, err := registry.CreateDraft(ctx, content.Draft{
		Type: "catalogue", Reference: catalog.Reference, Version: version,
		SchemaVersion: "1.0", Body: catalogueBody(roleTitle), CreatedBy: briefAuthor,
	})
	if err != nil {
		t.Fatalf("drafting catalogue %s: %v", version, err)
	}
	step := draft
	for _, to := range []content.Status{content.StatusValidating, content.StatusApproved} {
		if step, err = registry.Transition(ctx, step, to); err != nil {
			t.Fatalf("walking catalogue %s to %s: %v", version, to, err)
		}
	}
	published, err := registry.Publish(ctx, step, briefReviewer)
	if err != nil {
		t.Fatalf("publishing catalogue %s: %v", version, err)
	}
	return published.Digest
}

// seedBriefAuthors makes the author and reviewer real people, once.
func seedBriefAuthors(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, person := range []struct{ id, email string }{
		{briefAuthor, "brief.author@example.com"},
		{briefReviewer, "brief.reviewer@example.com"},
	} {
		if _, err := usagePool.Exec(ctx,
			`INSERT INTO identity.users (id, email) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING`,
			person.id, person.email); err != nil {
			t.Fatalf("seeding %s: %v", person.email, err)
		}
	}
}

// briefSession seeds a session whose bundle pins the given catalogue digest,
// which is what composition writes and what the brief reads.
//
// pins is written as the composer writes it, artifact_type and digest per
// entry, because the point of the test is which digest the brief reaches,
// and a bundle shaped any other way would prove something else.
func briefSession(t *testing.T, mode string, pins []map[string]string) interview.Session {
	t.Helper()
	return briefSessionWith(t, mode, pins, nil)
}

// briefSessionWith composes a session carrying extra configuration.
//
// The config is written at creation and never after: a trigger makes
// interview.sessions.config immutable, which is what pins a practice
// interview's job description to the words it was actually prepared against.
// A test that edited it afterwards would be testing a path production does not
// have.
func briefSessionWith(
	t *testing.T, mode string, pins []map[string]string, extra map[string]any,
) interview.Session {
	t.Helper()
	seedAgentCandidate(t)
	ctx := context.Background()
	store := interview.NewStore(usagePool)
	actor := interview.Actor{ID: agentCandidate, Type: "user"}

	settings := map[string]any{"role": "rl_swe", "persona": "per_ama", "minutes": 25}
	for key, value := range extra {
		settings[key] = value
	}
	config, err := json.Marshal(settings)
	if err != nil {
		t.Fatalf("encoding the config: %v", err)
	}
	session := interview.Session{
		ID: id.New().String(), Mode: mode, CandidateID: agentCandidate,
		BlueprintID: "bp_brief", Config: config,
	}
	var tenant string
	if mode == "screening" {
		session.TenantID, session.CampaignID = usageTenant, agentCampaign(t)
		tenant = usageTenant
	}
	if err := store.Create(ctx, session, actor); err != nil {
		t.Fatalf("creating the %s session: %v", mode, err)
	}
	created, err := store.Get(ctx, session.ID, mode, agentCandidate, tenant)
	if err != nil {
		t.Fatalf("reading back: %v", err)
	}
	composing, err := store.Transition(ctx, created, interview.StateComposing, interview.Effects{}, actor)
	if err != nil {
		t.Fatalf("to composing: %v", err)
	}
	body, err := json.Marshal(map[string]any{"pinned_inputs": pins})
	if err != nil {
		t.Fatalf("encoding the bundle: %v", err)
	}
	ready, err := store.Transition(ctx, composing, interview.StateReady, interview.Effects{
		BundleRef: "bundles/" + session.ID, BundleDigest: "sha256:bundle",
		BundleRevision: 1, BundleBody: body,
	}, actor)
	if err != nil {
		t.Fatalf("to ready: %v", err)
	}
	return ready
}

// briefAdapter wires the adapter with the two things the brief reads.
func briefAdapter() interviewAdapter {
	registry := content.NewStore(usagePool)
	return interviewAdapter{
		rollout:   drivingRollout(),
		sessions:  interview.NewStore(usagePool),
		registry:  registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}
}

func TestEditingTheCatalogueDoesNotChangeAComposedSessionsBrief(t *testing.T) {
	// One catalogue at composition, a second published afterwards with the
	// role retitled. Under the old lookup the brief would follow the second.
	composed := publishCatalogue(t, "1.0.0", "Senior Backend Engineer")

	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session := briefSession(t, mode, []map[string]string{
			{"artifact_type": "catalogue", "digest": composed},
		})

		before, err := briefAdapter().Brief(ctx, session.ID, agentCandidate)
		if err != nil {
			t.Fatalf("briefing: %v", err)
		}
		if before.RoleTitle != "Senior Backend Engineer" {
			t.Fatalf("role title = %q, want the composed one", before.RoleTitle)
		}
		if before.PersonaName != "Ama" {
			t.Fatalf("persona = %q, want the composed one", before.PersonaName)
		}

		// The recruiter retitles the role while the session is in flight,
		// which is the ordinary thing that happens to a catalogue.
		retitled := publishCatalogue(t, nextVersion(t, mode), "Staff Engineer")
		if retitled == composed {
			t.Fatal("the two versions share a digest, so this proves nothing")
		}
		current, err := briefAdapter().catalogue.Catalogue(ctx, session.TenantID)
		if err != nil {
			t.Fatalf("reading the current catalogue: %v", err)
		}
		if titles := roleTitles(current); !strings.Contains(titles, "Staff Engineer") {
			t.Fatalf("the registry did not actually move on: roles are %s", titles)
		}

		after, err := briefAdapter().Brief(ctx, session.ID, agentCandidate)
		if err != nil {
			t.Fatalf("briefing after the edit: %v", err)
		}
		if after.RoleTitle != "Senior Backend Engineer" {
			t.Fatalf("role title = %q after the catalogue moved on; the brief followed the edit",
				after.RoleTitle)
		}
	})
}

func TestABundleThatPinsNoCatalogueRefusesRatherThanReadingTheCurrentOne(t *testing.T) {
	eachBriefMode(t, func(t *testing.T, mode string) {
		// A bundle composed before ICT-02: the plan is pinned, the
		// catalogue is not.
		session := briefSession(t, mode, []map[string]string{
			{"artifact_type": "rubric", "digest": "sha256:whatever"},
		})

		_, err := briefAdapter().Brief(context.Background(), session.ID, agentCandidate)
		if !errors.Is(err, api.ErrBriefUnpinned) {
			t.Fatalf("err = %v, want the refusal; reading the current catalogue is the drift the pin prevents", err)
		}
	})
}

// eachBriefMode runs body for practice and screening, for the reason
// eachAgentMode does: an agent-path test that covers one mode is how the
// last defect on this path survived a full suite.
func eachBriefMode(t *testing.T, body func(t *testing.T, mode string)) {
	t.Helper()
	for _, mode := range []string{"practice", "screening"} {
		t.Run(mode, func(t *testing.T) { body(t, mode) })
	}
}

// roleTitles renders a catalogue's role titles, so a failure says what the
// registry actually held rather than that a substring was absent.
func roleTitles(catalogue catalog.Catalogue) string {
	titles := make([]string, 0, len(catalogue.Roles))
	for _, role := range catalogue.Roles {
		titles = append(titles, role.Title)
	}
	return strings.Join(titles, ", ")
}

// nextVersion keeps the two subtests from publishing the same version of
// one reference, which the registry rightly refuses.
func nextVersion(t *testing.T, mode string) string {
	t.Helper()
	if mode == "practice" {
		return "2.0.0"
	}
	return "3.0.0"
}
