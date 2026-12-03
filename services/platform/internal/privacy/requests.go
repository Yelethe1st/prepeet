// Package privacy holds a person's requests about their own data: a copy of
// what is held, a correction, or deletion (SEC-05, SEC-06, SEC-07).
//
// What lives here is the request and its progress, which are the person's
// promise to keep and the privacy team's account of keeping it. The work of
// fulfilment, assembling an export across every module or running a
// deletion through every store, is not here yet: an operator does it and
// records the outcome (DEC-35). The record and the status the person sees
// do not change when that work is automated.
package privacy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	privacydb "github.com/Yelethe1st/prepeet/services/platform/internal/privacy/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// Kind is what the person asked for.
type Kind string

const (
	KindExport     Kind = "export"
	KindCorrection Kind = "correction"
	KindDeletion   Kind = "deletion"
)

// State is where a request stands. Received is the absence of progress, not
// a recorded event: nothing has to happen for a request to be received.
type State string

const (
	StateReceived        State = "received"
	StateInProgress      State = "in_progress"
	StateCompleted       State = "completed"
	StatePartlyCompleted State = "partly_completed"
	StateRefused         State = "refused"
)

// ResponseWindow is how long the privacy team has to answer, fixed on each
// request at receipt. DEC-35's provisional one month, read as thirty days,
// until legal approves a schedule (retention-and-deletion.md approves none).
const ResponseWindow = 30 * 24 * time.Hour

// Owner is who answers a request: the team retention-and-deletion.md names,
// stated on every request because SEC-07 says the person sees who owns it.
const Owner = "Prepeet privacy and data governance"

var (
	ErrNoRequester      = errors.New("privacy: a request needs the person making it")
	ErrUnknownKind      = errors.New("privacy: not a kind of request that can be made")
	ErrDetailRequired   = errors.New("privacy: a correction must say what is wrong")
	ErrDetailNotAsked   = errors.New("privacy: only a correction carries words")
	ErrUnknownState     = errors.New("privacy: not a state progress can be recorded as")
	ErrNoteRequired     = errors.New("privacy: progress must be explained in words the person can read")
	ErrEvidenceRequired = errors.New("privacy: an answered request needs evidence the person can keep")
	ErrEvidenceTooEarly = errors.New("privacy: evidence belongs to an answered request")
	ErrAlreadyAnswered  = errors.New("privacy: the request has been answered; a new need is a new request")
	ErrNoSuchRequest    = errors.New("privacy: no such request")
	ErrNoOperator       = errors.New("privacy: progress is recorded by a named operator")
)

// Request is one request as the person sees it.
type Request struct {
	ID         string
	Kind       Kind
	Detail     string
	ReceivedAt time.Time
	DueAt      time.Time
	State      State
	Events     []Event
	// Export is the copy that answered an export request, when one was made.
	Export *ExportCopy
}

// Event is one step of progress.
type Event struct {
	State      State
	Note       string
	Evidence   string
	RecordedAt time.Time
}

// Progress is what an operator records.
type Progress struct {
	State    State
	Note     string
	Evidence string
}

// Queued is one open request as the privacy team's queue shows it.
type Queued struct {
	ID         string
	UserID     string
	Kind       Kind
	Detail     string
	ReceivedAt time.Time
	DueAt      time.Time
	State      State
}

// NewRequest builds a request, refusing what cannot be acted on.
func NewRequest(userID string, kind Kind, detail string, now time.Time) (Request, error) {
	if strings.TrimSpace(userID) == "" {
		return Request{}, ErrNoRequester
	}
	detail = strings.TrimSpace(detail)
	switch kind {
	case KindCorrection:
		if detail == "" {
			return Request{}, ErrDetailRequired
		}
	case KindExport, KindDeletion:
		if detail != "" {
			return Request{}, ErrDetailNotAsked
		}
	default:
		return Request{}, fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	return Request{
		ID: id.New().String(), Kind: kind, Detail: detail,
		ReceivedAt: now, DueAt: now.Add(ResponseWindow), State: StateReceived,
	}, nil
}

// answered reports whether a state ends the request.
func answered(state State) bool {
	return state == StateCompleted || state == StatePartlyCompleted || state == StateRefused
}

// CheckProgress decides whether next may follow current.
func CheckProgress(current State, next Progress) error {
	if answered(current) {
		return ErrAlreadyAnswered
	}
	switch next.State {
	case StateInProgress, StateRefused, StateCompleted, StatePartlyCompleted:
	default:
		return fmt.Errorf("%w: %q", ErrUnknownState, next.State)
	}
	if strings.TrimSpace(next.Note) == "" {
		return ErrNoteRequired
	}
	hasEvidence := strings.TrimSpace(next.Evidence) != ""
	if next.State == StateCompleted || next.State == StatePartlyCompleted {
		if !hasEvidence {
			return ErrEvidenceRequired
		}
	} else if hasEvidence {
		return ErrEvidenceTooEarly
	}
	return nil
}

// Store keeps requests and their progress.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore wires the store to the application pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// File records a request from the person, as themselves.
func (s *Store) File(ctx context.Context, userID string, kind Kind, detail string) (Request, error) {
	request, err := NewRequest(userID, kind, detail, time.Now().UTC())
	if err != nil {
		return Request{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Request{}, fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return Request{}, err
	}
	params := privacydb.InsertRequestParams{
		ID: request.ID, UserID: userID, Kind: string(request.Kind),
		ReceivedAt: request.ReceivedAt, DueAt: request.DueAt,
	}
	if request.Detail != "" {
		params.Detail = pgtype.Text{String: request.Detail, Valid: true}
	}
	if err := privacydb.New(tx).InsertRequest(ctx, params); err != nil {
		return Request{}, fmt.Errorf("privacy: recording the request: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Request{}, fmt.Errorf("privacy: committing: %w", err)
	}
	return request, nil
}

// Mine answers the person's own requests, newest first, each with its
// progress and the state that progress leaves it in.
func (s *Store) Mine(ctx context.Context, userID string) ([]Request, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return nil, err
	}
	q := privacydb.New(tx)
	rows, err := q.RequestsOf(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("privacy: reading requests: %w", err)
	}
	requests := make([]Request, 0, len(rows))
	ids := make([]string, 0, len(rows))
	byID := map[string]int{}
	for _, row := range rows {
		byID[row.ID] = len(requests)
		ids = append(ids, row.ID)
		requests = append(requests, Request{
			ID: row.ID, Kind: Kind(row.Kind), Detail: row.Detail,
			ReceivedAt: row.ReceivedAt, DueAt: row.DueAt, State: StateReceived,
		})
	}
	if len(ids) == 0 {
		return requests, nil
	}
	events, err := q.EventsForRequests(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("privacy: reading progress: %w", err)
	}
	for _, event := range events {
		at := byID[event.RequestID]
		requests[at].Events = append(requests[at].Events, Event{
			State: State(event.State), Note: event.Note, Evidence: event.Evidence, RecordedAt: event.RecordedAt,
		})
		// Oldest first, so the last one read is the state.
		requests[at].State = State(event.State)
	}
	copies, err := exportsOf(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for requestID, copyOf := range copies {
		at := byID[requestID]
		answer := copyOf
		requests[at].Export = &answer
		// The copy is the answer, whatever was recorded by hand.
		requests[at].State = StateCompleted
	}
	return requests, nil
}

// Queue answers every open request, earliest deadline first, for a named
// operator.
func (s *Store) Queue(ctx context.Context, operatorID string) ([]Queued, error) {
	if strings.TrimSpace(operatorID) == "" {
		return nil, ErrNoOperator
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetOperator(ctx, tx, operatorID); err != nil {
		return nil, err
	}
	rows, err := privacydb.New(tx).OpenRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("privacy: reading the queue: %w", err)
	}
	queue := make([]Queued, 0, len(rows))
	for _, row := range rows {
		queue = append(queue, Queued{
			ID: row.ID, UserID: row.UserID, Kind: Kind(row.Kind), Detail: row.Detail,
			ReceivedAt: row.ReceivedAt, DueAt: row.DueAt, State: State(row.State),
		})
	}
	return queue, nil
}

// Record adds one step of progress, as a named operator. The request is
// locked while its current state is read, so two operators answering at
// once cannot both pass the end-state rule.
func (s *Store) Record(ctx context.Context, operatorID, requestID string, next Progress) error {
	if strings.TrimSpace(operatorID) == "" {
		return ErrNoOperator
	}
	next.Note = strings.TrimSpace(next.Note)
	next.Evidence = strings.TrimSpace(next.Evidence)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetOperator(ctx, tx, operatorID); err != nil {
		return err
	}
	q := privacydb.New(tx)
	found, err := q.RequestExists(ctx, requestID)
	if err != nil {
		return fmt.Errorf("privacy: finding the request: %w", err)
	}
	if !found {
		return ErrNoSuchRequest
	}
	if err := q.LockRequest(ctx, requestID); err != nil {
		return fmt.Errorf("privacy: locking the request: %w", err)
	}
	current, err := q.LatestState(ctx, requestID)
	if err != nil {
		return fmt.Errorf("privacy: reading the state: %w", err)
	}
	if err := CheckProgress(State(current), next); err != nil {
		return err
	}
	params := privacydb.InsertEventParams{
		ID: id.New().String(), RequestID: requestID, State: string(next.State),
		Note: next.Note, RecordedBy: operatorID, RecordedAt: time.Now().UTC(),
	}
	if next.Evidence != "" {
		params.Evidence = pgtype.Text{String: next.Evidence, Valid: true}
	}
	if err := q.InsertEvent(ctx, params); err != nil {
		return fmt.Errorf("privacy: recording progress: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("privacy: committing: %w", err)
	}
	return nil
}
