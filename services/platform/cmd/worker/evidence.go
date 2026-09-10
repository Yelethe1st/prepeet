package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetrpc/intelligencev1"
	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetrpc/rpcv1"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
)

// grpcEvidence presents the intelligence plane as the Extractor evaluation
// declared. The one place allowed to see the seal, the object store and
// the wire together: it reads the seal for the pinned digest, presigns the
// sealed input's own key, has Python extract over verified bytes, and
// hands the activity both the document and the spans so validation runs
// against exactly what was served.
type grpcEvidence struct {
	client    intelligencev1.IntelligenceServiceClient
	store     *objectstore.S3Store
	completer *interview.Completer
	// pins answers the rubric and model policy the session's own bundle
	// pinned. They ride the request rather than the sealed input, because
	// the sealed input is the conversation as evaluated and policy
	// versions independently of it.
	pins pinnedPolicySource
}

// pinnedPolicySource is what the adapters need of the bundle: the two
// artifacts a model-backed stage reads, by digest.
type pinnedPolicySource interface {
	PinnedRubric(ctx context.Context, ref evaluation.SessionRef) (evaluation.RubricPin, error)
	PinnedPolicy(ctx context.Context, ref evaluation.SessionRef) (evaluation.PolicyPin, error)
}

// pinnedArtifacts resolves both pins into the wire shape, verified on the
// far side against the digests carried here. A bundle missing either pin
// is not an error: the stage then runs its deterministic floor, which is
// exactly what a session composed before the model phases should do.
func pinnedArtifacts(ctx context.Context, pins pinnedPolicySource, ref evaluation.SessionRef) []*intelligencev1.PinnedArtifact {
	if pins == nil {
		return nil
	}
	artifacts := make([]*intelligencev1.PinnedArtifact, 0, 2)
	if rubric, err := pins.PinnedRubric(ctx, ref); err == nil && len(rubric.Body) > 0 {
		artifacts = append(artifacts, &intelligencev1.PinnedArtifact{
			ArtifactType: "rubric", Reference: rubric.Reference,
			Version: rubric.Version, Digest: rubric.Digest, Body: rubric.Body,
		})
	}
	if policy, err := pins.PinnedPolicy(ctx, ref); err == nil && len(policy.Body) > 0 {
		artifacts = append(artifacts, &intelligencev1.PinnedArtifact{
			ArtifactType: "model_policy", Reference: policy.Reference,
			Version: policy.Version, Digest: policy.Digest, Body: policy.Body,
		})
	}
	return artifacts
}

const evidenceFetchTTL = 5 * time.Minute

func newEvidence(conn *grpc.ClientConn, store *objectstore.S3Store, completer *interview.Completer, pins pinnedPolicySource) *grpcEvidence {
	return &grpcEvidence{
		client:    intelligencev1.NewIntelligenceServiceClient(conn),
		store:     store,
		completer: completer,
		pins:      pins,
	}
}

func (e *grpcEvidence) Extract(ctx context.Context, ref evaluation.SessionRef) (evaluation.Extraction, error) {
	seal, err := e.completer.SealOf(ctx, ref.SessionID, ref.Mode, ref.CandidateID, ref.TenantID)
	if err != nil {
		return evaluation.Extraction{}, fmt.Errorf("reading the seal: %w", err)
	}
	if seal.EvaluationInputDigest == "" {
		return evaluation.Extraction{}, &evaluation.ExtractFailure{
			Code: "FAILURE_CODE_ARTIFACT_NOT_FOUND", Retryable: false,
			Message: "the seal records no evaluation input object",
		}
	}

	key, err := objectstore.SealedInputKey(ref.Mode, ref.TenantID, ref.CandidateID, ref.SessionID)
	if err != nil {
		return evaluation.Extraction{}, err
	}
	fetchURL, err := e.store.PresignPlayback(ctx, key, evidenceFetchTTL)
	if err != nil {
		return evaluation.Extraction{}, fmt.Errorf("presigning the sealed input: %w", err)
	}

	response, err := e.client.EvaluateTurns(ctx, &intelligencev1.EvaluateTurnsRequest{
		Context: &intelligencev1.RequestContext{
			SchemaVersion: "1.0",
			RequestId:     ref.SessionID,
			TenantId:      ref.TenantID,
		},
		SessionId:    ref.SessionID,
		BundleDigest: seal.BundleDigest,
		Turns: []*intelligencev1.ObjectRef{{
			StorageKey: key.String(),
			Digest:     seal.EvaluationInputDigest,
			MediaType:  "application/json",
			FetchUrl:   fetchURL,
		}},
		PinnedInputs: pinnedArtifacts(ctx, e.pins, ref),
	})
	if err != nil {
		return evaluation.Extraction{}, translateEvidenceFailure(err)
	}

	spans := make([]evaluation.Span, 0, len(response.GetObservations()))
	pairs := []evaluation.Contradiction{}
	for _, observation := range response.GetObservations() {
		var decoded struct {
			Kind              string                       `json:"kind"`
			Quote             string                       `json:"quote"`
			SegmentSequence   int                          `json:"segment_sequence"`
			CharStart         int                          `json:"char_start"`
			CharEnd           int                          `json:"char_end"`
			StartMs           int                          `json:"start_ms"`
			EndMs             int                          `json:"end_ms"`
			Topic             []string                     `json:"topic"`
			SideA             evaluation.ContradictionSide `json:"side_a"`
			SideB             evaluation.ContradictionSide `json:"side_b"`
			ExtractionVersion string                       `json:"extraction_version"`
		}
		if err := json.Unmarshal(observation.GetObservation(), &decoded); err != nil {
			return evaluation.Extraction{}, &evaluation.ExtractFailure{
				Code: "FAILURE_CODE_SCHEMA_VALIDATION_FAILED", Retryable: false,
				Message: fmt.Sprintf("an observation does not decode: %v", err),
			}
		}
		if decoded.Kind == "contradiction" {
			pairs = append(pairs, evaluation.Contradiction{
				Topic: decoded.Topic, SideA: decoded.SideA, SideB: decoded.SideB,
				ExtractionVersion: decoded.ExtractionVersion,
			})
			continue
		}
		spans = append(spans, evaluation.Span{
			CompetencyID: observation.GetCompetencyId(), Kind: decoded.Kind,
			SegmentSequence: decoded.SegmentSequence, Quote: decoded.Quote,
			CharStart: decoded.CharStart, CharEnd: decoded.CharEnd,
			StartMs: decoded.StartMs, EndMs: decoded.EndMs,
			ExtractionVersion: decoded.ExtractionVersion,
		})
	}

	// The document, fetched server-side for validation: the same bytes the
	// digest pinned, so the honesty gate judges what Python actually read.
	body, err := e.store.Fetch(ctx, key)
	if err != nil {
		return evaluation.Extraction{}, fmt.Errorf("fetching the sealed input: %w", err)
	}
	sealed, err := evaluation.DecodeSealedInput(body)
	if err != nil {
		return evaluation.Extraction{}, err
	}
	meta := response.GetMeta()
	return evaluation.Extraction{
		Sealed: sealed, Spans: spans, Contradictions: pairs,
		CostUnits:      int(meta.GetUsage().GetCostUnits()),
		Route:          meta.GetRoute(),
		AttemptedRoute: meta.GetAttemptedRoute(),
		FallbackUsed:   meta.GetFallbackUsed(),
		FailureClass:   meta.GetFailureClass(),
		ModelVersion:   meta.GetModelVersion(),
		PromptVersion:  meta.GetPromptVersion(),
		Warnings:       meta.GetWarnings(),
	}, nil
}

// translateEvidenceFailure carries the contract's own retry decision.
func translateEvidenceFailure(err error) error {
	failed, ok := status.FromError(err)
	if !ok {
		return err
	}
	for _, detail := range failed.Details() {
		if failure, ok := detail.(*rpcv1.Failure); ok {
			return &evaluation.ExtractFailure{
				Code:      failure.GetCode().String(),
				Retryable: retryableCodes[failure.GetCode()],
				Message:   failure.GetMessage(),
			}
		}
	}
	return err
}
