package api

import (
	"context"
	"net/http"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// ScreeningSessionView is the candidate's own screening session while they
// prepare: where it is, and who it is for. It carries nothing about how the
// interview will be evaluated, because that belongs to the hiring team and
// what the candidate may see of it is the result surface's to decide.
type ScreeningSessionView struct {
	SessionID   string
	CampaignID  string
	State       string
	Employer    string
	Role        string
	FailureCode string
	// ConnectionEpoch and AcceptedSequence are where the durable timeline
	// stands; zero epoch means the interview never opened a connection.
	ConnectionEpoch  int
	AcceptedSequence int
}

// GetScreeningSession answers the caller's own screening session. Somebody
// else's, or a practice session, is ErrSessionMissing: existence is not
// answered across candidates, nor across modes.
func (h *screeningHandlers) GetScreeningSession(ctx context.Context, request prepeetapi.GetScreeningSessionRequestObject) (prepeetapi.GetScreeningSessionResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := h.authentication.rejectedSession(ctx)
		return refusal, nil
	}
	principal, err := h.authentication.identity.Authorize(ctx, presented, requiredCapabilityFrom(ctx))
	if err != nil {
		return h.authentication.failed(ctx, err), nil
	}

	view, err := h.invitations.ScreeningSession(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return h.startScreeningFailure(ctx, err), nil
	}
	body := prepeetapi.ScreeningSessionView{
		SessionID:  campaignUUID(view.SessionID),
		CampaignID: campaignUUID(view.CampaignID),
		State:      view.State,
		Employer:   view.Employer,
	}
	// Absent rather than empty: an empty role reads as a role with no name.
	if view.Role != "" {
		role := view.Role
		body.Role = &role
	}
	if view.FailureCode != "" {
		code := view.FailureCode
		body.FailureCode = &code
	}
	if view.ConnectionEpoch > 0 {
		body.Cursor = &struct {
			AcceptedSequence int `json:"accepted_sequence"`
			ConnectionEpoch  int `json:"connection_epoch"`
		}{AcceptedSequence: view.AcceptedSequence, ConnectionEpoch: view.ConnectionEpoch}
	}
	return prepeetapi.GetScreeningSession200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetScreeningSession200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func (f failure) VisitGetScreeningSessionResponse(w http.ResponseWriter) error { return f.write(w) }
