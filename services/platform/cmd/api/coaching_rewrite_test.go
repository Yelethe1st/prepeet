package main

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// The review's read of a stored model rewrite. The merge rules are the
// evaluation package's and tested there; what is tested here is that every way
// the stored rewrite can be missing or unreadable leaves the floor standing.

type fakeRewriteReader struct {
	stored evaluation.CoachingRewrite
	err    error
}

func (f fakeRewriteReader) CoachingRewriteOf(context.Context, evaluation.SessionRef) (evaluation.CoachingRewrite, error) {
	return f.stored, f.err
}

func rewriteSession() (evaluation.SealedInput, evaluation.Review) {
	sealed := evaluation.SealedInput{
		SessionID: "ses-1",
		Turns:     []evaluation.Turn{{Sequence: 5, Speaker: "candidate", Text: "I am good at design."}},
	}
	spans := []evaluation.StoredSpan{{ID: "sp-1", Span: evaluation.Span{
		CompetencyID: "design", Kind: "claim_unverified", SegmentSequence: 5, Quote: "I am good at design.",
	}}}
	return sealed, evaluation.Coach(sealed, spans)
}

func TestAStoredRewriteReplacesTheFloorsWhereItHolds(t *testing.T) {
	sealed, floor := rewriteSession()
	reader := fakeRewriteReader{stored: evaluation.CoachingRewrite{Document: []byte(
		`{"schema_version":"coaching-rewrite-1","answers":[{"sequence":5,"rewrite":[
			{"kind":"placeholder","text":"[Which design?]"},{"kind":"quote","text":"good at design"}]}]}`)}}
	review := withModelRewrite(context.Background(), reader, evaluation.SessionRef{}, sealed, floor)
	if review.Answers[0].RewriteSource != evaluation.RewriteByModel {
		t.Fatalf("the stored rewrite was not applied: %+v", review.Answers[0])
	}
}

func TestEveryWayTheRewriteIsMissingLeavesTheFloor(t *testing.T) {
	sealed, floor := rewriteSession()
	for name, reader := range map[string]fakeRewriteReader{
		"none stored": {err: evaluation.ErrNoCoachingRewrite},
		"read failed": {err: errors.New("down")},
		"unreadable":  {stored: evaluation.CoachingRewrite{Document: []byte(`not json`)}},
		"a fallback":  {stored: evaluation.CoachingRewrite{Document: []byte(`{}`)}},
	} {
		review := withModelRewrite(context.Background(), reader, evaluation.SessionRef{}, sealed, floor)
		if review.Answers[0].RewriteSource != evaluation.RewriteByFloor {
			t.Fatalf("%s: the floor should stand: %+v", name, review.Answers[0])
		}
	}
}
