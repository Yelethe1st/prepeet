package notification_test

import (
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
)

// Quiet hours, and the wrap that makes them interesting.
//
// A window from 22:00 to 07:00 is the normal one, so the arithmetic that
// only works for a window inside one day is the arithmetic that fails for
// almost everybody. Every case here is stated in the candidate's own zone,
// because a window expressed in local time and applied in UTC would wake
// somebody at the wrong hour from a setting that looked right where they
// set it.

func london(t *testing.T) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skipf("no zone database in this environment: %v", err)
	}
	return zone
}

func nightly(zone *time.Location) notification.QuietHours {
	return notification.QuietHours{
		StartMinute: 22 * 60, EndMinute: 7 * 60, Location: zone, Set: true,
	}
}

func TestAMessageOutsideTheWindowGoesNow(t *testing.T) {
	zone := london(t)
	now := time.Date(2026, 9, 10, 14, 30, 0, 0, zone)

	if got := nightly(zone).SendAfter(now); !got.Equal(now) {
		t.Fatalf("send after = %s, want now", got)
	}
}

func TestAMessageInsideTheWindowWaitsForItToEnd(t *testing.T) {
	zone := london(t)
	cases := map[string]struct {
		now  time.Time
		want time.Time
	}{
		"just after it starts": {
			now:  time.Date(2026, 9, 10, 22, 5, 0, 0, zone),
			want: time.Date(2026, 9, 11, 7, 0, 0, 0, zone),
		},
		"in the small hours, which is the next day already": {
			now:  time.Date(2026, 9, 11, 3, 0, 0, 0, zone),
			want: time.Date(2026, 9, 11, 7, 0, 0, 0, zone),
		},
		"one minute before it ends": {
			now:  time.Date(2026, 9, 11, 6, 59, 0, 0, zone),
			want: time.Date(2026, 9, 11, 7, 0, 0, 0, zone),
		},
	}
	for name, one := range cases {
		t.Run(name, func(t *testing.T) {
			if got := nightly(zone).SendAfter(one.now); !got.Equal(one.want) {
				t.Fatalf("send after = %s, want %s", got, one.want)
			}
		})
	}
}

func TestTheEndOfTheWindowIsNotInsideIt(t *testing.T) {
	// Half open, so a message due at exactly 07:00 goes at 07:00 rather
	// than waiting another day.
	zone := london(t)
	now := time.Date(2026, 9, 11, 7, 0, 0, 0, zone)

	if got := nightly(zone).SendAfter(now); !got.Equal(now) {
		t.Fatalf("send after = %s, want now", got)
	}
}

func TestAWindowInsideOneDayAlsoHolds(t *testing.T) {
	zone := london(t)
	lunch := notification.QuietHours{
		StartMinute: 12 * 60, EndMinute: 13 * 60, Location: zone, Set: true,
	}

	inside := time.Date(2026, 9, 10, 12, 30, 0, 0, zone)
	if got := lunch.SendAfter(inside); !got.Equal(time.Date(2026, 9, 10, 13, 0, 0, 0, zone)) {
		t.Fatalf("send after = %s", got)
	}
	outside := time.Date(2026, 9, 10, 18, 0, 0, 0, zone)
	if got := lunch.SendAfter(outside); !got.Equal(outside) {
		t.Fatalf("send after = %s, want now", got)
	}
}

func TestTheWindowIsReadInTheCandidatesOwnZone(t *testing.T) {
	// The failure this catches: a window expressed in local time and
	// applied in UTC. At this instant it is the small hours in Auckland
	// and the middle of the afternoon in London, and only one of those
	// candidates should be waiting.
	auckland, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Skipf("no zone database in this environment: %v", err)
	}
	instant := time.Date(2026, 9, 10, 15, 0, 0, 0, time.UTC)

	if got := nightly(auckland).SendAfter(instant); got.Equal(instant) {
		t.Fatal("a candidate in the small hours was written to immediately")
	}
	if got := nightly(london(t)).SendAfter(instant); !got.Equal(instant) {
		t.Fatalf("a candidate in the afternoon was made to wait until %s", got)
	}
}

func TestNoQuietHoursMeansNow(t *testing.T) {
	instant := time.Date(2026, 9, 11, 3, 0, 0, 0, time.UTC)

	if got := (notification.QuietHours{}).SendAfter(instant); !got.Equal(instant) {
		t.Fatalf("send after = %s, want now", got)
	}
	// A window of zero length is a window somebody set to nothing, which
	// is not a reason to hold anything.
	zero := notification.QuietHours{StartMinute: 60, EndMinute: 60, Set: true}
	if got := zero.SendAfter(instant); !got.Equal(instant) {
		t.Fatalf("send after = %s, want now", got)
	}
}

func TestAWindowWithNoZoneIsAppliedInUTC(t *testing.T) {
	// The honest reading of a candidate who set hours and never said
	// where they are. Guessing a zone from an address nobody asked for
	// would be worse than applying the window they did state.
	hours := notification.QuietHours{StartMinute: 22 * 60, EndMinute: 7 * 60, Set: true}
	night := time.Date(2026, 9, 11, 2, 0, 0, 0, time.UTC)

	if got := hours.SendAfter(night); !got.Equal(time.Date(2026, 9, 11, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("send after = %s", got)
	}
}
