//go:build integration

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// SEC-05's third box: a correction reaches the surfaces that used the
// incorrect fact.
//
// The surface a fact is used on is the practice interview: the interviewer
// is told what the candidate's CV says so it can ask about it. A candidate
// who corrects a misread skill, or rejects a role they never held, must not
// be asked about the wrong one in their next interview. An interview that
// already ran keeps what it was told, because that is the record of what
// happened in it; the brief-pinning tests prove that half.

// extractedFacts stores a document and its extraction for a person, through
// the same activity the extraction workflow uses, and returns the facts by
// kind.
func extractedFacts(t *testing.T, person string) map[string]string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	documentID := id.New().String()
	// Stored and awaiting extraction: the state the workflow finds it in.
	if _, err := conn.Exec(ctx, `INSERT INTO candidate.documents (id, user_id, kind, version, storage_key, media_type, size_bytes, state, extraction_state)
		VALUES ($1, $2, 'cv', 1, $3, 'application/pdf', 1024, 'stored', 'pending')`,
		documentID, person, "candidate/"+person+"/document/cv.pdf"); err != nil {
		t.Fatalf("seeding a document: %v", err)
	}

	store := candidate.NewStore(usagePool)
	if err := candidate.NewExtractionActivities(store, nil).StoreFacts(ctx,
		candidate.ExtractionInput{DocumentID: documentID, CandidateID: person},
		[]candidate.ExtractedFact{
			{Kind: "role", Value: json.RawMessage(`{"title":"Head of Payments at Northgate"}`),
				SpanStart: 0, SpanEnd: 30, Confidence: 0.7, ExtractorVersion: "extract-1"},
			{Kind: "skill", Value: json.RawMessage(`{"name":"Gopher"}`),
				SpanStart: 40, SpanEnd: 46, Confidence: 0.6, ExtractorVersion: "extract-1"},
		}); err != nil {
		t.Fatalf("storing the extraction: %v", err)
	}

	facts, err := candidate.NewDocuments(store, nil, nil).ListFacts(ctx, person, documentID)
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	byKind := map[string]string{}
	for _, fact := range facts {
		byKind[fact.Kind] = fact.ID
	}
	return byKind
}

func TestACorrectedFactIsWhatTheNextInterviewIsToldAndARejectedOneIsNot(t *testing.T) {
	ctx := context.Background()
	// A session that has not been projected yet, so its first read, and the
	// pin that read takes, happens after the review: the next interview.
	session := briefSession(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": publishPlan(t, uniqueVersion(t, "plan"))},
		{"artifact_type": "catalogue", "digest": publishCatalogue(t, uniqueVersion(t, "catalogue"), "Senior Backend Engineer")},
	})
	facts := extractedFacts(t, agentCandidate)
	documents := candidate.NewDocuments(candidate.NewStore(usagePool), nil, nil)

	// The extraction misread "Go" and invented a role the candidate never
	// held. They correct one and reject the other before practising.
	if _, err := documents.ReviewFact(ctx, agentCandidate, facts["skill"], "corrected",
		json.RawMessage(`{"name":"Go"}`)); err != nil {
		t.Fatalf("correcting: %v", err)
	}
	if _, err := documents.ReviewFact(ctx, agentCandidate, facts["role"], "rejected", nil); err != nil {
		t.Fatalf("rejecting: %v", err)
	}

	adapter := controllerAdapter()
	adapter.candidates = documents
	brief, err := json.Marshal(groundedFacts(t, adapter, session.ID))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(brief), `"Go"`) {
		t.Fatalf("the interviewer was not told the correction: %s", brief)
	}
	if strings.Contains(string(brief), "Gopher") {
		t.Fatalf("the interviewer was told the misreading the candidate corrected: %s", brief)
	}
	if strings.Contains(string(brief), "Northgate") {
		t.Fatalf("the interviewer was told a role the candidate rejected: %s", brief)
	}
}
