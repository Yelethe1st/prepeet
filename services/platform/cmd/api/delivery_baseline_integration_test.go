//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The personal delivery baseline through the adapter the API serves: no
// range until enough of the candidate's own sessions were measured, then
// the middle half of their own values, carried to the screen as pairs.

func measured(t *testing.T, candidate string, wordsPerMinute int) {
	t.Helper()
	document := json.RawMessage(fmt.Sprintf(
		`{"metrics":{"words_per_minute":%d,"fillers_per_100_words":2,"long_pause_count":1}}`, wordsPerMinute))
	if _, err := evaluation.NewStore(usagePool).StoreArticulation(context.Background(), evaluation.SessionRef{
		SessionID: id.New().String(), Mode: "practice", CandidateID: candidate,
	}, evaluation.Analysis{
		Status: "assessable", Warnings: []string{}, Document: document,
		CalculationVersion: "articulation-features-v1", PolicyVersion: "articulation-practice-v1",
		InputDigest: "sha256:" + id.New().String(),
	}); err != nil {
		t.Fatalf("storing: %v", err)
	}
}

func TestTheBaselineWaitsForEnoughOfTheCandidatesOwnSessions(t *testing.T) {
	ctx := context.Background()
	adapter := interviewAdapter{results: evaluation.NewStore(usagePool)}
	candidate := freshCandidate(t)
	rates := []int{120, 130, 140, 150, 160}

	for _, rate := range rates[:len(rates)-1] {
		measured(t, candidate, rate)
	}
	// Somebody else's sessions do not make this person's baseline ready.
	for _, rate := range rates {
		measured(t, freshCandidate(t), rate)
	}
	early, err := adapter.DeliveryBaseline(ctx, candidate)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if early.Ready || early.SessionsMeasured != len(rates)-1 || len(early.Ranges) != 0 {
		t.Fatalf("baseline after %d sessions = %+v, want the honest absence", len(rates)-1, early)
	}
	if early.MinimumSessions != evaluation.MinBaselineSessions || early.Note == "" {
		t.Fatalf("the absence does not say what it is waiting for: %+v", early)
	}

	measured(t, candidate, rates[len(rates)-1])
	ready, err := adapter.DeliveryBaseline(ctx, candidate)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if !ready.Ready || ready.Ranges["words_per_minute"] != [2]float64{130, 150} {
		t.Fatalf("baseline = %+v, want the middle half of the candidate's own rates", ready)
	}
}
