package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	sdkclient "go.temporal.io/sdk/client"
	"google.golang.org/grpc"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetrpc/intelligencev1"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// grpcCoaching presents the intelligence plane as the Rewriter the
// evaluation context declared (PRC-02): the sealed input by a presigned
// read, the stored evidence by quote, the pinned policy beside them, and
// back a rewrite that is a recommendation until ValidateCoaching says
// otherwise on every read.
type grpcCoaching struct {
	client    intelligencev1.IntelligenceServiceClient
	store     *objectstore.S3Store
	completer *interview.Completer
	pins      pinnedPolicySource
}

func newCoaching(conn *grpc.ClientConn, store *objectstore.S3Store, completer *interview.Completer, pins pinnedPolicySource) *grpcCoaching {
	return &grpcCoaching{
		client: intelligencev1.NewIntelligenceServiceClient(conn), store: store,
		completer: completer, pins: pins,
	}
}

var _ evaluation.Rewriter = (*grpcCoaching)(nil)

func (c *grpcCoaching) Rewrite(ctx context.Context, ref evaluation.SessionRef, spans []evaluation.StoredSpan) (evaluation.RewriteAttempt, error) {
	seal, err := c.completer.SealOf(ctx, ref.SessionID, ref.Mode, ref.CandidateID, ref.TenantID)
	if err != nil {
		return evaluation.RewriteAttempt{}, fmt.Errorf("reading the seal: %w", err)
	}
	if seal.EvaluationInputDigest == "" {
		return evaluation.RewriteAttempt{}, &evaluation.ExtractFailure{
			Code: "FAILURE_CODE_ARTIFACT_NOT_FOUND", Retryable: false,
			Message: "the seal records no evaluation input object",
		}
	}
	key, err := objectstore.SealedInputKey(ref.Mode, ref.TenantID, ref.CandidateID, ref.SessionID)
	if err != nil {
		return evaluation.RewriteAttempt{}, err
	}
	fetchURL, err := c.store.PresignPlayback(ctx, key, evidenceFetchTTL)
	if err != nil {
		return evaluation.RewriteAttempt{}, fmt.Errorf("presigning the sealed input: %w", err)
	}
	response, err := c.client.GeneratePracticeCoaching(ctx, coachingRequest(ref,
		&intelligencev1.ObjectRef{
			StorageKey: key.String(), Digest: seal.EvaluationInputDigest,
			MediaType: "application/json", FetchUrl: fetchURL,
		}, pinnedArtifacts(ctx, c.pins, ref), spans))
	if err != nil {
		return evaluation.RewriteAttempt{}, translateEvidenceFailure(err)
	}
	return rewriteAttempt(response), nil
}

// coachingRequest builds the request. Practice is the only purpose it can
// carry, because the activity refused anything else before reaching here
// and the plane refuses it again.
func coachingRequest(ref evaluation.SessionRef, manifest *intelligencev1.ObjectRef,
	pins []*intelligencev1.PinnedArtifact, spans []evaluation.StoredSpan,
) *intelligencev1.GeneratePracticeCoachingRequest {
	evidence := make([]*intelligencev1.StoredEvidence, 0, len(spans))
	for _, span := range spans {
		evidence = append(evidence, &intelligencev1.StoredEvidence{
			Id: span.ID, CompetencyId: span.CompetencyID, Kind: span.Kind,
			SegmentSequence: uint32(span.SegmentSequence), Quote: span.Quote,
		})
	}
	return &intelligencev1.GeneratePracticeCoachingRequest{
		Context: &intelligencev1.RequestContext{
			SchemaVersion: "1.0", RequestId: ref.SessionID, TenantId: ref.TenantID,
			Purpose: purposeOf(ref.Mode),
		},
		SessionId:    ref.SessionID,
		Manifest:     manifest,
		PinnedInputs: pins,
		Evidence:     evidence,
	}
}

// rewriteAttempt reads the response's provenance onto the attempt.
func rewriteAttempt(response *intelligencev1.GeneratePracticeCoachingResponse) evaluation.RewriteAttempt {
	meta := response.GetMeta()
	return evaluation.RewriteAttempt{
		Document:        response.GetCoaching(),
		RewriterVersion: meta.GetCalculationVersion(),
		Route:           meta.GetRoute(),
		AttemptedRoute:  meta.GetAttemptedRoute(),
		FallbackUsed:    meta.GetFallbackUsed(),
		FailureClass:    meta.GetFailureClass(),
		ModelVersion:    meta.GetModelVersion(),
		PromptVersion:   meta.GetPromptVersion(),
		PolicyVersion:   meta.GetPolicyVersion(),
		InputDigest:     meta.GetInputDigest(),
		CostUnits:       int(meta.GetUsage().GetCostUnits()),
	}
}

// startCoaching begins the rewrite once an evaluation has completed, which
// is the first moment the stored evidence it is built from exists.
//
// Practice only, and a screening completion is nothing to do rather than a
// failure. One workflow id per session, so a redelivered event joins the
// rewrite already running instead of asking the model a second time.
func startCoaching(workflows sdkclient.Client) outbox.HandlerFunc {
	return func(ctx context.Context, event outbox.Pending) error {
		if event.Purpose != "practice" {
			return nil
		}
		var payload struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf("decoding %s: %w", event.Type, err)
		}
		_, err := workflows.ExecuteWorkflow(ctx, sdkclient.StartWorkflowOptions{
			ID:                    "coaching-" + payload.SessionID,
			TaskQueue:             evaluation.TaskQueue,
			WorkflowIDReusePolicy: enums.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		}, evaluation.CoachingWorkflow, evaluation.EvidenceInput{
			SessionID: payload.SessionID, Mode: event.Purpose,
			CandidateID: event.Actor.ID, TenantID: event.TenantID,
		})
		var already *serviceerror.WorkflowExecutionAlreadyStarted
		if errors.As(err, &already) {
			return nil
		}
		return err
	}
}
