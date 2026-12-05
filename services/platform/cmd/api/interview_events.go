package main

// The control timeline at the adapter: what the browser and the agent send,
// and how it is read back. Split from interview_adapter.go by concern (T-08);
// moved, not changed.
import (
	"context"
	"encoding/json"
	"errors"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// IngestEvents accepts one control batch under the owner's practice scope.
func (a interviewAdapter) IngestEvents(ctx context.Context, userID, sessionID string, epoch int, events []api.ControlEventIn) (api.ControlAck, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.ControlAck{}, err
	}
	return a.ingest(ctx, sessionID, "practice", userID, "", epoch, events)
}

// IngestScreeningEvents accepts one control batch for the caller's own
// screening session, written under the employer's tenant: a screening
// conversation is a hiring record, and one written under the candidate's
// authority would be invisible to the people who ran the campaign.
func (a interviewAdapter) IngestScreeningEvents(ctx context.Context, userID, sessionID string, epoch int, events []api.ControlEventIn) (api.ControlAck, error) {
	session, err := a.screeningOwned(ctx, userID, sessionID)
	if err != nil {
		return api.ControlAck{}, err
	}
	return a.ingest(ctx, sessionID, "screening", userID, session.TenantID, epoch, events)
}

func (a interviewAdapter) ingest(ctx context.Context, sessionID, mode, userID, tenantID string, epoch int, events []api.ControlEventIn) (api.ControlAck, error) {
	batch := make([]interview.ControlEvent, 0, len(events))
	for _, event := range events {
		batch = append(batch, interview.ControlEvent{
			EventID: event.EventID, Epoch: epoch, Sequence: event.Sequence,
			Type: event.Type, Payload: event.Payload, OccurredAt: event.OccurredAt,
		})
	}
	ack, err := a.events.Ingest(ctx, sessionID, mode, userID, tenantID, epoch, batch)
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ControlAck{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrEpochStale):
		return api.ControlAck{}, &api.StartRefusedError{Code: "EPOCH_STALE",
			Message: "This connection was superseded by a newer one. Resume to continue; the newer connection owns the session."}
	case errors.Is(err, interview.ErrNoAttempt):
		return api.ControlAck{}, &api.StartRefusedError{Code: "NO_ATTEMPT",
			Message: "The session has no active connection attempt. Start it first."}
	case err != nil:
		return api.ControlAck{}, err
	}

	out := api.ControlAck{Epoch: ack.Epoch, Accepted: ack.Accepted}
	for _, gap := range ack.Missing {
		out.Missing = append(out.Missing, [2]int{gap.From, gap.To})
	}
	for _, outcome := range ack.Outcomes {
		out.Outcomes = append(out.Outcomes, api.ControlOutcome{
			EventID: outcome.EventID, Status: outcome.Status, Reason: outcome.Reason,
		})
	}
	return out, nil
}

// Transcript answers the assembled read model under the owner's scope.
func (a interviewAdapter) Transcript(ctx context.Context, userID, sessionID string) (api.TranscriptView, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.TranscriptView{}, err
	}
	transcript, err := a.events.AssembleTranscript(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.TranscriptView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.TranscriptView{}, err
	}
	view := api.TranscriptView{OrphanCorrections: transcript.OrphanCorrections}
	redoBySequence := map[int]string{}
	if parent, err := a.sessions.Get(ctx, sessionID, "practice", userID, ""); err == nil {
		if redos, err := a.sessions.Redos(ctx, parent); err == nil {
			for _, redo := range redos {
				redoBySequence[redo.Sequence] = redo.RedoSessionID
			}
		}
	}
	for _, segment := range transcript.Segments {
		encoded := api.TranscriptSegmentView{
			Epoch: segment.Epoch, Sequence: segment.Sequence, Type: segment.Type,
			Speaker: segment.Speaker, Text: segment.Text,
			StartMs: segment.StartMs, EndMs: segment.EndMs,
			Confidence: segment.Confidence, Superseded: segment.Superseded,
			CorrectedBySequence: segment.CorrectedBySequence, Supersedes: segment.Supersedes,
			RedoSessionID: redoBySequence[segment.Sequence],
		}
		for _, word := range segment.Words {
			encoded.Words = append(encoded.Words, api.TranscriptWordView{
				Word: word.Word, StartMs: word.StartMs, EndMs: word.EndMs, Confidence: word.Confidence,
			})
		}
		view.Segments = append(view.Segments, encoded)
	}
	return view, nil
}

// ReplayEvents answers the durable timeline after a cursor.
func (a interviewAdapter) ReplayEvents(ctx context.Context, userID, sessionID string, afterEpoch, afterSequence int) ([]api.ControlEventOut, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return nil, err
	}
	return a.replay(ctx, sessionID, "practice", userID, "", afterEpoch, afterSequence)
}

// ReplayScreeningEvents answers the caller's own screening timeline, read
// under the employer's tenant where it was written.
func (a interviewAdapter) ReplayScreeningEvents(ctx context.Context, userID, sessionID string, afterEpoch, afterSequence int) ([]api.ControlEventOut, error) {
	session, err := a.screeningOwned(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	return a.replay(ctx, sessionID, "screening", userID, session.TenantID, afterEpoch, afterSequence)
}

func (a interviewAdapter) replay(ctx context.Context, sessionID, mode, userID, tenantID string, afterEpoch, afterSequence int) ([]api.ControlEventOut, error) {
	replayed, err := a.events.Replay(ctx, sessionID, mode, userID, tenantID, afterEpoch, afterSequence)
	if errors.Is(err, interview.ErrNotFound) {
		return nil, api.ErrSessionMissing
	}
	if err != nil {
		return nil, err
	}
	out := make([]api.ControlEventOut, 0, len(replayed))
	for _, event := range replayed {
		out = append(out, api.ControlEventOut{
			EventID: event.EventID, Epoch: event.Epoch, Sequence: event.Sequence,
			Type: event.Type, Payload: event.Payload, OccurredAt: event.OccurredAt,
		})
	}
	return out, nil
}

// EndAsService seals on the interviewer's own request (ICT-10).
//
// No cursor arrives with the request, because the agent does not know one.
// The server seals at what is accepted now, which is what puts a final
// segment that landed while the ending was in flight under the seal rather
// than after it.
//
// A session another ending already sealed answers that seal rather than
// refusing: the endings race by design, and the one that lost was still a
// legitimate request to end an interview that has now ended.
func (a interviewAdapter) EndAsService(ctx context.Context, sessionID, candidateID, reason string) (api.CompletionReceiptView, error) {
	origin, known := serviceEndings[reason]
	if !known {
		return api.CompletionReceiptView{}, &api.StartRefusedError{Code: "UNKNOWN_END_REASON",
			Message: "That is not a way the interviewer can end an interview."}
	}
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.CompletionReceiptView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.CompletionReceiptView{}, err
	}

	// The ask is recorded before the seal is attempted, so a request that
	// never became a seal is visible as its own condition (ICT-03) rather
	// than inferred from a session that expired with an interviewer nearby.
	// A failure here is logged and is not fatal: failing the ending because
	// its own measurement could not be written would trade a real interview
	// for a number.
	payload, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil {
		return api.CompletionReceiptView{}, err
	}
	_, err = a.events.IngestAsService(ctx, sessionID, session.Mode, candidateID, session.TenantID,
		[]interview.ControlEvent{{
			EventID: id.New().String(), Type: "interviewer.end_requested",
			Payload: payload, OccurredAt: time.Now().UTC(),
		}})
	bestEffort(ctx, "recording the interviewer's request to end", err)

	receipt, err := a.completer.Seal(ctx, interview.SealRequest{
		SessionID: sessionID, Mode: session.Mode,
		CandidateID: candidateID, TenantID: session.TenantID,
		Origin: origin,
	})
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.CompletionReceiptView{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrCompleteNotRunning):
		return api.CompletionReceiptView{}, &api.StartRefusedError{Code: "SESSION_NOT_RUNNING",
			Message: "There is no interview in progress to end."}
	case err != nil:
		return api.CompletionReceiptView{}, err
	}
	a.closeCoverage(ctx, session, origin)
	return completionView(receipt), nil
}

// serviceEndings are the endings that reach the server through the agent.
// The candidate's own completion arrives from the browser and grace expiry
// from the server's own timer, so neither is here.
var serviceEndings = map[string]interview.SealOrigin{
	"interviewer":      interview.SealByInterviewer,
	"deadline":         interview.SealByDeadline,
	"retake":           interview.SealByRetake,
	"provider_failure": interview.SealByProviderFailure,
}

// IngestServiceEvents lands the agent's events under the candidate it
// heard, the server assigning epoch and sequences. NO_ATTEMPT when no
// connection epoch is open yet: the agent spoke before anyone joined.
//
// The session decides the write's authority. Resolving it first is what
// makes a screening conversation land as the tenant's: the agent asserted
// a mode that defaulted to practice while this path supplied no tenant at
// all, and the two errors concealed each other until a screening session
// was written under its candidate's own scope.
func (a interviewAdapter) IngestServiceEvents(ctx context.Context, sessionID, candidateID string, events []api.ControlEventIn) (api.ControlAck, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.ControlAck{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.ControlAck{}, err
	}

	batch := make([]interview.ControlEvent, 0, len(events))
	for _, event := range events {
		batch = append(batch, interview.ControlEvent{
			EventID: event.EventID, Type: event.Type,
			Payload: event.Payload, OccurredAt: event.OccurredAt,
		})
	}
	ack, err := a.events.IngestAsService(ctx, sessionID, session.Mode, candidateID, session.TenantID, batch)
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ControlAck{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrNoAttempt):
		return api.ControlAck{}, &api.StartRefusedError{Code: "NO_ATTEMPT",
			Message: "No connection epoch is open for this session yet."}
	case err != nil:
		return api.ControlAck{}, err
	}
	out := api.ControlAck{Epoch: ack.Epoch, Accepted: ack.Accepted}
	for _, gap := range ack.Missing {
		out.Missing = append(out.Missing, [2]int{gap.From, gap.To})
	}
	for _, outcome := range ack.Outcomes {
		out.Outcomes = append(out.Outcomes, api.ControlOutcome{
			EventID: outcome.EventID, Status: outcome.Status, Reason: outcome.Reason,
		})
	}
	return out, nil
}
