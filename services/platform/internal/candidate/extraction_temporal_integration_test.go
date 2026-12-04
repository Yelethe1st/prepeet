//go:build integration

package candidate_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// PLT-10's first box for the Go control plane's third real dependency.
//
// Every workflow test elsewhere runs under Temporal's in-memory test
// environment, which decides control flow faithfully but is not the server:
// it does not serialise payloads over the wire, schedule retries on a real
// timer, or hand work to a worker polling a task queue. This test does all
// three against a real Temporal dev server in a container, with the real
// extraction activities writing to the real database, so the pipeline the
// worker runs in production is exercised end to end at least once.

// flakyExtractor fails its first call the way a dropped connection to the
// intelligence plane does, then answers. A retry the server schedules is the
// only way the facts arrive.
type flakyExtractor struct {
	mu    sync.Mutex
	calls int
	facts []candidate.ExtractedFact
}

func (f *flakyExtractor) Extract(context.Context, candidate.ExtractRequest) ([]candidate.ExtractedFact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.calls == 1 {
		return nil, errors.New("connection reset by the intelligence plane")
	}
	return f.facts, nil
}

// temporalServer starts a Temporal dev server and answers its address.
func temporalServer(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "temporalio/temporal:1.4.1",
			Cmd:          []string{"server", "start-dev", "--ip", "0.0.0.0", "--headless"},
			ExposedPorts: []string{"7233/tcp"},
			WaitingFor:   wait.ForListeningPort("7233/tcp").WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("starting Temporal: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	host, err := container.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := container.MappedPort(ctx, "7233/tcp")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s:%s", host, port.Port())
}

func TestExtractionRunsOnARealTemporalServerAndSurvivesAFailedAttempt(t *testing.T) {
	ctx := context.Background()

	// A stored document awaiting extraction, as the upload completion leaves it.
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	// A person of its own: the package's shared fixtures already hold a first
	// CV, and a document's version is unique per person.
	owner := id.New().String()
	if _, err := admin.Exec(ctx, `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		owner, owner+"@example.com"); err != nil {
		t.Fatalf("seeding the person: %v", err)
	}
	documentID := id.New().String()
	if _, err := admin.Exec(ctx, `INSERT INTO candidate.documents
		(id, user_id, kind, version, storage_key, media_type, size_bytes, state, extraction_state)
		VALUES ($1, $2, 'cv', 1, $3, 'application/pdf', 2048, 'stored', 'pending')`,
		documentID, owner, "candidate/"+owner+"/document/"+documentID); err != nil {
		t.Fatalf("seeding the document: %v", err)
	}

	var temporalClient client.Client
	address := temporalServer(t)
	// The dev server accepts connections a moment before its frontend
	// answers, so the first dial is retried briefly rather than flaking.
	deadline := time.Now().Add(30 * time.Second)
	for {
		temporalClient, err = client.Dial(client.Options{HostPort: address})
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("connecting to Temporal: %v", err)
	}
	defer temporalClient.Close()

	extractor := &flakyExtractor{facts: cvFacts()}
	runner := worker.New(temporalClient, candidate.ExtractionTaskQueue, worker.Options{})
	runner.RegisterWorkflow(candidate.ExtractionWorkflow)
	runner.RegisterActivity(candidate.NewExtractionActivities(candidate.NewStore(pool), extractor))
	if err := runner.Start(); err != nil {
		t.Fatalf("starting the worker: %v", err)
	}
	defer runner.Stop()

	input := candidate.ExtractionInput{DocumentID: documentID, CandidateID: owner}
	run, err := temporalClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID: "extract-" + documentID, TaskQueue: candidate.ExtractionTaskQueue,
	}, candidate.ExtractionWorkflow, input)
	if err != nil {
		t.Fatalf("starting the workflow: %v", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := run.Get(waitCtx, nil); err != nil {
		t.Fatalf("the workflow did not complete: %v", err)
	}

	if extractor.calls != 2 {
		t.Fatalf("the extractor was called %d times; the server should have retried the failed attempt once", extractor.calls)
	}
	var state string
	var facts int
	if err := admin.QueryRow(ctx, `SELECT extraction_state FROM candidate.documents WHERE id = $1`, documentID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM candidate.extracted_facts WHERE document_id = $1`, documentID).Scan(&facts); err != nil {
		t.Fatal(err)
	}
	if state != "extracted" || facts != len(cvFacts()) {
		t.Fatalf("after the run: extraction %s with %d facts, want extracted with %d", state, facts, len(cvFacts()))
	}
}
