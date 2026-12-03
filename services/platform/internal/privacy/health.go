package privacy

import (
	"context"
	"fmt"
	"time"

	privacydb "github.com/Yelethe1st/prepeet/services/platform/internal/privacy/db"
)

// Health is how the privacy team's queue stands, in counts only. It carries
// no identifier because the reader is the watcher that alerts the team, and
// the team reads who asked for what through opsctl, as named operators.
type Health struct {
	// Overdue counts open requests past their due date.
	Overdue int
	// DueSoon counts open requests due within the next seven days.
	DueSoon int
	// Waiting counts open requests nobody has started.
	Waiting int
	// OldestOverdue is how far past due the most overdue request is.
	OldestOverdue time.Duration
}

// NeedsAttention reports whether the team should be told anything.
func (h Health) NeedsAttention() bool {
	return h.Overdue > 0 || h.DueSoon > 0 || h.Waiting > 0
}

// Health reads the queue's standing at now. It needs no scope: the function
// it calls returns counts and nothing else (migration 0089).
func (s *Store) Health(ctx context.Context, now time.Time) (Health, error) {
	row, err := privacydb.New(s.pool).RequestHealth(ctx, now)
	if err != nil {
		return Health{}, fmt.Errorf("privacy: reading the queue's health: %w", err)
	}
	return Health{
		Overdue: int(row.Overdue), DueSoon: int(row.DueSoon), Waiting: int(row.Waiting),
		OldestOverdue: time.Duration(row.OldestOverdueSeconds) * time.Second,
	}, nil
}
