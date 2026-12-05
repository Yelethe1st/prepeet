//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview/interviewtest"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// A candidate deletes one practice session and keeps their progress
// (DEC-37), against real PostgreSQL. What the session was, said and earned
// goes; what other sessions earned stays; and what progression reads next
// is recalculated from what remains.

func freshCandidate(t *testing.T) string {
	t.Helper()
	candidate := id.New().String()
	if _, err := usagePool.Exec(context.Background(), `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		candidate, "erase-"+candidate+"@example.com"); err != nil {
		t.Fatalf("seeding: %v", err)
	}
	return candidate
}

// finishedPractice takes a practice session through a real interview to
// review_ready: an attempt, something said, a seal, an evaluation stage.
func finishedPractice(t *testing.T, candidate string) interview.Session {
	t.Helper()
	ctx := context.Background()
	store := interview.NewStore(usagePool)
	actor := interview.Actor{ID: candidate, Type: "user"}
	session := interviewtest.Practice(candidate, interviewtest.Blueprint("bp_erase"))
	if err := store.Create(ctx, session, actor); err != nil {
		t.Fatalf("create: %v", err)
	}
	walk := func(to interview.State) interview.Session {
		t.Helper()
		current, err := store.Get(ctx, session.ID, "practice", candidate, "")
		if err != nil {
			t.Fatal(err)
		}
		next, err := store.Transition(ctx, current, to, interview.Effects{}, actor)
		if err != nil {
			t.Fatalf("to %s: %v", to, err)
		}
		return next
	}
	walk(interview.StateComposing)
	walk(interview.StateReady)
	connecting := walk(interview.StateConnecting)
	if _, err := interview.NewEvents(store).BeginAttempt(ctx, connecting); err != nil {
		t.Fatal(err)
	}
	adapter := liveAdapter()
	ack, err := adapter.IngestEvents(ctx, candidate, session.ID, 1, []api.ControlEventIn{{
		EventID: id.New().String(), Sequence: 1, Type: "transcript.segment.final",
		Payload: json.RawMessage(`{"speaker":"candidate","text":"An answer I would rather forget.",
			"start_ms":0,"end_ms":2000,"confidence":0.9,
			"words":[{"w":"An","start_ms":0,"end_ms":100,"confidence":0.9}]}`),
		OccurredAt: time.Now(),
	}})
	if err != nil || ack.Accepted != 1 {
		t.Fatalf("ingesting: %+v %v", ack, err)
	}
	walk(interview.StateInProgress)
	// Sealing hands the session to evaluation itself.
	if _, err := adapter.CompleteInterview(ctx, candidate, session.ID, 1, 1); err != nil {
		t.Fatalf("sealing: %v", err)
	}
	return walk(interview.StateReviewReady)
}

func observed(t *testing.T, candidate, sessionID, competency, band string) progression.Observation {
	t.Helper()
	ctx := context.Background()
	store := progression.NewStore(usagePool)
	owner := progression.Owner{Mode: "practice", CandidateID: candidate}
	observation := progression.Observation{
		SessionID: sessionID, EvaluationID: id.New().String(),
		CompetencyID: competency, Status: "assessed", Band: band,
		Confidence: "medium", EvidenceCount: 3, Supporting: 2,
		RubricReference: "rubric/practice-default", RubricVersion: "1.0.0",
		RubricDigest: "sha256:1", AggregationVersion: "aggregate-1",
		ExtractionVersion: "evidence-1", ModelVersion: "none", PolicyVersion: "none",
		ObservedAt: time.Now(),
	}
	if err := store.Append(ctx, owner, []progression.Observation{observation}); err != nil {
		t.Fatalf("observing: %v", err)
	}
	return observation
}

func goalOn(t *testing.T, candidate, competency, target string) progression.Goal {
	t.Helper()
	goal := progression.Goal{
		ID: id.New().String(), Origin: progression.GoalFromGap,
		OriginReference: "readiness/backend-engineer", CompetencyID: competency,
		TargetBand: target, RubricReference: "rubric/practice-default",
		Bands:  []string{"emerging", "developing", "solid", "strong"},
		Status: progression.GoalActive,
	}
	if err := progression.NewStore(usagePool).CreateGoal(context.Background(),
		progression.Owner{Mode: "practice", CandidateID: candidate}, goal); err != nil {
		t.Fatalf("goal: %v", err)
	}
	return goal
}

// count reads as the migrator, past every policy, so a zero means the rows
// are gone rather than that the reader could not see them.
func count(t *testing.T, query string, args ...any) int {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var n int
	if err := conn.QueryRow(ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func milestonesOf(t *testing.T, candidate, goalID string) []string {
	t.Helper()
	tracked, err := progression.NewStore(usagePool).TrackGoals(context.Background(),
		progression.Owner{Mode: "practice", CandidateID: candidate}, time.Now())
	if err != nil {
		t.Fatalf("tracking: %v", err)
	}
	for _, progress := range tracked {
		if progress.Goal.ID != goalID {
			continue
		}
		bands := []string{}
		for _, milestone := range progress.Milestones {
			bands = append(bands, milestone.Band)
		}
		return bands
	}
	t.Fatalf("goal %s not tracked", goalID)
	return nil
}

func TestDeletingAPracticeSessionTakesWhatItEarnedAndKeepsTheRest(t *testing.T) {
	ctx := context.Background()
	candidate := freshCandidate(t)
	forgotten := finishedPractice(t, candidate)
	kept := finishedPractice(t, candidate)
	goal := goalOn(t, candidate, "systems-design", "strong")

	// The forgotten session reached solid; the kept one only developing.
	observed(t, candidate, forgotten.ID, "systems-design", "solid")
	observed(t, candidate, kept.ID, "systems-design", "developing")
	// A milestone is a band the evidence reached, once each.
	if reached := milestonesOf(t, candidate, goal.ID); !sameBands(reached, "solid", "developing") {
		t.Fatalf("before: reached %v, want solid and developing", reached)
	}

	erased, err := interview.NewStore(usagePool).ErasePractice(ctx, candidate, forgotten.ID,
		interview.Actor{ID: candidate, Type: "user"})
	if err != nil {
		t.Fatalf("erasing: %v", err)
	}
	if len(erased.SessionIDs) != 1 || erased.SessionIDs[0] != forgotten.ID || erased.Removed["sessions"] != 1 {
		t.Fatalf("erased = %+v", erased)
	}

	for query, want := range map[string]int{
		`SELECT count(*) FROM interview.sessions WHERE id = $1`:               0,
		`SELECT count(*) FROM interview.control_events WHERE session_id = $1`: 0,
		`SELECT count(*) FROM interview.seals WHERE session_id = $1`:          0,
		`SELECT count(*) FROM interview.attempts WHERE session_id = $1`:       0,
		`SELECT count(*) FROM progression.observations WHERE session_id = $1`: 0,
	} {
		if got := count(t, query, forgotten.ID); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM interview.sessions WHERE id = $1`:               1,
		`SELECT count(*) FROM interview.control_events WHERE session_id = $1`: 1,
		`SELECT count(*) FROM interview.seals WHERE session_id = $1`:          1,
		`SELECT count(*) FROM progression.observations WHERE session_id = $1`: 1,
	} {
		if got := count(t, query, kept.ID); got != want {
			t.Errorf("kept: %s = %d, want %d", query, got, want)
		}
	}

	// Recalculated on the next read: solid is gone with the evidence that
	// earned it, developing stands on what remains, and the goal itself
	// stays because the candidate set it.
	if reached := milestonesOf(t, candidate, goal.ID); !sameBands(reached, "developing") {
		t.Fatalf("after: reached %v, want developing only", reached)
	}

	// The guards are back: nothing else can delete from these tables.
	if count(t, `SELECT count(*) FROM pg_class WHERE oid = 'interview.control_events'::regclass AND relforcerowsecurity`) != 1 {
		t.Fatal("row-level security was left unforced after the deletion")
	}
	if count(t, `SELECT count(*) FROM pg_trigger WHERE tgname = 'control_events_append_only' AND tgenabled = 'O'`) != 1 {
		t.Fatal("the append-only guard was left disabled after the deletion")
	}

	// The recording files are left to the worker, through the outbox.
	if count(t, `SELECT count(*) FROM integration.outbox WHERE event_type = 'interview.practice_session_erased.v1'
		AND payload->'session_ids' ? $1`, forgotten.ID) != 1 {
		t.Fatal("no event asks for the session's files to be removed")
	}
}

func TestDeletingASessionTakesItsRetakes(t *testing.T) {
	ctx := context.Background()
	candidate := freshCandidate(t)
	parent := finishedPractice(t, candidate)
	retake := finishedPractice(t, candidate)
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO interview.redos (parent_session_id, redo_session_id, sequence, mode, candidate_id)
		VALUES ($1, $2, 1, 'practice', $3)`, parent.ID, retake.ID, candidate); err != nil {
		t.Fatalf("linking the retake: %v", err)
	}

	erased, err := interview.NewStore(usagePool).ErasePractice(ctx, candidate, parent.ID,
		interview.Actor{ID: candidate, Type: "user"})
	if err != nil {
		t.Fatalf("erasing: %v", err)
	}
	if len(erased.SessionIDs) != 2 || erased.Removed["sessions"] != 2 {
		t.Fatalf("erased = %+v, want the session and its retake", erased)
	}
	if count(t, `SELECT count(*) FROM interview.sessions WHERE id = ANY($1)`, []string{parent.ID, retake.ID}) != 0 {
		t.Fatal("a retake outlived the session it retook")
	}
}

func TestOnlyAFinishedOwnPracticeSessionCanBeDeleted(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(usagePool)
	candidate := freshCandidate(t)

	// Somebody else's.
	theirs := finishedPractice(t, freshCandidate(t))
	if _, err := store.ErasePractice(ctx, candidate, theirs.ID, interview.Actor{ID: candidate, Type: "user"}); !errors.Is(err, interview.ErrNotFound) {
		t.Fatalf("another candidate's session: err = %v", err)
	}
	if count(t, `SELECT count(*) FROM interview.sessions WHERE id = $1`, theirs.ID) != 1 {
		t.Fatal("another candidate's session was deleted")
	}

	// A screening interview, even the candidate's own, is a hiring record.
	setup, screeningID := startedScreening(t)
	if _, err := store.ErasePractice(ctx, setup.candidate, screeningID, interview.Actor{ID: setup.candidate, Type: "user"}); !errors.Is(err, interview.ErrNotFound) {
		t.Fatalf("a screening session: err = %v", err)
	}

	// One that is still running.
	running := agentSession(t, "practice")
	if _, err := store.ErasePractice(ctx, agentCandidate, running.ID, interview.Actor{ID: agentCandidate, Type: "user"}); !errors.Is(err, interview.ErrEraseBusy) {
		t.Fatalf("a running session: err = %v", err)
	}
	if count(t, `SELECT count(*) FROM interview.sessions WHERE id = $1`, running.ID) != 1 {
		t.Fatal("a running session was deleted")
	}
}

func sameBands(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]bool{}
	for _, band := range got {
		seen[band] = true
	}
	for _, band := range want {
		if !seen[band] {
			return false
		}
	}
	return true
}

func TestTheDeleteRouteMapsTheStoresRefusals(t *testing.T) {
	ctx := context.Background()
	adapter := liveAdapter()

	running := agentSession(t, "practice")
	if _, err := adapter.DeletePractice(ctx, agentCandidate, running.ID); !errors.Is(err, api.ErrPracticeSessionBusy) {
		t.Fatalf("a running session: err = %v", err)
	}
	setup, screeningID := startedScreening(t)
	if _, err := adapter.DeletePractice(ctx, setup.candidate, screeningID); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("a screening session: err = %v", err)
	}

	candidate := freshCandidate(t)
	finished := finishedPractice(t, candidate)
	erased, err := adapter.DeletePractice(ctx, candidate, finished.ID)
	if err != nil || len(erased.SessionIDs) != 1 || erased.Removed["sessions"] != 1 {
		t.Fatalf("erased = %+v, err %v", erased, err)
	}
	if _, err := adapter.GetPractice(ctx, candidate, finished.ID); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("the deleted session still reads: err = %v", err)
	}
}
