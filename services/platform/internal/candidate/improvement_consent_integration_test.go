//go:build integration

package candidate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// SEC-04 for the optional improvement consent, against real PostgreSQL: a
// yes is recorded per session, withdrawing it stops its use from that moment,
// the history of both decisions is kept, and the record outlives the session.

func TestAGivenConsentPermitsUseUntilItIsWithdrawn(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	session := id.New().String()

	permitted, err := store.ImprovementPermitted(ctx, amaraID, session)
	if err != nil || permitted {
		t.Fatalf("a session nobody consented for is permitted = %v (%v)", permitted, err)
	}

	if err := store.GiveImprovementConsent(ctx, amaraID, session, "1.0.0"); err != nil {
		t.Fatalf("giving: %v", err)
	}
	if permitted, _ := store.ImprovementPermitted(ctx, amaraID, session); !permitted {
		t.Fatal("a given consent does not permit use")
	}

	withdrawn, err := store.WithdrawImprovementConsent(ctx, amaraID, session)
	if err != nil {
		t.Fatalf("withdrawing: %v", err)
	}
	if withdrawn.Permitted || withdrawn.WithdrawnAt == nil || withdrawn.GivenAt == nil {
		t.Fatalf("withdrawn = %+v", withdrawn)
	}
	// Immediately: the very next read refuses.
	if permitted, _ := store.ImprovementPermitted(ctx, amaraID, session); permitted {
		t.Fatal("use is still permitted after withdrawal")
	}

	consents, err := store.ImprovementConsents(ctx, amaraID)
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	var found *candidate.ImprovementConsent
	for i := range consents {
		if consents[i].SessionID == session {
			found = &consents[i]
		}
	}
	if found == nil || found.Permitted || found.ConsentVersion != "1.0.0" {
		t.Fatalf("listed = %+v", found)
	}
}

func TestOnlyAGivenConsentCanBeWithdrawn(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	session := id.New().String()

	if _, err := store.WithdrawImprovementConsent(ctx, amaraID, session); !errors.Is(err, candidate.ErrImprovementConsentMissing) {
		t.Fatalf("withdrawing what was never given = %v", err)
	}
	if err := store.GiveImprovementConsent(ctx, amaraID, session, "1.0.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.WithdrawImprovementConsent(ctx, amaraID, session); err != nil {
		t.Fatal(err)
	}
	if _, err := store.WithdrawImprovementConsent(ctx, amaraID, session); !errors.Is(err, candidate.ErrImprovementConsentMissing) {
		t.Fatalf("withdrawing twice = %v", err)
	}
}

func TestSomebodyElsesConsentIsNotTheirsToReadOrWithdraw(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	session := id.New().String()
	if err := store.GiveImprovementConsent(ctx, amaraID, session, "1.0.0"); err != nil {
		t.Fatal(err)
	}

	if _, err := store.WithdrawImprovementConsent(ctx, priyaID, session); !errors.Is(err, candidate.ErrImprovementConsentMissing) {
		t.Fatalf("a stranger's withdrawal = %v", err)
	}
	theirs, err := store.ImprovementConsents(ctx, priyaID)
	if err != nil {
		t.Fatal(err)
	}
	for _, consent := range theirs {
		if consent.SessionID == session {
			t.Fatal("a stranger listed somebody else's consent")
		}
	}
	if permitted, _ := store.ImprovementPermitted(ctx, amaraID, session); !permitted {
		t.Fatal("a stranger's attempt changed the owner's consent")
	}
}

func TestTheRecordIsAppendOnlyAndOutlivesTheSession(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	session := id.New().String()
	if err := store.GiveImprovementConsent(ctx, amaraID, session, "1.0.0"); err != nil {
		t.Fatal(err)
	}

	// The application role cannot rewrite or delete a decision.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `DELETE FROM candidate.improvement_consents WHERE session_id = $1`, session); err == nil {
		t.Fatal("the application deleted a consent decision")
	}

	// Nor can anybody else: the trigger holds for the owner of the schema.
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, `UPDATE candidate.improvement_consents SET decision = 'withdrawn' WHERE session_id = $1`, session); err == nil {
		t.Fatal("a consent decision was rewritten")
	}

	// No foreign key ties it to a session, so erasing the session cannot take
	// the evidence with it: a decision for a session that does not exist is
	// exactly what remains after erasure.
	var references int
	if err := admin.QueryRow(ctx, `
		SELECT count(*) FROM pg_constraint
		WHERE conrelid = 'candidate.improvement_consents'::regclass AND contype = 'f'
		  AND confrelid = 'interview.sessions'::regclass`).Scan(&references); err != nil {
		t.Fatal(err)
	}
	if references != 0 {
		t.Fatal("the consent record is tied to the session it governed")
	}
}

func TestAConsentCannotBeRecordedUnderAnEmployersContext(t *testing.T) {
	// The candidate schema's tripwire: practice data is never written from a
	// tenant-scoped code path.
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.user_id', $1, true), set_config('app.tenant_id', $2, true)`,
		amaraID, id.New().String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO candidate.improvement_consents (id, user_id, session_id, decision, consent_version)
		VALUES ($1, $2, $3, 'given', '1.0.0')`, id.New().String(), amaraID, id.New().String()); err == nil {
		t.Fatal("a consent was recorded under tenant context")
	}
}
