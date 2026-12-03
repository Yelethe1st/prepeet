package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// Readiness against the published role standards (PRG-02), recomputed
// whenever the history it reads changes.
//
// The calculation and the snapshot store already existed; what was missing
// was anything calling them, so readiness was never produced and the
// dashboard's role cards never rendered. The route composes three contexts
// (content for the standards, progression for the history and the
// snapshots, outbox for the trigger), which is why it lives here.
//
// It recomputes from the whole history rather than folding the event in.
// SaveReadiness converges on an unchanged answer, so a redelivery stores
// nothing new, and a deletion is answered by exactly what remains.

// standardSource answers the role standards currently published.
type standardSource interface {
	CurrentStandards(ctx context.Context, tenantID string) ([]progression.Standard, error)
}

// readinessBook is the progression store's half this route needs.
type readinessBook interface {
	History(ctx context.Context, owner progression.Owner) ([]progression.Observation, error)
	SaveReadiness(ctx context.Context, owner progression.Owner, readiness progression.Readiness) error
}

// recomputeReadiness answers a practice candidate's readiness against
// every published standard they have practised for, and stores it.
//
// Practice only. Readiness is the candidate's own measure of their
// preparation; computed on a screening it would be a hiring signal, and
// nobody has decided an employer gets one (DEC-39).
func recomputeReadiness(standards standardSource, book readinessBook, now func() time.Time) outbox.HandlerFunc {
	return func(ctx context.Context, event outbox.Pending) error {
		if event.Purpose != "practice" {
			return nil
		}
		// A deletion names the candidate in its payload, and somebody acting
		// for them may be the actor. An evaluation's actor is the candidate.
		var payload struct {
			CandidateID string `json:"candidate_id"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf("decoding %s: %w", event.Type, err)
		}
		candidateID := payload.CandidateID
		if candidateID == "" {
			candidateID = event.Actor.ID
		}
		if candidateID == "" {
			return fmt.Errorf("%s names no candidate", event.Type)
		}
		owner := progression.Owner{Mode: event.Purpose, CandidateID: candidateID, TenantID: event.TenantID}

		published, err := standards.CurrentStandards(ctx, event.TenantID)
		if err != nil {
			return err
		}
		if len(published) == 0 {
			// Nothing is approved to measure against yet. Not a failure: a
			// retry would find the same nothing.
			return nil
		}
		history, err := book.History(ctx, owner)
		if err != nil {
			return err
		}
		readinesses, err := progression.ComputeAll(progression.Practised(published, history), history, now())
		if err != nil {
			return err
		}
		for _, readiness := range readinesses {
			if err := book.SaveReadiness(ctx, owner, readiness); err != nil {
				return err
			}
		}
		return nil
	}
}

// registryStandards reads the role standards the content registry points
// at, each pinned by the reference, version and digest it was published
// under.
type registryStandards struct {
	registry *content.Store
}

// roleStandardType is the registry's name for a role standard (migration
// 0013).
const roleStandardType = "role_standard"

// CurrentStandards resolves the current version of every published role
// standard reference.
//
// Through the pointer rather than "the newest row", because a rollback
// points a reference at an older version and readiness must follow what
// the registry says is current, exactly as a composition does.
func (r registryStandards) CurrentStandards(ctx context.Context, tenantID string) ([]progression.Standard, error) {
	artifacts, err := r.registry.ListByType(ctx, roleStandardType, tenantID)
	if err != nil {
		return nil, err
	}
	references := make([]string, 0, len(artifacts))
	seen := make(map[string]bool, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.Status != content.StatusPublished || seen[artifact.Reference] {
			continue
		}
		seen[artifact.Reference] = true
		references = append(references, artifact.Reference)
	}

	standards := make([]progression.Standard, 0, len(references))
	for _, reference := range references {
		current, err := r.registry.Resolve(ctx, reference, tenantID)
		if err != nil {
			return nil, fmt.Errorf("resolving %s: %w", reference, err)
		}
		standard, err := progression.ParseStandard(progression.Pin{
			Reference: current.Reference, Version: current.Version, Digest: current.Digest,
		}, current.Body)
		if err != nil {
			return nil, fmt.Errorf("%s@%s: %w", current.Reference, current.Version, err)
		}
		standards = append(standards, standard)
	}
	return standards, nil
}
