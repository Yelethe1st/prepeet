package main

import (
	"context"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The equivalence report, translated from the domain into the surface's shape.
//
// Here rather than in either, because api must not import interview and
// interview must not know it is being served over HTTP (ADR-0005). This
// composition root is the one place both vocabularies are visible, which also
// makes it the only place a drift between them can be caught, and a test
// beside this file does exactly that: an unmapped status or cause would
// otherwise reach a reviewer's screen as an empty string.

// equivalenceAdapter serves criterion 17's report.
type equivalenceAdapter struct {
	interviews interviewAdapter
}

func newEquivalenceAdapter(interviews interviewAdapter) equivalenceAdapter {
	return equivalenceAdapter{interviews: interviews}
}

// CampaignEquivalence computes one campaign's report and renders it for the
// surface.
func (a equivalenceAdapter) CampaignEquivalence(
	ctx context.Context, tenantID, campaignID string,
) (api.EquivalenceReport, error) {
	report, err := a.interviews.CampaignEquivalence(ctx, tenantID, campaignID)
	if err != nil {
		return api.EquivalenceReport{}, err
	}

	rendered := api.EquivalenceReport{
		Version:          report.Version,
		Status:           string(report.Status),
		SessionsCompared: report.Sessions,
		Plans:            make([]api.EquivalencePlan, 0, len(report.Plans)),
		Divergences:      make([]api.EquivalenceDivergence, 0, len(report.Divergences)),
	}
	for _, plan := range report.Plans {
		rendered.Plans = append(rendered.Plans, api.EquivalencePlan{
			Reference: plan.Reference, Digest: plan.Digest, SessionIDs: plan.SessionIDs,
		})
	}
	for _, divergence := range report.Divergences {
		rendered.Divergences = append(rendered.Divergences, api.EquivalenceDivergence{
			Kind:       string(divergence.Kind),
			Cause:      string(divergence.Cause),
			ReasonCode: divergence.ReasonCode,
			ItemID:     divergence.ItemID,
			SessionIDs: divergence.SessionIDs,
			// The explanation crosses unchanged. It is written for the person
			// reading it and rewriting it here would put two versions of the
			// same sentence in the codebase, which is how they diverge.
			Explanation: divergence.Explanation,
		})
	}
	return rendered, nil
}

// equivalenceVocabulary is every status and cause the domain can produce.
//
// Listed so a test can assert the contract carries all of them. The
// translation above is a string conversion, which means a value the contract
// has never heard of would pass through silently and render as an unknown
// enum on a reviewer's screen rather than failing anywhere a developer looks.
func equivalenceVocabulary() (statuses []string, causes []string, kinds []string) {
	return []string{
			string(interview.EquivalenceEquivalent),
			string(interview.EquivalenceNotEquivalent),
			string(interview.EquivalenceIndeterminate),
		}, []string{
			string(interview.CauseControllerOrPlan),
			string(interview.CauseTechnicalIncident),
			string(interview.CauseCandidateDecision),
			string(interview.CauseIncomparablePlans),
			string(interview.CauseMissingData),
		}, []string{
			string(interview.DivergencePlanDiffers),
			string(interview.DivergenceRequiredItemMissed),
			string(interview.DivergenceExplainedShortfall),
			string(interview.DivergenceFollowUpsUnbounded),
			string(interview.DivergenceSessionUnreadable),
		}
}
