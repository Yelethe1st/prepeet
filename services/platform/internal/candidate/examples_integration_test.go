//go:build integration

package candidate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The evidence bank against real PostgreSQL (PRO-05). Its owner writes,
// reads, edits and deletes their own examples; nobody else, and no tenant
// context, reaches one, even naming the row.

func storedExample(t *testing.T, owner, title string) candidate.Example {
	t.Helper()
	example, err := candidate.NewExample(candidate.ExampleInput{Title: title, Situation: "it broke"})
	if err != nil {
		t.Fatal(err)
	}
	example.ID = id.New().String()
	saved, err := candidate.NewStore(pool).CreateExample(context.Background(), owner, example)
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	return saved
}

func TestTheOwnerKeepsEditsAndDeletesTheirExamples(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	created := storedExample(t, amaraID, "Duplicate orders "+id.New().String()[24:])

	edited, err := candidate.NewExample(candidate.ExampleInput{
		Title: created.Title, Competency: "Debugging & incident response",
		Situation: "it broke", Task: "fix it", Action: "I fixed it", Result: "it works",
	})
	if err != nil {
		t.Fatal(err)
	}
	edited.ID = created.ID
	updated, err := store.UpdateExample(ctx, amaraID, edited)
	if err != nil {
		t.Fatalf("editing: %v", err)
	}
	if updated.Action != "I fixed it" || updated.Competency != "Debugging & incident response" ||
		!updated.UpdatedAt.After(created.UpdatedAt) && !updated.UpdatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("updated = %+v", updated)
	}

	listed, err := store.Examples(ctx, amaraID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, example := range listed {
		if example.ID == created.ID {
			found = example.Result == "it works"
		}
	}
	if !found {
		t.Fatalf("the edited example is not listed as edited: %+v", listed)
	}

	if err := store.DeleteExample(ctx, amaraID, created.ID); err != nil {
		t.Fatalf("deleting: %v", err)
	}
	if err := store.DeleteExample(ctx, amaraID, created.ID); !errors.Is(err, candidate.ErrExampleMissing) {
		t.Fatalf("deleting twice = %v, want ErrExampleMissing", err)
	}
}

func TestSomebodyElsesExampleIsMissingNotForbidden(t *testing.T) {
	ctx := context.Background()
	store := candidate.NewStore(pool)
	theirs := storedExample(t, amaraID, "Pricing split")

	change, err := candidate.NewExample(candidate.ExampleInput{Title: "taken over"})
	if err != nil {
		t.Fatal(err)
	}
	change.ID = theirs.ID
	if _, err := store.UpdateExample(ctx, priyaID, change); !errors.Is(err, candidate.ErrExampleMissing) {
		t.Fatalf("another candidate's edit = %v", err)
	}
	if err := store.DeleteExample(ctx, priyaID, theirs.ID); !errors.Is(err, candidate.ErrExampleMissing) {
		t.Fatalf("another candidate's delete = %v", err)
	}
	listed, err := store.Examples(ctx, priyaID)
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range listed {
		if example.ID == theirs.ID {
			t.Fatal("another candidate listed the example")
		}
	}
}

func TestTheEvidenceBankIsInvisibleToEveryoneButItsOwner(t *testing.T) {
	// PRO-05's second box, attacked below the store as the profile's is:
	// another user, tenant context, and tenant context carrying the owner's
	// own id all read nothing, naming the row.
	ctx := context.Background()
	example := storedExample(t, amaraID, "EHR mapping bug")

	shapes := map[string]func(tx pgx.Tx) error{
		"another user": func(tx pgx.Tx) error { return database.SetUser(ctx, tx, priyaID) },
		"tenant context": func(tx pgx.Tx) error {
			return database.SetTenant(ctx, tx, tenant)
		},
		"tenant context with the owner's own id": func(tx pgx.Tx) error {
			if err := database.SetTenant(ctx, tx, tenant); err != nil {
				return err
			}
			return database.SetUser(ctx, tx, amaraID)
		},
		"no context": func(pgx.Tx) error { return nil },
	}
	for name, arrange := range shapes {
		t.Run(name, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if err := arrange(tx); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := tx.QueryRow(ctx,
				"SELECT count(*) FROM candidate.evidence_examples WHERE id = $1", example.ID).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Fatalf("%s read the example", name)
			}
		})
	}

	// Paired with the owner's own read, so the zeros above are the policy
	// rather than the row being absent.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, amaraID); err != nil {
		t.Fatal(err)
	}
	var mine int
	if err := tx.QueryRow(ctx,
		"SELECT count(*) FROM candidate.evidence_examples WHERE id = $1", example.ID).Scan(&mine); err != nil || mine != 1 {
		t.Fatalf("the owner reads %d: %v", mine, err)
	}
}

func TestTheTripwireRefusesAnExampleWriteUnderTenantContext(t *testing.T) {
	// The owner's own insert, inside a transaction that also carries tenant
	// context. An insert because the policy already hides every row from an
	// update there, so only a new row reaches the trigger.
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	if err := database.SetUser(ctx, tx, amaraID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO candidate.evidence_examples (id, user_id, title) VALUES ($1, $2, 'planted')`,
		id.New().String(), amaraID); err == nil {
		t.Fatal("an example write went through under tenant context")
	}
}
