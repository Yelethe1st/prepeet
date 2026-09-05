package api

import (
	"context"
	"errors"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// Equivalent required opportunity within a campaign, served to the people who
// decide about candidates.
//
// The word is opportunity, not outcome. Nothing this surface returns describes
// how anybody answered, and there is deliberately nowhere to put it: the
// reader of this report is the same person deciding whether to advance a
// candidate, and a number about opportunity beside a number about quality gets
// read as one number.
//
// The status is one of three because two would be a lie by omission. "These
// candidates were treated differently" and "nobody can tell whether they were"
// call for opposite responses, and a reader given a boolean false would treat
// a campaign whose records could not be read as a campaign that wronged
// somebody.

// EquivalenceReads is what this surface needs of the composition in cmd.
//
// The report joins interviews, their pinned plans and the content registry,
// which only cmd may see together. Declared by the consumer, as ADR-0005
// requires.
type EquivalenceReads interface {
	CampaignEquivalence(ctx context.Context, tenantID, campaignID string) (EquivalenceReport, error)
}

// EquivalenceReport is one campaign's answer as this surface serves it.
//
// A copy of the domain's shape rather than the domain type, because api must
// not import interview. The translation is mechanical and the test that the
// vocabularies have not drifted is in cmd, where both are visible.
type EquivalenceReport struct {
	Version          string
	Status           string
	SessionsCompared int
	Plans            []EquivalencePlan
	Divergences      []EquivalenceDivergence
}

// EquivalencePlan is one plan version and the interviews pinned to it.
type EquivalencePlan struct {
	Reference  string
	Digest     string
	SessionIDs []string
}

// EquivalenceDivergence is one finding.
type EquivalenceDivergence struct {
	Kind        string
	Cause       string
	ReasonCode  string
	ItemID      string
	SessionIDs  []string
	Explanation string
}

// equivalenceHandlers serves the campaign equivalence report.
type equivalenceHandlers struct {
	authentication *authentication
	campaigns      Recruiting
	equivalence    EquivalenceReads
}

func (h *equivalenceHandlers) caller(ctx context.Context) (Principal, *failure) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := h.authentication.rejectedSession(ctx)
		return Principal{}, &refusal
	}
	principal, err := h.authentication.identity.Authorize(ctx, presented, requiredCapabilityFrom(ctx))
	if err != nil {
		refusal := h.authentication.failed(ctx, err)
		return Principal{}, &refusal
	}
	return principal, nil
}

// GetCampaignEquivalence answers whether a campaign offered its candidates the
// same interview.
func (h *equivalenceHandlers) GetCampaignEquivalence(
	ctx context.Context, request prepeetapi.GetCampaignEquivalenceRequestObject,
) (prepeetapi.GetCampaignEquivalenceResponseObject, error) {
	principal, refused := h.caller(ctx)
	if refused != nil {
		return *refused, nil
	}
	// The campaign join, exactly as for reading the campaign itself. A
	// fairness report about somebody else's hiring is among the last documents
	// that should be reachable by guessing an identifier, so a caller with no
	// claim on this campaign is told the campaign does not exist rather than
	// that it exists and is not theirs.
	campaign, err := h.campaigns.CampaignForRecruiter(
		ctx, principal.ActiveTenantID, request.CampaignID.String(), principal.UserID)
	if err != nil {
		return h.equivalenceFailure(ctx, err), nil
	}

	report, err := h.equivalence.CampaignEquivalence(ctx, principal.ActiveTenantID, campaign.ID)
	if err != nil {
		return h.equivalenceFailure(ctx, err), nil
	}

	body := prepeetapi.CampaignEquivalence{
		Version:          report.Version,
		CampaignID:       request.CampaignID,
		Status:           prepeetapi.EquivalenceStatus(report.Status),
		SessionsCompared: report.SessionsCompared,
		Divergences:      make([]prepeetapi.EquivalenceDivergence, 0, len(report.Divergences)),
	}
	plans := make([]prepeetapi.PlanProvenance, 0, len(report.Plans))
	for _, plan := range report.Plans {
		row := prepeetapi.PlanProvenance{
			Reference:  plan.Reference,
			Digest:     plan.Digest,
			SessionIds: make([]openapi_types.UUID, 0, len(plan.SessionIDs)),
		}
		for _, sessionID := range plan.SessionIDs {
			row.SessionIds = append(row.SessionIds, campaignUUID(sessionID))
		}
		plans = append(plans, row)
	}
	body.Plans = &plans
	for _, divergence := range report.Divergences {
		row := prepeetapi.EquivalenceDivergence{
			Kind:        prepeetapi.EquivalenceDivergenceKind(divergence.Kind),
			Cause:       prepeetapi.EquivalenceDivergenceCause(divergence.Cause),
			ReasonCode:  divergence.ReasonCode,
			Explanation: divergence.Explanation,
			SessionIds:  make([]openapi_types.UUID, 0, len(divergence.SessionIDs)),
		}
		if divergence.ItemID != "" {
			item := divergence.ItemID
			row.ItemID = &item
		}
		for _, sessionID := range divergence.SessionIDs {
			row.SessionIds = append(row.SessionIds, campaignUUID(sessionID))
		}
		body.Divergences = append(body.Divergences, row)
	}

	return prepeetapi.GetCampaignEquivalence200JSONResponse{
		Body: body,
		Headers: prepeetapi.GetCampaignEquivalence200ResponseHeaders{
			// Never stored by a cache. The report is computed from live state
			// and a stale one would tell a reviewer a campaign was equivalent
			// after the interview that made it otherwise had run.
			CacheControl: NoStore,
		},
	}, nil
}

// equivalenceFailure translates the refusals this surface can meet.
func (h *equivalenceHandlers) equivalenceFailure(ctx context.Context, err error) failure {
	base := h.authentication.failed(ctx, err)
	if errors.Is(err, ErrCampaignNoAccess) {
		base.status = http.StatusNotFound
		base.code = string(prepeetapi.NOTFOUND)
		base.message = "There is no campaign at that identifier."
	}
	return base
}

func (f failure) VisitGetCampaignEquivalenceResponse(w http.ResponseWriter) error {
	return f.write(w)
}
