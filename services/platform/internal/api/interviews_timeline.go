package api

// The running interview at the HTTP boundary: the brief, the control timeline,
// completion and the controller's endpoints. Split from interviews.go by
// concern (T-09); moved, not changed.
import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/google/uuid"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// GetInterviewBrief answers the agent's brief under the service token.
func (i *interviews) GetInterviewBrief(ctx context.Context, request prepeetapi.GetInterviewBriefRequestObject) (prepeetapi.GetInterviewBriefResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	brief, err := i.flows.Brief(ctx, request.SessionID.String(),
		request.Params.CandidateID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	sessionID, err := uuid.Parse(brief.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the brief's session id is not a uuid: %w", err)
	}
	var plan map[string]any
	if len(brief.Plan) > 0 {
		if err := json.Unmarshal(brief.Plan, &plan); err != nil {
			return nil, fmt.Errorf("api: the pinned plan is not an object: %w", err)
		}
	}
	if plan == nil {
		plan = map[string]any{}
	}
	competencies := brief.Competencies
	if competencies == nil {
		competencies = []string{}
	}
	body := prepeetapi.InterviewBrief{SessionID: sessionID, Minutes: brief.Minutes, Plan: plan}
	body.Persona.Name = brief.PersonaName
	body.Persona.Style = brief.PersonaStyle
	body.Persona.Description = brief.PersonaAbout
	body.Role.Title = brief.RoleTitle
	body.Role.Competencies = competencies
	if brief.RedoOf != nil {
		origin, err := uuid.Parse(brief.RedoOf.SessionID)
		if err != nil {
			return nil, fmt.Errorf("api: the redo origin is not a uuid: %w", err)
		}
		body.RedoOf = &struct {
			Question  string             `json:"question"`
			Sequence  int                `json:"sequence"`
			SessionID openapi_types.UUID `json:"session_id"`
		}{Question: brief.RedoOf.Question, Sequence: brief.RedoOf.Sequence, SessionID: origin}
	}
	if brief.Engine == string(prepeetapi.Native) {
		engine := prepeetapi.Native
		body.Engine = &engine
	}
	return prepeetapi.GetInterviewBrief200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetInterviewBrief200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ackBody encodes an acknowledgment for the wire, shared by both ingest
// paths so the agent and the browser read the same shape.
func ackBody(ack ControlAck) (prepeetapi.ControlAcknowledgment, error) {
	body := prepeetapi.ControlAcknowledgment{
		ConnectionEpoch:  ack.Epoch,
		AcceptedSequence: ack.Accepted,
		Missing: make([]struct {
			From int `json:"from"`
			To   int `json:"to"`
		}, 0, len(ack.Missing)),
	}
	for _, gap := range ack.Missing {
		body.Missing = append(body.Missing, struct {
			From int `json:"from"`
			To   int `json:"to"`
		}{From: gap[0], To: gap[1]})
	}
	for _, outcome := range ack.Outcomes {
		id, err := uuid.Parse(outcome.EventID)
		if err != nil {
			return prepeetapi.ControlAcknowledgment{}, err
		}
		encoded := struct {
			EventID uuid.UUID                                      `json:"event_id"`
			Reason  *string                                        `json:"reason,omitempty"`
			Status  prepeetapi.ControlAcknowledgmentOutcomesStatus `json:"status"`
		}{EventID: id, Status: prepeetapi.ControlAcknowledgmentOutcomesStatus(outcome.Status)}
		if outcome.Reason != "" {
			reason := outcome.Reason
			encoded.Reason = &reason
		}
		body.Outcomes = append(body.Outcomes, encoded)
	}
	return body, nil
}

// IngestServiceEvents lands the voice agent's events (ADR-0019). The
// credential is the deployment's service token, compared in constant
// time; a missing or wrong token, or a deployment with none configured,
// answers the same 401 so the surface reveals nothing about itself.
func (i *interviews) IngestServiceEvents(ctx context.Context, request prepeetapi.IngestServiceEventsRequestObject) (prepeetapi.IngestServiceEventsResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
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
			EventID: event.EventID.String(), Type: event.Type,
			Payload: payload, OccurredAt: event.OccurredAt,
		})
	}

	ack, err := i.flows.IngestServiceEvents(ctx, request.SessionID.String(),
		request.Body.CandidateID.String(), events)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body, err := ackBody(ack)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	if request.Body.ReturnContext != nil && *request.Body.ReturnContext {
		// Read after the batch folded, so it is the state the agent's next
		// proposal must bind to (ICT-17): the read it would otherwise make.
		document, err := i.flows.ControllerContext(ctx, request.SessionID.String(), request.Body.CandidateID.String())
		if err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		body.Context = &document
	}
	return prepeetapi.IngestServiceEvents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.IngestServiceEvents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// IngestControlEvents accepts a control event batch.
func (i *interviews) IngestControlEvents(ctx context.Context, request prepeetapi.IngestControlEventsRequestObject) (prepeetapi.IngestControlEventsResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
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

	ack, err := i.flows.IngestEvents(ctx, principal.UserID, request.SessionID.String(),
		request.Body.ConnectionEpoch, events)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body, err := ackBody(ack)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.IngestControlEvents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.IngestControlEvents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ReplayControlEvents answers the timeline after a cursor.
func (i *interviews) ReplayControlEvents(ctx context.Context, request prepeetapi.ReplayControlEventsRequestObject) (prepeetapi.ReplayControlEventsResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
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
	replayed, err := i.flows.ReplayEvents(ctx, principal.UserID, request.SessionID.String(), afterEpoch, afterSequence)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body := prepeetapi.ControlEventList{}
	for _, event := range replayed {
		id, err := uuid.Parse(event.EventID)
		if err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		var payload map[string]interface{}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		body.Events = append(body.Events, struct {
			ConnectionEpoch int                    `json:"connection_epoch"`
			EventID         uuid.UUID              `json:"event_id"`
			OccurredAt      time.Time              `json:"occurred_at"`
			Payload         map[string]interface{} `json:"payload"`
			Sequence        int                    `json:"sequence"`
			Type            string                 `json:"type"`
		}{
			ConnectionEpoch: event.Epoch, EventID: id, OccurredAt: event.OccurredAt,
			Payload: payload, Sequence: event.Sequence, Type: event.Type,
		})
	}
	if body.Events == nil {
		body.Events = []struct {
			ConnectionEpoch int                    `json:"connection_epoch"`
			EventID         uuid.UUID              `json:"event_id"`
			OccurredAt      time.Time              `json:"occurred_at"`
			Payload         map[string]interface{} `json:"payload"`
			Sequence        int                    `json:"sequence"`
			Type            string                 `json:"type"`
		}{}
	}
	return prepeetapi.ReplayControlEvents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ReplayControlEvents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// CompleteInterview seals the session.
func (i *interviews) CompleteInterview(ctx context.Context, request prepeetapi.CompleteInterviewRequestObject) (prepeetapi.CompleteInterviewResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}

	receipt, err := i.flows.CompleteInterview(ctx, principal.UserID, request.SessionID.String(),
		request.Body.ConnectionEpoch, request.Body.FinalSequence)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body, err := receiptBody(receipt)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.CompleteInterview200JSONResponse{
		Body:    body,
		Headers: prepeetapi.CompleteInterview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// receiptBody encodes a seal for the wire, shared by the browser's completion
// and the agent's, so the five endings ICT-10 converges answer identically.
// An ending that produced a differently shaped receipt would be a second
// record of one interview by the back door.
func receiptBody(receipt CompletionReceiptView) (prepeetapi.CompletionReceipt, error) {
	sessionID, err := uuid.Parse(receipt.SessionID)
	if err != nil {
		return prepeetapi.CompletionReceipt{}, err
	}
	body := prepeetapi.CompletionReceipt{
		SessionID: sessionID, State: receipt.State,
		SealedEpoch: receipt.SealedEpoch, SealedSequence: receipt.SealedSequence,
		TranscriptDigest: receipt.TranscriptDigest,
		MediaStatus:      prepeetapi.CompletionReceiptMediaStatus(receipt.MediaStatus),
		Warnings:         receipt.Warnings,
		SealedAt:         receipt.SealedAt,
		Gaps: make([]struct {
			From int `json:"from"`
			To   int `json:"to"`
		}, 0, len(receipt.Gaps)),
	}
	if body.Warnings == nil {
		body.Warnings = []string{}
	}
	if receipt.BundleDigest != "" {
		digest := receipt.BundleDigest
		body.BundleDigest = &digest
	}
	for _, gap := range receipt.Gaps {
		body.Gaps = append(body.Gaps, struct {
			From int `json:"from"`
			To   int `json:"to"`
		}{From: gap[0], To: gap[1]})
	}
	return body, nil
}

// SubmitActionProposal is the only route from a model to a candidate's ears.
//
// A refusal answers 200 with a typed outcome rather than an error status,
// because the agent has to act on which kind it was. Collapsing
// "recompute against current state" and "this will never be admissible"
// into one HTTP error would turn the second into a retry loop with a person
// waiting through it.
func (i *interviews) SubmitActionProposal(ctx context.Context, request prepeetapi.SubmitActionProposalRequestObject) (prepeetapi.SubmitActionProposalResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	proposal := proposalFrom(*request.Body)
	proposal.ClaimForSpeech = request.Body.ClaimForSpeech != nil && *request.Body.ClaimForSpeech

	outcome, err := i.flows.SubmitProposal(ctx, request.SessionID.String(),
		request.Body.CandidateID.String(), proposal)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	answer := prepeetapi.ProposalOutcome{
		Result: prepeetapi.ProposalOutcomeResult(outcome.Result),
	}
	if outcome.ReasonCode != "" {
		code := outcome.ReasonCode
		answer.ReasonCode = &code
	}
	if outcome.Detail != "" {
		detail := outcome.Detail
		answer.Detail = &detail
	}
	if outcome.AdmittedBy != "" {
		admitted := prepeetapi.ProposalOutcomeAdmittedBy(outcome.AdmittedBy)
		answer.AdmittedBy = &admitted
	}
	if len(outcome.Admissible) > 0 {
		admissible := outcome.Admissible
		answer.Admissible = &admissible
	}
	if outcome.Directive != nil {
		directiveID, err := uuid.Parse(outcome.Directive.DirectiveID)
		if err != nil {
			return i.authentication.failed(ctx, err), nil
		}
		directive := prepeetapi.AcceptedDirective{
			DirectiveID: directiveID, Action: outcome.Directive.Action,
			StageID: outcome.Directive.StageID, Content: outcome.Directive.Content,
			Status: outcome.Directive.Status,
		}
		if outcome.Directive.TopicID != "" {
			topic := outcome.Directive.TopicID
			directive.TopicID = &topic
		}
		answer.Directive = &directive
	}
	answer.Claimed = outcome.Claimed
	return prepeetapi.SubmitActionProposal200JSONResponse{
		Body:    answer,
		Headers: prepeetapi.SubmitActionProposal200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// ReportDirectiveSpeech records what the candidate actually heard.
func (i *interviews) ReportDirectiveSpeech(ctx context.Context, request prepeetapi.ReportDirectiveSpeechRequestObject) (prepeetapi.ReportDirectiveSpeechResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	heard := ""
	if request.Body.HeardText != nil {
		heard = *request.Body.HeardText
	}
	state, err := i.flows.ReportSpeech(ctx, request.SessionID.String(),
		request.Body.CandidateID.String(), request.DirectiveID.String(),
		string(request.Body.Event), heard)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	directiveID, err := uuid.Parse(state.DirectiveID)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	claimed := state.Claimed
	return prepeetapi.ReportDirectiveSpeech200JSONResponse{
		Body: prepeetapi.DirectiveState{
			DirectiveID: directiveID,
			Status:      prepeetapi.DirectiveStateStatus(state.Status),
			Claimed:     &claimed,
		},
		Headers: prepeetapi.ReportDirectiveSpeech200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetControllerContext answers what the interviewer needs to decide (ICT-13).
func (i *interviews) GetControllerContext(ctx context.Context, request prepeetapi.GetControllerContextRequestObject) (prepeetapi.GetControllerContextResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	document, err := i.flows.ControllerContext(ctx, request.SessionID.String(),
		request.Params.CandidateID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.GetControllerContext200JSONResponse{
		Body:    document,
		Headers: prepeetapi.GetControllerContext200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// EndInterviewAsService is the interviewer's own ending (ICT-10).
//
// The browser does not participate, which is the point: an interview that
// could only be ended by the browser could not be ended once the browser had
// gone, and that is exactly the session that most needs ending. No cursor
// arrives with the request because the agent does not know one; the server
// seals at what is accepted now.
func (i *interviews) EndInterviewAsService(ctx context.Context, request prepeetapi.EndInterviewAsServiceRequestObject) (prepeetapi.EndInterviewAsServiceResponseObject, error) {
	presented := bearerFromContext(ctx)
	if i.agentToken == "" || presented == "" ||
		subtle.ConstantTimeCompare([]byte(presented), []byte(i.agentToken)) != 1 {
		return i.authentication.rejectedSession(ctx), nil
	}

	receipt, err := i.flows.EndAsService(ctx, request.SessionID.String(),
		request.Body.CandidateID.String(), string(request.Body.Reason))
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body, err := receiptBody(receipt)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.EndInterviewAsService200JSONResponse{
		Body:    body,
		Headers: prepeetapi.EndInterviewAsService200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// proposalFrom translates the contract's proposal into the flow's, field for
// field. Optional fields stay at their zero value when absent.
func proposalFrom(submission prepeetapi.ActionProposalSubmission) ProposalIn {
	body := submission.Proposal
	proposal := ProposalIn{
		SchemaVersion: body.SchemaVersion, ProposalID: body.ProposalID.String(),
		ConnectionEpoch: body.ConnectionEpoch, BasedOnCursor: body.BasedOnCursor,
		ExpectedStateDigest: body.ExpectedStateDigest, AnswersTurnDigest: deref(body.AnswersTurnDigest),
		Action: string(body.Action), StageID: body.StageID,
		ReasonCode: body.ReasonCode,
		Route:      body.ModelProvenance.Route, Model: body.ModelProvenance.Model,
	}
	if body.TopicID != nil {
		proposal.TopicID = *body.TopicID
	}
	if body.Content != nil {
		proposal.Content = *body.Content
	}
	if body.RequestedWaitMs != nil {
		proposal.RequestedWaitMS = *body.RequestedWaitMs
	}
	if body.ObligationID != nil {
		proposal.ObligationID = *body.ObligationID
	}
	if body.SourceSegmentIds != nil {
		proposal.SourceSegmentIDs = *body.SourceSegmentIds
	}
	if body.ModelProvenance.ModelRevision != nil {
		proposal.ModelRevision = *body.ModelProvenance.ModelRevision
	}
	if body.ModelProvenance.PromptVersion != nil {
		proposal.PromptVersion = *body.ModelProvenance.PromptVersion
	}
	if body.ModelProvenance.PolicyVersion != nil {
		proposal.PolicyVersion = *body.ModelProvenance.PolicyVersion
	}
	if body.Interpretation != nil {
		proposal.Interpretation = *body.Interpretation
	}
	if body.CoverageUpdates != nil {
		for _, update := range *body.CoverageUpdates {
			into := CoverageUpdateIn{
				ItemID: update.CoverageItemID, Dimension: update.Dimension,
				Status: string(update.Status),
			}
			if update.EvidenceSegmentIds != nil {
				into.EvidenceSegmentIDs = *update.EvidenceSegmentIds
			}
			proposal.CoverageUpdates = append(proposal.CoverageUpdates, into)
		}
	}
	if body.CoverageTargets != nil {
		for _, target := range *body.CoverageTargets {
			into := CoverageTargetIn{ItemID: target.ItemID}
			if target.Dimensions != nil {
				into.Dimensions = *target.Dimensions
			}
			proposal.CoverageTargets = append(proposal.CoverageTargets, into)
		}
	}
	return proposal
}
