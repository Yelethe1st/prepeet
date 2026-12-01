package billing_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
)

// The refusals OPS-05 needs before anything is written: a quota change
// nobody can be named for, or with no reason, could not be reviewed, and a
// limit or threshold the table would refuse is better refused in words.

func TestAQuotaChangeIsRefusedBeforeTheDatabaseIsTouched(t *testing.T) {
	// A nil pool: any refusal that reached the database would panic, so
	// each of these passing proves the check comes first.
	ledger := billing.NewLedger(nil)
	five, negative := 5, -1
	cases := []struct {
		name   string
		change billing.QuotaChange
		want   error
	}{
		{"no operator", billing.QuotaChange{Limit: &five, Reason: "contract signed"}, billing.ErrQuotaOperator},
		{"a blank reason", billing.QuotaChange{Limit: &five, Operator: "op", Reason: "  "}, billing.ErrQuotaReason},
		{"a negative limit", billing.QuotaChange{Limit: &negative, Operator: "op", Reason: "r"}, billing.ErrQuotaInvalid},
		{"a threshold of one", billing.QuotaChange{Limit: &five, WarnThreshold: 1, Operator: "op", Reason: "r"}, billing.ErrQuotaInvalid},
		{"a negative threshold", billing.QuotaChange{Limit: &five, WarnThreshold: -0.2, Operator: "op", Reason: "r"}, billing.ErrQuotaInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ledger.ChangeQuota(context.Background(), "ten-1", c.change)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestAQuotaChangeNeedsATenant(t *testing.T) {
	five := 5
	_, err := billing.NewLedger(nil).ChangeQuota(context.Background(), "",
		billing.QuotaChange{Limit: &five, Operator: "op", Reason: "r"})
	if err == nil {
		t.Fatal("a quota change for no tenant was accepted")
	}
}
