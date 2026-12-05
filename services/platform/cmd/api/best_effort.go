package main

import (
	"context"
	"log/slog"
)

// bestEffort reports a write that was allowed to fail.
//
// Some writes are deliberately not fatal: a measurement, a coverage fact, a
// fulfilled accommodation. Each site says why failing the request would cost
// more than losing the write. That reasoning holds only if somebody can see the
// write was lost, so the failure is logged here at warning level, by the name
// of the operation, instead of being discarded with `_ =` and leaving a broken
// write indistinguishable from a healthy one.
//
// It logs through the default logger, which main sets to the scrubbing,
// trace-correlated one, so the line carries the request's trace and never the
// candidate's content.
func bestEffort(ctx context.Context, operation string, err error) {
	if err == nil {
		return
	}
	slog.WarnContext(ctx, "a best-effort write failed and was skipped",
		slog.String("operation", operation), slog.String("error", err.Error()))
}
