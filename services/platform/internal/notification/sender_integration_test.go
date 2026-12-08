//go:build integration

package notification_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
)

// A send that fails. The email must stay owed, with the attempt and the
// reason recorded so the backoff and the dead letter can act on them, and the
// warning an operator reads must name the mail id and never the address: the
// address is personal data, and the id is enough to find the row.

func TestAFailedSendIsRecordedForRetryWithoutLoggingTheAddress(t *testing.T) {
	ctx := t.Context()
	queue := notification.NewQueue(pool)
	const recipient = "unreachable.person@example.test"
	mailID := enqueueOne(t, queue, recipient)

	var logged bytes.Buffer
	sender := notification.NewSender(queue, &recordingTransport{fail: true},
		slog.New(slog.NewTextHandler(&logged, nil)))

	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { _ = sender.Run(runCtx); close(done) }()

	var attempts int
	var sentAt *time.Time
	var lastError *string
	deadline := time.Now().Add(8 * time.Second)
	for {
		if err := pool.QueryRow(ctx,
			"SELECT attempts, sent_at, last_error FROM notification.emails WHERE id = $1", mailID).
			Scan(&attempts, &sentAt, &lastError); err != nil {
			t.Fatalf("reading: %v", err)
		}
		if attempts > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sender never attempted the email")
		}
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	<-done

	if sentAt != nil {
		t.Fatal("a send the transport refused was recorded as sent")
	}
	if lastError == nil || *lastError != "transport down" {
		t.Fatalf("last error = %v, want the transport's reason for the operator", lastError)
	}
	log := logged.String()
	if !strings.Contains(log, mailID) {
		t.Fatalf("the warning does not name the mail id an operator looks up:\n%s", log)
	}
	if strings.Contains(log, recipient) || strings.Contains(log, "unreachable.person") {
		t.Fatalf("the recipient's address reached the log:\n%s", log)
	}
}
