package notification

// Quiet hours: when a message may first arrive.
//
// PRC-05 asks that preferences and quiet hours be respected. The queue
// already drains by next_attempt_at, so honouring a quiet window is a
// question of what time to write there rather than a new holding place.
//
// The arithmetic is deliberately small and pure, because the interesting
// cases are all about wrapping midnight, and a window that runs from 22:00
// to 07:00 is the normal one rather than the exception.

import "time"

// QuietHours is a candidate's own window, in minutes from local midnight,
// with the zone that makes them mean something.
//
// The zero value is no quiet hours at all, which is what a candidate who
// has not said anything has. Absent is not the same as a window of zero
// length: one is "any time is fine" and the other is a window somebody set
// to nothing.
type QuietHours struct {
	StartMinute int
	EndMinute   int
	// Location is the candidate's zone. Nil applies the window in UTC,
	// which is the honest reading of a candidate who set hours and never
	// said where they are: guessing a zone from an address nobody asked
	// for would be worse.
	Location *time.Location
	// Set says whether the candidate has quiet hours at all.
	Set bool
}

// SendAfter answers when a message may first be sent.
//
// Now, unless now is inside the quiet window, in which case the moment the
// window ends. A message deferred out of the small hours arrives at the
// start of the day rather than being dropped: the news is still wanted,
// just not at 3am.
func (q QuietHours) SendAfter(now time.Time) time.Time {
	if !q.Set || q.StartMinute == q.EndMinute {
		return now
	}
	zone := q.Location
	if zone == nil {
		zone = time.UTC
	}
	local := now.In(zone)
	minute := local.Hour()*60 + local.Minute()
	if !q.contains(minute) {
		return now
	}

	// The next local midnight-relative moment the window ends. A window
	// that wraps midnight ends tomorrow when we are before midnight and
	// today when we are after it, which is the whole of the wrap case.
	end := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone).
		Add(time.Duration(q.EndMinute) * time.Minute)
	if !end.After(local) {
		end = end.AddDate(0, 0, 1)
	}
	return end
}

// contains reports whether a minute of the local day is inside the window,
// wrapping midnight when the end is before the start.
func (q QuietHours) contains(minute int) bool {
	if q.StartMinute < q.EndMinute {
		return minute >= q.StartMinute && minute < q.EndMinute
	}
	return minute >= q.StartMinute || minute < q.EndMinute
}
