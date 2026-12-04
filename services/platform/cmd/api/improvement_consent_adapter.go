package main

import (
	"context"
	"errors"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// improvementConsentAdapter serves the improvement consent record to the
// HTTP boundary (SEC-04), translating the candidate context's refusal into
// the boundary's.
type improvementConsentAdapter struct {
	store *candidate.Store
}

func (a improvementConsentAdapter) ImprovementConsents(ctx context.Context, userID string) ([]api.ImprovementConsentView, error) {
	consents, err := a.store.ImprovementConsents(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]api.ImprovementConsentView, 0, len(consents))
	for _, consent := range consents {
		views = append(views, improvementView(consent))
	}
	return views, nil
}

func (a improvementConsentAdapter) WithdrawImprovementConsent(ctx context.Context, userID, sessionID string) (api.ImprovementConsentView, error) {
	withdrawn, err := a.store.WithdrawImprovementConsent(ctx, userID, sessionID)
	if errors.Is(err, candidate.ErrImprovementConsentMissing) {
		return api.ImprovementConsentView{}, api.ErrImprovementConsentMissing
	}
	if err != nil {
		return api.ImprovementConsentView{}, err
	}
	return improvementView(withdrawn), nil
}

func improvementView(consent candidate.ImprovementConsent) api.ImprovementConsentView {
	return api.ImprovementConsentView{
		SessionID: consent.SessionID, Permitted: consent.Permitted,
		ConsentVersion: consent.ConsentVersion,
		GivenAt:        consent.GivenAt, WithdrawnAt: consent.WithdrawnAt,
	}
}
