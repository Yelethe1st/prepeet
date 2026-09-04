//go:build integration

package interview_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-06's second and third criteria, against a real database.
//
// The fold's algebra is proven in runtime_test.go with no storage in sight.
// What needs a database is the claim that a worker killed mid-interview
// resumes where it was, and that a snapshot which disagrees with itself is
// discarded rather than trusted. Both are about a row surviving a process,
// which is not something an in-memory test can say anything about.
//
// Both modes, through eachMode, because a screening snapshot is a tenant's
// row and a practice one is the candidate's, and a snapshot readable by the
// wrong scope is a transcript-shaped leak.

func TestAKilledWorkerResumesFromWhereItWas(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		plan := runtimePlan(t)
		inputs := interview.RuntimeInputs{
			SessionID: session.ID, BundleDigest: "sha256:bundle", Plan: plan,
		}
		events := aFullInterview()

		// A worker gets partway and writes what it knows.
		before, err := interview.Fold(inputs, events[:6])
		if err != nil {
			t.Fatalf("folding: %v", err)
		}
		if err := store.SaveRuntimeSnapshot(ctx, session, before); err != nil {
			t.Fatalf("saving: %v", err)
		}

		// It dies. Another reads the row and carries on from it.
		loaded, found, err := store.RuntimeSnapshot(ctx, session)
		if err != nil {
			t.Fatalf("loading: %v", err)
		}
		if !found {
			t.Fatal("the snapshot the worker wrote was not there")
		}
		resumed, err := interview.Resume(inputs, loaded, events[6:])
		if err != nil {
			t.Fatalf("resuming: %v", err)
		}

		// The same interview a replay from zero would have produced. If this
		// diverged, a resumed session and a replayed one would be different
		// interviews and neither could be defended afterwards.
		whole, err := interview.Fold(inputs, events)
		if err != nil {
			t.Fatalf("replaying: %v", err)
		}
		if resumed.Digest() != whole.Digest() {
			t.Fatalf("the resumed interview differs from the replayed one:\n%+v\nwant\n%+v",
				resumed, whole)
		}
	})
}

func TestASnapshotThatDisagreesWithItselfIsDiscardedRatherThanTrusted(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		inputs := interview.RuntimeInputs{
			SessionID: session.ID, BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
		}
		state, err := interview.Fold(inputs, aFullInterview()[:6])
		if err != nil {
			t.Fatalf("folding: %v", err)
		}
		if err := store.SaveRuntimeSnapshot(ctx, session, state); err != nil {
			t.Fatalf("saving: %v", err)
		}

		// Something edits the row: a migration, a manual fix, a version that
		// folded differently. The stored digest still describes what the
		// fold produced, so the edit is visible.
		editRuntimeState(t, session, `{"questions_asked": 99}`)

		loaded, found, err := store.RuntimeSnapshot(ctx, session)
		if err != nil {
			t.Fatalf("loading: %v", err)
		}
		if !found {
			t.Fatal("the row vanished")
		}
		if _, err := interview.Resume(inputs, loaded, nil); !errors.Is(err, interview.ErrSnapshotMismatch) {
			t.Fatalf("err = %v, want the edited snapshot refused", err)
		}

		// And the caller's actual move: discard it and rebuild from the
		// events, which is always available and always correct.
		rebuilt, err := interview.Fold(inputs, aFullInterview()[:6])
		if err != nil {
			t.Fatalf("rebuilding: %v", err)
		}
		if rebuilt.QuestionsAsked == 99 {
			t.Fatal("the rebuild read the edited row rather than the events")
		}
	})
}

func TestASnapshotWrittenByAnotherFoldVersionIsRefused(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		inputs := interview.RuntimeInputs{
			SessionID: session.ID, BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
		}
		state, err := interview.Fold(inputs, aFullInterview()[:6])
		if err != nil {
			t.Fatalf("folding: %v", err)
		}
		if err := store.SaveRuntimeSnapshot(ctx, session, state); err != nil {
			t.Fatalf("saving: %v", err)
		}

		// A deployment changes the fold. Every stored digest is now about a
		// shape this version does not produce, so the rows are stale in a
		// way no field comparison would catch.
		asOwner(t, session, func(tx pgx.Tx) {
			if _, err := tx.Exec(ctx,
				`UPDATE interview.runtime_snapshot SET schema_version = 'interview-runtime-1'
				 WHERE session_id = $1`, session.ID); err != nil {
				t.Fatalf("ageing the row: %v", err)
			}
		})

		loaded, _, err := store.RuntimeSnapshot(ctx, session)
		if err != nil {
			t.Fatalf("loading: %v", err)
		}
		if _, err := interview.Resume(inputs, loaded, nil); !errors.Is(err, interview.ErrSnapshotMismatch) {
			t.Fatalf("err = %v, want a snapshot from another fold version refused", err)
		}
	})
}

func TestASessionWithNoSnapshotIsAnAbsenceRatherThanAnError(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		// Every session begins here, so absence is the ordinary case and
		// must not read as a failure that a caller might retry.
		_, found, err := interview.NewStore(pool).RuntimeSnapshot(context.Background(), session)
		if err != nil {
			t.Fatalf("reading a session with no snapshot: %v", err)
		}
		if found {
			t.Fatal("a session that has never been folded has a snapshot")
		}
	})
}

func TestSavingTwiceReplacesRatherThanAccumulates(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		inputs := interview.RuntimeInputs{
			SessionID: session.ID, BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
		}
		events := aFullInterview()

		for _, cut := range []int{4, 8, len(events)} {
			state, err := interview.Fold(inputs, events[:cut])
			if err != nil {
				t.Fatalf("folding to %d: %v", cut, err)
			}
			if err := store.SaveRuntimeSnapshot(ctx, session, state); err != nil {
				t.Fatalf("saving at %d: %v", cut, err)
			}
		}

		var rows int
		asOwner(t, session, func(tx pgx.Tx) {
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM interview.runtime_snapshot WHERE session_id = $1`,
				session.ID).Scan(&rows); err != nil {
				t.Fatalf("counting: %v", err)
			}
		})
		if rows != 1 {
			t.Fatalf("%d snapshot rows; a second record of the interview is a second thing to disagree with the events", rows)
		}

		loaded, _, err := store.RuntimeSnapshot(ctx, session)
		if err != nil {
			t.Fatalf("loading: %v", err)
		}
		if loaded.FoldedCursor != len(events) {
			t.Fatalf("cursor = %d, want the last write", loaded.FoldedCursor)
		}
	})
}

func TestASnapshotIsOnlyVisibleToWhoeverMaySeeTheSession(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	starter := interview.NewStarter(store, newScriptedLedger(10), &grantRecorder{})

	ready := readyScreening(t)
	started, err := starter.Start(ctx, ready.ID, "screening", candidateID, tenantID)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	inputs := interview.RuntimeInputs{
		SessionID: started.Session.ID, BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}
	state, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	if err := store.SaveRuntimeSnapshot(ctx, started.Session, state); err != nil {
		t.Fatalf("saving: %v", err)
	}

	// A snapshot holds the interview's position and its counts. Read under
	// another tenant's scope it would be a transcript-shaped leak, so the
	// session's own policies apply to it.
	stranger := started.Session
	stranger.TenantID = id.New().String()
	_, found, err := store.RuntimeSnapshot(ctx, stranger)
	if err != nil {
		t.Fatalf("reading as a stranger: %v", err)
	}
	if found {
		t.Fatal("another tenant read the session's runtime snapshot")
	}
}

// editRuntimeState merges fields into a stored snapshot's state document
// without touching its digest, which is what an edit from outside the fold
// looks like.
func editRuntimeState(t *testing.T, session interview.Session, patch string) {
	t.Helper()
	asOwner(t, session, func(tx pgx.Tx) {
		if _, err := tx.Exec(context.Background(),
			`UPDATE interview.runtime_snapshot SET state = state || $2::jsonb WHERE session_id = $1`,
			session.ID, patch); err != nil {
			t.Fatalf("editing the row: %v", err)
		}
	})
}

// asOwner runs raw SQL under the session's own scope and commits.
//
// Row-level security applies to this suite exactly as it applies to the
// product, so an unscoped statement here silently affects nothing and a test
// built on one would pass by touching no rows at all. Which is how the first
// version of these tests reported zero snapshot rows after writing three.
func asOwner(t *testing.T, session interview.Session, body func(tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if session.TenantID != "" {
		err = database.SetTenant(ctx, tx, session.TenantID)
	} else {
		err = database.SetUser(ctx, tx, session.CandidateID)
	}
	if err != nil {
		t.Fatalf("scope: %v", err)
	}
	body(tx)
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
}
