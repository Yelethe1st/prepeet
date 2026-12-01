package main

import (
	"context"
	"strings"
	"testing"
)

// OPS-05 at the command line: what a quota change must say before it
// reaches the ledger. The ledger's own refusals and the audited write are
// tested against PostgreSQL in internal/billing.

const tenant = "00000000-0000-7000-8000-0000000000aa"

func TestAQuotaSetReadsALimitAThresholdAndAReason(t *testing.T) {
	cases := []struct {
		name      string
		args      []string
		limit     *int
		threshold float64
		reason    string
	}{
		{"a limit", []string{tenant, "50", "pilot", "contract"}, ptr(50), 0, "pilot contract"},
		{"lifted", []string{tenant, "unlimited", "moved to enterprise"}, nil, 0, "moved to enterprise"},
		{"with a threshold", []string{tenant, "50", "--warn", "0.9", "asked for later warning"}, ptr(50), 0.9, "asked for later warning"},
		{"zero blocks every start", []string{tenant, "0", "account suspended"}, ptr(0), 0, "account suspended"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gotTenant, change, err := parseQuotaSet(c.args)
			if err != nil {
				t.Fatal(err)
			}
			if gotTenant != tenant || change.Reason != c.reason || change.WarnThreshold != c.threshold {
				t.Fatalf("parsed %q %+v", gotTenant, change)
			}
			if (change.Limit == nil) != (c.limit == nil) || (c.limit != nil && *change.Limit != *c.limit) {
				t.Fatalf("limit = %v, want %v", change.Limit, c.limit)
			}
		})
	}
}

func TestAQuotaSetThatCannotBeReadIsRefusedInWords(t *testing.T) {
	cases := []struct {
		name, want string
		args       []string
	}{
		{"nothing", "tenant", nil},
		{"no limit", "limit", []string{tenant}},
		{"no reason", "reason", []string{tenant, "50"}},
		{"no reason after the threshold", "reason", []string{tenant, "50", "--warn", "0.9"}},
		{"a limit that is not a number", "limit", []string{tenant, "lots", "because"}},
		{"a threshold with no value", "--warn", []string{tenant, "50", "--warn"}},
		{"a threshold that is not a number", "--warn", []string{tenant, "50", "--warn", "high", "r"}},
		{"a tenant that is not an id", "tenant", []string{"acme", "50", "r"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := parseQuotaSet(c.args)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to name %q", err, c.want)
			}
		})
	}
}

func TestAQuotaChangeWithoutAnOperatorIsRefusedBeforeConnecting(t *testing.T) {
	t.Setenv("PREPEET_DATABASE_URL", "postgres://user:pass@127.0.0.1:1/prepeet")
	t.Setenv("PREPEET_OPERATOR", "")
	err := run(context.Background(), []string{"quota", "set", tenant, "50", "pilot"})
	if err == nil || !strings.Contains(err.Error(), "PREPEET_OPERATOR") {
		t.Fatalf("err = %v, want the operator demanded", err)
	}
}

func TestAQuotaReadWithoutAnOperatorIsRefused(t *testing.T) {
	// One workspace's usage is its own business; reading it is recorded
	// against somebody, as every cross-tenant read here is.
	t.Setenv("PREPEET_DATABASE_URL", "postgres://user:pass@127.0.0.1:1/prepeet")
	t.Setenv("PREPEET_OPERATOR", "")
	err := run(context.Background(), []string{"quota", tenant})
	if err == nil || !strings.Contains(err.Error(), "PREPEET_OPERATOR") {
		t.Fatalf("err = %v, want the operator demanded", err)
	}
}

func TestAQuotaCommandWithNothingElseNamesWhatItNeeds(t *testing.T) {
	t.Setenv("PREPEET_DATABASE_URL", "postgres://user:pass@127.0.0.1:1/prepeet")
	t.Setenv("PREPEET_OPERATOR", "00000000-0000-7000-8000-0000000000f1")
	err := run(context.Background(), []string{"quota"})
	if err == nil || !strings.Contains(err.Error(), "tenant") {
		t.Fatalf("err = %v, want the tenant asked for", err)
	}
}

func TestQuotaLinesSayWhatAnOperatorNeeds(t *testing.T) {
	limit, remaining := 10, 2
	lines := quotaLines(quotaView{
		Started: 9, Credited: 1, Billable: 8, Limit: &limit, Remaining: &remaining,
		WarnThreshold: 0.8, Warning: "approaching",
	})
	for _, want := range []string{"billable       8", "limit          10", "remaining      2", "warning        approaching at 80%"} {
		if !strings.Contains(lines, want) {
			t.Fatalf("%q missing from\n%s", want, lines)
		}
	}
	if lines := quotaLines(quotaView{WarnThreshold: 0.8, Warning: "none"}); !strings.Contains(lines, "limit          none") {
		t.Fatalf("an unlimited workspace reads\n%s", lines)
	}
}

func ptr(n int) *int { return &n }
