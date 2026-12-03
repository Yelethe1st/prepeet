//go:build integration

package privacy_test

import (
	"context"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
)

// The watcher's read: how many open requests are overdue, due soon, or
// untouched, counted against a moment the test chooses, so a request can be
// made overdue by asking about the future rather than by rewriting a row
// that refuses to be rewritten.

func TestTheQueuesHealthCountsWhatNeedsTheTeam(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(pool)
	now := time.Now().UTC()

	before, err := store.Health(ctx, now)
	if err != nil {
		t.Fatal(err)
	}

	untouched, err := store.File(ctx, person(t), privacy.KindDeletion, "")
	if err != nil {
		t.Fatal(err)
	}
	started, err := store.File(ctx, person(t), privacy.KindCorrection, "My surname is Okafor.")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Record(ctx, person(t), started.ID, privacy.Progress{State: privacy.StateInProgress, Note: "On it."}); err != nil {
		t.Fatal(err)
	}
	answered, err := store.File(ctx, person(t), privacy.KindDeletion, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Record(ctx, person(t), answered.ID, privacy.Progress{State: privacy.StateRefused, Note: "Could not verify."}); err != nil {
		t.Fatal(err)
	}

	// Today: two open requests, one of them never started, none overdue.
	today, err := store.Health(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if today.Waiting-before.Waiting != 1 {
		t.Fatalf("waiting went %d -> %d, want one untouched request", before.Waiting, today.Waiting)
	}
	if today.Overdue != before.Overdue {
		t.Fatalf("overdue went %d -> %d on the day they were filed", before.Overdue, today.Overdue)
	}

	// Three weeks and a half on: both open requests are due within a week.
	nearly := now.Add(privacy.ResponseWindow - 3*24*time.Hour)
	soon, err := store.Health(ctx, nearly)
	if err != nil {
		t.Fatal(err)
	}
	if soon.DueSoon < 2 {
		t.Fatalf("due soon = %d, want at least the two open requests", soon.DueSoon)
	}

	// Past the window: both are overdue, the answered one is not counted,
	// and the oldest is at least a day late.
	late := now.Add(privacy.ResponseWindow + 24*time.Hour)
	overdue, err := store.Health(ctx, late)
	if err != nil {
		t.Fatal(err)
	}
	if overdue.Overdue-before.Overdue < 2 || overdue.OldestOverdue < 23*time.Hour || !overdue.NeedsAttention() {
		t.Fatalf("overdue = %+v", overdue)
	}
	_ = untouched
}

func TestReadingHealthLeavesTheCallersScopeAlone(t *testing.T) {
	// The function names itself an operator for its own reads; a caller that
	// was one before must still be one after, and one that was not must not
	// become one.
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT * FROM privacy.request_health(now())`); err != nil {
		t.Fatal(err)
	}
	var setting string
	if err := tx.QueryRow(ctx, `SELECT coalesce(current_setting('app.operator_id', true), '')`).Scan(&setting); err != nil {
		t.Fatal(err)
	}
	if setting != "" {
		t.Fatalf("calling the health read made the caller an operator: %q", setting)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.operator_id', 'op-1', true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT * FROM privacy.request_health(now())`); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT current_setting('app.operator_id', true)`).Scan(&setting); err != nil {
		t.Fatal(err)
	}
	if setting != "op-1" {
		t.Fatalf("calling the health read cost the caller its operator scope: %q", setting)
	}
}
