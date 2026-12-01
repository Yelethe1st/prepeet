package main

import (
	"context"
	"testing"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetrpc/intelligencev1"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// The coaching adapter's translations and its starter. The wire is Python's
// test; what is checked here is that what Go sends is what the plane needs,
// and that what comes back is recorded without losing its provenance.

func TestTheCoachingRequestCarriesTheEvidenceThePinsAndTheGrant(t *testing.T) {
	ref := evaluation.SessionRef{SessionID: "ses-1", Mode: "practice", CandidateID: "c-1"}
	manifest := &intelligencev1.ObjectRef{Digest: "sha256:in", FetchUrl: "https://grant"}
	pins := []*intelligencev1.PinnedArtifact{{ArtifactType: "model_policy", Version: "2.1.0"}}
	spans := []evaluation.StoredSpan{{ID: "sp-1", Span: evaluation.Span{
		CompetencyID: "ownership", Kind: "claim_unverified", SegmentSequence: 5, Quote: "I own it.",
	}}}

	request := coachingRequest(ref, manifest, pins, spans)
	if request.GetContext().GetPurpose() != intelligencev1.Purpose_PURPOSE_PRACTICE ||
		request.GetSessionId() != "ses-1" || request.GetContext().GetRequestId() != "ses-1" {
		t.Fatalf("envelope = %+v", request.GetContext())
	}
	if request.GetManifest().GetFetchUrl() != "https://grant" || len(request.GetPinnedInputs()) != 1 {
		t.Fatalf("the plane cannot read what it was not given: %+v", request)
	}
	evidence := request.GetEvidence()
	if len(evidence) != 1 || evidence[0].GetId() != "sp-1" || evidence[0].GetSegmentSequence() != 5 ||
		evidence[0].GetQuote() != "I own it." || evidence[0].GetKind() != "claim_unverified" {
		t.Fatalf("evidence = %+v", evidence)
	}
}

func TestTheRewriteResponseKeepsEveryVersion(t *testing.T) {
	attempt := rewriteAttempt(&intelligencev1.GeneratePracticeCoachingResponse{
		Meta: &intelligencev1.ResponseMeta{
			CalculationVersion: "rewrite-model-1", Route: "coaching-2", AttemptedRoute: "deployment-default",
			FallbackUsed: true, FailureClass: "timeout", ModelVersion: "m", PromptVersion: "p",
			PolicyVersion: "2.1.0", InputDigest: "sha256:in",
			Usage: &intelligencev1.Usage{CostUnits: 4},
		},
		Coaching: []byte(`{}`),
	})
	want := evaluation.RewriteAttempt{
		Document: []byte(`{}`), RewriterVersion: "rewrite-model-1", Route: "coaching-2",
		AttemptedRoute: "deployment-default", FallbackUsed: true, FailureClass: "timeout",
		ModelVersion: "m", PromptVersion: "p", PolicyVersion: "2.1.0", InputDigest: "sha256:in", CostUnits: 4,
	}
	if string(attempt.Document) != string(want.Document) || attempt.RewriterVersion != want.RewriterVersion ||
		attempt.Route != want.Route || attempt.AttemptedRoute != want.AttemptedRoute ||
		attempt.FallbackUsed != want.FallbackUsed || attempt.FailureClass != want.FailureClass ||
		attempt.ModelVersion != want.ModelVersion || attempt.PromptVersion != want.PromptVersion ||
		attempt.PolicyVersion != want.PolicyVersion || attempt.InputDigest != want.InputDigest ||
		attempt.CostUnits != want.CostUnits {
		t.Fatalf("attempt = %+v", attempt)
	}
}

func TestCoachingStartsOncePerSessionAndOnlyForPractice(t *testing.T) {
	workflows := &fakeWorkflows{}
	completed := event(t, "evaluation.completed.v1", map[string]string{"session_id": "ses-1"})
	for range 2 {
		if err := startCoaching(workflows)(context.Background(), completed); err != nil {
			t.Fatalf("a redelivered completion failed: %v", err)
		}
	}
	if len(workflows.started) != 1 || workflows.started[0] != "coaching-ses-1" {
		t.Fatalf("started = %v", workflows.started)
	}

	for _, purpose := range []string{"screening", ""} {
		other := event(t, "evaluation.completed.v1", map[string]string{"session_id": "ses-2"})
		other.Purpose = purpose
		if err := startCoaching(workflows)(context.Background(), other); err != nil {
			t.Fatalf("%q: a non-practice completion was reported as a failure: %v", purpose, err)
		}
	}
	if len(workflows.started) != 1 {
		t.Fatalf("coaching began for a session that is not practice: %v", workflows.started)
	}

	broken := event(t, "evaluation.completed.v1", nil)
	broken.Payload = []byte(`not json`)
	if err := startCoaching(workflows)(context.Background(), broken); err == nil {
		t.Fatal("an unreadable payload was treated as handled")
	}
}
