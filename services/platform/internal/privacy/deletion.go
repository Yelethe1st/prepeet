package privacy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	privacydb "github.com/Yelethe1st/prepeet/services/platform/internal/privacy/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// SEC-06's practice erasure (DEC-38): a deletion request answered by
// erasing the person's own practice data, through a plan an operator
// reviews, a freeze, the erasure, the files, and a reconciliation, each
// recorded as it finishes so a rerun resumes rather than repeats.
//
// What is kept is said to be kept. Screening interviews are an employer's
// hiring record, consent and acceptance records survive as evidence
// (SEC-04), the audit trail holds identifiers only, and the account stays
// because those records point at it. Whether any of that may go is DEC-15's
// to decide; until it does, nothing here touches it.

var (
	ErrNotADeletion      = errors.New("privacy: that request is not a deletion")
	ErrNoPlan            = errors.New("privacy: plan the deletion before erasing")
	ErrPracticeRunning   = errors.New("privacy: SESSION_BUSY: a practice session is still running; erase once it has finished")
	ErrReconcileFailed   = errors.New("privacy: something erasable is still there after the erasure")
	ErrDeletionCompleted = errors.New("privacy: the deletion is already complete")
)

// Kept is what a practice erasure leaves, each with the reason the person
// is given. One list, so the plan and the report cannot say different things.
var Kept = []string{
	"Screening interviews you took for an employer, which are that employer's hiring record. Ask the employer about deleting them.",
	"Your consent and disclosure records, which are kept as evidence of what you agreed to.",
	"The audit trail of what happened to your account, which holds identifiers only, never what you said.",
	"Your account, so you can still sign in, and because the records above point at it.",
	"Backups, which expire on their own schedule rather than being edited; nothing is restored from them into your account.",
}

// Area is one part of a person's data and how much of it there is.
type Area struct {
	Area   string `json:"area"`
	Amount int64  `json:"amount"`
}

// Plan is what an operator reviews before anything is erased.
type Plan struct {
	RequestID string    `json:"request_id"`
	PersonID  string    `json:"person_id"`
	Erase     []Area    `json:"erase"`
	Keep      []Area    `json:"keep"`
	PlannedBy string    `json:"planned_by"`
	PlannedAt time.Time `json:"planned_at"`
}

// Running counts the person's practice sessions something is still working
// on. The erasure refuses while any are.
func (p Plan) Running() int64 {
	for _, area := range p.Erase {
		if area.Area == "practice sessions still running" {
			return area.Amount
		}
	}
	return 0
}

// Report is what the erasure did, kept with the request and summarised to
// the person.
type Report struct {
	RequestID   string    `json:"request_id"`
	Erased      []Area    `json:"erased"`
	Objects     int       `json:"files_deleted"`
	Kept        []string  `json:"kept"`
	CompletedAt time.Time `json:"completed_at"`
}

// ObjectEraser empties the person's storage prefix and proves it empty,
// answering how many files it deleted.
type ObjectEraser interface {
	EmptyCandidate(ctx context.Context, personID string) (int, error)
}

// PlanDeletion measures what erasing the person's practice would remove and
// keep, stores it with the request, and tells the person the work has
// started. Planning twice answers the first plan.
func (s *Store) PlanDeletion(ctx context.Context, operatorID, requestID string) (Plan, error) {
	if strings.TrimSpace(operatorID) == "" {
		return Plan{}, ErrNoOperator
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetOperator(ctx, tx, operatorID); err != nil {
		return Plan{}, err
	}
	q := privacydb.New(tx)

	request, err := q.RequestForDeletion(ctx, requestID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Plan{}, ErrNoSuchRequest
	}
	if err != nil {
		return Plan{}, fmt.Errorf("privacy: reading the request: %w", err)
	}
	if Kind(request.Kind) != KindDeletion {
		return Plan{}, ErrNotADeletion
	}
	if existing, err := q.DeletionFor(ctx, requestID); err == nil {
		var plan Plan
		if err := json.Unmarshal(existing.Plan, &plan); err != nil {
			return Plan{}, fmt.Errorf("privacy: reading the stored plan: %w", err)
		}
		return plan, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Plan{}, fmt.Errorf("privacy: reading the deletion: %w", err)
	}

	current, err := q.LatestState(ctx, requestID)
	if err != nil {
		return Plan{}, err
	}
	if answered(State(current)) {
		return Plan{}, ErrAlreadyAnswered
	}

	plan, err := scopeOf(ctx, q, request.UserID)
	if err != nil {
		return Plan{}, err
	}
	plan.RequestID, plan.PlannedBy, plan.PlannedAt = requestID, operatorID, time.Now().UTC()
	encoded, err := json.Marshal(plan)
	if err != nil {
		return Plan{}, err
	}
	if err := q.InsertDeletion(ctx, privacydb.InsertDeletionParams{
		RequestID: requestID, UserID: request.UserID, Plan: encoded, PlannedBy: operatorID,
	}); err != nil {
		return Plan{}, fmt.Errorf("privacy: storing the plan: %w", err)
	}
	if err := recordStep(ctx, q, operatorID, requestID, Progress{
		State: StateInProgress,
		Note: "We are deleting your practice data: your practice interviews, their recordings and " +
			"evaluations, your progress, goals and requirements, your profile and your documents. " +
			"Some records are kept, and the answer to this request will say which and why.",
	}); err != nil {
		return Plan{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Plan{}, fmt.Errorf("privacy: committing: %w", err)
	}
	return plan, nil
}

// scopeOf reads the erasure scope into a plan's two lists.
func scopeOf(ctx context.Context, q *privacydb.Queries, personID string) (Plan, error) {
	rows, err := q.ErasureScope(ctx, personID)
	if err != nil {
		return Plan{}, fmt.Errorf("privacy: measuring the scope: %w", err)
	}
	plan := Plan{PersonID: personID, Erase: []Area{}, Keep: []Area{}}
	for _, row := range rows {
		area := Area{Area: row.Area, Amount: row.Amount}
		if row.Kind == "keep" {
			plan.Keep = append(plan.Keep, area)
		} else {
			plan.Erase = append(plan.Erase, area)
		}
	}
	return plan, nil
}

// EraseDeletion runs a planned deletion to the end: freeze, erase, files,
// reconcile, and answer the request. Each step is recorded as it finishes,
// so after a failure the same call resumes at the step that failed.
func (s *Store) EraseDeletion(ctx context.Context, operatorID, requestID string, objects ObjectEraser) (Report, error) {
	if strings.TrimSpace(operatorID) == "" {
		return Report{}, ErrNoOperator
	}
	deletion, done, err := s.deletionState(ctx, operatorID, requestID)
	if err != nil {
		return Report{}, err
	}
	if deletion.CompletedAt != nil {
		return Report{}, ErrDeletionCompleted
	}
	person := deletion.UserID

	if !done.has("freeze") {
		if err := s.inOperatorTx(ctx, operatorID, func(q *privacydb.Queries) error {
			if err := q.Freeze(ctx, privacydb.FreezeParams{UserID: person, RequestID: requestID}); err != nil {
				return fmt.Errorf("privacy: freezing: %w", err)
			}
			return insertStep(ctx, q, operatorID, requestID, "freeze", map[string]any{})
		}); err != nil {
			return Report{}, err
		}
	}

	var erased []Area
	if !done.has("erase") {
		if err := s.inOperatorTx(ctx, operatorID, func(q *privacydb.Queries) error {
			rows, err := q.ErasePersonPractice(ctx, person)
			if err != nil {
				return eraseRefusal(err)
			}
			for _, row := range rows {
				erased = append(erased, Area{Area: row.Area, Amount: row.Removed})
			}
			return insertStep(ctx, q, operatorID, requestID, "erase", map[string]any{"erased": erased})
		}); err != nil {
			return Report{}, err
		}
	} else {
		erased = done.erased()
	}

	files := done.files()
	if !done.has("objects") {
		deleted, err := objects.EmptyCandidate(ctx, person)
		if err != nil {
			return Report{}, fmt.Errorf("privacy: deleting files: %w", err)
		}
		files = deleted
		if err := s.inOperatorTx(ctx, operatorID, func(q *privacydb.Queries) error {
			return insertStep(ctx, q, operatorID, requestID, "objects", map[string]any{"files_deleted": files})
		}); err != nil {
			return Report{}, err
		}
	}

	report := Report{RequestID: requestID, Erased: erased, Objects: files, Kept: Kept, CompletedAt: time.Now().UTC()}
	if err := s.inOperatorTx(ctx, operatorID, func(q *privacydb.Queries) error {
		if !done.has("reconcile") {
			after, err := scopeOf(ctx, q, person)
			if err != nil {
				return err
			}
			left := []string{}
			for _, area := range after.Erase {
				if area.Amount > 0 {
					left = append(left, fmt.Sprintf("%s: %d", area.Area, area.Amount))
				}
			}
			if len(left) > 0 {
				sort.Strings(left)
				return fmt.Errorf("%w (%s)", ErrReconcileFailed, strings.Join(left, ", "))
			}
			if err := insertStep(ctx, q, operatorID, requestID, "reconcile", map[string]any{"left": 0}); err != nil {
				return err
			}
		}
		encoded, err := json.Marshal(report)
		if err != nil {
			return err
		}
		if err := q.CompleteDeletion(ctx, privacydb.CompleteDeletionParams{RequestID: requestID, Report: encoded}); err != nil {
			return fmt.Errorf("privacy: recording the report: %w", err)
		}
		if err := recordStep(ctx, q, operatorID, requestID, Progress{
			State:    StatePartlyCompleted,
			Note:     answerNote(report),
			Evidence: "Deletion report " + digestOf(encoded) + ", completed " + report.CompletedAt.Format("2 January 2006"),
		}); err != nil {
			return err
		}
		// The person may practise again from an empty history.
		return q.Thaw(ctx, person)
	}); err != nil {
		return Report{}, err
	}
	return report, nil
}

// answerNote is what the person reads: what went, and what stayed and why.
func answerNote(report Report) string {
	var note strings.Builder
	note.WriteString("Your practice data has been deleted: ")
	parts := []string{}
	for _, area := range report.Erased {
		if area.Amount > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", area.Amount, area.Area))
		}
	}
	if report.Objects > 0 {
		parts = append(parts, fmt.Sprintf("%d stored files", report.Objects))
	}
	if len(parts) == 0 {
		parts = append(parts, "there was nothing to delete")
	}
	note.WriteString(strings.Join(parts, ", "))
	note.WriteString(". Kept: ")
	note.WriteString(strings.Join(report.Kept, " "))
	return note.String()
}

// eraseRefusal names the erasure function's refusals.
func eraseRefusal(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		// The session function's own refusal names itself; the same code
		// is also PostgreSQL's for other conflicts, which are faults.
		case pgErr.Code == "55006" && strings.HasPrefix(pgErr.Message, "SESSION_BUSY"):
			return ErrPracticeRunning
		case pgErr.Code == "55P03": // the locks were not available in time
			return ErrPracticeRunning
		case pgErr.Code == "55000":
			return ErrNoPlan
		}
	}
	return fmt.Errorf("privacy: erasing: %w", err)
}

// stepsDone is each finished step's recorded detail, so a resumed run
// skips what is done and its report says what the earlier run did.
type stepsDone map[string]json.RawMessage

func (d stepsDone) has(step string) bool {
	_, ok := d[step]
	return ok
}

// erased reads back what the erase step recorded.
func (d stepsDone) erased() []Area {
	var detail struct {
		Erased []Area `json:"erased"`
	}
	_ = json.Unmarshal(d["erase"], &detail)
	return detail.Erased
}

// files reads back how many files the objects step deleted.
func (d stepsDone) files() int {
	var detail struct {
		Files int `json:"files_deleted"`
	}
	_ = json.Unmarshal(d["objects"], &detail)
	return detail.Files
}

// deletionState reads a planned deletion and its finished steps.
func (s *Store) deletionState(ctx context.Context, operatorID, requestID string) (privacydb.DeletionForRow, stepsDone, error) {
	var deletion privacydb.DeletionForRow
	done := stepsDone{}
	err := s.inOperatorTx(ctx, operatorID, func(q *privacydb.Queries) error {
		row, err := q.DeletionFor(ctx, requestID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoPlan
		}
		if err != nil {
			return fmt.Errorf("privacy: reading the deletion: %w", err)
		}
		deletion = row
		steps, err := q.DeletionSteps(ctx, requestID)
		if err != nil {
			return fmt.Errorf("privacy: reading the steps: %w", err)
		}
		for _, step := range steps {
			done[step.Step] = step.Detail
		}
		return nil
	})
	return deletion, done, err
}

func (s *Store) inOperatorTx(ctx context.Context, operatorID string, work func(q *privacydb.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("privacy: beginning: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetOperator(ctx, tx, operatorID); err != nil {
		return err
	}
	if err := work(privacydb.New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("privacy: committing: %w", err)
	}
	return nil
}

func insertStep(ctx context.Context, q *privacydb.Queries, operatorID, requestID, step string, detail map[string]any) error {
	encoded, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	if err := q.InsertDeletionStep(ctx, privacydb.InsertDeletionStepParams{
		RequestID: requestID, Step: step, Detail: encoded, RecordedBy: operatorID,
	}); err != nil {
		return fmt.Errorf("privacy: recording the %s step: %w", step, err)
	}
	return nil
}

// recordStep appends progress the person reads, inside the caller's
// transaction, under the same rules as Record.
func recordStep(ctx context.Context, q *privacydb.Queries, operatorID, requestID string, next Progress) error {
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
	return nil
}
