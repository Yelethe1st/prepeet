//go:build integration

package privacy_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The store against real PostgreSQL. Who may see and write what is the
// policies' job, so each test acts through the application role, under the
// scope the store sets, and checks that the database refused rather than
// that the store forgot to ask.

var (
	pool     *pgxpool.Pool
	adminURL string
)

func TestMain(m *testing.M) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithDatabase("prepeet"),
		tcpostgres.WithUsername("prepeet_migrator"),
		tcpostgres.WithPassword("migrator-password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(2*time.Minute)),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "starting PostgreSQL: %v\n", err)
		os.Exit(1)
	}
	adminURL, err = container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintf(os.Stderr, "connection string: %v\n", err)
		os.Exit(1)
	}
	if err := database.Migrate(ctx, adminURL, database.MigrateOptions{AppPassword: "app-password"}); err != nil {
		fmt.Fprintf(os.Stderr, "migrating: %v\n", err)
		os.Exit(1)
	}
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parsing: %v\n", err)
		os.Exit(1)
	}
	pool, err = pgxpool.New(ctx, fmt.Sprintf(
		"postgres://prepeet_app:app-password@%s:%d/%s?sslmode=disable",
		cfg.Host, cfg.Port, cfg.Database))
	if err != nil {
		fmt.Fprintf(os.Stderr, "app pool: %v\n", err)
		os.Exit(1)
	}
	code := m.Run()
	pool.Close()
	_ = container.Terminate(ctx)
	os.Exit(code)
}

// person seeds an account, as the migrator, and returns its id.
func person(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	userID := id.New().String()
	if _, err := conn.Exec(ctx, `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		userID, "privacy-"+userID+"@example.com"); err != nil {
		t.Fatalf("seeding a person: %v", err)
	}
	return userID
}

func TestAPersonFilesAndReadsTheirOwnRequests(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(pool)
	someone := person(t)

	export, err := store.File(ctx, someone, privacy.KindExport, "")
	if err != nil {
		t.Fatalf("filing: %v", err)
	}
	correction, err := store.File(ctx, someone, privacy.KindCorrection, "My surname is Okafor.")
	if err != nil {
		t.Fatalf("filing a correction: %v", err)
	}

	mine, err := store.Mine(ctx, someone)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 2 || mine[0].ID != correction.ID || mine[1].ID != export.ID {
		t.Fatalf("mine = %+v, want newest first", mine)
	}
	if mine[1].State != privacy.StateReceived || !mine[1].DueAt.After(mine[1].ReceivedAt) {
		t.Fatalf("export = %+v", mine[1])
	}
	if mine[0].Detail != "My surname is Okafor." {
		t.Fatalf("correction detail = %q", mine[0].Detail)
	}
}

func TestNobodyElseReadsSomeonesRequests(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(pool)
	someone, other := person(t), person(t)
	if _, err := store.File(ctx, someone, privacy.KindDeletion, ""); err != nil {
		t.Fatal(err)
	}
	theirs, err := store.Mine(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if len(theirs) != 0 {
		t.Fatalf("another person read %d requests", len(theirs))
	}
}

func TestTheDatabaseRefusesARequestFiledForSomebodyElse(t *testing.T) {
	// The policy, not the store: a transaction scoped to one person writing a
	// row naming another is refused by WITH CHECK.
	ctx := context.Background()
	someone, other := person(t), person(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, someone); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy.data_requests (id, user_id, kind, received_at, due_at)
		VALUES ($1, $2, 'export', now(), now() + interval '1 day')`, id.New().String(), other)
	if err == nil {
		t.Fatal("a request was filed in somebody else's name")
	}
}

func TestAnOperatorWorksTheQueueAndThePersonSeesEachStep(t *testing.T) {
	ctx := context.Background()
	store := privacy.NewStore(pool)
	someone, operator := person(t), person(t)
	filed, err := store.File(ctx, someone, privacy.KindExport, "")
	if err != nil {
		t.Fatal(err)
	}

	queue, err := store.Queue(ctx, operator)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, queued := range queue {
		found = found || (queued.ID == filed.ID && queued.UserID == someone && queued.State == privacy.StateReceived)
	}
	if !found {
		t.Fatalf("the queue %+v does not hold the filed request", queue)
	}

	if err := store.Record(ctx, operator, filed.ID, privacy.Progress{
		State: privacy.StateInProgress, Note: "We have started collecting your data.",
	}); err != nil {
		t.Fatalf("recording progress: %v", err)
	}
	if err := store.Record(ctx, operator, filed.ID, privacy.Progress{
		State: privacy.StatePartlyCompleted,
		Note: "Your export was sent. Northwind Health's hiring record is kept for the period " +
			"their policy requires, and is not part of it.",
		Evidence: "Export delivered 2026-12-03, reference EXP-1042",
	}); err != nil {
		t.Fatalf("completing: %v", err)
	}

	mine, err := store.Mine(ctx, someone)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 1 || mine[0].State != privacy.StatePartlyCompleted || len(mine[0].Events) != 2 {
		t.Fatalf("the person sees %+v", mine)
	}
	if mine[0].Events[1].Evidence != "Export delivered 2026-12-03, reference EXP-1042" {
		t.Fatalf("evidence = %q", mine[0].Events[1].Evidence)
	}

	// Answered, so off the queue and closed to further progress.
	queue, err = store.Queue(ctx, operator)
	if err != nil {
		t.Fatal(err)
	}
	for _, queued := range queue {
		if queued.ID == filed.ID {
			t.Fatal("an answered request is still on the queue")
		}
	}
	err = store.Record(ctx, operator, filed.ID, privacy.Progress{State: privacy.StateInProgress, Note: "Again."})
	if !errors.Is(err, privacy.ErrAlreadyAnswered) {
		t.Fatalf("err = %v, want the answered request closed", err)
	}
}

func TestThePersonCannotRecordProgressOnTheirOwnRequest(t *testing.T) {
	// Progress is the privacy team's: a person marking their own request
	// completed would be a record of a promise nobody kept.
	ctx := context.Background()
	store := privacy.NewStore(pool)
	someone := person(t)
	filed, err := store.File(ctx, someone, privacy.KindExport, "")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, someone); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy.data_request_events (id, request_id, state, note, evidence, recorded_by)
		VALUES ($1, $2, 'completed', 'done', 'x', $3)`, id.New().String(), filed.ID, someone)
	if err == nil {
		t.Fatal("a person recorded progress on their own request")
	}
}

func TestRecordingOnARequestThatDoesNotExistIsRefused(t *testing.T) {
	err := privacy.NewStore(pool).Record(context.Background(), person(t), id.New().String(),
		privacy.Progress{State: privacy.StateInProgress, Note: "Started."})
	if !errors.Is(err, privacy.ErrNoSuchRequest) {
		t.Fatalf("err = %v, want no such request", err)
	}
}

func TestARequestCannotBeRewritten(t *testing.T) {
	ctx := context.Background()
	someone := person(t)
	filed, err := privacy.NewStore(pool).File(ctx, someone, privacy.KindExport, "")
	if err != nil {
		t.Fatal(err)
	}
	// As the migrator, past every policy and grant: the trigger is what holds.
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `UPDATE privacy.data_requests SET kind = 'deletion' WHERE id = $1`, filed.ID); err == nil {
		t.Fatal("a filed request was rewritten")
	}
	if _, err := conn.Exec(ctx, `DELETE FROM privacy.data_requests WHERE id = $1`, filed.ID); err == nil {
		t.Fatal("a filed request was deleted")
	}
}
