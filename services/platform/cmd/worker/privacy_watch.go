package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"

	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/platform/telemetry"
)

// The alert DEC-35 and DEC-38 left open. A data request has a deadline the
// person was given when they asked, and until this nothing told anybody when
// one was close to it, past it, or never started: the privacy team found out
// by running the queue. The watcher reads the queue's standing in counts,
// records it as metrics, logs a warning a pager rule can match while
// anything is overdue, and emails the team one digest a day when anything
// needs them.
//
// Counts only, all the way through. Who asked for what is read through
// opsctl, as a named operator, and audited; a log line or an email that
// named a person would put that somewhere far less careful.

// privacyWatchInterval is how often the queue is read. A deadline is days
// away, so minutes is plenty, and the digest is once a day however often
// this runs.
const privacyWatchInterval = 15 * time.Minute

type queueHealth interface {
	Health(ctx context.Context, now time.Time) (privacy.Health, error)
}

type digestSender interface {
	SendDigest(ctx context.Context, recipient, dedupeKey string, digest notification.PrivacyRequestsDigest) (bool, error)
}

type privacyWatch struct {
	health    queueHealth
	mail      digestSender
	recipient string
	log       *slog.Logger
	now       func() time.Time

	breaching bool
	overdue   metric.Int64Gauge
	dueSoon   metric.Int64Gauge
	waiting   metric.Int64Gauge
}

func newPrivacyWatch(health queueHealth, mail digestSender, recipient string, log *slog.Logger, now func() time.Time) *privacyWatch {
	meter := telemetry.Meter("cmd/worker/privacy")
	return &privacyWatch{
		health: health, mail: mail, recipient: recipient, log: log, now: now,
		overdue: mustGauge(meter, "prepeet.privacy.requests.overdue", "Open data requests past their due date."),
		dueSoon: mustGauge(meter, "prepeet.privacy.requests.due_soon", "Open data requests due within seven days."),
		waiting: mustGauge(meter, "prepeet.privacy.requests.waiting", "Open data requests nobody has started."),
	}
}

func mustGauge(meter metric.Meter, name, description string) metric.Int64Gauge {
	gauge, err := meter.Int64Gauge(name, metric.WithDescription(description))
	if err != nil {
		panic("privacy watch: building " + name + ": " + err.Error())
	}
	return gauge
}

// Check takes one reading and acts on it.
func (w *privacyWatch) Check(ctx context.Context) (privacy.Health, error) {
	now := w.now()
	health, err := w.health.Health(ctx, now)
	if err != nil {
		return privacy.Health{}, fmt.Errorf("privacy watch: reading the queue: %w", err)
	}
	w.overdue.Record(ctx, int64(health.Overdue))
	w.dueSoon.Record(ctx, int64(health.DueSoon))
	w.waiting.Record(ctx, int64(health.Waiting))

	switch {
	case health.Overdue > 0:
		w.breaching = true
		// Warning, matched by the pager rule: a person was promised an answer
		// by now and has not had one.
		w.log.WarnContext(ctx, "data requests are overdue",
			slog.Int("overdue", health.Overdue),
			slog.Float64("oldest_overdue_hours", health.OldestOverdue.Hours()),
			slog.Int("due_soon", health.DueSoon),
			slog.Int("waiting", health.Waiting))
	case w.breaching:
		w.breaching = false
		w.log.InfoContext(ctx, "no data requests are overdue now")
	}

	if w.recipient != "" && health.NeedsAttention() {
		// One a day, keyed by the date: the outbox-style dedupe in the queue
		// makes the fifth tick of the day a no-op rather than a fifth email.
		if _, err := w.mail.SendDigest(ctx, w.recipient, "privacy-requests:"+now.UTC().Format("2006-01-02"),
			notification.PrivacyRequestsDigest{
				Overdue: health.Overdue, DueSoon: health.DueSoon, Waiting: health.Waiting,
			}); err != nil {
			return health, fmt.Errorf("privacy watch: queueing the digest: %w", err)
		}
	}
	return health, nil
}

// Run checks until ctx is cancelled. A failed reading is logged and tried
// again next tick: a watcher that exited on a transient error would stop
// alerting at exactly the moment it was needed.
func (w *privacyWatch) Run(ctx context.Context) {
	ticker := time.NewTicker(privacyWatchInterval)
	defer ticker.Stop()
	for {
		if _, err := w.Check(ctx); err != nil && ctx.Err() == nil {
			w.log.ErrorContext(ctx, "the privacy queue could not be checked",
				slog.String("error", telemetry.Scrub(err.Error())))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// queueDigest sends the digest through the notification queue, once per key.
type queueDigest struct {
	pool  *pgxpool.Pool
	queue *notification.Queue
}

func (q queueDigest) SendDigest(ctx context.Context, recipient, dedupeKey string, digest notification.PrivacyRequestsDigest) (bool, error) {
	tx, err := q.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	stored, err := q.queue.EnqueueOnce(ctx, tx, recipient, dedupeKey, time.Now(), digest)
	if err != nil {
		return false, err
	}
	return stored, tx.Commit(ctx)
}
