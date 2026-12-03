package api

import (
	"context"
	"errors"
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
	// Export is the copy an export request produced, once it exists.
	Export *DataExportCopyView
}

// DataExportCopyView describes a copy without carrying it.
type DataExportCopyView struct {
	Digest    string
	ByteSize  int
	CreatedAt time.Time
	ExpiresAt time.Time
	Purged    bool
}

// DataExportView is the copy itself, as its person fetches it. Content is
// the exact bytes the digest was taken over.
type DataExportView struct {
	Format    string
	Digest    string
	CreatedAt time.Time
	ExpiresAt time.Time
	Content   []byte
}

var (
	// ErrDataExportMissing is a copy the caller has no claim to: none was
	// made, or the request is somebody else's.
	ErrDataExportMissing = errors.New("api: no such data export")
	// ErrDataExportExpired is a copy that was made and has gone.
	ErrDataExportExpired = errors.New("api: the data export has expired")
)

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
	// DownloadDataExport hands the person the copy one of their export
	// requests produced: ErrDataExportMissing when there is none of theirs,
	// ErrDataExportExpired once it has gone.
	DownloadDataExport(ctx context.Context, userID, requestID string) (DataExportView, error)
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

// DownloadDataExport hands the caller their copy.
func (h *dataRequestHandlers) DownloadDataExport(ctx context.Context, request prepeetapi.DownloadDataExportRequestObject) (prepeetapi.DownloadDataExportResponseObject, error) {
	userID, refused := h.person(ctx)
	if refused != nil {
		return *refused, nil
	}
	export, err := h.requests.DownloadDataExport(ctx, userID, request.RequestID.String())
	if err != nil {
		return h.exportFailure(ctx, err), nil
	}
	return prepeetapi.DownloadDataExport200JSONResponse{
		Body: prepeetapi.DataExport{
			Format: export.Format, Digest: export.Digest,
			CreatedAt: export.CreatedAt, ExpiresAt: export.ExpiresAt,
			Content: string(export.Content),
		},
		Headers: prepeetapi.DownloadDataExport200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func (h *dataRequestHandlers) exportFailure(ctx context.Context, err error) failure {
	base := h.authentication.failed(ctx, err)
	switch {
	case errors.Is(err, ErrDataExportMissing):
		base.status = http.StatusNotFound
		base.code = string(prepeetapi.NOTFOUND)
		base.message = "There is no copy of your data for that request."
	case errors.Is(err, ErrDataExportExpired):
		base.status = http.StatusGone
		base.code = "EXPORT_EXPIRED"
		base.message = "This copy has expired and been removed. Make a new request for a fresh one."
	}
	return base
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
	if request.Export != nil {
		body.Export = &struct {
			ByteSize  int       `json:"byte_size"`
			CreatedAt time.Time `json:"created_at"`
			Digest    string    `json:"digest"`
			ExpiresAt time.Time `json:"expires_at"`
			Purged    bool      `json:"purged"`
		}{
			ByteSize: request.Export.ByteSize, CreatedAt: request.Export.CreatedAt,
			Digest: request.Export.Digest, ExpiresAt: request.Export.ExpiresAt, Purged: request.Export.Purged,
		}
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
func (f failure) VisitDownloadDataExportResponse(w http.ResponseWriter) error { return f.write(w) }
