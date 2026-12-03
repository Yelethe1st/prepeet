package api

import (
	"context"
	"errors"
	"net/http"
	"sort"

	openapi_types "github.com/oapi-codegen/runtime/types"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// A candidate deleting one of their own practice sessions (DEC-37).

// PracticeErasedView is what one deletion removed.
type PracticeErasedView struct {
	// SessionIDs is the session and every retake deleted with it.
	SessionIDs []string
	// Removed counts the records that left each area.
	Removed map[string]int64
}

// ErrPracticeSessionBusy refuses a session something is still working on.
var ErrPracticeSessionBusy = errors.New("api: the session is still being worked on")

// DeletePracticeSession deletes one of the caller's practice sessions. The
// capability asks for a recent sign-in, decided by Authorize like every
// other step-up, so an old session gets STEP_UP_REQUIRED before anything is
// touched.
func (i *interviews) DeletePracticeSession(ctx context.Context, request prepeetapi.DeletePracticeSessionRequestObject) (prepeetapi.DeletePracticeSessionResponseObject, error) {
	candidate, refused := i.authorizedCaller(ctx)
	if refused != nil {
		return *refused, nil
	}
	erased, err := i.flows.DeletePractice(ctx, candidate, request.SessionID.String())
	if err != nil {
		return i.erasureFailure(ctx, err), nil
	}
	body := prepeetapi.PracticeSessionErased{
		SessionIds: make([]openapi_types.UUID, 0, len(erased.SessionIDs)),
	}
	for _, sessionID := range erased.SessionIDs {
		body.SessionIds = append(body.SessionIds, campaignUUID(sessionID))
	}
	areas := make([]string, 0, len(erased.Removed))
	for area := range erased.Removed {
		areas = append(areas, area)
	}
	sort.Strings(areas)
	body.Removed = make([]struct {
		Area  string `json:"area"`
		Count int    `json:"count"`
	}, 0, len(areas))
	for _, area := range areas {
		body.Removed = append(body.Removed, struct {
			Area  string `json:"area"`
			Count int    `json:"count"`
		}{Area: area, Count: int(erased.Removed[area])})
	}
	return prepeetapi.DeletePracticeSession200JSONResponse{
		Body:    body,
		Headers: prepeetapi.DeletePracticeSession200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func (i *interviews) erasureFailure(ctx context.Context, err error) failure {
	base := i.authentication.failed(ctx, err)
	if errors.Is(err, ErrPracticeSessionBusy) {
		base.status = http.StatusConflict
		base.code = "SESSION_BUSY"
		base.message = "This session is still being worked on. Try again once it has finished."
	}
	return base
}

func (f failure) VisitDeletePracticeSessionResponse(w http.ResponseWriter) error { return f.write(w) }
