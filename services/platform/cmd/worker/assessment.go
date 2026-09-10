package main

import (
	"context"
	"fmt"

	"google.golang.org/grpc"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetrpc/intelligencev1"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// grpcAssessment presents the intelligence plane as the Assessor the
// evaluation context declared (ADR-0022, stage 6).
//
// The stored evidence goes out by identifier and quote; the pinned rubric
// and policy go out beside it, digest-verified on arrival. What comes back
// is a recommendation, and it is a recommendation all the way home: Go's
// law validates it, may lower it, and refuses it without costing the
// candidate the evaluation their interview already produced.
type grpcAssessment struct {
	client    intelligencev1.IntelligenceServiceClient
	completer *interview.Completer
	pins      pinnedPolicySource
}

func newAssessment(conn *grpc.ClientConn, completer *interview.Completer, pins pinnedPolicySource) *grpcAssessment {
	return &grpcAssessment{
		client:    intelligencev1.NewIntelligenceServiceClient(conn),
		completer: completer,
		pins:      pins,
	}
}

var _ evaluation.Assessor = (*grpcAssessment)(nil)

func (a *grpcAssessment) Assess(ctx context.Context, ref evaluation.SessionRef, spans []evaluation.StoredSpan) (evaluation.AssessmentAttempt, error) {
	seal, err := a.completer.SealOf(ctx, ref.SessionID, ref.Mode, ref.CandidateID, ref.TenantID)
	if err != nil {
		return evaluation.AssessmentAttempt{}, fmt.Errorf("reading the seal: %w", err)
	}

	evidence := make([]*intelligencev1.StoredEvidence, 0, len(spans))
	for _, span := range spans {
		evidence = append(evidence, &intelligencev1.StoredEvidence{
			Id:              span.ID,
			CompetencyId:    span.CompetencyID,
			Kind:            span.Kind,
			SegmentSequence: uint32(span.SegmentSequence),
			Quote:           span.Quote,
		})
	}

	response, err := a.client.EvaluateSession(ctx, &intelligencev1.EvaluateSessionRequest{
		Context: &intelligencev1.RequestContext{
			SchemaVersion: "1.0",
			RequestId:     ref.SessionID,
			TenantId:      ref.TenantID,
			Purpose:       purposeOf(ref.Mode),
		},
		SessionId:    ref.SessionID,
		BundleDigest: seal.BundleDigest,
		// The manifest names what was assessed: the sealed input's digest,
		// so the recommendation records which conversation it read.
		Manifest:     &intelligencev1.ObjectRef{Digest: seal.EvaluationInputDigest},
		PinnedInputs: pinnedArtifacts(ctx, a.pins, ref),
		Evidence:     evidence,
	})
	if err != nil {
		return evaluation.AssessmentAttempt{}, translateEvidenceFailure(err)
	}

	meta := response.GetMeta()
	return evaluation.AssessmentAttempt{
		Document:        response.GetResult(),
		AssessorVersion: meta.GetCalculationVersion(),
		Route:           meta.GetRoute(),
		AttemptedRoute:  meta.GetAttemptedRoute(),
		FallbackUsed:    meta.GetFallbackUsed(),
		FailureClass:    meta.GetFailureClass(),
		ModelVersion:    meta.GetModelVersion(),
		PromptVersion:   meta.GetPromptVersion(),
		PolicyVersion:   meta.GetPolicyVersion(),
		CostUnits:       int(meta.GetUsage().GetCostUnits()),
		Warnings:        meta.GetWarnings(),
	}, nil
}

// purposeOf maps the session's mode onto the contract's purpose, which
// decides whose authority the intelligence plane acts under.
func purposeOf(mode string) intelligencev1.Purpose {
	if mode == "screening" {
		return intelligencev1.Purpose_PURPOSE_SCREENING
	}
	return intelligencev1.Purpose_PURPOSE_PRACTICE
}
