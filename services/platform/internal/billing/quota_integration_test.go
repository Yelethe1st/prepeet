//go:build integration

package billing_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// OPS-05 against real PostgreSQL: a quota changes only with a named
// operator and a reason, the change and its audit row commit together, the
// row says what it was before and after, and the workspace's own trail can
// read it.

// operator seeds one account to act as, because the audit row's actor is a
// foreign key: an operator id that names nobody is refused by the table.
func operator(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer conn.Close(ctx)
	userID := id.New().String()
	if _, err := conn.Exec(ctx, `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		userID, "operator-"+userID[len(userID)-12:]+"@example.test"); err != nil {
		t.Fatalf("seeding operator: %v", err)
	}
	return userID
}

// setQuota is the ladder tests' way in: an audited change like any other.
func setQuota(t *testing.T, ledger *billing.Ledger, tenantID string, limit int) {
	t.Helper()
	if _, err := ledger.ChangeQuota(context.Background(), tenantID, billing.QuotaChange{
		Limit: &limit, WarnThreshold: 0.8, Operator: operator(t), Reason: "test quota",
	}); err != nil {
		t.Fatalf("quota: %v", err)
	}
}

type quotaAudit struct {
	actorID, actorType, action, subjectType, subjectID, outcome, requestID string
	detail                                                                 map[string]any
}

// auditOf reads the tenant's quota audit rows as the workspace would.
func auditOf(t *testing.T, tenantID string) []quotaAudit {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, `
		SELECT actor_id::text, actor_type, action, subject_type, subject_id, outcome,
		       coalesce(request_id, ''), detail
		FROM audit.events WHERE action = 'billing.quota_changed' ORDER BY occurred_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []quotaAudit
	for rows.Next() {
		var row quotaAudit
		var detail []byte
		if err := rows.Scan(&row.actorID, &row.actorType, &row.action, &row.subjectType,
			&row.subjectID, &row.outcome, &row.requestID, &detail); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(detail, &row.detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	return out
}

func TestAQuotaChangeIsAuditedWithItsReasonAndBothValues(t *testing.T) {
	ctx := context.Background()
	ledger := billing.NewLedger(pool)
	tenantID := tenant(t)
	actor := operator(t)

	ten := 10
	changed, err := ledger.ChangeQuota(ctx, tenantID, billing.QuotaChange{
		Limit: &ten, Operator: actor, RequestID: "req-1", Reason: "pilot contract, 10 sessions",
	})
	if err != nil {
		t.Fatalf("first change: %v", err)
	}
	if changed.Before.Configured || changed.After.Limit == nil || *changed.After.Limit != 10 {
		t.Fatalf("first change = %+v", changed)
	}
	// No threshold asked for and none configured: the ADR's default.
	if changed.After.WarnThreshold != 0.80 {
		t.Fatalf("threshold = %v, want the 0.80 default", changed.After.WarnThreshold)
	}

	// Lifting the limit keeps the threshold already chosen.
	changed, err = ledger.ChangeQuota(ctx, tenantID, billing.QuotaChange{
		Operator: actor, Reason: "moved to the unlimited plan",
	})
	if err != nil {
		t.Fatalf("second change: %v", err)
	}
	if changed.After.Limit != nil || changed.Before.Limit == nil || *changed.Before.Limit != 10 {
		t.Fatalf("second change = %+v", changed)
	}

	usage, err := ledger.Usage(ctx, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Limit != nil {
		t.Fatalf("usage still shows a limit of %d", *usage.Limit)
	}

	trail := auditOf(t, tenantID)
	if len(trail) != 2 {
		t.Fatalf("%d audit rows, want one per change", len(trail))
	}
	first := trail[0]
	if first.actorID != actor || first.actorType != "platform" || first.subjectType != "tenant" ||
		first.subjectID != tenantID || first.outcome != "allowed" || first.requestID != "req-1" {
		t.Fatalf("first row = %+v", first)
	}
	if first.detail["reason"] != "pilot contract, 10 sessions" ||
		first.detail["limit_before"] != nil || first.detail["limit_after"] != float64(10) {
		t.Fatalf("first detail = %v", first.detail)
	}
	if trail[1].detail["limit_before"] != float64(10) || trail[1].detail["limit_after"] != nil {
		t.Fatalf("second detail = %v; the lift is not recorded as one", trail[1].detail)
	}
}

func TestAQuotaChangeByNobodyChangesNothing(t *testing.T) {
	// An operator id that names no account fails the audit row's foreign
	// key, and the quota write is rolled back with it: no change exists
	// that the trail cannot attribute.
	ctx := context.Background()
	ledger := billing.NewLedger(pool)
	tenantID := tenant(t)
	three := 3

	_, err := ledger.ChangeQuota(ctx, tenantID, billing.QuotaChange{
		Limit: &three, Operator: id.New().String(), Reason: "nobody did this",
	})
	if err == nil {
		t.Fatal("a change by an account that does not exist was accepted")
	}
	usage, err := ledger.Usage(ctx, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Limit != nil {
		t.Fatalf("the quota was written without its audit row: limit %d", *usage.Limit)
	}
}

func TestAQuotaChangeForAWorkspaceThatDoesNotExistIsRefused(t *testing.T) {
	five := 5
	_, err := billing.NewLedger(pool).ChangeQuota(context.Background(), id.New().String(),
		billing.QuotaChange{Limit: &five, Operator: operator(t), Reason: "typo in the id"})
	if !errors.Is(err, billing.ErrNoSuchTenant) {
		t.Fatalf("err = %v, want ErrNoSuchTenant", err)
	}
}
