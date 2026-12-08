//go:build integration

package evaluation_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The per-dimension readings goal tracking is built on. A goal compares
// levels across sessions, so what reaches it must be only levels that were
// measured, in the order they were observed, each pinned to the profile that
// gave the level its meaning. An unmeasured dimension that arrived as a level
// would read as a poor session; one unreadable old document must not stop a
// candidate's goals from tracking at all.

func profiled(t *testing.T, profileVersion string, levels map[string]string) evaluation.Analysis {
	t.Helper()
	dimensions := map[string]map[string]string{}
	for dimension, level := range levels {
		dimensions[dimension] = map[string]string{"level": level}
	}
	document, err := json.Marshal(map[string]any{
		"profile": map[string]any{"profile_version": profileVersion, "dimensions": dimensions},
	})
	if err != nil {
		t.Fatal(err)
	}
	return evaluation.Analysis{
		Status: "assessable", Warnings: []string{}, Document: document,
		CalculationVersion: "articulation-features-v1", PolicyVersion: "articulation-practice-v1",
		InputDigest: "sha256:" + id.New().String(),
	}
}

func TestDeliveryReadingsAreOnlyMeasuredLevelsInTheOrderTheyWereObserved(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	candidate := id.New().String()
	practice := func() evaluation.SessionRef {
		return evaluation.SessionRef{SessionID: id.New().String(), Mode: "practice", CandidateID: candidate}
	}

	first := practice()
	if _, err := store.StoreArticulation(ctx, first, profiled(t, "profile-1", map[string]string{
		"structure": "developing", "precision": "solid",
		// The calculator could not measure these: an absence, not a level.
		"vocal_delivery": "not_assessable", "responsiveness": "",
	})); err != nil {
		t.Fatalf("storing the first session: %v", err)
	}
	unreadable := evaluation.Analysis{
		Status: "assessable", Warnings: []string{},
		Document:           json.RawMessage(`{"profile":"written by a bug"}`),
		CalculationVersion: "articulation-features-v1", PolicyVersion: "articulation-practice-v1",
		InputDigest: "sha256:unreadable",
	}
	if _, err := store.StoreArticulation(ctx, practice(), unreadable); err != nil {
		t.Fatalf("storing the unreadable session: %v", err)
	}
	second := practice()
	if _, err := store.StoreArticulation(ctx, second, profiled(t, "profile-2", map[string]string{
		"structure": "solid",
	})); err != nil {
		t.Fatalf("storing the second session: %v", err)
	}
	// Someone else's practice: the scope must never reach it.
	if _, err := store.StoreArticulation(ctx, evaluation.SessionRef{
		SessionID: id.New().String(), Mode: "practice", CandidateID: id.New().String(),
	}, profiled(t, "profile-1", map[string]string{"structure": "strong"})); err != nil {
		t.Fatalf("storing a stranger's session: %v", err)
	}

	readings, err := store.DeliveryReadings(ctx, evaluation.SessionRef{Mode: "practice", CandidateID: candidate})
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	type seen struct{ session, dimension, level, profile string }
	want := []seen{
		{first.SessionID, "precision", "solid", "profile-1"},
		{first.SessionID, "structure", "developing", "profile-1"},
		{second.SessionID, "structure", "solid", "profile-2"},
	}
	if len(readings) != len(want) {
		t.Fatalf("readings = %+v, want %d measured levels", readings, len(want))
	}
	for i, reading := range readings {
		got := seen{reading.SessionID, reading.Dimension, reading.Level, reading.ProfileVersion}
		if got != want[i] {
			t.Fatalf("reading %d = %+v, want %+v", i, got, want[i])
		}
		if reading.AnalysisID == "" || reading.CalculationVersion != "articulation-features-v1" || reading.ObservedAt.IsZero() {
			t.Fatalf("reading %d lost what makes it comparable: %+v", i, reading)
		}
	}
	if readings[1].ObservedAt.After(readings[2].ObservedAt) {
		t.Fatal("a later session's reading came before an earlier one")
	}
}

func TestACandidateWhoHasNeverBeenMeasuredHasNoReadings(t *testing.T) {
	readings, err := evaluation.NewStore(pool).DeliveryReadings(context.Background(),
		evaluation.SessionRef{Mode: "practice", CandidateID: id.New().String()})
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if len(readings) != 0 {
		t.Fatalf("readings = %+v, want none", readings)
	}
}
