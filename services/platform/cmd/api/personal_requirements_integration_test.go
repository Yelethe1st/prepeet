//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// Personal requirements through the adapter, against the real schema.
//
// The handler tests prove the wire. These prove the composition: that the
// resolver's refusals arrive as the API's codes with the domain's sentence,
// that a revision is a new version, that the lifecycle refuses what the
// domain refuses, and that another candidate's requirement is absent
// rather than forbidden.

func personalAdapter() personalRequirementsAdapter {
	return personalRequirementsAdapter{history: progression.NewStore(usagePool)}
}

func newRequirementOwner(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	owner := id.New().String()
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		owner, "requirements-"+owner+"@example.com"); err != nil {
		t.Fatalf("seeding a candidate: %v", err)
	}
	return owner
}

func TestARequirementIsCreatedAsADraftWithItsCriteria(t *testing.T) {
	ctx := context.Background()
	owner := newRequirementOwner(t)
	adapter := personalAdapter()

	created, err := adapter.CreateRequirement(ctx, owner, "I want to open with a proper greeting")
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if created.Status != progression.RequirementDraft || created.Version != 1 {
		t.Fatalf("a new requirement should be a version 1 draft: %+v", created)
	}
	if len(created.Criteria) == 0 || created.Criteria[0].ID != "greeting" {
		t.Fatalf("criteria = %+v", created.Criteria)
	}

	listed, err := adapter.MyRequirements(ctx, owner)
	if err != nil || len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("listed = %+v, %v", listed, err)
	}
}

func TestARequestTheSystemWillNotInferIsRefusedOrReframed(t *testing.T) {
	ctx := context.Background()
	owner := newRequirementOwner(t)
	adapter := personalAdapter()

	if _, err := adapter.CreateRequirement(ctx, owner, "Do I have a neutral accent?"); !errors.Is(err, api.ErrRequirementProhibited) {
		t.Fatalf("an accent request = %v, want REQUIREMENT_PROHIBITED", err)
	}
	if _, err := adapter.CreateRequirement(ctx, owner, "purple elephants"); !errors.Is(err, api.ErrRequirementUnclear) {
		t.Fatalf("an unreadable request = %v, want REQUIREMENT_UNCLEAR", err)
	}

	reframed, err := adapter.CreateRequirement(ctx, owner, "I want to seem less nervous")
	if err != nil {
		t.Fatalf("a reframable request was refused: %v", err)
	}
	if reframed.Reframing == "" || reframed.Prohibited == "" {
		t.Fatalf("the reframing was not kept with the requirement: %+v", reframed)
	}
}

func TestARevisionIsANewVersion(t *testing.T) {
	ctx := context.Background()
	owner := newRequirementOwner(t)
	adapter := personalAdapter()

	created, err := adapter.CreateRequirement(ctx, owner, "greet the interviewer")
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	revised, err := adapter.ReviseRequirement(ctx, owner, created.ID, "ask the interviewer a question")
	if err != nil {
		t.Fatalf("revising: %v", err)
	}
	if revised.Version != 2 || revised.Criteria[0].ID != "questions" {
		t.Fatalf("revised = %+v", revised)
	}
	if _, err := adapter.ReviseRequirement(ctx, owner, created.ID, "my accent"); !errors.Is(err, api.ErrRequirementProhibited) {
		t.Fatalf("a revision is refused as creation is: %v", err)
	}
}

func TestARetiredRequirementStaysRetired(t *testing.T) {
	ctx := context.Background()
	owner := newRequirementOwner(t)
	adapter := personalAdapter()

	created, err := adapter.CreateRequirement(ctx, owner, "close the interview clearly")
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	for _, status := range []string{"active", "paused", "active", "retired"} {
		if err := adapter.SetRequirementStatus(ctx, owner, created.ID, status); err != nil {
			t.Fatalf("to %s: %v", status, err)
		}
	}
	if err := adapter.SetRequirementStatus(ctx, owner, created.ID, "active"); !errors.Is(err, api.ErrRequirementIncoherent) {
		t.Fatalf("reactivating a retired requirement = %v", err)
	}
}

func TestAnotherCandidatesRequirementIsAbsent(t *testing.T) {
	ctx := context.Background()
	owner, stranger := newRequirementOwner(t), newRequirementOwner(t)
	adapter := personalAdapter()

	created, err := adapter.CreateRequirement(ctx, owner, "explain technical trade-offs")
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	if err := adapter.SetRequirementStatus(ctx, stranger, created.ID, "active"); !errors.Is(err, api.ErrPersonalRequirementMissing) {
		t.Fatalf("status change by a stranger = %v", err)
	}
	if _, err := adapter.ReviseRequirement(ctx, stranger, created.ID, "greet"); !errors.Is(err, api.ErrPersonalRequirementMissing) {
		t.Fatalf("revision by a stranger = %v", err)
	}
	if err := adapter.EraseRequirement(ctx, stranger, created.ID); !errors.Is(err, api.ErrPersonalRequirementMissing) {
		t.Fatalf("erasure by a stranger = %v", err)
	}

	if err := adapter.EraseRequirement(ctx, owner, created.ID); err != nil {
		t.Fatalf("erasing: %v", err)
	}
	if listed, _ := adapter.MyRequirements(ctx, owner); len(listed) != 0 {
		t.Fatalf("an erased requirement is still listed: %+v", listed)
	}
}
