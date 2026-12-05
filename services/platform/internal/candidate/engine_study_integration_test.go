//go:build integration

package candidate_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// DEC-41 and ICT-21 against real PostgreSQL: only an enrolled person's
// practice sessions are in the engine comparison, each session's arm is
// assigned once and kept, the arms alternate, withdrawal stops assignment
// from that moment, and the record of both is kept.

// enrolled puts a fresh participant in the study, with priya as the operator
// who recorded their written consent.
func enrolled(t *testing.T, first string) string {
	t.Helper()
	ctx := context.Background()
	user := freshUser(t)
	if err := candidate.NewStore(pool).EnrolInEngineStudy(ctx, user, first, "consent-form-17", priyaID); err != nil {
		t.Fatalf("enrolling: %v", err)
	}
	return user
}

// freshUser seeds an account of its own, so tests counting a person's
// assigned sessions do not count each other's.
func freshUser(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	user := id.New().String()
	if _, err := conn.Exec(ctx, `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		user, user+"@example.com"); err != nil {
		t.Fatalf("seeding a user: %v", err)
	}
	return user
}

func TestSomebodyNotEnrolledIsNeverInTheStudy(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	user := freshUser(t)
	session := id.New().String()

	arm, inStudy, err := store.AssignStudyArm(ctx, user, session)
	if err != nil || inStudy || arm != candidate.ArmComposed {
		t.Fatalf("assigned %q, in study %v (%v)", arm, inStudy, err)
	}
	if in, err := store.InEngineStudy(ctx, user, session); err != nil || in {
		t.Fatalf("an unenrolled session is in the study = %v (%v)", in, err)
	}
}

func TestAnEnrolledPersonsSessionsAlternateFromTheirFirstArm(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	user := enrolled(t, candidate.ArmNative)

	want := []string{candidate.ArmNative, candidate.ArmComposed, candidate.ArmNative}
	for i, expected := range want {
		session := id.New().String()
		arm, inStudy, err := store.AssignStudyArm(ctx, user, session)
		if err != nil || !inStudy || arm != expected {
			t.Fatalf("session %d: assigned %q, in study %v (%v); want %q", i, arm, inStudy, err, expected)
		}
		if in, _ := store.InEngineStudy(ctx, user, session); !in {
			t.Fatalf("session %d is not recorded as in the study", i)
		}
	}
}

func TestASessionsArmIsAssignedOnceAndKept(t *testing.T) {
	// The agent reads the brief again after a restart. A second reading that
	// assigned again would move the session to the other arm mid-interview.
	ctx := context.Background()
	store := candidate.NewStore(pool)
	user := enrolled(t, candidate.ArmComposed)
	session := id.New().String()

	first, _, err := store.AssignStudyArm(ctx, user, session)
	if err != nil {
		t.Fatalf("assigning: %v", err)
	}
	for i := 0; i < 3; i++ {
		again, inStudy, err := store.AssignStudyArm(ctx, user, session)
		if err != nil || !inStudy || again != first {
			t.Fatalf("reading %d: %q, in study %v (%v); first was %q", i, again, inStudy, err, first)
		}
	}
	// And it did not count as more sessions: the next one takes the other arm.
	next, _, _ := store.AssignStudyArm(ctx, user, id.New().String())
	if next == first {
		t.Fatalf("the next session repeated %q: rereading a session counted as a new one", next)
	}
}

func TestConcurrentFirstReadsAgreeOnOneArm(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	user := enrolled(t, candidate.ArmNative)
	session := id.New().String()

	arms := make([]string, 6)
	var wg sync.WaitGroup
	for i := range arms {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			arm, _, err := store.AssignStudyArm(ctx, user, session)
			if err != nil {
				t.Errorf("reader %d: %v", i, err)
			}
			arms[i] = arm
		}(i)
	}
	wg.Wait()
	for i, arm := range arms {
		if arm != arms[0] {
			t.Fatalf("reader %d saw %q, reader 0 saw %q", i, arm, arms[0])
		}
	}
}

func TestWithdrawalStopsAssignmentAndKeepsWhatWasAssigned(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	user := enrolled(t, candidate.ArmNative)
	before := id.New().String()
	if _, _, err := store.AssignStudyArm(ctx, user, before); err != nil {
		t.Fatalf("assigning: %v", err)
	}

	if err := store.WithdrawFromEngineStudy(ctx, user, "asked to stop by email", priyaID); err != nil {
		t.Fatalf("withdrawing: %v", err)
	}

	after := id.New().String()
	arm, inStudy, err := store.AssignStudyArm(ctx, user, after)
	if err != nil || inStudy || arm != candidate.ArmComposed {
		t.Fatalf("after withdrawal: %q, in study %v (%v)", arm, inStudy, err)
	}
	// A session already in the study stays out of progression: withdrawing
	// does not turn an ungoverned interview into evidence.
	if in, _ := store.InEngineStudy(ctx, user, before); !in {
		t.Fatal("withdrawal took an earlier session out of the study")
	}
	enrolment, err := store.EngineStudyEnrolment(ctx, user)
	if err != nil || enrolment.Enrolled || enrolment.WithdrawnAt == nil || enrolment.EnrolledAt == nil {
		t.Fatalf("standing after withdrawal = %+v (%v)", enrolment, err)
	}
}

func TestWithdrawingSomebodyNotEnrolledIsRefused(t *testing.T) {
	err := candidate.NewStore(pool).WithdrawFromEngineStudy(context.Background(), freshUser(t), "x", priyaID)
	if !errors.Is(err, candidate.ErrNotInEngineStudy) {
		t.Fatalf("err = %v", err)
	}
}

func TestEnrolmentRefusesWhatNobodyChose(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	user := freshUser(t)

	if err := store.EnrolInEngineStudy(ctx, user, "hybrid", "form", priyaID); !errors.Is(err, candidate.ErrStudyArmUnknown) {
		t.Fatalf("an unknown first arm: %v", err)
	}
	if err := store.EnrolInEngineStudy(ctx, user, candidate.ArmNative, "  ", priyaID); !errors.Is(err, candidate.ErrStudyConsentMissing) {
		t.Fatalf("no consent reference: %v", err)
	}
	if enrolment, _ := store.EngineStudyEnrolment(ctx, user); enrolment.Enrolled {
		t.Fatal("a refused enrolment enrolled them")
	}
}

func TestEnrolmentRecordsWhoTookTheConsentAndWhich(t *testing.T) {
	ctx := context.Background()
	user := enrolled(t, candidate.ArmComposed)

	enrolment, err := candidate.NewStore(pool).EngineStudyEnrolment(ctx, user)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if !enrolment.Enrolled || enrolment.FirstArm != candidate.ArmComposed ||
		enrolment.ConsentReference != "consent-form-17" || enrolment.OperatorID != priyaID {
		t.Fatalf("enrolment = %+v", enrolment)
	}
}

func TestTheStudyRecordIsAppendOnly(t *testing.T) {
	ctx := context.Background()
	user := enrolled(t, candidate.ArmNative)

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.user_id', $1, true)`, user); err != nil {
		t.Fatalf("scoping: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE candidate.engine_study_enrolments SET first_arm = 'composed' WHERE user_id = $1`, user); err == nil {
		t.Fatal("an enrolment was rewritten in place")
	}
}

func TestOnePersonCannotReadAnothersStudyRecord(t *testing.T) {
	ctx := context.Background()
	user := enrolled(t, candidate.ArmNative)
	session := id.New().String()
	if _, _, err := candidate.NewStore(pool).AssignStudyArm(ctx, user, session); err != nil {
		t.Fatalf("assigning: %v", err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.user_id', $1, true)`, amaraID); err != nil {
		t.Fatalf("scoping: %v", err)
	}
	var seen int
	if err := tx.QueryRow(ctx,
		`SELECT (SELECT count(*) FROM candidate.engine_study_enrolments WHERE user_id = $1)
		      + (SELECT count(*) FROM candidate.engine_study_arms WHERE user_id = $1)`, user).Scan(&seen); err != nil {
		t.Fatalf("reading: %v", err)
	}
	if seen != 0 {
		t.Fatalf("amara saw %d of another person's study rows", seen)
	}
}
