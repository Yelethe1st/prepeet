package main

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// The consumer that finally asks the ledger for ADR-0014's credits.

type creditCall struct{ tenant, session, reason string }

type fakeCredits struct {
	calls []creditCall
	err   error
}

func (f *fakeCredits) CreditStart(_ context.Context, tenantID, sessionID, reason string) error {
	f.calls = append(f.calls, creditCall{tenantID, sessionID, reason})
	return f.err
}

func completedFor(purpose, tenant, payload string) outbox.Pending {
	return outbox.Pending{
		ID: "01a06d36-dd23-7000-a8fa-a8fbfdfdf2d0", Type: "interview.session_completed.v1",
		SchemaVersion: "1.0", Purpose: purpose, TenantID: tenant, Payload: []byte(payload),
	}
}

func TestAScreeningSessionWeInterruptedIsCredited(t *testing.T) {
	credits := &fakeCredits{}
	err := creditCompleted(credits)(context.Background(), completedFor("screening", "ten-1",
		`{"session_id":"ses-1","completion":"terminated","turn_count":4,"duration_seconds":900}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []creditCall{{"ten-1", "ses-1", billing.ReasonPlatformInterrupted}}
	if len(credits.calls) != 1 || credits.calls[0] != want[0] {
		t.Fatalf("calls = %v, want %v", credits.calls, want)
	}
}

func TestAScreeningSessionInsideTheMinuteIsCredited(t *testing.T) {
	credits := &fakeCredits{}
	err := creditCompleted(credits)(context.Background(), completedFor("screening", "ten-1",
		`{"session_id":"ses-2","completion":"completed","turn_count":0,"duration_seconds":12}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(credits.calls) != 1 || credits.calls[0].reason != billing.ReasonEarlyAbandon {
		t.Fatalf("calls = %v, want one early-abandon credit", credits.calls)
	}
}

func TestABillableSessionAsksTheLedgerNothing(t *testing.T) {
	credits := &fakeCredits{}
	err := creditCompleted(credits)(context.Background(), completedFor("screening", "ten-1",
		`{"session_id":"ses-3","completion":"completed","turn_count":9,"duration_seconds":1500}`))
	if err != nil || len(credits.calls) != 0 {
		t.Fatalf("err = %v, calls = %v; a billable session was corrected", err, credits.calls)
	}
}

func TestPracticeIsNeverCredited(t *testing.T) {
	// Practice reserves nothing (ADR-0014), so there is no start to correct.
	// Asking would fail on every short practice session and dead letter it.
	credits := &fakeCredits{}
	err := creditCompleted(credits)(context.Background(), completedFor("practice", "",
		`{"session_id":"ses-4","completion":"terminated","turn_count":0,"duration_seconds":3}`))
	if err != nil || len(credits.calls) != 0 {
		t.Fatalf("err = %v, calls = %v; practice reached the ledger", err, credits.calls)
	}
}

func TestARedeliveredCreditIsAlreadyDone(t *testing.T) {
	// The outbox delivers at least once and the ledger credits exactly once,
	// so the second delivery's refusal is the first one's success.
	credits := &fakeCredits{err: billing.ErrAlreadyMetered}
	err := creditCompleted(credits)(context.Background(), completedFor("screening", "ten-1",
		`{"session_id":"ses-5","completion":"terminated","turn_count":1,"duration_seconds":40}`))
	if err != nil {
		t.Fatalf("a redelivery failed: %v", err)
	}
}

func TestALedgerFailureIsRetried(t *testing.T) {
	// Returned, so the outbox redelivers: a swallowed failure here is a
	// tenant billed for a session the unit says is free, with no trace.
	credits := &fakeCredits{err: errors.New("connection refused")}
	err := creditCompleted(credits)(context.Background(), completedFor("screening", "ten-1",
		`{"session_id":"ses-6","completion":"terminated","turn_count":1,"duration_seconds":40}`))
	if err == nil {
		t.Fatal("a failed credit was reported as delivered")
	}
}

func TestAPayloadThatDoesNotDecodeIsRefused(t *testing.T) {
	credits := &fakeCredits{}
	err := creditCompleted(credits)(context.Background(), completedFor("screening", "ten-1", `{`))
	if err == nil || len(credits.calls) != 0 {
		t.Fatalf("err = %v, calls = %v; garbage was billed against", err, credits.calls)
	}
}

func TestAPayloadWithoutASessionIsRefused(t *testing.T) {
	// A credit with no session would fail in the ledger anyway; refusing it
	// here names the actual defect, the event, rather than the ledger.
	credits := &fakeCredits{}
	err := creditCompleted(credits)(context.Background(), completedFor("screening", "ten-1",
		`{"completion":"terminated","duration_seconds":4}`))
	if err == nil || len(credits.calls) != 0 {
		t.Fatalf("err = %v, calls = %v", err, credits.calls)
	}
}
