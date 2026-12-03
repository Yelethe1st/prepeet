package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
)

// The alert DEC-35 and DEC-38 left open: a request past its deadline, or one
// nobody has started, tells somebody instead of waiting to be noticed. The
// watcher logs a warning a pager rule can match, and emails the privacy team
// at most one digest a day, counts only.

type fixedHealth struct {
	health privacy.Health
	err    error
}

func (f fixedHealth) Health(context.Context, time.Time) (privacy.Health, error) {
	return f.health, f.err
}

type sentDigest struct {
	recipient, key string
	digest         notification.PrivacyRequestsDigest
}

type digestBox struct {
	sent []sentDigest
	seen map[string]bool
}

// SendDigest behaves as EnqueueOnce does: one message per key, a repeat is
// "already sent" rather than an error.
func (d *digestBox) SendDigest(_ context.Context, recipient, key string, digest notification.PrivacyRequestsDigest) (bool, error) {
	if d.seen == nil {
		d.seen = map[string]bool{}
	}
	if d.seen[key] {
		return false, nil
	}
	d.seen[key] = true
	d.sent = append(d.sent, sentDigest{recipient, key, digest})
	return true, nil
}

func watchWith(health privacy.Health, recipient string, logs *bytes.Buffer) (*privacyWatch, *digestBox) {
	box := &digestBox{}
	day := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	return newPrivacyWatch(fixedHealth{health: health}, box, recipient,
		slog.New(slog.NewTextHandler(logs, nil)), func() time.Time { return day }), box
}

func TestAnOverdueRequestWarnsAndEmailsTheTeamOnceADay(t *testing.T) {
	var logs bytes.Buffer
	watch, box := watchWith(privacy.Health{Overdue: 2, DueSoon: 1, Waiting: 1, OldestOverdue: 50 * time.Hour},
		"privacy@example.com", &logs)

	for range 3 { // the watcher ticks every few minutes; the team hears once
		if _, err := watch.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(box.sent) != 1 {
		t.Fatalf("sent %d digests, want one for the day", len(box.sent))
	}
	got := box.sent[0]
	if got.recipient != "privacy@example.com" || got.key != "privacy-requests:2026-12-03" ||
		got.digest != (notification.PrivacyRequestsDigest{Overdue: 2, DueSoon: 1, Waiting: 1}) {
		t.Fatalf("sent %+v", got)
	}
	// The warning a pager rule matches, with counts and nothing else.
	if !strings.Contains(logs.String(), "data requests are overdue") || !strings.Contains(logs.String(), "overdue=2") {
		t.Fatalf("no overdue warning:\n%s", logs.String())
	}
}

func TestAWaitingRequestEmailsWithoutAnOverdueWarning(t *testing.T) {
	// A new deletion request nobody has started is DEC-38's case: the team
	// is told, though nothing is late yet.
	var logs bytes.Buffer
	watch, box := watchWith(privacy.Health{Waiting: 1}, "privacy@example.com", &logs)
	if _, err := watch.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(box.sent) != 1 || box.sent[0].digest.Waiting != 1 {
		t.Fatalf("sent %+v", box.sent)
	}
	if strings.Contains(logs.String(), "overdue") {
		t.Fatalf("a request on time was reported overdue:\n%s", logs.String())
	}
}

func TestAQuietQueueTellsNobody(t *testing.T) {
	var logs bytes.Buffer
	watch, box := watchWith(privacy.Health{}, "privacy@example.com", &logs)
	if _, err := watch.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(box.sent) != 0 || strings.Contains(logs.String(), "level=WARN") {
		t.Fatalf("a quiet queue raised something: sent %v\n%s", box.sent, logs.String())
	}
}

func TestWithoutATeamAddressItStillWarns(t *testing.T) {
	var logs bytes.Buffer
	watch, box := watchWith(privacy.Health{Overdue: 1}, "", &logs)
	if _, err := watch.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(box.sent) != 0 {
		t.Fatalf("emailed with no address: %v", box.sent)
	}
	if !strings.Contains(logs.String(), "data requests are overdue") {
		t.Fatalf("no warning without an address:\n%s", logs.String())
	}
}

func TestRecoveryIsSaidOnce(t *testing.T) {
	var logs bytes.Buffer
	health := &mutableHealth{health: privacy.Health{Overdue: 1}}
	watch := newPrivacyWatch(health, &digestBox{}, "", slog.New(slog.NewTextHandler(&logs, nil)), time.Now)
	_, _ = watch.Check(context.Background())
	health.health = privacy.Health{}
	_, _ = watch.Check(context.Background())
	_, _ = watch.Check(context.Background())
	if strings.Count(logs.String(), "no data requests are overdue now") != 1 {
		t.Fatalf("recovery said %d times:\n%s", strings.Count(logs.String(), "no data requests are overdue now"), logs.String())
	}
}

type mutableHealth struct{ health privacy.Health }

func (m *mutableHealth) Health(context.Context, time.Time) (privacy.Health, error) {
	return m.health, nil
}

func TestAnUnreadableQueueIsAnErrorNotSilence(t *testing.T) {
	watch := newPrivacyWatch(fixedHealth{err: errors.New("connection refused")}, &digestBox{}, "x@example.com",
		slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), time.Now)
	if _, err := watch.Check(context.Background()); err == nil {
		t.Fatal("an unreadable queue was reported as healthy")
	}
}
