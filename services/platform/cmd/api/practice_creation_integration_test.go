//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Starting a practice session through the adapter the API serves. The
// consent text a session records has to be the one the person was shown,
// and a selection the catalogue does not offer has to be refused before a
// session exists. Both checks live here and nowhere below, so they are only
// proven against the real registry.

// ensurePublished resolves reference, publishing it from body first when
// nothing is published yet. Earlier tests in this package may already have
// published a catalogue; reusing theirs keeps the registry as they left it.
func ensurePublished(t *testing.T, kind, reference string, body json.RawMessage) content.Artifact {
	t.Helper()
	ctx := context.Background()
	registry := content.NewStore(usagePool)
	if current, err := registry.Resolve(ctx, reference, ""); err == nil {
		return current
	} else if !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("resolving %s: %v", reference, err)
	}
	seedBriefAuthors(t)
	draft, err := registry.CreateDraft(ctx, content.Draft{
		Type: kind, Reference: reference, Version: "1.0.0",
		SchemaVersion: "1.0", Body: body, CreatedBy: briefAuthor,
	})
	if err != nil {
		t.Fatalf("drafting %s: %v", reference, err)
	}
	step := draft
	for _, to := range []content.Status{content.StatusValidating, content.StatusApproved} {
		if step, err = registry.Transition(ctx, step, to); err != nil {
			t.Fatalf("walking %s to %s: %v", reference, to, err)
		}
	}
	published, err := registry.Publish(ctx, step, briefReviewer)
	if err != nil {
		t.Fatalf("publishing %s: %v", reference, err)
	}
	return published
}

// publishedConsent is the consent text the product ships, published once.
func publishedConsent(t *testing.T) content.Artifact {
	t.Helper()
	raw, err := os.ReadFile("../../../intelligence/artifacts/consent/practice-recording@1.0.0.json")
	if err != nil {
		t.Fatalf("reading the shipped consent text: %v", err)
	}
	var shipped struct {
		Body json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(raw, &shipped); err != nil {
		t.Fatalf("decoding the shipped consent text: %v", err)
	}
	return ensurePublished(t, "consent_text", interview.ConsentReference, shipped.Body)
}

func practiceStarter() interviewAdapter {
	registry := content.NewStore(usagePool)
	return interviewAdapter{
		sessions:  interview.NewStore(usagePool),
		registry:  registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}
}

func aSelection(consentVersion string) api.InterviewSelection {
	return api.InterviewSelection{
		Discipline: "software-engineering", Role: "rl_swe", Shape: "shape_technical",
		Minutes: 25, Persona: "per_ama",
		Recording: api.RecordingConsent{Preference: "transcript_only", ConsentVersion: consentVersion},
	}
}

func TestTheConsentShownIsThePublishedText(t *testing.T) {
	consent := publishedConsent(t)
	shown, err := practiceStarter().PracticeConsent(context.Background())
	if err != nil {
		t.Fatalf("reading the consent: %v", err)
	}
	if shown.Version != consent.Version || shown.Title == "" || len(shown.Statements) == 0 {
		t.Fatalf("shown %+v, want version %s with its words", shown, consent.Version)
	}
	// What choosing transcript only gives up is part of the agreement, so it
	// has to reach the screen rather than be dropped in translation.
	if len(shown.TranscriptOnly.Forfeits) == 0 || shown.AudioAndTranscript.Label == "" {
		t.Fatalf("the choices lost their words: %+v", shown)
	}
}

func TestAPracticeSessionStartsComposingWithTheConsentItWasShown(t *testing.T) {
	ensurePublished(t, "catalogue", catalog.Reference, catalogueBody("Senior Backend Engineer"))
	consent := publishedConsent(t)
	candidate := freshCandidate(t)

	created, err := practiceStarter().CreatePractice(context.Background(), candidate, aSelection(consent.Version))
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if created.State != string(interview.StateComposing) || created.Mode != "practice" {
		t.Fatalf("created %s in %s, want a practice session composing", created.State, created.Mode)
	}
	if created.ConsentVersion != consent.Version || created.RecordingPreference != "transcript_only" {
		t.Fatalf("recorded consent %s for %s, want what was shown", created.ConsentVersion, created.RecordingPreference)
	}

	stored, err := interview.NewStore(usagePool).Get(context.Background(), created.ID, "practice", candidate, "")
	if err != nil {
		t.Fatalf("reading back: %v", err)
	}
	var config map[string]any
	if err := json.Unmarshal(stored.Config, &config); err != nil {
		t.Fatalf("decoding the config: %v", err)
	}
	if config["role"] != "rl_swe" || config["shape"] != "shape_technical" || stored.BlueprintID != "plan/shape_technical" {
		t.Fatalf("stored config %v on blueprint %s, want the selection composition will pin", config, stored.BlueprintID)
	}
}

func TestAStaleConsentIsRefusedBeforeASessionExists(t *testing.T) {
	ensurePublished(t, "catalogue", catalog.Reference, catalogueBody("Senior Backend Engineer"))
	publishedConsent(t)

	_, err := practiceStarter().CreatePractice(context.Background(), freshCandidate(t), aSelection("0.9.0"))
	var invalid *api.ValidationError
	if !errors.As(err, &invalid) || len(invalid.Fields) != 1 || invalid.Fields[0].Code != "CONSENT_STALE" {
		t.Fatalf("err = %v, want the stale consent refused so the wizard shows the new words", err)
	}
}

func TestASelectionTheCatalogueDoesNotOfferIsRefused(t *testing.T) {
	ensurePublished(t, "catalogue", catalog.Reference, catalogueBody("Senior Backend Engineer"))
	consent := publishedConsent(t)

	selection := aSelection(consent.Version)
	selection.Persona = "per_nobody"
	_, err := practiceStarter().CreatePractice(context.Background(), freshCandidate(t), selection)
	var invalid *api.ValidationError
	if !errors.As(err, &invalid) || len(invalid.Fields) == 0 {
		t.Fatalf("err = %v, want the unknown persona refused field by field", err)
	}
}
