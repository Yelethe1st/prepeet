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
