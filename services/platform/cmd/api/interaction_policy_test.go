package main

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The assembled boundary's own completion kind maps to the signal the agent
// actually saw. It used to fold to "done answering" whatever the kind, which
// counted every silence timeout as an explicit ending and left the server's
// assembler with nothing to assemble.
func TestABoundaryFoldsToTheSignalTheAgentSaw(t *testing.T) {
	pacing := interview.PacingPolicy{SilenceToleranceMS: 2_000, AccommodationFactor: 1, PersonaPatienceScale: 1}
	cases := map[string]struct {
		kind string
		want interview.SignalKind
		at   int64
	}{
		"silence":       {"silence_timeout", interview.SignalSilence, 12_000},
		"push to talk":  {"push_to_talk_release", interview.SignalPushToTalkReleased, 10_000},
		"explicit done": {"explicit_done", interview.SignalDoneAnswering, 10_000},
		"maximum":       {"maximum_length", interview.SignalSilence, 12_000},
		"legacy agent":  {"", interview.SignalDoneAnswering, 10_000},
	}
	for name, c := range cases {
		got := boundarySignal(c.kind, 10_000, pacing)
		if got.Kind != c.want || got.AtMS != c.at {
			t.Fatalf("%s: %s at %d, want %s at %d", name, got.Kind, got.AtMS, c.want, c.at)
		}
	}
}
