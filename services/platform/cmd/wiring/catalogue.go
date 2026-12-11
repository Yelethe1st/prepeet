package wiring

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Registry narrows the content store to what the catalogue reads.
//
// The api and the worker each carried a copy of this, and of the three
// adapters beside it, each saying it was the other's copy. They were
// identical, which is the only reason nothing had gone wrong yet.
type Registry struct{ store *content.Store }

// NewRegistry adapts a content store.
func NewRegistry(store *content.Store) Registry { return Registry{store: store} }

// ResolveBody answers the published body a reference names, and its digest.
func (r Registry) ResolveBody(ctx context.Context, reference, tenantID string) (json.RawMessage, string, error) {
	artifact, err := r.store.Resolve(ctx, reference, tenantID)
	if err != nil {
		return nil, "", err
	}
	return artifact.Body, artifact.Digest, nil
}

// BodyByDigest answers exactly what the registry holds at one digest, which
// is how a session in flight reads the catalogue it was composed against
// rather than the one published since.
func (r Registry) BodyByDigest(ctx context.Context, digest, tenantID string) (json.RawMessage, error) {
	artifact, err := r.store.GetByDigest(ctx, digest, tenantID)
	if err != nil {
		return nil, err
	}
	return artifact.Body, nil
}

var _ catalog.Source = Registry{}

// CompetenciesFrom resolves a session's competencies from its configured
// role through the catalogue.
func CompetenciesFrom(catalogue *catalog.Service) interview.CompetencySource {
	return func(ctx context.Context, session interview.Session) ([]interview.Competency, error) {
		var config struct {
			Role string `json:"role"`
		}
		if err := json.Unmarshal(session.Config, &config); err != nil || config.Role == "" {
			// A session with no configured role has nothing to look for;
			// evaluation degrades to zero competencies rather than guessing.
			return []interview.Competency{}, nil
		}

		document, err := catalogue.Catalogue(ctx, session.TenantID)
		if err != nil {
			return nil, fmt.Errorf("resolving the catalogue: %w", err)
		}
		for _, role := range document.Roles {
			if role.ID != config.Role {
				continue
			}
			competencies := make([]interview.Competency, 0, len(role.Competencies))
			for _, name := range role.Competencies {
				competencies = append(competencies, interview.Competency{
					ID: catalog.CompetencyID(name), Name: name,
				})
			}
			return competencies, nil
		}
		return []interview.Competency{}, nil
	}
}
