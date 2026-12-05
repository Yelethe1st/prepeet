package main

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

// ADR-0025: under the practice profile no screen-mode session is created or
// started, whatever reaches the adapters. The router already answers 404 for
// every screening operation; this is the refusal behind it, so an operation
// tagged wrongly still cannot start one. Checked before any store is touched,
// which is why the adapters here have none.

func TestUnderPracticeAScreeningSessionIsNotCreated(t *testing.T) {
	t.Parallel()

	adapter := screeningAdapter{profile: config.ProfilePractice}
	_, err := adapter.StartScreeningSession(context.Background(), "candidate", api.ScreeningStart{})
	if !errors.Is(err, api.ErrScreeningNotOffered) {
		t.Fatalf("err = %v, want ErrScreeningNotOffered", err)
	}
}

func TestUnderPracticeAScreeningInterviewIsNotStarted(t *testing.T) {
	t.Parallel()

	adapter := interviewAdapter{profile: config.ProfilePractice}
	_, err := adapter.StartScreening(context.Background(), "candidate", "session")
	if !errors.Is(err, api.ErrScreeningNotOffered) {
		t.Fatalf("err = %v, want ErrScreeningNotOffered", err)
	}
}
