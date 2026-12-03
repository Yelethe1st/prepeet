package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// The screening live room's routes: the practice live protocol on paths of
// their own, so the practice surface never acts on a screening session and a
// screening one is written under the employer's tenant (IAM-06). The bodies
// are shared with practice on purpose: one protocol for one kind of room,
// whichever authority the rows are written under.
//
// Each handler asks authorization for the operation's capability rather than
// only looking the session up, as the other screening routes do.

// authorizedCaller resolves the presented session to the candidate, asking
// authorization for the operation's own capability (so a step-up the
// capability requires is enforced here), or answers the refusal to send.
func (i *interviews) authorizedCaller(ctx context.Context) (string, *failure) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		refusal := i.authentication.rejectedSession(ctx)
		return "", &refusal
	}
	principal, err := i.authentication.identity.Authorize(ctx, presented, requiredCapabilityFrom(ctx))
	if err != nil {
		refusal := i.authentication.failed(ctx, err)
		return "", &refusal
	}
	return principal.UserID, nil
}

func roomGrantBody(grant RoomGrantView) prepeetapi.RoomGrant {
	return prepeetapi.RoomGrant{URL: grant.URL, Room: grant.Room, Token: grant.Token, ExpiresAt: grant.ExpiresAt}
}

func timingBody(timing TimingPolicyView) prepeetapi.TimingPolicyView {
	return prepeetapi.TimingPolicyView{
		PolicyVersion:         timing.PolicyVersion,
		ReconnectGraceSeconds: timing.ReconnectGraceSeconds,
		MaxOverrunSeconds:     timing.MaxOverrunSeconds,
	}
}

// StartScreeningInterview starts the caller's ready screening session. The
// answer carries no session: the practice session shape does not describe a
// screening interview, and the live screen reads it from getScreeningSession.
func (i *interviews) StartScreeningInterview(ctx context.Context, request prepeetapi.StartScreeningInterviewRequestObject) (prepeetapi.StartScreeningInterviewResponseObject, error) {
	candidate, refused := i.authorizedCaller(ctx)
	if refused != nil {
		return *refused, nil
	}
	started, err := i.flows.StartScreening(ctx, candidate, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.StartScreeningInterview200JSONResponse{
		Body:    prepeetapi.ScreeningStarted{Realtime: roomGrantBody(started.Realtime), Timing: timingBody(started.Timing)},
		Headers: prepeetapi.StartScreeningInterview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ResumeScreeningInterview opens the next connection attempt.
func (i *interviews) ResumeScreeningInterview(ctx context.Context, request prepeetapi.ResumeScreeningInterviewRequestObject) (prepeetapi.ResumeScreeningInterviewResponseObject, error) {
	candidate, refused := i.authorizedCaller(ctx)
	if refused != nil {
		return *refused, nil
	}
	resumed, err := i.flows.ResumeScreening(ctx, candidate, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.ScreeningResumed{
		ConnectionEpoch: resumed.Session.ConnectionEpoch,
		Realtime:        roomGrantBody(resumed.Realtime), Timing: timingBody(resumed.Timing),
	}
	body.Recovery.PreviousEpoch = resumed.Recovery.PreviousEpoch
	body.Recovery.AcceptedSequence = resumed.Recovery.AcceptedSequence
	body.Recovery.Missing = make([]struct {
		From int `json:"from"`
		To   int `json:"to"`
	}, 0, len(resumed.Recovery.Missing))
	for _, gap := range resumed.Recovery.Missing {
		body.Recovery.Missing = append(body.Recovery.Missing, struct {
			From int `json:"from"`
			To   int `json:"to"`
		}{From: gap[0], To: gap[1]})
	}
	return prepeetapi.ResumeScreeningInterview200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ResumeScreeningInterview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// IngestScreeningEvents accepts one control batch.
func (i *interviews) IngestScreeningEvents(ctx context.Context, request prepeetapi.IngestScreeningEventsRequestObject) (prepeetapi.IngestScreeningEventsResponseObject, error) {
	candidate, refused := i.authorizedCaller(ctx)
	if refused != nil {
		return *refused, nil
	}
	events := make([]ControlEventIn, 0, len(request.Body.Events))
	for _, event := range request.Body.Events {
		var payload json.RawMessage
		if event.Payload != nil {
			encoded, err := json.Marshal(event.Payload)
			if err != nil {
				return i.authentication.failed(ctx, err), nil
			}
			payload = encoded
		}
		events = append(events, ControlEventIn{
			EventID: event.EventID.String(), Sequence: event.Sequence,
			Type: event.Type, Payload: payload, OccurredAt: event.OccurredAt,
		})
	}
	ack, err := i.flows.IngestScreeningEvents(ctx, candidate, request.SessionID.String(), request.Body.ConnectionEpoch, events)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body, err := ackBody(ack)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.IngestScreeningEvents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.IngestScreeningEvents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// replayedEvent is one event of the generated list's element type.
type replayedEvent = struct {
	ConnectionEpoch int                    `json:"connection_epoch"`
	EventID         uuid.UUID              `json:"event_id"`
	OccurredAt      time.Time              `json:"occurred_at"`
	Payload         map[string]interface{} `json:"payload"`
	Sequence        int                    `json:"sequence"`
	Type            string                 `json:"type"`
}

// ReplayScreeningEvents answers the timeline after a cursor.
func (i *interviews) ReplayScreeningEvents(ctx context.Context, request prepeetapi.ReplayScreeningEventsRequestObject) (prepeetapi.ReplayScreeningEventsResponseObject, error) {
	candidate, refused := i.authorizedCaller(ctx)
	if refused != nil {
		return *refused, nil
	}
	afterEpoch, afterSequence := 0, 0
	if request.Params.AfterEpoch != nil {
		afterEpoch = *request.Params.AfterEpoch
	}
	if request.Params.AfterSequence != nil {
		afterSequence = *request.Params.AfterSequence
	}
	replayed, err := i.flows.ReplayScreeningEvents(ctx, candidate, request.SessionID.String(), afterEpoch, afterSequence)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	// Never null: the captions poll folds the list, and an empty timeline is
	// an empty list, not the absence of one.
	body := prepeetapi.ControlEventList{Events: make([]replayedEvent, 0, len(replayed))}
	for _, event := range replayed {
		id, err := uuid.Parse(event.EventID)
		if err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		var payload map[string]interface{}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		body.Events = append(body.Events, replayedEvent{
			ConnectionEpoch: event.Epoch, EventID: id, OccurredAt: event.OccurredAt,
			Payload: payload, Sequence: event.Sequence, Type: event.Type,
		})
	}
	return prepeetapi.ReplayScreeningEvents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ReplayScreeningEvents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// CompleteScreeningInterview submits the interview.
func (i *interviews) CompleteScreeningInterview(ctx context.Context, request prepeetapi.CompleteScreeningInterviewRequestObject) (prepeetapi.CompleteScreeningInterviewResponseObject, error) {
	candidate, refused := i.authorizedCaller(ctx)
	if refused != nil {
		return *refused, nil
	}
	receipt, err := i.flows.CompleteScreening(ctx, candidate, request.SessionID.String(),
		request.Body.ConnectionEpoch, request.Body.FinalSequence)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body, err := receiptBody(receipt)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.CompleteScreeningInterview200JSONResponse{
		Body:    body,
		Headers: prepeetapi.CompleteScreeningInterview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func (f failure) VisitStartScreeningInterviewResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitResumeScreeningInterviewResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f failure) VisitIngestScreeningEventsResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitReplayScreeningEventsResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitCompleteScreeningInterviewResponse(w http.ResponseWriter) error {
	return f.write(w)
}
