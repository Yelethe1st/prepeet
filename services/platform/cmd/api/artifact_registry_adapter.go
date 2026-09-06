package main

import (
	"context"
	"errors"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
)

// The artifact registry, as the workspace libraries need it.
//
// tenantadmin mirrors the registry's shape at its port rather than importing
// content, which is ADR-0005's rule and also what lets the libraries be tested
// against a fake. This is the translation, and it is mechanical: the registry
// is doing the work, and the library is deciding what a workspace may ask it
// to do.
//
// One thing here is not mechanical. Absence and another workspace's artifact
// answer the same way, because the registry's read is already tenant-scoped
// and a caller who could tell those apart could enumerate what other
// workspaces have.

type artifactRegistry struct {
	store *content.Store
}

func newArtifactRegistry(store *content.Store) artifactRegistry {
	return artifactRegistry{store: store}
}

func (a artifactRegistry) CreateDraft(
	ctx context.Context, draft tenantadmin.ArtifactDraft,
) (tenantadmin.ArtifactVersion, error) {
	created, err := a.store.CreateDraft(ctx, content.Draft{
		Type: draft.Type, Reference: draft.Reference, Version: draft.Version,
		SchemaVersion: draft.SchemaVersion, Body: draft.Body,
		TenantID: draft.TenantID, CreatedBy: draft.CreatedBy,
	})
	if err != nil {
		return tenantadmin.ArtifactVersion{}, err
	}
	return artifactVersion(created), nil
}

func (a artifactRegistry) Get(
	ctx context.Context, artifactID, tenantID string,
) (tenantadmin.ArtifactVersion, error) {
	artifact, err := a.store.Get(ctx, artifactID, tenantID)
	if errors.Is(err, content.ErrNotFound) {
		return tenantadmin.ArtifactVersion{}, tenantadmin.ErrPlanNotFound
	}
	if err != nil {
		return tenantadmin.ArtifactVersion{}, err
	}
	return artifactVersion(artifact), nil
}

func (a artifactRegistry) Transition(
	ctx context.Context, artifact tenantadmin.ArtifactVersion, to string,
) (tenantadmin.ArtifactVersion, error) {
	current, err := a.store.Get(ctx, artifact.ID, artifact.TenantID)
	if err != nil {
		return tenantadmin.ArtifactVersion{}, err
	}
	moved, err := a.store.Transition(ctx, current, content.Status(to))
	if err != nil {
		return tenantadmin.ArtifactVersion{}, err
	}
	return artifactVersion(moved), nil
}

func (a artifactRegistry) Publish(
	ctx context.Context, artifact tenantadmin.ArtifactVersion, publisherID string,
) (tenantadmin.ArtifactVersion, error) {
	current, err := a.store.Get(ctx, artifact.ID, artifact.TenantID)
	if err != nil {
		return tenantadmin.ArtifactVersion{}, err
	}
	published, err := a.store.Publish(ctx, current, publisherID)
	if err != nil {
		return tenantadmin.ArtifactVersion{}, err
	}
	return artifactVersion(published), nil
}

func (a artifactRegistry) Versions(
	ctx context.Context, reference, tenantID string,
) ([]tenantadmin.ArtifactVersion, error) {
	versions, err := a.store.Versions(ctx, reference, tenantID)
	if err != nil {
		return nil, err
	}
	return artifactVersions(versions), nil
}

func (a artifactRegistry) ListByType(
	ctx context.Context, artifactType, tenantID string,
) ([]tenantadmin.ArtifactVersion, error) {
	artifacts, err := a.store.ListByType(ctx, artifactType, tenantID)
	if err != nil {
		return nil, err
	}
	return artifactVersions(artifacts), nil
}

func (a artifactRegistry) DeleteDraft(ctx context.Context, artifactID, tenantID string) error {
	return a.store.DeleteDraft(ctx, artifactID, tenantID)
}

func artifactVersions(artifacts []content.Artifact) []tenantadmin.ArtifactVersion {
	out := make([]tenantadmin.ArtifactVersion, 0, len(artifacts))
	for _, artifact := range artifacts {
		out = append(out, artifactVersion(artifact))
	}
	return out
}

func artifactVersion(artifact content.Artifact) tenantadmin.ArtifactVersion {
	return tenantadmin.ArtifactVersion{
		ID: artifact.ID, Reference: artifact.Reference, Version: artifact.Version,
		SchemaVersion: artifact.SchemaVersion, Digest: artifact.Digest,
		Status: string(artifact.Status), Body: artifact.Body,
		TenantID: artifact.TenantID, CreatedBy: artifact.CreatedBy,
		CreatedAt: artifact.CreatedAt, PublishedBy: artifact.PublishedBy,
		PublishedAt: artifact.PublishedAt,
	}
}

// planUsage answers whether a running campaign still needs a plan.
//
// Open campaigns only, and the names rather than a count, because the refusal
// they produce has to tell an administrator what to go and look at.
//
// A read that fails is not treated as "nothing is using it". The library asks
// this before removing something, so an error has to propagate: answering an
// empty list on a failed read would retire a plan that a campaign was
// depending on, and the campaign would find out mid-interview.
type planUsage struct {
	store *recruiting.Store
}

func newPlanUsage(store *recruiting.Store) planUsage {
	return planUsage{store: store}
}

func (u planUsage) InUse(ctx context.Context, tenantID, reference string) ([]string, error) {
	return u.store.CampaignsPinning(ctx, tenantID, reference)
}
