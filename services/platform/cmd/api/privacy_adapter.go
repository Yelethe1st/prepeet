package main

import (
	"context"
	"errors"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
)

// privacyAdapter composes the privacy module's store onto the API's port.
// The privacy rules refuse what cannot be acted on; this turns each refusal
// into a field error with words the person can act on.
type privacyAdapter struct {
	store *privacy.Store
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
	return requestView(filed), nil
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
	return view
}
