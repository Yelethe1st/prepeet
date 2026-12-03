package api

import (
	"context"
	"net/http"
	"time"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// SEC-07's surface: a person's requests about their own data. The port is
// owner-scoped end to end; nothing here takes a person from the body.

// DataRequestView is one request as its person sees it.
type DataRequestView struct {
	ID         string
	Kind       string
	Detail     string
	State      string
	Owner      string
	ReceivedAt time.Time
	DueAt      time.Time
	Events     []DataRequestEventView
}

// DataRequestEventView is one step of the privacy team's progress.
type DataRequestEventView struct {
	State      string
	Note       string
	Evidence   string
	RecordedAt time.Time
}

// DataRequests is what this package needs of the privacy module.
type DataRequests interface {
	// FileDataRequest records a request from the person, refusing one that
	// cannot be acted on with a ValidationError naming the field.
	FileDataRequest(ctx context.Context, userID, kind, detail string) (DataRequestView, error)
	// MyDataRequests answers the person's own requests, newest first.
	MyDataRequests(ctx context.Context, userID string) ([]DataRequestView, error)
}

type dataRequestHandlers struct {
	authentication *authentication
	requests       DataRequests
}

// person resolves the session to the person, or the refusal to send.
func (h *dataRequestHandlers) person(ctx context.Context) (string, *failure) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := h.authentication.rejectedSession(ctx)
		return "", &refusal
	}
	principal, err := h.authentication.identity.Authorize(ctx, presented, requiredCapabilityFrom(ctx))
	if err != nil {
		refusal := h.authentication.failed(ctx, err)
		return "", &refusal
	}
	return principal.UserID, nil
}

// ListMyDataRequests answers the caller's own requests.
func (h *dataRequestHandlers) ListMyDataRequests(ctx context.Context, _ prepeetapi.ListMyDataRequestsRequestObject) (prepeetapi.ListMyDataRequestsResponseObject, error) {
	userID, refused := h.person(ctx)
	if refused != nil {
		return *refused, nil
	}
	requests, err := h.requests.MyDataRequests(ctx, userID)
	if err != nil {
		return h.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.DataRequestList{Requests: make([]prepeetapi.DataRequest, 0, len(requests))}
	for _, request := range requests {
		body.Requests = append(body.Requests, dataRequestBody(request))
	}
	return prepeetapi.ListMyDataRequests200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ListMyDataRequests200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// FileDataRequest records the caller's request.
func (h *dataRequestHandlers) FileDataRequest(ctx context.Context, request prepeetapi.FileDataRequestRequestObject) (prepeetapi.FileDataRequestResponseObject, error) {
	userID, refused := h.person(ctx)
	if refused != nil {
		return *refused, nil
	}
	detail := ""
	if request.Body.Detail != nil {
		detail = *request.Body.Detail
	}
	filed, err := h.requests.FileDataRequest(ctx, userID, string(request.Body.Kind), detail)
	if err != nil {
		return h.authentication.failed(ctx, err), nil
	}
	return prepeetapi.FileDataRequest201JSONResponse{
		Body:    dataRequestBody(filed),
		Headers: prepeetapi.FileDataRequest201ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// dataRequestBody maps one request onto the wire. Events is never null: a
// request nobody has worked yet has an empty history, not an absent one.
func dataRequestBody(request DataRequestView) prepeetapi.DataRequest {
	body := prepeetapi.DataRequest{
		ID:         campaignUUID(request.ID),
		Kind:       prepeetapi.DataRequestKind(request.Kind),
		State:      prepeetapi.DataRequestState(request.State),
		Owner:      request.Owner,
		ReceivedAt: request.ReceivedAt,
		DueAt:      request.DueAt,
	}
	if request.Detail != "" {
		detail := request.Detail
		body.Detail = &detail
	}
	body.Events = make([]struct {
		Evidence   *string                           `json:"evidence,omitempty"`
		Note       string                            `json:"note"`
		RecordedAt time.Time                         `json:"recorded_at"`
		State      prepeetapi.DataRequestEventsState `json:"state"`
	}, 0, len(request.Events))
	for _, event := range request.Events {
		entry := struct {
			Evidence   *string                           `json:"evidence,omitempty"`
			Note       string                            `json:"note"`
			RecordedAt time.Time                         `json:"recorded_at"`
			State      prepeetapi.DataRequestEventsState `json:"state"`
		}{Note: event.Note, RecordedAt: event.RecordedAt, State: prepeetapi.DataRequestEventsState(event.State)}
		if event.Evidence != "" {
			evidence := event.Evidence
			entry.Evidence = &evidence
		}
		body.Events = append(body.Events, entry)
	}
	return body
}

func (f failure) VisitListMyDataRequestsResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitFileDataRequestResponse(w http.ResponseWriter) error    { return f.write(w) }
