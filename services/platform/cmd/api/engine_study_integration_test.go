//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-21 under DEC-41, through the brief the agent actually reads: only an
// enrolled person's practice session is put on an arm, the arm is the same
// however often the brief is read, and screening and retakes are never in the
// comparison whoever is enrolled.

// studyBriefAdapter is the brief's adapter with the study wired, as main does.
func studyBriefAdapter() interviewAdapter {
	adapter := briefAdapter()
	adapter.study = candidate.NewStore(usagePool)
	return adapter
}

// enrolAgentCandidate puts the shared agent candidate in the study for one
// test and takes them out after it, so no other test's brief is on an arm.
func enrolAgentCandidate(t *testing.T, first string) {
	t.Helper()
	ctx := context.Background()
	seedAgentCandidate(t)
	seedBriefAuthors(t)
	store := candidate.NewStore(usagePool)
	if err := store.EnrolInEngineStudy(ctx, agentCandidate, first, "consent-form-3", briefAuthor); err != nil {
		t.Fatalf("enrolling: %v", err)
	}
	t.Cleanup(func() {
		if err := store.WithdrawFromEngineStudy(ctx, agentCandidate, "test ended", briefAuthor); err != nil {
			t.Errorf("withdrawing: %v", err)
		}
	})
}

func TestAnEnrolledPersonsPracticeBriefCarriesTheirArm(t *testing.T) {
	ctx := context.Background()
	digest := publishCatalogue(t, "7.1.0", "Senior Backend Engineer")
	enrolAgentCandidate(t, candidate.ArmNative)

	first := briefSession(t, "practice", []map[string]string{{"artifact_type": "catalogue", "digest": digest}})
	brief, err := studyBriefAdapter().Brief(ctx, first.ID, agentCandidate)
	if err != nil || brief.Engine != candidate.ArmNative {
		t.Fatalf("first session's arm = %q (%v), want native", brief.Engine, err)
	}
	// A restarted worker reads the brief again and must land on the same arm.
	again, err := studyBriefAdapter().Brief(ctx, first.ID, agentCandidate)
	if err != nil || again.Engine != candidate.ArmNative {
		t.Fatalf("rereading moved the session to %q (%v)", again.Engine, err)
	}

	second := briefSession(t, "practice", []map[string]string{{"artifact_type": "catalogue", "digest": digest}})
	next, err := studyBriefAdapter().Brief(ctx, second.ID, agentCandidate)
	if err != nil || next.Engine != candidate.ArmComposed {
		t.Fatalf("second session's arm = %q (%v), want composed", next.Engine, err)
	}
}

func TestScreeningIsNeverInTheStudyWhoeverIsEnrolled(t *testing.T) {
	ctx := context.Background()
	digest := publishCatalogue(t, "7.2.0", "Senior Backend Engineer")
	enrolAgentCandidate(t, candidate.ArmNative)

	session := briefSession(t, "screening", []map[string]string{{"artifact_type": "catalogue", "digest": digest}})
	brief, err := studyBriefAdapter().Brief(ctx, session.ID, agentCandidate)
	if err != nil || brief.Engine != "" {
		t.Fatalf("a screening brief carried arm %q (%v)", brief.Engine, err)
	}
	if in, _ := candidate.NewStore(usagePool).InEngineStudy(ctx, agentCandidate, session.ID); in {
		t.Fatal("a screening session was recorded in the study")
	}
}

func TestARetakeIsNeverInTheStudy(t *testing.T) {
	ctx := context.Background()
	digest := publishCatalogue(t, "7.3.0", "Senior Backend Engineer")
	enrolAgentCandidate(t, candidate.ArmNative)

	session := briefSessionWith(t, "practice",
		[]map[string]string{{"artifact_type": "catalogue", "digest": digest}},
		map[string]any{"redo_of": map[string]any{
			"session_id": id.New().String(), "sequence": 3, "question": "Tell me again.",
		}})
	brief, err := studyBriefAdapter().Brief(ctx, session.ID, agentCandidate)
	if err != nil || brief.RedoOf == nil || brief.Engine != "" {
		t.Fatalf("retake brief: arm %q, redo %v (%v)", brief.Engine, brief.RedoOf, err)
	}
}

func TestSomebodyNotEnrolledHasAnOrdinaryBrief(t *testing.T) {
	ctx := context.Background()
	digest := publishCatalogue(t, "7.4.0", "Senior Backend Engineer")
	seedAgentCandidate(t)

	session := briefSession(t, "practice", []map[string]string{{"artifact_type": "catalogue", "digest": digest}})
	brief, err := studyBriefAdapter().Brief(ctx, session.ID, agentCandidate)
	if err != nil || brief.Engine != "" {
		t.Fatalf("arm %q (%v)", brief.Engine, err)
	}
}
