package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// Readiness is recomputed whenever the history it reads changes (PRG-02):
// when an evaluation lands, and when a practice session is deleted. It is
// computed from the whole history every time rather than updated from the
// event, so a redelivery, a late event or a deletion all converge on the
// one answer the history supports.

type fakeStandards struct {
	standards []progression.Standard
	err       error
	tenants   []string
}

func (f *fakeStandards) CurrentStandards(_ context.Context, tenantID string) ([]progression.Standard, error) {
	f.tenants = append(f.tenants, tenantID)
	return f.standards, f.err
}

type fakeBook struct {
	history []progression.Observation
	saved   []progression.Readiness
	owners  []progression.Owner
	readErr error
	saveErr error
}

func (f *fakeBook) History(_ context.Context, owner progression.Owner) ([]progression.Observation, error) {
	f.owners = append(f.owners, owner)
	return f.history, f.readErr
}

func (f *fakeBook) SaveReadiness(_ context.Context, owner progression.Owner, readiness progression.Readiness) error {
	f.owners = append(f.owners, owner)
	f.saved = append(f.saved, readiness)
	return f.saveErr
}

var readinessNow = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func roleStandard(t *testing.T, reference, role string, competencies ...string) progression.Standard {
	t.Helper()
	requirements := make([]progression.Requirement, 0, len(competencies))
	for _, competency := range competencies {
		requirements = append(requirements, progression.Requirement{CompetencyID: competency, TargetBand: "solid"})
	}
	return progression.Standard{
		Pin:  progression.Pin{Reference: reference, Version: "1.0.0", Digest: "sha256:" + role},
		Role: role, Discipline: "software-engineering",
		RubricReference: "rubric/practice-default",
		Bands:           []string{"developing", "solid", "strong"},
		Requirements:    requirements,
	}
}

func evaluated(purpose string) outbox.Pending {
	return outbox.Pending{
		Type: "evaluation.completed.v1", Purpose: purpose,
		Actor:   outbox.Actor{Type: "user", ID: "cand-1"},
		Payload: []byte(`{"session_id": "ses-1"}`),
	}
}

func readingOf(competency, band string) progression.Observation {
	return progression.Observation{
		ID: "obs-" + competency, CompetencyID: competency, Status: "assessed", Band: band,
		RubricReference: "rubric/practice-default", ObservedAt: readinessNow.Add(-time.Hour),
	}
}

func TestAnEvaluationRecomputesReadinessForThePractisedRole(t *testing.T) {
	standards := &fakeStandards{standards: []progression.Standard{
		roleStandard(t, "role-standard/rl_swe", "rl_swe", "systems-design", "collaboration"),
		roleStandard(t, "role-standard/rl_em", "rl_em", "people-development"),
	}}
	book := &fakeBook{history: []progression.Observation{readingOf("systems-design", "strong")}}

	route := recomputeReadiness(standards, book, func() time.Time { return readinessNow })
	if err := route(context.Background(), evaluated("practice")); err != nil {
		t.Fatalf("route: %v", err)
	}

	if len(book.saved) != 1 {
		t.Fatalf("saved %d readings, want one for the practised role only", len(book.saved))
	}
	saved := book.saved[0]
	if saved.Role != "rl_swe" || saved.Standard.Reference != "role-standard/rl_swe" {
		t.Fatalf("saved %+v", saved)
	}
	if saved.Met != 1 || saved.Unassessed != 1 || !saved.ComputedAt.Equal(readinessNow) {
		t.Fatalf("saved %+v; want one met, one unassessed, computed now", saved)
	}
	want := progression.Owner{Mode: "practice", CandidateID: "cand-1"}
	for _, owner := range book.owners {
		if owner != want {
			t.Fatalf("owner %+v, want %+v", owner, want)
		}
	}
}

func TestAScreeningEvaluationComputesNoReadiness(t *testing.T) {
	// Readiness is the candidate's own measure of their preparation. On a
	// screening it would be a hiring signal nobody has decided to produce.
	standards := &fakeStandards{standards: []progression.Standard{
		roleStandard(t, "role-standard/rl_swe", "rl_swe", "systems-design"),
	}}
	book := &fakeBook{history: []progression.Observation{readingOf("systems-design", "strong")}}

	route := recomputeReadiness(standards, book, func() time.Time { return readinessNow })
	if err := route(context.Background(), evaluated("screening")); err != nil {
		t.Fatalf("route: %v", err)
	}
	if len(book.saved) != 0 || len(book.owners) != 0 || len(standards.tenants) != 0 {
		t.Fatalf("a screening touched readiness: saved %d, read %d", len(book.saved), len(book.owners))
	}
}

func TestNoPublishedStandardMeansNothingIsComputed(t *testing.T) {
	// The honest state before a standard is approved: nothing to measure
	// against, so nothing is stored and the delivery still succeeds.
	book := &fakeBook{history: []progression.Observation{readingOf("systems-design", "strong")}}
	route := recomputeReadiness(&fakeStandards{}, book, func() time.Time { return readinessNow })
	if err := route(context.Background(), evaluated("practice")); err != nil {
		t.Fatalf("route: %v", err)
	}
	if len(book.saved) != 0 {
		t.Fatalf("saved %+v with no standard", book.saved)
	}
}

func TestADeletedSessionRecomputesFromWhatRemains(t *testing.T) {
	// DEC-37 removes the snapshots resting on the deleted session. What the
	// candidate is shown next is the answer the rest of their history
	// supports, not an older snapshot that happened to survive.
	standards := &fakeStandards{standards: []progression.Standard{
		roleStandard(t, "role-standard/rl_swe", "rl_swe", "systems-design"),
	}}
	book := &fakeBook{history: []progression.Observation{readingOf("systems-design", "developing")}}
	erased := outbox.Pending{
		Type: "interview.practice_session_erased.v1", Purpose: "practice",
		Actor:   outbox.Actor{Type: "user", ID: "cand-1"},
		Payload: []byte(`{"candidate_id": "cand-1", "session_ids": ["ses-1"]}`),
	}

	route := recomputeReadiness(standards, book, func() time.Time { return readinessNow })
	if err := route(context.Background(), erased); err != nil {
		t.Fatalf("route: %v", err)
	}
	if len(book.saved) != 1 || book.saved[0].Below != 1 {
		t.Fatalf("saved %+v", book.saved)
	}
}

func TestTheCandidateNamedInTheEventIsTheOneRecomputed(t *testing.T) {
	// A deletion run by somebody acting for the candidate still recomputes
	// the candidate's readiness, never the actor's.
	standards := &fakeStandards{standards: []progression.Standard{
		roleStandard(t, "role-standard/rl_swe", "rl_swe", "systems-design"),
	}}
	book := &fakeBook{history: []progression.Observation{readingOf("systems-design", "solid")}}
	erased := outbox.Pending{
		Type: "interview.practice_session_erased.v1", Purpose: "practice",
		Actor:   outbox.Actor{Type: "operator", ID: "op-1"},
		Payload: []byte(`{"candidate_id": "cand-1", "session_ids": ["ses-1"]}`),
	}
	route := recomputeReadiness(standards, book, func() time.Time { return readinessNow })
	if err := route(context.Background(), erased); err != nil {
		t.Fatalf("route: %v", err)
	}
	if book.owners[0].CandidateID != "cand-1" {
		t.Fatalf("recomputed %+v", book.owners[0])
	}
}

func TestAFailureIsReturnedSoTheOutboxTriesAgain(t *testing.T) {
	broken := errors.New("database unavailable")
	swe := roleStandard(t, "role-standard/rl_swe", "rl_swe", "systems-design")
	history := []progression.Observation{readingOf("systems-design", "solid")}
	for name, setup := range map[string]struct {
		standards *fakeStandards
		book      *fakeBook
	}{
		"standards": {&fakeStandards{err: broken}, &fakeBook{history: history}},
		"history":   {&fakeStandards{standards: []progression.Standard{swe}}, &fakeBook{readErr: broken}},
		"save":      {&fakeStandards{standards: []progression.Standard{swe}}, &fakeBook{history: history, saveErr: broken}},
	} {
		route := recomputeReadiness(setup.standards, setup.book, func() time.Time { return readinessNow })
		if err := route(context.Background(), evaluated("practice")); !errors.Is(err, broken) {
			t.Errorf("%s: err = %v, want the failure returned", name, err)
		}
	}
}

func TestTwoStandardsForOneRoleAreRefusedRatherThanGuessed(t *testing.T) {
	standards := &fakeStandards{standards: []progression.Standard{
		roleStandard(t, "role-standard/a", "rl_swe", "systems-design"),
		roleStandard(t, "role-standard/b", "rl_swe", "systems-design"),
	}}
	book := &fakeBook{history: []progression.Observation{readingOf("systems-design", "solid")}}
	route := recomputeReadiness(standards, book, func() time.Time { return readinessNow })
	if err := route(context.Background(), evaluated("practice")); !errors.Is(err, progression.ErrIncomparable) {
		t.Fatalf("err = %v, want ErrIncomparable", err)
	}
	if len(book.saved) != 0 {
		t.Fatal("an ambiguous role was stored")
	}
}

func TestAnUnreadableEventIsRefused(t *testing.T) {
	event := outbox.Pending{Type: "interview.practice_session_erased.v1", Purpose: "practice", Payload: []byte(`{`)}
	route := recomputeReadiness(&fakeStandards{}, &fakeBook{}, func() time.Time { return readinessNow })
	if err := route(context.Background(), event); err == nil {
		t.Fatal("a malformed payload was acknowledged")
	}
}

func TestAnEventNamingNoCandidateIsRefused(t *testing.T) {
	// Nobody to recompute for is a malformed event, not a quiet success.
	event := outbox.Pending{Type: "evaluation.completed.v1", Purpose: "practice", Payload: []byte(`{}`)}
	route := recomputeReadiness(&fakeStandards{}, &fakeBook{}, func() time.Time { return readinessNow })
	if err := route(context.Background(), event); err == nil {
		t.Fatal("an event naming no candidate was acknowledged")
	}
}
