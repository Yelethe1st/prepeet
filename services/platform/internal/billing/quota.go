package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/billing/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// Changing a workspace's quota: OPS-05's control, to ADR-0014.
//
// The only way a quota is written. There used to be a bare setter, and its
// having no caller is why no workspace had a limit; it is gone rather than
// kept beside this, because a second way in that skips the audit row is the
// way somebody would take under pressure.

// defaultWarnThreshold is ADR-0014's: the warning begins at 80 percent.
const defaultWarnThreshold = 0.80

// The refusals. Each is decided before anything is read or written.
var (
	// ErrQuotaOperator refuses a change nobody can be named for. The audit
	// row's actor is a real account, so the change could not be recorded.
	ErrQuotaOperator = errors.New("billing: QUOTA_OPERATOR_REQUIRED: a quota change needs the acting operator")
	// ErrQuotaReason refuses a change that could not be reviewed later: the
	// reason is the only part of the record a reviewer can argue with.
	ErrQuotaReason = errors.New("billing: QUOTA_REASON_REQUIRED: a quota change needs a reason")
	// ErrQuotaInvalid refuses values the table would refuse, in words.
	ErrQuotaInvalid = errors.New("billing: QUOTA_INVALID: a limit is zero or more and a threshold lies between 0 and 1")
	// ErrNoSuchTenant means the workspace named does not exist.
	ErrNoSuchTenant = errors.New("billing: NO_SUCH_TENANT: no workspace has that id")
)

// QuotaChange is one operator's change to one workspace's quota.
type QuotaChange struct {
	// Limit is the session limit; nil lifts it, which is a change like any
	// other and is audited as one.
	Limit *int
	// WarnThreshold is where the warning begins, as a fraction of the limit.
	// Zero keeps the threshold already configured, or the default when none
	// is, so changing a limit never silently resets a chosen warning.
	WarnThreshold float64
	// Operator is the acting account's id; RequestID ties the audit row to
	// the trace and may be empty.
	Operator  string
	RequestID string
	Reason    string
}

// QuotaSetting is a quota as configured.
type QuotaSetting struct {
	// Configured is false when the workspace had no quota row at all, which
	// is unlimited and distinguishable from a lifted limit.
	Configured    bool
	Limit         *int
	WarnThreshold float64
}

// QuotaChanged is what a change replaced and what it wrote.
type QuotaChanged struct {
	Before QuotaSetting
	After  QuotaSetting
}

// ChangeQuota writes one workspace's quota and its audit row together.
//
// The current row is locked first, so the "before" in the record is the
// value this change replaced even if two operators race, and a reservation
// in flight waits rather than reading half a change. Shrinking a limit below
// usage refuses new starts only; nothing already metered is touched, and no
// running interview consults the quota (ADR-0014).
func (l *Ledger) ChangeQuota(ctx context.Context, tenantID string, change QuotaChange) (QuotaChanged, error) {
	if strings.TrimSpace(tenantID) == "" {
		return QuotaChanged{}, ErrNoSuchTenant
	}
	if strings.TrimSpace(change.Operator) == "" {
		return QuotaChanged{}, ErrQuotaOperator
	}
	if strings.TrimSpace(change.Reason) == "" {
		return QuotaChanged{}, ErrQuotaReason
	}
	if change.Limit != nil && *change.Limit < 0 {
		return QuotaChanged{}, ErrQuotaInvalid
	}
	if change.WarnThreshold < 0 || change.WarnThreshold >= 1 {
		return QuotaChanged{}, ErrQuotaInvalid
	}

	tx, err := l.begin(ctx, tenantID)
	if err != nil {
		return QuotaChanged{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	before := QuotaSetting{WarnThreshold: defaultWarnThreshold}
	current, err := q.LockQuota(ctx, tenantID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return QuotaChanged{}, fmt.Errorf("billing: reading the quota: %w", err)
	default:
		before = QuotaSetting{Configured: true, WarnThreshold: current.WarnThreshold}
		if current.SessionLimit.Valid {
			limit := int(current.SessionLimit.Int32)
			before.Limit = &limit
		}
	}

	after := QuotaSetting{Configured: true, Limit: change.Limit, WarnThreshold: change.WarnThreshold}
	if after.WarnThreshold == 0 {
		after.WarnThreshold = before.WarnThreshold
	}

	encoded := int32(-1)
	if after.Limit != nil {
		encoded = int32(*after.Limit)
	}
	if err := q.UpsertQuota(ctx, db.UpsertQuotaParams{
		TenantID: tenantID, SessionLimit: encoded, WarnThreshold: after.WarnThreshold,
	}); err != nil {
		if isForeignKeyViolation(err) {
			return QuotaChanged{}, ErrNoSuchTenant
		}
		return QuotaChanged{}, fmt.Errorf("billing: writing the quota: %w", err)
	}

	detail, err := json.Marshal(map[string]any{
		"reason":       change.Reason,
		"limit_before": before.Limit, "limit_after": after.Limit,
		"warn_before": before.WarnThreshold, "warn_after": after.WarnThreshold,
	})
	if err != nil {
		return QuotaChanged{}, fmt.Errorf("billing: encoding the audit detail: %w", err)
	}
	if err := q.InsertQuotaAudit(ctx, db.InsertQuotaAuditParams{
		ID: id.New().String(), TenantID: tenantID, ActorID: change.Operator,
		Detail: detail, RequestID: change.RequestID,
	}); err != nil {
		// The quota write rolls back with it: no change exists that the
		// trail cannot attribute.
		return QuotaChanged{}, fmt.Errorf("billing: auditing the quota change: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return QuotaChanged{}, fmt.Errorf("billing: committing the quota change: %w", err)
	}
	return QuotaChanged{Before: before, After: after}, nil
}

func isForeignKeyViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	return errors.As(err, &pgErr) && pgErr.SQLState() == "23503"
}
