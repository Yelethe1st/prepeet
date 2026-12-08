//go:build integration

package progression_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// How regularly somebody has practised, read from the store. The arithmetic
// is Practice's and is tested beside it; what is left for PostgreSQL is that
// the store reads the history Practice is given from the one person asking,
// so somebody else's busy week never shows up as yours, and that a person
// with no history is answered as nobody having practised rather than an error.

func TestPracticeCadenceIsReadFromTheCandidatesOwnHistory(t *testing.T) {
	ctx := context.Background()
	store := progression.NewStore(pool)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	mine := id.New().String()
	theirs := id.New().String()

	observedBand(t, mine, "communication", "developing", now.AddDate(0, 0, -8))
	latest := observedBand(t, mine, "communication", "solid", now.AddDate(0, 0, -1))
	// Somebody else practised every day this week; none of it is mine.
	for day := 1; day <= 5; day++ {
		observedBand(t, theirs, "communication", "solid", now.AddDate(0, 0, -day))
	}

	cadence, err := store.PracticeCadence(ctx, goalOwner(mine), now)
	if err != nil {
		t.Fatalf("cadence: %v", err)
	}
	history, err := store.History(ctx, goalOwner(mine))
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if want := progression.Practice(history, now); !reflect.DeepEqual(cadence, want) {
		t.Fatalf("cadence = %+v, want what my own history gives, %+v", cadence, want)
	}
	if cadence.WeeksPractised != 2 || !cadence.ActiveThisWeek {
		t.Fatalf("cadence = %+v, want two weeks practised including this one", cadence)
	}
	if !cadence.LastPractisedAt.Equal(latest.ObservedAt) {
		t.Fatalf("last practised %v, want my latest session at %v", cadence.LastPractisedAt, latest.ObservedAt)
	}
}

func TestSomebodyWhoHasNeverPractisedHasAnEmptyCadence(t *testing.T) {
	cadence, err := progression.NewStore(pool).PracticeCadence(
		context.Background(), goalOwner(id.New().String()), time.Now())
	if err != nil {
		t.Fatalf("cadence: %v", err)
	}
	if cadence.Run != 0 || cadence.LongestRun != 0 || cadence.WeeksPractised != 0 ||
		cadence.ActiveThisWeek || !cadence.LastPractisedAt.IsZero() {
		t.Fatalf("cadence = %+v, want nobody having practised", cadence)
	}
}
