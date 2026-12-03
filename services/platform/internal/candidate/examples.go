package candidate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/candidate/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
)

// The private practice evidence bank (PRO-05).
//
// The candidate's own written-up examples in Situation, Task, Action and
// Result form, kept so they can rehearse a specific example instead of
// improvising one. Notes they wrote, not scores the product gave them:
// nothing that evaluates, scores readiness or tracks progression reads an
// example, which is why deleting one changes no result and the product can
// say so plainly.
//
// Privacy is structural rather than filtered. The table has no tenant
// column, its one policy admits only the owner with no tenant context, and
// a tripwire refuses any write made under a tenant context (migration
// 0090).

// ErrExampleInvalid refuses an example that cannot be stored: no title, or
// a part longer than an example has any reason to be.
var ErrExampleInvalid = errors.New("candidate: EXAMPLE_INVALID")

// ErrExampleMissing says the example is not the caller's. Absence and "not
// yours" share one answer, so a stranger probing identifiers learns nothing.
var ErrExampleMissing = errors.New("candidate: no such example")

// The bounds an example is held to, and the schema holds again.
const (
	maxExampleTitle = 120
	maxExamplePart  = 2000
	maxCompetency   = 120
)

// ExampleInput is an example as the candidate wrote it.
//
// Tagged because the data export writes it as the candidate context keeps
// it, and a person reading their own copy should see these names.
type ExampleInput struct {
	Title      string `json:"title"`
	Competency string `json:"competency,omitempty"`
	Situation  string `json:"situation"`
	Task       string `json:"task"`
	Action     string `json:"action"`
	Result     string `json:"result"`
}

// Example is one stored evidence bank entry.
type Example struct {
	ID string `json:"id"`
	ExampleInput
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Draft says the example is missing a STAR part. A normal state: half an
// example is still worth keeping, and the screen offers to finish it.
func (e Example) Draft() bool {
	return e.Situation == "" || e.Task == "" || e.Action == "" || e.Result == ""
}

// NewExample checks and tidies what the candidate wrote.
//
// Only the title is required. Each part is trimmed and bounded; the bounds
// are generous for an example and small for a pasted document, which is
// the thing they exist to refuse.
func NewExample(input ExampleInput) (Example, error) {
	cleaned := ExampleInput{
		Title:      strings.TrimSpace(input.Title),
		Competency: strings.TrimSpace(input.Competency),
		Situation:  strings.TrimSpace(input.Situation),
		Task:       strings.TrimSpace(input.Task),
		Action:     strings.TrimSpace(input.Action),
		Result:     strings.TrimSpace(input.Result),
	}
	if cleaned.Title == "" {
		return Example{}, fmt.Errorf("%w: an example needs a short title", ErrExampleInvalid)
	}
	if len([]rune(cleaned.Title)) > maxExampleTitle {
		return Example{}, fmt.Errorf("%w: a title is at most %d characters", ErrExampleInvalid, maxExampleTitle)
	}
	if len([]rune(cleaned.Competency)) > maxCompetency {
		return Example{}, fmt.Errorf("%w: a competency is at most 120 characters", ErrExampleInvalid)
	}
	for name, part := range map[string]string{
		"situation": cleaned.Situation, "task": cleaned.Task,
		"action": cleaned.Action, "result": cleaned.Result,
	} {
		if len([]rune(part)) > maxExamplePart {
			return Example{}, fmt.Errorf("%w: the %s is at most %d characters", ErrExampleInvalid, name, maxExamplePart)
		}
	}
	return Example{ExampleInput: cleaned}, nil
}

// Examples answers the owner's evidence bank, most recently changed first.
func (s *Store) Examples(ctx context.Context, userID string) ([]Example, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("candidate: beginning the evidence bank read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).ListExamples(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("candidate: reading the evidence bank: %w", err)
	}
	examples := make([]Example, 0, len(rows))
	for _, row := range rows {
		examples = append(examples, exampleOf(db.InsertExampleRow(row)))
	}
	return examples, nil
}

// CreateExample stores a new example under the owner, with the identifier
// the caller chose.
func (s *Store) CreateExample(ctx context.Context, userID string, example Example) (Example, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Example{}, fmt.Errorf("candidate: beginning the example write: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return Example{}, err
	}
	row, err := db.New(tx).InsertExample(ctx, db.InsertExampleParams{
		ID: example.ID, UserID: userID, Title: example.Title, Competency: example.Competency,
		Situation: example.Situation, Task: example.Task, Action: example.Action, Result: example.Result,
	})
	if err != nil {
		return Example{}, fmt.Errorf("candidate: writing an example: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Example{}, err
	}
	return exampleOf(row), nil
}

// UpdateExample rewrites one of the owner's examples in place.
//
// In place, unlike almost everything else the candidate owns, because an
// example is a working note and nothing pins it: no result was reached
// against it, so there is no earlier version anything could need.
func (s *Store) UpdateExample(ctx context.Context, userID string, example Example) (Example, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Example{}, fmt.Errorf("candidate: beginning the example edit: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return Example{}, err
	}
	rows, err := db.New(tx).UpdateExample(ctx, db.UpdateExampleParams{
		ID: example.ID, Title: example.Title, Competency: example.Competency,
		Situation: example.Situation, Task: example.Task, Action: example.Action, Result: example.Result,
	})
	if err != nil {
		return Example{}, fmt.Errorf("candidate: editing an example: %w", err)
	}
	if len(rows) == 0 {
		return Example{}, ErrExampleMissing
	}
	if err := tx.Commit(ctx); err != nil {
		return Example{}, err
	}
	return exampleOf(db.InsertExampleRow(rows[0])), nil
}

// DeleteExample removes one of the owner's examples. Nothing else changes,
// because nothing else reads it.
func (s *Store) DeleteExample(ctx context.Context, userID, exampleID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("candidate: beginning the example delete: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, userID); err != nil {
		return err
	}
	removed, err := db.New(tx).DeleteExample(ctx, exampleID)
	if err != nil {
		return fmt.Errorf("candidate: deleting an example: %w", err)
	}
	if removed == 0 {
		return ErrExampleMissing
	}
	return tx.Commit(ctx)
}

func exampleOf(row db.InsertExampleRow) Example {
	return Example{
		ID: row.ID,
		ExampleInput: ExampleInput{
			Title: row.Title, Competency: row.Competency,
			Situation: row.Situation, Task: row.Task, Action: row.Action, Result: row.Result,
		},
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
