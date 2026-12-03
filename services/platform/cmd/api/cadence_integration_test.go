//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// PRG-03's cadence against real PostgreSQL, read through the same adapter
// the API serves: a candidate's own practice, under their own scope.

func TestTheCadenceIsReadFromTheCandidatesOwnPractice(t *testing.T) {
	ctx := context.Background()
	candidate := freshCandidate(t)
	session := finishedPractice(t, candidate)
	observed(t, candidate, session.ID, "systems-design", "solid")

	now := time.Now().UTC()
	cadence, err := goalsAdapter{history: progression.NewStore(usagePool)}.Cadence(ctx, candidate)
	if err != nil {
		t.Fatalf("cadence: %v", err)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if cadence.Run != 1 || !cadence.ActiveThisWeek || cadence.Resting || cadence.WeeksPractised != 1 {
		t.Fatalf("cadence = %+v", cadence)
	}
	if len(cadence.LastSevenDays) != 1 || !cadence.LastSevenDays[0].Equal(today) || !cadence.AsOf.Equal(today) {
		t.Fatalf("days = %v as of %v, want today", cadence.LastSevenDays, cadence.AsOf)
	}

	// Somebody else's practice is not this person's cadence.
	stranger, err := goalsAdapter{history: progression.NewStore(usagePool)}.Cadence(ctx, freshCandidate(t))
	if err != nil {
		t.Fatal(err)
	}
	if stranger.WeeksPractised != 0 || len(stranger.LastSevenDays) != 0 || !stranger.LastPractisedAt.IsZero() {
		t.Fatalf("a candidate with no practice reads %+v", stranger)
	}
}
