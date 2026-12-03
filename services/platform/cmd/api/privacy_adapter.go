package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
)

// exporter builds a person's copy. The assembler is the real one; a test
// supplies its own, so the adapter's handling is what it tests.
type exporter interface {
	Assemble(ctx context.Context, userID string) ([]byte, error)
}

// privacyAdapter composes the privacy module's store onto the API's port.
// The privacy rules refuse what cannot be acted on; this turns each refusal
// into a field error with words the person can act on, and answers an export
// request with its copy as soon as it is filed (DEC-36).
type privacyAdapter struct {
	store    *privacy.Store
	exporter exporter
}

var _ api.DataRequests = privacyAdapter{}

func (a privacyAdapter) FileDataRequest(ctx context.Context, userID, kind, detail string) (api.DataRequestView, error) {
	filed, err := a.store.File(ctx, userID, privacy.Kind(kind), detail)
	switch {
	case errors.Is(err, privacy.ErrUnknownKind):
		return api.DataRequestView{}, api.Invalid("kind", "KIND_UNKNOWN",
			"Ask for a copy of your data, a correction or deletion.")
	case errors.Is(err, privacy.ErrDetailRequired):
		return api.DataRequestView{}, api.Invalid("detail", "DETAIL_REQUIRED",
			"Say what is wrong, so it can be put right.")
	case errors.Is(err, privacy.ErrDetailNotAsked):
		return api.DataRequestView{}, api.Invalid("detail", "DETAIL_NOT_ASKED",
			"Only a correction carries words. Leave this empty for a copy or a deletion.")
	case err != nil:
		return api.DataRequestView{}, err
	}
	if filed.Kind == privacy.KindExport {
		a.answerWithCopy(ctx, userID, &filed)
	}
	return requestView(filed), nil
}

// answerWithCopy assembles and stores the person's copy. A failure is
// logged and leaves the request received, on the privacy team's queue: the
// request is already safely filed, and a copy missing a section would be
// answered as complete when it was not.
func (a privacyAdapter) answerWithCopy(ctx context.Context, userID string, filed *privacy.Request) {
	body, err := a.exporter.Assemble(ctx, userID)
	if err == nil {
		var saved privacy.ExportCopy
		if saved, err = a.store.SaveExport(ctx, userID, filed.ID, body); err == nil {
			filed.Export = &saved
			filed.State = privacy.StateCompleted
			return
		}
	}
	slog.ErrorContext(ctx, "an export request could not be answered automatically; it waits on the privacy queue",
		slog.String("request_id", filed.ID), slog.String("error", err.Error()))
}

func (a privacyAdapter) MyDataRequests(ctx context.Context, userID string) ([]api.DataRequestView, error) {
	requests, err := a.store.Mine(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]api.DataRequestView, 0, len(requests))
	for _, request := range requests {
		views = append(views, requestView(request))
	}
	return views, nil
}

func (a privacyAdapter) DownloadDataExport(ctx context.Context, userID, requestID string) (api.DataExportView, error) {
	body, copyOf, err := a.store.FetchExport(ctx, userID, requestID)
	switch {
	case errors.Is(err, privacy.ErrNoSuchExport):
		return api.DataExportView{}, api.ErrDataExportMissing
	case errors.Is(err, privacy.ErrExportExpired):
		return api.DataExportView{}, api.ErrDataExportExpired
	case err != nil:
		return api.DataExportView{}, err
	}
	// The format is the copy's own, read from it rather than assumed, so a
	// copy made before the shape changes still says which shape it is.
	var header struct {
		Format string `json:"format"`
	}
	_ = json.Unmarshal(body, &header)
	return api.DataExportView{
		Format: header.Format, Digest: copyOf.Digest,
		CreatedAt: copyOf.CreatedAt, ExpiresAt: copyOf.ExpiresAt, Content: body,
	}, nil
}

func requestView(request privacy.Request) api.DataRequestView {
	view := api.DataRequestView{
		ID: request.ID, Kind: string(request.Kind), Detail: request.Detail,
		State: string(request.State), Owner: privacy.Owner,
		ReceivedAt: request.ReceivedAt, DueAt: request.DueAt,
	}
	for _, event := range request.Events {
		view.Events = append(view.Events, api.DataRequestEventView{
			State: string(event.State), Note: event.Note, Evidence: event.Evidence, RecordedAt: event.RecordedAt,
		})
	}
	if request.Export != nil {
		view.Export = &api.DataExportCopyView{
			Digest: request.Export.Digest, ByteSize: request.Export.ByteSize,
			CreatedAt: request.Export.CreatedAt, ExpiresAt: request.Export.ExpiresAt,
			Purged: request.Export.Purged,
		}
	}
	return view
}
