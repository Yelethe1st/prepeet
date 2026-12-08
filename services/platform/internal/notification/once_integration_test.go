//go:build integration

package notification_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The deduplicated enqueue, against real PostgreSQL: how "your results are
// ready" and the privacy digest are sent. The outbox redelivers and workflows
// retry, so the same news is asked for more than once by design; the person
// must still get it once. And a message held past quiet hours must not be
// sent before the hour it was held for.

func verification() notification.Input {
	return notification.VerifyEmail{Link: "https://app.example.test/verify?token=T", ExpiresMinutes: 30}
}

// enqueueOnce runs one deduplicated enqueue in its own committed transaction.
func enqueueOnce(t *testing.T, queue *notification.Queue, key string, sendAfter time.Time) bool {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	stored, err := queue.EnqueueOnce(ctx, tx, "once@example.test", key, sendAfter, verification())
	if err != nil {
		t.Fatalf("enqueue once: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return stored
}

// emailsKeyed counts the messages stored under one key, and answers one id.
func emailsKeyed(t *testing.T, key string) (int, string) {
	t.Helper()
	var count int
	var mailID string
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*), coalesce(min(id::text), '') FROM notification.emails WHERE dedupe_key = $1`,
		key).Scan(&count, &mailID); err != nil {
		t.Fatalf("counting: %v", err)
	}
	return count, mailID
}

func TestTheSameNewsAskedForTwiceIsStoredOnce(t *testing.T) {
	queue := notification.NewQueue(pool)
	key := "results/" + id.New().String()

	if !enqueueOnce(t, queue, key, time.Now()) {
		t.Fatal("the first ask did not report storing the message")
	}
	// A redelivery: not an error, and the caller can tell it changed nothing.
	if enqueueOnce(t, queue, key, time.Now()) {
		t.Fatal("the second ask reported storing a second copy")
	}
	if count, _ := emailsKeyed(t, key); count != 1 {
		t.Fatalf("%d messages under one key, want 1", count)
	}
}

func TestRacingAsksForTheSameNewsStoreOneMessage(t *testing.T) {
	queue := notification.NewQueue(pool)
	key := "results/" + id.New().String()

	stored := make([]bool, 6)
	var waiting sync.WaitGroup
	for n := range stored {
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			stored[n] = enqueueOnce(t, queue, key, time.Now())
		}()
	}
	waiting.Wait()

	winners := 0
	for _, won := range stored {
		if won {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("%d callers believed they stored it, want exactly 1", winners)
	}
	if count, _ := emailsKeyed(t, key); count != 1 {
		t.Fatalf("%d messages under one key, want 1", count)
	}
}

func TestAnAskThatRolledBackDoesNotUseUpTheKey(t *testing.T) {
	// A workflow whose transaction failed retries; the retry is the one that
	// must store the message, or the news is never sent at all.
	ctx := context.Background()
	queue := notification.NewQueue(pool)
	key := "results/" + id.New().String()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := queue.EnqueueOnce(ctx, tx, "once@example.test", key, time.Now(), verification()); err != nil {
		t.Fatalf("enqueue once: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	if !enqueueOnce(t, queue, key, time.Now()) {
		t.Fatal("the retry after a rollback was treated as a duplicate")
	}
}

func TestAMessageHeldPastQuietHoursIsNotSentEarly(t *testing.T) {
	queue := notification.NewQueue(pool)
	key := "results/" + id.New().String()
	enqueueOnce(t, queue, key, time.Now().Add(8*time.Hour))
	_, mailID := emailsKeyed(t, key)

	if _, claimed := claimAll(t, queue)[mailID]; claimed {
		t.Fatal("a message held for the morning was handed to a sender tonight")
	}
}

func TestADeduplicatedEmailNeedsARecipientAndAKey(t *testing.T) {
	ctx := context.Background()
	queue := notification.NewQueue(pool)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := queue.EnqueueOnce(ctx, tx, "", "results/x", time.Now(), verification()); err == nil {
		t.Error("an email with no recipient was accepted")
	}
	if _, err := queue.EnqueueOnce(ctx, tx, "once@example.test", "", time.Now(), verification()); err == nil {
		t.Error("a deduplicated email with no key was accepted, which would dedupe nothing")
	}
}
