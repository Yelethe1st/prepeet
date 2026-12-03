package main

import (
	"context"
	"errors"
	"strings"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The candidate's evidence bank, composed (PRO-05). The candidate context
// owns the examples and their rules; this carries them to the API and turns
// a refusal into the API's code with the rule's own sentence.
type evidenceBankAdapter struct {
	store *candidate.Store
}

var _ api.EvidenceBank = evidenceBankAdapter{}

// Examples answers the owner's examples.
func (b evidenceBankAdapter) Examples(ctx context.Context, userID string) ([]api.EvidenceExampleView, error) {
	examples, err := b.store.Examples(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]api.EvidenceExampleView, 0, len(examples))
	for _, example := range examples {
		views = append(views, exampleView(example))
	}
	return views, nil
}

// CreateExample checks and stores a new example under a fresh identifier.
func (b evidenceBankAdapter) CreateExample(ctx context.Context, userID string, input api.EvidenceExampleInput) (api.EvidenceExampleView, error) {
	example, err := candidate.NewExample(candidate.ExampleInput(input))
	if err != nil {
		return api.EvidenceExampleView{}, exampleRefusal(err)
	}
	example.ID = id.New().String()
	created, err := b.store.CreateExample(ctx, userID, example)
	if err != nil {
		return api.EvidenceExampleView{}, err
	}
	return exampleView(created), nil
}

// UpdateExample checks and rewrites one of the owner's examples.
func (b evidenceBankAdapter) UpdateExample(ctx context.Context, userID, exampleID string, input api.EvidenceExampleInput) (api.EvidenceExampleView, error) {
	example, err := candidate.NewExample(candidate.ExampleInput(input))
	if err != nil {
		return api.EvidenceExampleView{}, exampleRefusal(err)
	}
	example.ID = exampleID
	updated, err := b.store.UpdateExample(ctx, userID, example)
	if errors.Is(err, candidate.ErrExampleMissing) {
		return api.EvidenceExampleView{}, api.ErrEvidenceExampleMissing
	}
	if err != nil {
		return api.EvidenceExampleView{}, err
	}
	return exampleView(updated), nil
}

// DeleteExample removes one of the owner's examples.
func (b evidenceBankAdapter) DeleteExample(ctx context.Context, userID, exampleID string) error {
	err := b.store.DeleteExample(ctx, userID, exampleID)
	if errors.Is(err, candidate.ErrExampleMissing) {
		return api.ErrEvidenceExampleMissing
	}
	return err
}

// exampleRefusal keeps the candidate context's own sentence and drops its
// package prefix, which is for logs rather than for the person reading it.
func exampleRefusal(err error) error {
	if !errors.Is(err, candidate.ErrExampleInvalid) {
		return err
	}
	reason := strings.TrimPrefix(err.Error(), candidate.ErrExampleInvalid.Error()+": ")
	return api.EvidenceExampleRefused(reason)
}

func exampleView(example candidate.Example) api.EvidenceExampleView {
	return api.EvidenceExampleView{
		ID:                   example.ID,
		EvidenceExampleInput: api.EvidenceExampleInput(example.ExampleInput),
		Draft:                example.Draft(),
		CreatedAt:            example.CreatedAt,
		UpdatedAt:            example.UpdatedAt,
	}
}
