//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// SEC-04's third box for the recording consent: what a practice session was
// consented to keep is recorded as the session is created, and survives the
// session's erasure as the evidence of what the person agreed to.

func TestARecordingConsentIsKeptAfterItsSessionIsErased(t *testing.T) {
	ctx := context.Background()
	person := freshCandidate(t)
	session := finishedPractice(t, person)
	store := candidate.NewStore(usagePool)

	before, err := store.RecordingConsents(ctx, person)
	if err != nil || len(before) != 1 || before[0].SessionID != session.ID {
		t.Fatalf("recorded at creation = %+v (%v)", before, err)
	}
	if before[0].RecordingPreference != session.RecordingPreference && session.RecordingPreference != "" {
		t.Fatalf("preference = %q, session chose %q", before[0].RecordingPreference, session.RecordingPreference)
	}

	if _, err := interview.NewStore(usagePool).ErasePractice(ctx, person, session.ID,
		interview.Actor{ID: person, Type: "user"}); err != nil {
		t.Fatalf("erasing: %v", err)
	}

	after, err := store.RecordingConsents(ctx, person)
	if err != nil || len(after) != 1 || after[0].SessionID != session.ID {
		t.Fatalf("after erasure = %+v (%v)", after, err)
	}

	body, err := testAssembler().Assemble(ctx, person)
	if err != nil {
		t.Fatalf("assembling: %v", err)
	}
	exported, _ := decodeExport(t, body)["recording_consents"].([]any)
	if len(exported) != 1 {
		t.Fatalf("recording_consents = %v", decodeExport(t, body)["recording_consents"])
	}
}

func TestAScreeningSessionWritesNoPracticeConsent(t *testing.T) {
	// What a screening candidate agreed to is the campaign's disclosure
	// acceptance, kept in its own record; this one is practice's.
	setup, _ := startedScreening(t)
	consents, err := candidate.NewStore(usagePool).RecordingConsents(context.Background(), setup.candidate)
	if err != nil {
		t.Fatal(err)
	}
	if len(consents) != 0 {
		t.Fatalf("a screening session wrote a practice consent: %+v", consents)
	}
}

func TestARecordingConsentCannotBeRewritten(t *testing.T) {
	ctx := context.Background()
	person := freshCandidate(t)
	session := finishedPractice(t, person)

	admin, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, `UPDATE candidate.recording_consents SET recording_preference = 'audio_and_transcript' WHERE session_id = $1`, session.ID); err == nil {
		t.Fatal("a recording consent was rewritten")
	}
	if _, err := usagePool.Exec(ctx, `DELETE FROM candidate.recording_consents WHERE session_id = $1`, session.ID); err == nil {
		t.Fatal("the application deleted a recording consent")
	}
}
