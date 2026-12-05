package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// T-05: a write that is allowed to fail without failing the request must still
// say that it failed. The writes this guards were already non-fatal by design,
// each for a reason its comment gives; what was missing was any trace of the
// failure, so a broken measurement looked identical to a healthy one.

func capturedDefault(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &out
}

func TestAFailedBestEffortWriteIsLoggedByName(t *testing.T) {
	out := capturedDefault(t)

	bestEffort(context.Background(), "recording coverage", errors.New("database unavailable"))

	line := out.String()
	if !strings.Contains(line, `"level":"WARN"`) ||
		!strings.Contains(line, `"operation":"recording coverage"`) ||
		!strings.Contains(line, `"error":"database unavailable"`) {
		t.Fatalf("logged %q", line)
	}
}

func TestASucceededBestEffortWriteSaysNothing(t *testing.T) {
	out := capturedDefault(t)

	bestEffort(context.Background(), "recording coverage", nil)

	if out.Len() != 0 {
		t.Fatalf("a successful write logged %q", out.String())
	}
}
