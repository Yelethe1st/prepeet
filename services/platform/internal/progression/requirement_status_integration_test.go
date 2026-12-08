//go:build integration

package progression_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// Moving a personal requirement through its lifecycle, at the store. The
// store used to judge a move against a stand-in draft rather than the row,
// so the one rule with teeth, that retiring is final, was enforced only by a
// caller that read first. Two tabs, one retiring and one reactivating, got
// past that read, and the trigger's refusal reached the candidate as a
// server fault. The store now judges the move against the row it holds.

func statusOf(t *testing.T, owner progression.Owner, requirementID string) string {
	t.Helper()
	requirements, err := progression.NewStore(pool).Requirements(context.Background(), owner)
	if err != nil {
		t.Fatalf("requirements: %v", err)
	}
	for _, requirement := range requirements {
		if requirement.ID == requirementID {
			return requirement.Status
		}
	}
	t.Fatalf("requirement %s is not there", requirementID)
	return ""
}

func TestARequirementMovesBetweenActiveAndPausedAndThenRetires(t *testing.T) {
	ctx := context.Background()
	store := progression.NewStore(pool)
	candidate := id.New().String()
	owner := requirementOwner(candidate)
	requirement := storedRequirement(t, candidate, "close the interview clearly")

	for _, status := range []string{
		progression.RequirementPaused, progression.RequirementActive, progression.RequirementRetired,
	} {
		if err := store.SetRequirementStatus(ctx, owner, requirement.ID, status); err != nil {
			t.Fatalf("to %s: %v", status, err)
		}
		if got := statusOf(t, owner, requirement.ID); got != status {
			t.Fatalf("stored %s, want %s", got, status)
		}
	}
}

func TestTheStoreRefusesToBringARetiredRequirementBack(t *testing.T) {
	// Asked of the store directly, as a second tab's stale request would
	// reach it: a refusal the candidate can read, not a fault.
	ctx := context.Background()
	store := progression.NewStore(pool)
	candidate := id.New().String()
	owner := requirementOwner(candidate)
	requirement := storedRequirement(t, candidate, "close the interview clearly")
	if err := store.SetRequirementStatus(ctx, owner, requirement.ID, progression.RequirementRetired); err != nil {
		t.Fatalf("retiring: %v", err)
	}

	for _, status := range []string{progression.RequirementActive, progression.RequirementPaused} {
		err := store.SetRequirementStatus(ctx, owner, requirement.ID, status)
		if !errors.Is(err, progression.ErrRequirementIncoherent) {
			t.Fatalf("to %s: err = %v, want ErrRequirementIncoherent", status, err)
		}
	}
	if got := statusOf(t, owner, requirement.ID); got != progression.RequirementRetired {
		t.Fatalf("stored %s, want it still retired", got)
	}
	// Retiring again is not a change of mind, so it is not refused.
	if err := store.SetRequirementStatus(ctx, owner, requirement.ID, progression.RequirementRetired); err != nil {
		t.Fatalf("retiring twice: %v", err)
	}
}

func TestAStatusChangeIsRefusedForAnUnknownStateOrSomebodyElsesRequirement(t *testing.T) {
	ctx := context.Background()
	store := progression.NewStore(pool)
	candidate := id.New().String()
	requirement := storedRequirement(t, candidate, "close the interview clearly")

	if err := store.SetRequirementStatus(ctx, requirementOwner(candidate), requirement.ID, "archived"); !errors.Is(err, progression.ErrRequirementIncoherent) {
		t.Fatalf("an unknown state: err = %v, want ErrRequirementIncoherent", err)
	}
	stranger := requirementOwner(id.New().String())
	if err := store.SetRequirementStatus(ctx, stranger, requirement.ID, progression.RequirementRetired); !errors.Is(err, progression.ErrRequirementNotFound) {
		t.Fatalf("a stranger: err = %v, want ErrRequirementNotFound", err)
	}
	if err := store.SetRequirementStatus(ctx, requirementOwner(candidate), id.New().String(), progression.RequirementPaused); !errors.Is(err, progression.ErrRequirementNotFound) {
		t.Fatalf("no such requirement: err = %v, want ErrRequirementNotFound", err)
	}
	if got := statusOf(t, requirementOwner(candidate), requirement.ID); got != progression.RequirementActive {
		t.Fatalf("stored %s, want the refusals to have changed nothing", got)
	}
}

func TestARevisionFromAStaleCopyIsRefusedRatherThanMixedIntoTheNextVersion(t *testing.T) {
	// Two tabs open on version 1, both edited. The first edit is version 2.
	// The second was made from version 1 too, so it also calls itself
	// version 2; written, its criteria would join the first edit's under one
	// version, and an outcome judged against version 2 would be judged
	// against criteria nobody wrote together.
	ctx := context.Background()
	store := progression.NewStore(pool)
	candidate := id.New().String()
	owner := requirementOwner(candidate)
	original := storedRequirement(t, candidate, "I want to give a clear greeting")

	first, err := original.Revise("ask a question at the close")
	if err != nil {
		t.Fatalf("first revision: %v", err)
	}
	stale, err := original.Revise("explain the trade-offs behind a decision")
	if err != nil {
		t.Fatalf("second revision: %v", err)
	}
	if err := store.ReviseRequirement(ctx, owner, first); err != nil {
		t.Fatalf("storing the first revision: %v", err)
	}

	if err := store.ReviseRequirement(ctx, owner, stale); !errors.Is(err, progression.ErrRequirementIncoherent) {
		t.Fatalf("the stale revision: err = %v, want ErrRequirementIncoherent", err)
	}
	history, err := store.Export(ctx, owner)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	stored := history.Criteria[original.ID][2]
	if len(stored) != len(first.Criteria) {
		t.Fatalf("version 2 holds %d criteria, want only the first edit's %d: %+v",
			len(stored), len(first.Criteria), stored)
	}
	for n, criterion := range stored {
		if criterion.ID != first.Criteria[n].ID {
			t.Fatalf("version 2 criterion %d is %q, want the first edit's %q", n, criterion.ID, first.Criteria[n].ID)
		}
	}
	for _, requirement := range history.Requirements {
		if requirement.ID == original.ID && requirement.Intent != first.Intent {
			t.Fatalf("intent is %q, want the first edit's %q", requirement.Intent, first.Intent)
		}
	}
}
