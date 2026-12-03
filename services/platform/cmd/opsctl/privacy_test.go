package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
)

// The privacy team's commands: reading the queue, and recording progress
// with words the person will read. Parsing and rendering are tested without
// a database; the store's rules and policies are internal/privacy's.

func TestRecordingReadsAStateEvidenceAndTheNote(t *testing.T) {
	requestID, progress, err := parseRecord([]string{
		"01a2387b-42fd-7000-98ef-5508e3739fa5", "partly_completed",
		"--evidence", "Export delivered, reference EXP-1042",
		"Your", "export", "was", "sent.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if requestID != "01a2387b-42fd-7000-98ef-5508e3739fa5" || progress.State != privacy.StatePartlyCompleted ||
		progress.Evidence != "Export delivered, reference EXP-1042" || progress.Note != "Your export was sent." {
		t.Fatalf("parsed %s %+v", requestID, progress)
	}
}

func TestRecordingWithoutEvidenceLeavesItEmpty(t *testing.T) {
	_, progress, err := parseRecord([]string{
		"01a2387b-42fd-7000-98ef-5508e3739fa5", "in_progress", "Started", "collecting.",
	})
	if err != nil || progress.Evidence != "" || progress.Note != "Started collecting." {
		t.Fatalf("progress %+v, err %v", progress, err)
	}
}

func TestRecordingRefusesWhatCannotBeRecorded(t *testing.T) {
	cases := map[string][]string{
		"nothing":                {},
		"not a request id":       {"req-1", "in_progress", "note"},
		"no state":               {"01a2387b-42fd-7000-98ef-5508e3739fa5"},
		"no note":                {"01a2387b-42fd-7000-98ef-5508e3739fa5", "in_progress"},
		"evidence with no value": {"01a2387b-42fd-7000-98ef-5508e3739fa5", "completed", "--evidence"},
	}
	for name, args := range cases {
		if _, _, err := parseRecord(args); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestTheQueueShowsWhatIsDueFirstAndWhatWasAsked(t *testing.T) {
	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	out := queueLines([]privacy.Queued{
		{ID: "r-1", UserID: "u-1", Kind: privacy.KindCorrection, Detail: "Surname is Okafor.",
			DueAt: due, State: privacy.StateInProgress},
		{ID: "r-2", UserID: "u-2", Kind: privacy.KindExport, DueAt: due.Add(24 * time.Hour), State: privacy.StateReceived},
	}, due.Add(-48*time.Hour))
	for _, want := range []string{"r-1", "correction", "in_progress", "Surname is Okafor.", "r-2", "2 days"} {
		if !strings.Contains(out, want) {
			t.Fatalf("queue output lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "r-1") > strings.Index(out, "r-2") {
		t.Fatalf("queue out of order:\n%s", out)
	}
	if empty := queueLines(nil, due); !strings.Contains(empty, "No open data requests") {
		t.Fatalf("empty queue: %q", empty)
	}
}

func TestAnOverdueRequestSaysSo(t *testing.T) {
	due := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	out := queueLines([]privacy.Queued{{ID: "r-3", Kind: privacy.KindDeletion, DueAt: due, State: privacy.StateReceived}},
		due.Add(72*time.Hour))
	if !strings.Contains(out, "OVERDUE") {
		t.Fatalf("an overdue request reads as on time:\n%s", out)
	}
}

func TestAPurgeSaysWhatItEmptied(t *testing.T) {
	if out := purgeLines(nil); !strings.Contains(out, "No expired copies") {
		t.Fatalf("empty purge: %q", out)
	}
	out := purgeLines([]string{"r-1"})
	if !strings.Contains(out, "Purged 1 expired copy") || !strings.Contains(out, "r-1") {
		t.Fatalf("one purged: %q", out)
	}
	if out := purgeLines([]string{"r-1", "r-2"}); !strings.Contains(out, "2 expired copies") {
		t.Fatalf("two purged: %q", out)
	}
}
