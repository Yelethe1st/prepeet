package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// Telling a candidate their own results are ready: PRC-05.
//
// Four contexts meet here and nowhere else. Evaluation says a result
// landed, interview says whose session it was and what it was for,
// candidate says whether they want to hear about it and when they would
// rather not, identity says where to write. cmd composes them.
//
// The three properties the ticket asks for are each structural rather
// than remembered. Once per session is the queue's dedupe key, so a
// retried workflow or a redelivered event enqueues nothing. Quiet hours
// are a send-after time rather than a decision to drop, because the news
// is still wanted, just not at three in the morning. And a screening
// session never reaches this at all: it returns on the purpose before it
// reads anything, because a candidate being told an employer now has
// their assessment is a different message with a different decision
// behind it, and SCR owns it.

// resultsNotifier is what this handler needs of each context.
type resultsNotifier struct {
	sessions *interview.Store
	profiles *candidate.Store
	people   *identity.PostgresRepository
	mail     *notification.Queue
	// pool is where the enqueue's transaction comes from. The queue takes
	// one rather than opening its own, because ordinarily an email commits
	// with the state change that wants it sent; here the state change
	// already happened, so this handler owns the transaction.
	pool *pgxpool.Pool
	// appBaseURL is where a candidate reads their own results. Empty
	// disables the notification rather than sending a link to nowhere: an
	// email whose only purpose is a link is worse than no email when the
	// link cannot be built.
	appBaseURL string
	log        *slog.Logger
}

// notifyResultsReady turns evaluation.completed.v1 into one email.
//
// Never fails the event. A notification is a courtesy on top of a result
// that already exists, and letting an email problem hold the outbox would
// stop the state machine that publishes results for everyone else.
func notifyResultsReady(notifier resultsNotifier) outbox.HandlerFunc {
	return func(ctx context.Context, event outbox.Pending) error {
		if event.Purpose != "practice" {
			// A screening candidate is told by the screening flow, under
			// its own disclosure rules. Returning here is what makes
			// PRC-05's third box structural rather than a filter somebody
			// could reorder.
			return nil
		}
		if notifier.appBaseURL == "" {
			return nil
		}

		var payload struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf("decoding %s: %w", event.Type, err)
		}
		candidateID := event.Actor.ID

		preferences, err := notifier.profiles.NotificationPreferences(ctx, candidateID)
		if err != nil {
			notifier.log.Warn("could not read notification preferences; not sending",
				slog.String("session_id", payload.SessionID))
			return nil
		}
		if !preferences.NotifyResults {
			return nil
		}

		session, err := notifier.sessions.Get(ctx, payload.SessionID, "practice", candidateID, "")
		if err != nil {
			notifier.log.Warn("could not read the session; not sending",
				slog.String("session_id", payload.SessionID))
			return nil
		}
		person, err := notifier.people.FindUserByID(ctx, candidateID)
		recipient := person.Email
		if err != nil || recipient == "" {
			notifier.log.Warn("no address for the candidate; not sending",
				slog.String("session_id", payload.SessionID))
			return nil
		}

		sendAfter := quietHoursOf(preferences).SendAfter(time.Now())
		tx, err := notifier.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		stored, err := notifier.mail.EnqueueOnce(ctx, tx, recipient,
			"results-ready:"+payload.SessionID, sendAfter,
			notification.PracticeResultsReady{
				Role: roleOf(session),
				Link: fmt.Sprintf("%s/session/%s/results", notifier.appBaseURL, payload.SessionID),
			})
		if err != nil {
			notifier.log.Warn("the results notification could not be queued",
				slog.String("session_id", payload.SessionID), slog.String("error", err.Error()))
			return nil
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		if stored {
			notifier.log.Info("results notification queued",
				slog.String("session_id", payload.SessionID),
				slog.Time("send_after", sendAfter))
		}
		return nil
	}
}

// quietHoursOf translates the candidate's stored window for the queue.
//
// A zone this process cannot load is applied as UTC rather than ignored:
// the candidate asked not to be disturbed, and honouring that in the
// wrong hour is closer to their intent than not honouring it at all. The
// zone is validated when it is saved, so this is the residual case of a
// zone database that changed underneath a stored name.
func quietHoursOf(profile candidate.Profile) notification.QuietHours {
	hours := notification.QuietHours{
		StartMinute: profile.QuietHours.StartMinute,
		EndMinute:   profile.QuietHours.EndMinute,
		Set:         profile.QuietHours.Set,
	}
	if profile.QuietHours.Zone != "" {
		if location, err := time.LoadLocation(profile.QuietHours.Zone); err == nil {
			hours.Location = location
		}
	}
	return hours
}

// roleOf reads what the session was for, so somebody with several sessions
// knows which one the message is about. Never an outcome: a role title is
// what they chose, not what anybody concluded.
func roleOf(session interview.Session) string {
	var config struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(session.Config, &config); err != nil || config.Role == "" {
		return "practice"
	}
	return config.Role
}
