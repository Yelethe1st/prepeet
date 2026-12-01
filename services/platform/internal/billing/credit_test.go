package billing_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
)

// ADR-0014's two corrections, decided from how a session ended. The ledger
// already knew how to append a credit; nothing ever asked it to, so every
// tenant was billed for sessions the unit says are free.

func TestWhichEndingsAreCredited(t *testing.T) {
	cases := []struct {
		name       string
		completion string
		active     int
		reason     string
		credited   bool
	}{
		{"our failure, long", "terminated", 1800, billing.ReasonPlatformInterrupted, true},
		// Both apply; the interruption names the real cause, and a session
		// is credited once whatever the count of reasons.
		{"our failure, inside the minute", "terminated", 10, billing.ReasonPlatformInterrupted, true},
		{"a wrong click", "completed", 0, billing.ReasonEarlyAbandon, true},
		{"just inside the minute", "completed", 59, billing.ReasonEarlyAbandon, true},
		// "Within sixty seconds" excludes the sixtieth: at a minute the
		// candidate has had the minute the rule forgives.
		{"exactly a minute", "completed", 60, "", false},
		{"walked away inside the minute", "expired", 30, billing.ReasonEarlyAbandon, true},
		{"walked away later", "expired", 300, "", false},
		{"a full interview", "completed", 1500, "", false},
		// Insufficient evidence is billable by the ADR, and nothing about
		// the ending distinguishes it: the absence of a case is the rule.
		{"an ending nobody defined", "something_new", 1500, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reason, credited := billing.CreditFor(c.completion, c.active)
			if credited != c.credited || reason != c.reason {
				t.Fatalf("CreditFor(%q, %d) = (%q, %v), want (%q, %v)",
					c.completion, c.active, reason, credited, c.reason, c.credited)
			}
		})
	}
}

func TestANegativeDurationIsNotAFreeSession(t *testing.T) {
	// A duration below zero is a defect upstream, not a session that ran
	// for no time. Crediting it would turn a bug into lost revenue silently.
	if reason, credited := billing.CreditFor("completed", -5); credited {
		t.Fatalf("a negative duration was credited as %q", reason)
	}
}
