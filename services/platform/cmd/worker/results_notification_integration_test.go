//go:build integration

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// PRC-05 against real PostgreSQL: told once, told when they asked to be
// told, and never told about somebody else's screening assessment.

func resultsTeller(t *testing.T) outbox.HandlerFunc {
	t.Helper()
	return notifyResultsReady(resultsNotifier{
		sessions:   interview.NewStore(pool),
		profiles:   candidate.NewStore(pool),
		people:     identity.NewRepository(pool),
		mail:       notification.NewQueue(pool),
		pool:       pool,
		appBaseURL: "https://app.example.test",
		log:        slog.New(slog.NewTextHandler(os.Stderr, nil)),
	})
}

func completedEvent(sessionID, candidateID, purpose string) outbox.Pending {
	payload, _ := json.Marshal(map[string]string{"session_id": sessionID})
	return outbox.Pending{
		Type: "evaluation.completed.v1", Purpose: purpose,
		Actor: outbox.Actor{Type: "service", ID: candidateID}, Payload: payload,
	}
}

// queuedFor answers what is waiting for one recipient, and when it may go.
func queuedFor(t *testing.T, recipient string) []struct {
	Subject   string
	SendAfter time.Time
	Dedupe    string
} {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT subject, next_attempt_at, coalesce(dedupe_key, '')
		 FROM notification.emails WHERE recipient = $1 ORDER BY id`, recipient)
	if err != nil {
		t.Fatalf("reading the queue: %v", err)
	}
	defer rows.Close()
	var queued []struct {
		Subject   string
		SendAfter time.Time
		Dedupe    string
	}
	for rows.Next() {
		var one struct {
			Subject   string
			SendAfter time.Time
			Dedupe    string
		}
		if err := rows.Scan(&one.Subject, &one.SendAfter, &one.Dedupe); err != nil {
			t.Fatalf("scanning: %v", err)
		}
		queued = append(queued, one)
	}
	return queued
}

func TestACandidateIsToldOnceHoweverOftenTheEventArrives(t *testing.T) {
	ctx := context.Background()
	person := newCandidate(t, "results-once@example.test")
	session := newPracticeSession(t, person)
	tell := resultsTeller(t)

	// The workflow retried, the outbox redelivered: the same news twice.
	for i := 0; i < 3; i++ {
		if err := tell(ctx, completedEvent(session, person, "practice")); err != nil {
			t.Fatalf("telling %d: %v", i, err)
		}
	}

	queued := queuedFor(t, "results-once@example.test")
	if len(queued) != 1 {
		t.Fatalf("%d messages about one session", len(queued))
	}
	if queued[0].Dedupe != "results-ready:"+session {
		t.Fatalf("dedupe key = %q", queued[0].Dedupe)
	}
	if queued[0].Subject == "" {
		t.Fatal("the message has no subject")
	}
}

func TestACandidateWhoTurnedTheseOffIsNotWrittenTo(t *testing.T) {
	ctx := context.Background()
	person := newCandidate(t, "results-off@example.test")
	session := newPracticeSession(t, person)
	saveProfile(t, person, candidate.Profile{NotifyResults: false})

	if err := resultsTeller(t)(ctx, completedEvent(session, person, "practice")); err != nil {
		t.Fatalf("telling: %v", err)
	}

	if queued := queuedFor(t, "results-off@example.test"); len(queued) != 0 {
		t.Fatalf("%d messages to somebody who asked for none", len(queued))
	}
}

func TestAMessageDueInTheQuietHoursWaitsRatherThanBeingDropped(t *testing.T) {
	ctx := context.Background()
	person := newCandidate(t, "results-quiet@example.test")
	session := newPracticeSession(t, person)
	// A window covering the whole day, so the test does not depend on
	// what time it is run. What it proves is that the send time moves,
	// and that the message still exists.
	saveProfile(t, person, candidate.Profile{
		NotifyResults: true,
		QuietHours: candidate.QuietHours{
			StartMinute: 0, EndMinute: 1439, Zone: "UTC", Set: true,
		},
	})

	if err := resultsTeller(t)(ctx, completedEvent(session, person, "practice")); err != nil {
		t.Fatalf("telling: %v", err)
	}

	queued := queuedFor(t, "results-quiet@example.test")
	if len(queued) != 1 {
		t.Fatalf("%d messages; a quiet hour is a delay, never a deletion", len(queued))
	}
	if !queued[0].SendAfter.After(time.Now().Add(time.Minute)) {
		t.Fatalf("send after = %s; the message was not deferred", queued[0].SendAfter)
	}
}

func TestAScreeningSessionNeverTellsTheCandidateAnything(t *testing.T) {
	// The employer's assessment arriving is a different message with a
	// different decision behind it, and SCR owns it. This path returns on
	// the purpose before it reads anything at all.
	ctx := context.Background()
	person := newCandidate(t, "results-screening@example.test")
	session := newPracticeSession(t, person)

	if err := resultsTeller(t)(ctx, completedEvent(session, person, "screening")); err != nil {
		t.Fatalf("telling: %v", err)
	}

	if queued := queuedFor(t, "results-screening@example.test"); len(queued) != 0 {
		t.Fatalf("%d messages about a screening assessment", len(queued))
	}
}

// saveProfile writes one candidate's preferences as themselves.
func saveProfile(t *testing.T, userID string, profile candidate.Profile) {
	t.Helper()
	// The arrays are not null in the schema, and the service normalises
	// them before the store sees them. A test that wrote through the
	// store alone would be testing a path production does not take.
	if profile.Disciplines == nil {
		profile.Disciplines = []string{}
	}
	if profile.TargetRoles == nil {
		profile.TargetRoles = []string{}
	}
	if err := candidate.NewStore(pool).Upsert(context.Background(), userID, profile); err != nil {
		t.Fatalf("saving the profile: %v", err)
	}
}

// newCandidate seeds one person with an address to write to.
func newCandidate(t *testing.T, email string) string {
	t.Helper()
	userID := id.New().String()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO identity.users (id, email) VALUES ($1, $2)`, userID, email); err != nil {
		t.Fatalf("seeding the candidate: %v", err)
	}
	return userID
}

// newPracticeSession creates one draft practice session for a candidate,
// carrying the role the message names.
func newPracticeSession(t *testing.T, candidateID string) string {
	t.Helper()
	session := interview.Session{
		ID: id.New().String(), Mode: "practice", CandidateID: candidateID,
		State: "draft", Config: json.RawMessage(`{"role":"Senior Backend Engineer"}`),
	}
	if err := interview.NewStore(pool).Create(context.Background(), session,
		interview.Actor{ID: candidateID, Type: "user"}); err != nil {
		t.Fatalf("creating the session: %v", err)
	}
	return session.ID
}
