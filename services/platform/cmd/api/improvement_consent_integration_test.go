//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// SEC-04 for the improvement consent, end to end on the server: a yes given
// at start is recorded, listed, withdrawn, carried in the person's copy, and
// kept after the session it governed is erased.

func TestAnImprovementConsentIsRecordedWithdrawnExportedAndOutlivesItsSession(t *testing.T) {
	ctx := context.Background()
	person := freshCandidate(t)
	session := finishedPractice(t, person)
	store := candidate.NewStore(usagePool)
	interviews := interviewAdapter{sessions: interview.NewStore(usagePool), consents: store}
	consents := improvementConsentAdapter{store: store}

	if err := interviews.recordImprovementConsent(ctx, person, session.ID); err != nil {
		t.Fatalf("recording at start: %v", err)
	}
	listed, err := consents.ImprovementConsents(ctx, person)
	if err != nil || len(listed) != 1 || !listed[0].Permitted || listed[0].SessionID != session.ID {
		t.Fatalf("listed = %+v (%v)", listed, err)
	}
	if listed[0].ConsentVersion == "" {
		t.Fatal("the consent was recorded against no text version")
	}

	withdrawn, err := consents.WithdrawImprovementConsent(ctx, person, session.ID)
	if err != nil || withdrawn.Permitted || withdrawn.WithdrawnAt == nil {
		t.Fatalf("withdrawn = %+v (%v)", withdrawn, err)
	}
	if _, err := consents.WithdrawImprovementConsent(ctx, person, session.ID); !errors.Is(err, api.ErrImprovementConsentMissing) {
		t.Fatalf("withdrawing twice = %v", err)
	}

	body, err := testAssembler().Assemble(ctx, person)
	if err != nil {
		t.Fatalf("assembling: %v", err)
	}
	exported, _ := decodeExport(t, body)["improvement_consents"].([]any)
	if len(exported) != 1 || exported[0].(map[string]any)["permitted"] != false {
		t.Fatalf("improvement_consents = %v", decodeExport(t, body)["improvement_consents"])
	}

	// Erasing the session leaves the evidence of what was agreed.
	if _, err := interview.NewStore(usagePool).ErasePractice(ctx, person, session.ID,
		interview.Actor{ID: person, Type: "user"}); err != nil {
		t.Fatalf("erasing: %v", err)
	}
	after, err := consents.ImprovementConsents(ctx, person)
	if err != nil || len(after) != 1 || after[0].WithdrawnAt == nil {
		t.Fatalf("after erasure = %+v (%v)", after, err)
	}
}

func TestAStartThatConsentsWithNothingToRecordItIsRefused(t *testing.T) {
	// A yes is never silently dropped: an adapter with no record refuses.
	person := freshCandidate(t)
	session := finishedPractice(t, person)
	interviews := interviewAdapter{sessions: interview.NewStore(usagePool)}
	if err := interviews.recordImprovementConsent(context.Background(), person, session.ID); err == nil {
		t.Fatal("a consent was accepted with nowhere to record it")
	}
}

func TestSomebodyElsesSessionCannotBeConsentedFor(t *testing.T) {
	owner := freshCandidate(t)
	session := finishedPractice(t, owner)
	interviews := interviewAdapter{sessions: interview.NewStore(usagePool), consents: candidate.NewStore(usagePool)}
	if err := interviews.recordImprovementConsent(context.Background(), freshCandidate(t), session.ID); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("a stranger's consent = %v", err)
	}
}
