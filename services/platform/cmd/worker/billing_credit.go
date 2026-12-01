package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// startCredits is what the credit consumer needs from the ledger.
type startCredits interface {
	CreditStart(ctx context.Context, tenantID, sessionID, reason string) error
}

// creditCompleted applies ADR-0014's corrections when a session finishes.
//
// It consumes session_completed rather than running inside the seal because
// the seal is idempotent to its receipt: a crash after sealing and before a
// credit would retry into the receipt path and never credit. The outbox
// delivers until the handler succeeds, and the ledger's exactly-once guard
// makes every delivery after the first a no-op, so the credit is neither
// lost nor doubled.
//
// Only screening is considered. Practice reserves no start (ADR-0014), so
// there is nothing to correct, and asking would fail on every short
// practice session.
func creditCompleted(ledger startCredits) outbox.HandlerFunc {
	return func(ctx context.Context, event outbox.Pending) error {
		if event.Purpose != "screening" {
			return nil
		}
		var payload struct {
			SessionID       string `json:"session_id"`
			Completion      string `json:"completion"`
			DurationSeconds int    `json:"duration_seconds"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf("decoding %s: %w", event.Type, err)
		}
		if payload.SessionID == "" {
			return fmt.Errorf("%s names no session to credit", event.Type)
		}

		reason, credited := billing.CreditFor(payload.Completion, payload.DurationSeconds)
		if !credited {
			return nil
		}
		err := ledger.CreditStart(ctx, event.TenantID, payload.SessionID, reason)
		if errors.Is(err, billing.ErrAlreadyMetered) {
			return nil // an earlier delivery credited it
		}
		return err
	}
}
