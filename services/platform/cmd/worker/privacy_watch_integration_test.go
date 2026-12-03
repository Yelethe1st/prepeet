//go:build integration

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The digest through the real queue: the day's key makes every tick after
// the first a no-op, and the stored body carries counts and nobody's name.
func TestTheDailyDigestIsQueuedOncePerDay(t *testing.T) {
	ctx := context.Background()
	sender := queueDigest{pool: pool, queue: notification.NewQueue(pool)}
	recipient := "privacy-" + id.New().String() + "@example.com"
	digest := notification.PrivacyRequestsDigest{Overdue: 2, DueSoon: 1, Waiting: 3}

	first, err := sender.SendDigest(ctx, recipient, "privacy-requests:2026-12-03", digest)
	if err != nil || !first {
		t.Fatalf("first: %v %v", first, err)
	}
	again, err := sender.SendDigest(ctx, recipient, "privacy-requests:2026-12-03", digest)
	if err != nil || again {
		t.Fatalf("a second digest the same day was queued: %v %v", again, err)
	}
	if next, err := sender.SendDigest(ctx, recipient, "privacy-requests:2026-12-04", digest); err != nil || !next {
		t.Fatalf("the next day's digest was refused: %v %v", next, err)
	}

	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT body FROM notification.emails WHERE recipient = $1`, recipient)
	if err != nil {
		t.Fatal(err)
	}
	bodies := []string{}
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
	}
	if len(bodies) != 2 {
		t.Fatalf("queued %d digests over two days, want 2", len(bodies))
	}
	if !strings.Contains(bodies[0], "Overdue:              2") || !strings.Contains(bodies[0], "opsctl privacy queue") {
		t.Fatalf("body:\n%s", bodies[0])
	}
}
