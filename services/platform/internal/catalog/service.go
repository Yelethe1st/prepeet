package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

// Reference is the registry reference the catalogue lives under. One
// document rather than one per collection, because the combination rules
// cross the collections and splitting them would let the halves version
// apart.
const Reference = "catalog"

// Source is what the service needs from the artifact registry, declared
// here per ADR-0005: resolve one reference for one tenant's view and answer
// the published body with its digest, or answer one exact published body
// for a session that pinned it.
type Source interface {
	ResolveBody(ctx context.Context, reference, tenantID string) (body json.RawMessage, digest string, err error)
	// BodyByDigest answers the immutable body the registry holds at one
	// digest, and an error when it holds none. Never a fall back to the
	// current version: a session that cannot read its own pin has to say
	// so, because today's content is the drift the pin exists to prevent.
	BodyByDigest(ctx context.Context, digest, tenantID string) (json.RawMessage, error)
}

// Service serves parsed catalogues from the registry.
//
// Parsing is cached by digest, so a repeated request costs one registry read
// and no re-validation; a newly published version has a new digest and
// misses the cache by construction, which is what makes the cache safe to
// never invalidate.
type Service struct {
	source Source

	mu     sync.RWMutex
	parsed map[string]Catalogue
}

// NewService wires the catalogue over the registry.
func NewService(source Source) *Service {
	return &Service{source: source, parsed: map[string]Catalogue{}}
}

// Catalogue answers one tenant's view: the platform's published catalogue,
// unless the tenant has published an override under the same reference.
func (s *Service) Catalogue(ctx context.Context, tenantID string) (Catalogue, error) {
	body, digest, err := s.source.ResolveBody(ctx, Reference, tenantID)
	if err != nil {
		return Catalogue{}, fmt.Errorf("catalog: resolving the catalogue: %w", err)
	}

	s.mu.RLock()
	cached, hit := s.parsed[digest]
	s.mu.RUnlock()
	if hit {
		return cached, nil
	}

	parsed, err := Parse(body)
	if err != nil {
		// A published catalogue that does not parse is a publication bug the
		// validating state should have refused; surfacing it beats serving a
		// stale or empty catalogue as if nothing were wrong.
		return Catalogue{}, err
	}
	s.mu.Lock()
	s.parsed[digest] = parsed
	s.mu.Unlock()
	return parsed, nil
}

// ByDigest answers the exact catalogue a session was composed against.
//
// Catalogue answers what is published now, which is what the wizard should
// offer and what an interview in flight must never be re-read against: a
// role edited while a campaign was open would brief later candidates
// differently while every session's bundle asserted identical
// configuration. A session names the digest its bundle pinned, and gets
// that, or an error.
//
// The same digest-keyed cache serves both, because an artifact's digest is
// its identity whether the caller reached it by reference or by pin.
func (s *Service) ByDigest(ctx context.Context, digest, tenantID string) (Catalogue, error) {
	s.mu.RLock()
	cached, hit := s.parsed[digest]
	s.mu.RUnlock()
	if hit {
		return cached, nil
	}

	body, err := s.source.BodyByDigest(ctx, digest, tenantID)
	if err != nil {
		return Catalogue{}, fmt.Errorf("catalog: resolving the pinned catalogue %s: %w", digest, err)
	}
	parsed, err := Parse(body)
	if err != nil {
		return Catalogue{}, err
	}
	s.mu.Lock()
	s.parsed[digest] = parsed
	s.mu.Unlock()
	return parsed, nil
}
