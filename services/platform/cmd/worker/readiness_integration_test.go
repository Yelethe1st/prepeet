//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// PRG-02 end to end against real PostgreSQL: a role standard published
// through the registry's own lifecycle, an evaluation landing for a
// practice candidate, and the readiness the dashboard reads back naming
// the exact standard, version and digest that judged it.

func publishStandard(t *testing.T, reference, version, body string) content.Artifact {
	t.Helper()
	ctx := context.Background()
	draft, err := registry.CreateDraft(ctx, content.Draft{
		Type: roleStandardType, Reference: reference, Version: version,
		SchemaVersion: "1.0", Body: json.RawMessage(body), CreatedBy: e2eAuthor,
	})
	if err != nil {
		t.Fatalf("drafting %s@%s: %v", reference, version, err)
	}
	step := draft
	for _, to := range []content.Status{content.StatusValidating, content.StatusApproved} {
		if step, err = registry.Transition(ctx, step, to); err != nil {
			t.Fatalf("walking %s to %s: %v", reference, to, err)
		}
	}
	published, err := registry.Publish(ctx, step, e2eReviewer)
	if err != nil {
		t.Fatalf("publishing %s@%s: %v", reference, version, err)
	}
	return published
}

func standardBodyFor(role, target string) string {
	return `{
		"role": "` + role + `", "discipline": "software-engineering",
		"rubric_reference": "rubric/practice-default",
		"bands": ["developing", "solid", "strong"],
		"requirements": [
			{"competency_id": "` + role + `-design", "target_band": "` + target + `"},
			{"competency_id": "` + role + `-communication", "target_band": "solid"}
		]
	}`
}

func practiseOnce(t *testing.T, candidateID, competency, band string) {
	t.Helper()
	if err := progression.NewStore(pool).Append(context.Background(),
		progression.Owner{Mode: "practice", CandidateID: candidateID},
		[]progression.Observation{{
			SessionID: id.New().String(), EvaluationID: id.New().String(),
			CompetencyID: competency, Status: "assessed", Band: band, Confidence: "medium",
			EvidenceCount: 2, Supporting: 2,
			RubricReference: "rubric/practice-default", RubricVersion: "2.0.0", RubricDigest: "sha256:r",
			AggregationVersion: "a", ExtractionVersion: "e", ModelVersion: "none", PolicyVersion: "none",
			ObservedAt: time.Now().Add(-time.Minute),
		}}); err != nil {
		t.Fatalf("appending: %v", err)
	}
}

func TestAPublishedStandardProducesTheReadinessTheDashboardReads(t *testing.T) {
	ctx := context.Background()
	role := "rl_" + id.New().String()[24:]
	published := publishStandard(t, "role-standard/"+role, "1.0.0", standardBodyFor(role, "solid"))
	candidate := id.New().String()
	practiseOnce(t, candidate, role+"-design", "strong")

	route := recomputeReadiness(registryStandards{registry: registry}, progression.NewStore(pool), time.Now)
	event := outbox.Pending{
		Type: "evaluation.completed.v1", Purpose: "practice",
		Actor: outbox.Actor{Type: "user", ID: candidate}, Payload: []byte(`{"session_id": "x"}`),
	}
	if err := route(ctx, event); err != nil {
		t.Fatalf("route: %v", err)
	}

	readings, err := progression.NewStore(pool).Readiness(ctx, progression.Owner{Mode: "practice", CandidateID: candidate})
	if err != nil {
		t.Fatal(err)
	}
	var mine *progression.Readiness
	for index := range readings {
		if readings[index].Role == role {
			mine = &readings[index]
		}
	}
	if mine == nil {
		t.Fatalf("no readiness for %s in %+v", role, readings)
	}
	if mine.Standard.Reference != published.Reference || mine.Standard.Version != "1.0.0" ||
		mine.Standard.Digest != published.Digest {
		t.Fatalf("readiness names %+v, want the published pin %s@%s %s",
			mine.Standard, published.Reference, published.Version, published.Digest)
	}
	if mine.Met != 1 || mine.Unassessed != 1 {
		t.Fatalf("readiness %+v; want the design competency met and communication unassessed", mine)
	}

	// Delivered again, the answer is unchanged and nothing new is stored.
	if err := route(ctx, event); err != nil {
		t.Fatalf("redelivery: %v", err)
	}
	if got := countRows(t, `SELECT count(*) FROM progression.readiness_snapshots WHERE candidate_id = $1`, candidate); got != 1 {
		t.Fatalf("a redelivery stored %d snapshots, want 1", got)
	}
}

func TestReadinessFollowsTheRegistrysPointerThroughARollback(t *testing.T) {
	ctx := context.Background()
	role := "rl_" + id.New().String()[24:]
	reference := "role-standard/" + role
	publishStandard(t, reference, "1.0.0", standardBodyFor(role, "solid"))
	publishStandard(t, reference, "1.1.0", standardBodyFor(role, "strong"))

	source := registryStandards{registry: registry}
	current := standardFor(t, source, role)
	if current.Version != "1.1.0" {
		t.Fatalf("current = %s, want the newest publication", current.Version)
	}

	if _, err := registry.Rollback(ctx, reference, "1.0.0", "", e2eReviewer); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if current := standardFor(t, source, role); current.Version != "1.0.0" {
		t.Fatalf("after rollback current = %s, want what the pointer names", current.Version)
	}
}

func TestADraftStandardIsNotMeasuredAgainst(t *testing.T) {
	ctx := context.Background()
	role := "rl_" + id.New().String()[24:]
	if _, err := registry.CreateDraft(ctx, content.Draft{
		Type: roleStandardType, Reference: "role-standard/" + role, Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(standardBodyFor(role, "solid")), CreatedBy: e2eAuthor,
	}); err != nil {
		t.Fatal(err)
	}
	standards, err := registryStandards{registry: registry}.CurrentStandards(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, standard := range standards {
		if standard.Role == role {
			t.Fatalf("an unpublished draft was measured against: %+v", standard)
		}
	}
}

func standardFor(t *testing.T, source registryStandards, role string) progression.Pin {
	t.Helper()
	standards, err := source.CurrentStandards(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, standard := range standards {
		if standard.Role == role {
			return standard.Pin
		}
	}
	t.Fatalf("no current standard for %s", role)
	return progression.Pin{}
}

// countRows counts as the owner, past row-level security, so the answer is
// what is stored rather than what one candidate's scope can see.
func countRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var n int
	if err := conn.QueryRow(ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}
