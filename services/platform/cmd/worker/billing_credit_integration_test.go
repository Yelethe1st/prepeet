//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// ADR-0014's credits against the real ledger: the session the unit says is
// free stops counting, however often its event arrives, and the one it says
// is billable keeps counting.

// billedTenant seeds a tenant of its own, so the counts this test reads are
// nobody else's.
func billedTenant(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatalf("owner connect: %v", err)
	}
	defer conn.Close(ctx)
	tenantID := id.New().String()
	if _, err := conn.Exec(ctx, `
		INSERT INTO tenancy.tenants (id, name, slug, region)
		VALUES ($1, 'Credit Test', $2, 'eu-west-2')`,
		tenantID, "credit-"+tenantID[len(tenantID)-12:]); err != nil {
		t.Fatalf("seeding tenant: %v", err)
	}
	return tenantID
}

func sessionCompleted(tenantID, sessionID, completion string, seconds int) outbox.Pending {
	payload, _ := json.Marshal(map[string]any{
		"session_id": sessionID, "completion": completion,
		"turn_count": 1, "duration_seconds": seconds,
	})
	return outbox.Pending{
		Type: "interview.session_completed.v1", SchemaVersion: "1.0",
		Purpose: "screening", TenantID: tenantID, Payload: payload,
	}
}

func billable(t *testing.T, ledger *billing.Ledger, tenantID string) int {
	t.Helper()
	usage, err := ledger.Usage(context.Background(), tenantID)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	return usage.Billable
}

func TestAFreeSessionStopsCountingOnceHoweverOftenItArrives(t *testing.T) {
	ctx := context.Background()
	ledger := billing.NewLedger(pool)
	credit := creditCompleted(ledger)
	tenantID := billedTenant(t)

	interrupted, abandoned, finished := id.New().String(), id.New().String(), id.New().String()
	for _, session := range []string{interrupted, abandoned, finished} {
		if err := ledger.ReserveStart(ctx, tenantID, session, "screening"); err != nil {
			t.Fatalf("reserving: %v", err)
		}
	}
	before := billable(t, ledger, tenantID)

	for range 2 { // at least once means twice, sometimes
		for _, event := range []outbox.Pending{
			sessionCompleted(tenantID, interrupted, "terminated", 1200),
			sessionCompleted(tenantID, abandoned, "completed", 8),
			sessionCompleted(tenantID, finished, "completed", 1500),
		} {
			if err := credit(ctx, event); err != nil {
				t.Fatalf("crediting: %v", err)
			}
		}
	}

	if before != 3 {
		t.Fatalf("billable before = %d, want the three reserved starts", before)
	}
	if after := billable(t, ledger, tenantID); after != before-2 {
		t.Fatalf("billable went %d -> %d; want the two free sessions credited exactly once "+
			"and the finished one still billed", before, after)
	}
}
