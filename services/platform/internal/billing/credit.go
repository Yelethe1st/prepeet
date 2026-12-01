package billing

// earlyAbandonSeconds is ADR-0014's first minute: a session that ends
// inside it is recorded in usage and not invoiced.
const earlyAbandonSeconds = 60

// CreditFor decides which of ADR-0014's corrections a finished session is
// owed, from how it ended and how long it actively ran.
//
// completion is the session_completed event's closed set: "terminated" is
// the ending the platform imposed because a provider failed, which is the
// interruption the ADR says is never billable however long it ran.
// Grace expiry ("expired") is deliberately not that: a candidate's
// connection lapsing is not evidence that our transport failed, and the
// event cannot tell the two apart, so it is billed like any other session
// past the first minute.
//
// activeSeconds is the event's duration, which SES-05 defines as active
// time summed per connection epoch. It is the product's one definition of
// how long an interview ran, and using it means a reconnection window a
// candidate spent away is never what pushes a session past the minute.
// DEC-31 records the choice and what it gives away (silence after the
// last spoken segment is not counted, so a silent session reads short).
//
// When both corrections apply the interruption wins, because it names the
// real cause and a session is credited once.
func CreditFor(completion string, activeSeconds int) (reason string, credited bool) {
	if completion == "terminated" {
		return ReasonPlatformInterrupted, true
	}
	if activeSeconds < 0 {
		// A defect upstream, not a session that ran for no time.
		return "", false
	}
	if activeSeconds < earlyAbandonSeconds {
		return ReasonEarlyAbandon, true
	}
	return "", false
}
