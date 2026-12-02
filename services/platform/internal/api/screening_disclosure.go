package api

import (
	"context"
	"net/http"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// ScreeningDisclosure is a campaign's pinned disclosure as its candidate
// reads it before starting. Every word comes from the published artifact:
// the consent screen renders it and writes none of its own, so what a
// candidate agreed to resolves by digest to exactly what they saw.
type ScreeningDisclosure struct {
	Employer string
	Role     string
	Version  string
	Digest   string
	Sections []DisclosureSection
	Purposes []DisclosurePurpose
}

// DisclosureSection is one required area and what the candidate is told.
type DisclosureSection struct {
	Area string
	Text string
}

// DisclosurePurpose is one thing the candidate is asked, in the employer's
// words, and whether the interview can run without it.
type DisclosurePurpose struct {
	Name      string
	Statement string
	Required  bool
}

// GetScreeningDisclosure answers the disclosure the caller must read before
// starting. Its refusals are the start's, because a disclosure for a session
// the candidate cannot start is nothing to consent to.
func (h *screeningHandlers) GetScreeningDisclosure(ctx context.Context, request prepeetapi.GetScreeningDisclosureRequestObject) (prepeetapi.GetScreeningDisclosureResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := h.authentication.rejectedSession(ctx)
		return refusal, nil
	}
	principal, err := h.authentication.identity.Authorize(ctx, presented, requiredCapabilityFrom(ctx))
	if err != nil {
		return h.authentication.failed(ctx, err), nil
	}

	disclosure, err := h.invitations.Disclosure(ctx, principal.UserID, request.Params.CampaignID.String())
	if err != nil {
		return h.startScreeningFailure(ctx, err), nil
	}
	return prepeetapi.GetScreeningDisclosure200JSONResponse{
		Body:    disclosureBody(disclosure),
		Headers: prepeetapi.GetScreeningDisclosure200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// disclosureBody maps the read onto the wire, keeping the order given:
// sections in the order a candidate is told them, purposes in the order asked.
func disclosureBody(disclosure ScreeningDisclosure) prepeetapi.ScreeningDisclosure {
	body := prepeetapi.ScreeningDisclosure{
		Employer: disclosure.Employer,
		Version:  disclosure.Version,
		Digest:   disclosure.Digest,
	}
	if disclosure.Role != "" {
		role := disclosure.Role
		body.Role = &role
	}
	body.Sections = make([]struct {
		Area prepeetapi.ScreeningDisclosureSectionsArea `json:"area"`
		Text string                                     `json:"text"`
	}, 0, len(disclosure.Sections))
	for _, section := range disclosure.Sections {
		body.Sections = append(body.Sections, struct {
			Area prepeetapi.ScreeningDisclosureSectionsArea `json:"area"`
			Text string                                     `json:"text"`
		}{Area: prepeetapi.ScreeningDisclosureSectionsArea(section.Area), Text: section.Text})
	}
	body.Purposes = make([]struct {
		Name      string `json:"name"`
		Required  bool   `json:"required"`
		Statement string `json:"statement"`
	}, 0, len(disclosure.Purposes))
	for _, purpose := range disclosure.Purposes {
		body.Purposes = append(body.Purposes, struct {
			Name      string `json:"name"`
			Required  bool   `json:"required"`
			Statement string `json:"statement"`
		}{Name: purpose.Name, Required: purpose.Required, Statement: purpose.Statement})
	}
	return body
}

func (f failure) VisitGetScreeningDisclosureResponse(w http.ResponseWriter) error {
	return f.write(w)
}
