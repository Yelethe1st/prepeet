package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/internal/operations"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// OPS-05's quota control: where a workspace stands, and the one way its
// limit changes.
//
// Here rather than behind an HTTP endpoint for the reason the rest of this
// tool is: an operator changing a limit is acting on a contract or an
// incident, from a shell, with an identity the audit row binds to a real
// account. The catalogue's platform.quota_manage capability, with its
// elevation, is for the web console when there is one; that console will
// call the same ledger method, so the reason, the audit row and the
// before-and-after record cannot differ between the two ways in.

// quotaView is what the read shows, decoupled from the ledger's type so the
// rendering is testable without a database.
type quotaView struct {
	Started, Credited, Billable int
	Limit, Remaining            *int
	WarnThreshold               float64
	Warning                     string
}

// quota dispatches `opsctl quota <tenant>` and `opsctl quota set ...`.
func quota(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("quota needs a tenant id\n%s", usage)
	}
	operator := strings.TrimSpace(os.Getenv("PREPEET_OPERATOR"))
	if operator == "" {
		return fmt.Errorf("PREPEET_OPERATOR is required: a workspace's quota is read and " +
			"changed by a named person")
	}
	acting := operations.Operator{UserID: operator, RequestID: id.New().String()}
	ledger := billing.NewLedger(pool)

	if args[0] == "set" {
		tenantID, change, err := parseQuotaSet(args[1:])
		if err != nil {
			return err
		}
		change.Operator, change.RequestID = acting.UserID, acting.RequestID
		changed, err := ledger.ChangeQuota(ctx, tenantID, change)
		if err != nil {
			return err
		}
		fmt.Printf("%s: limit %s -> %s, warning at %.0f%%; recorded with your reason\n",
			tenantID, describeLimit(changed.Before.Limit), describeLimit(changed.After.Limit),
			changed.After.WarnThreshold*100)
		return nil
	}

	tenantID := args[0]
	if _, err := id.Parse(tenantID); err != nil {
		return fmt.Errorf("the tenant is a workspace id, not %q", tenantID)
	}
	// Audited before it is read, as every read across workspaces here is.
	console := operations.NewConsole(pool, nil)
	if err := console.Observe(ctx, acting, tenantID, "quota and usage"); err != nil {
		return err
	}
	usage, err := ledger.Usage(ctx, tenantID)
	if err != nil {
		return err
	}
	fmt.Print(quotaLines(quotaView{
		Started: usage.Started, Credited: usage.Credited, Billable: usage.Billable,
		Limit: usage.Limit, Remaining: usage.Remaining,
		WarnThreshold: usage.WarnThreshold, Warning: string(usage.Warning),
	}))
	return nil
}

// parseQuotaSet reads `<tenant> <limit|unlimited> [--warn F] <reason...>`.
//
// The reason is positional and last, as retry and discard take theirs, so a
// script cannot forget it and pass an empty flag instead.
func parseQuotaSet(args []string) (string, billing.QuotaChange, error) {
	var change billing.QuotaChange
	if len(args) == 0 {
		return "", change, fmt.Errorf("quota set needs a tenant id, a limit and a reason\n%s", usage)
	}
	tenantID := args[0]
	if _, err := id.Parse(tenantID); err != nil {
		return "", change, fmt.Errorf("the tenant is a workspace id, not %q", tenantID)
	}
	if len(args) < 2 {
		return "", change, fmt.Errorf("quota set needs a limit (a number, or unlimited) and a reason")
	}
	if args[1] != "unlimited" {
		limit, err := strconv.Atoi(args[1])
		if err != nil || limit < 0 {
			return "", change, fmt.Errorf("the limit is a number of sessions or unlimited, not %q", args[1])
		}
		change.Limit = &limit
	}

	rest := args[2:]
	if len(rest) > 0 && rest[0] == "--warn" {
		if len(rest) < 2 {
			return "", change, fmt.Errorf("--warn wants a fraction between 0 and 1, such as 0.8")
		}
		threshold, err := strconv.ParseFloat(rest[1], 64)
		if err != nil || threshold <= 0 || threshold >= 1 {
			return "", change, fmt.Errorf("--warn wants a fraction between 0 and 1, not %q", rest[1])
		}
		change.WarnThreshold = threshold
		rest = rest[2:]
	}
	change.Reason = strings.TrimSpace(strings.Join(rest, " "))
	if change.Reason == "" {
		return "", change, fmt.Errorf("quota set needs a reason: it is the record a reviewer reads")
	}
	return tenantID, change, nil
}

// quotaLines renders a workspace's position in the invoice's own terms.
func quotaLines(view quotaView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "started        %d\n", view.Started)
	fmt.Fprintf(&b, "credited       %d\n", view.Credited)
	fmt.Fprintf(&b, "billable       %d\n", view.Billable)
	fmt.Fprintf(&b, "limit          %s\n", describeLimit(view.Limit))
	if view.Remaining != nil {
		fmt.Fprintf(&b, "remaining      %d\n", *view.Remaining)
	}
	fmt.Fprintf(&b, "warning        %s at %.0f%%\n", view.Warning, view.WarnThreshold*100)
	return b.String()
}

func describeLimit(limit *int) string {
	if limit == nil {
		return "none"
	}
	return strconv.Itoa(*limit)
}
