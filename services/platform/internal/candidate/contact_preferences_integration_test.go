//go:build integration

package candidate_test

import (
	"context"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The narrow read a sender makes before contacting someone. It answers a
// whole Profile, so every contact preference on it must be the one the
// candidate saved: a flag left at its zero value would read as "do not
// contact" and silently stop whatever sender trusts it.

func TestContactPreferencesAreTheOnesTheCandidateSaved(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	for name, saved := range map[string]candidate.Profile{
		"reminders on, results off": {
			NotifyPracticeReminders: true, NotifyResults: false,
			QuietHours: candidate.QuietHours{StartMinute: 22 * 60, EndMinute: 7 * 60, Zone: "Europe/London", Set: true},
		},
		"reminders off, results on": {NotifyPracticeReminders: false, NotifyResults: true},
	} {
		t.Run(name, func(t *testing.T) {
			owner := freshUser(t)
			if _, err := service().SaveProfile(ctx, owner, saved); err != nil {
				t.Fatalf("saving: %v", err)
			}
			got, err := store.NotificationPreferences(ctx, owner)
			if err != nil {
				t.Fatalf("reading: %v", err)
			}
			if got.NotifyPracticeReminders != saved.NotifyPracticeReminders || got.NotifyResults != saved.NotifyResults {
				t.Fatalf("reminders %v results %v, saved reminders %v results %v",
					got.NotifyPracticeReminders, got.NotifyResults, saved.NotifyPracticeReminders, saved.NotifyResults)
			}
			if got.QuietHours != saved.QuietHours {
				t.Fatalf("quiet hours = %+v, saved %+v", got.QuietHours, saved.QuietHours)
			}
		})
	}
}

func TestSomeoneWhoNeverSavedPreferencesIsContactedByDefault(t *testing.T) {
	got, err := candidate.NewStore(pool).NotificationPreferences(context.Background(), id.New().String())
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if !got.NotifyPracticeReminders || !got.NotifyResults || got.QuietHours.Set {
		t.Fatalf("defaults = %+v, want both kinds of contact on and no quiet hours", got)
	}
}
