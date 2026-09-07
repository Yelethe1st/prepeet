//go:build integration

package main

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The rollout stage, enforced where a session becomes controlled.
//
// The stage decides whether the controller may turn a proposal into sound, and
// for most of this file's life that decision was made by a function nothing
// called: rollout.go computed it correctly, opsctl printed it, and no path
// from a model to a candidate's ears consulted it. The file's own comment
// claimed the opposite - "the one function that authorizes speech refuses" -
// which is the worst version of the defect, because it is the sentence a
// reviewer would rely on instead of checking.
//
// The gate belongs at the projection rather than deeper in. A session is
// controlled exactly when the agent holds one, so withholding it runs the loop
// that already works; refusing further in would leave an agent proposing into
// refusals with a candidate sitting in the room waiting for a question.

// gateFixture numbers this file's published artifacts.
//
// Each publication is a new version of the same reference, and the registry
// holds one row per (reference, version) across the whole package. A fixed
// version here would collide with the next test that published one, and the
// failure arrives as a duplicate key from three layers down rather than as
// "two tests wanted the same artifact".
var gateFixture atomic.Int64

// controlledSession seeds a session pinned to a plan the controller can read.
func controlledSession(t *testing.T, mode string) interview.Session {
	t.Helper()
	n := gateFixture.Add(1)
	return briefSession(t, mode, []map[string]string{
		{"artifact_type": "plan", "digest": publishPlan(t, fmt.Sprintf("2.90%d.0", n))},
		{"artifact_type": "catalogue", "digest": publishCatalogue(
			t, fmt.Sprintf("9.90%d.0", n), "Senior Backend Engineer")},
	})
}

// drivingRollout is the policy a test that wants a controlled session declares.
//
// Spelled out at every call site rather than defaulted, because the zero value
// is off and that is the point: an adapter built without saying what stage it
// runs at has nobody's decision behind it, and a test that did not have to say
// would be asserting behaviour no deployment has.
func drivingRollout() interview.RolloutPolicy {
	return interview.RolloutPolicy{
		Version: interview.RolloutStageVersion,
		Stage:   interview.RolloutGeneral,
		// Every screening gate met, because "the controller is driving" is
		// not a fact about the stage alone: at the screening stages the gates
		// are part of the decision, and a helper that named the stage and
		// left them unmet would silently mean "driving for practice only".
		// The test that is about the gates supplies its own policy.
		Screening: interview.ScreeningGates{
			PlanApproved:                true,
			RouteApprovedForScreening:   true,
			JurisdictionDetermined:      true,
			FairnessMeasurementApproved: true,
			EquivalenceReporting:        true,
		},
	}
}

func TestShadowServesNoProjectionSoTheInterviewRunsTheLoopItAlwaysRan(t *testing.T) {
	ctx := context.Background()
	session := controlledSession(t, "practice")

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	shadow := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(registrySource{registry: registry}),
		rollout: interview.RolloutPolicy{
			Version: interview.RolloutStageVersion, Stage: interview.RolloutShadow,
		},
	}

	document, err := shadow.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting under shadow: %v", err)
	}
	if len(document) != 0 {
		t.Fatalf("shadow served a projection, so the session would be controlled: %v", document)
	}
}

func TestTheSameSessionIsControlledOnceTheStageAdmitsIt(t *testing.T) {
	// The other half, and the one that stops the gate from being a way to
	// break the controller and call it safe. Same session, same everything,
	// one stage apart.
	ctx := context.Background()
	session := controlledSession(t, "practice")

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	driving := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(registrySource{registry: registry}),
		rollout:   drivingRollout(),
	}

	document, err := driving.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	if len(document) == 0 {
		t.Fatal("the stage admits this session and it was served no projection")
	}
}

func TestAProposalIsRefusedOnceTheStageStopsAdmittingIt(t *testing.T) {
	// Defence in depth, and the reason rollback works at all. An agent holds
	// a projection issued before the stage moved; without this it would keep
	// speaking under a permission the deployment has withdrawn, and rolling
	// back would mean waiting out every live session.
	ctx := context.Background()
	session := controlledSession(t, "practice")

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	driving := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(registrySource{registry: registry}),
		rollout:   drivingRollout(),
	}
	document, err := driving.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	rolledBack := driving
	rolledBack.rollout = interview.RolloutPolicy{
		Version: interview.RolloutStageVersion, Stage: interview.RolloutShadow,
	}

	outcome, err := rolledBack.SubmitProposal(ctx, session.ID, session.CandidateID,
		proposalAgainst(document, "What did you weigh in that decision?"))
	if err != nil {
		t.Fatalf("proposing: %v", err)
	}

	if outcome.ReasonCode != interview.RefusalControllerNotDriving {
		t.Fatalf("reason = %q, want the rollout's own code", outcome.ReasonCode)
	}
	if outcome.Result != string(interview.ProposalTerminal) {
		t.Fatalf("result = %q; a stage does not change mid-session, so recomputing would not help",
			outcome.Result)
	}
	// The distinction the code exists for: this is not the proposal's fault.
	// A shadow session recording its refusals as content or staleness problems
	// would be unreadable as the measurement shadow is for.
	if outcome.Detail == "" {
		t.Fatal("the refusal says nothing about which stage refused it")
	}
}

func TestScreeningIsNeverReachedByWideningSomethingElse(t *testing.T) {
	// The second negative guarantee in rollout.go, asserted against the
	// adapter rather than the decision function. A screening session under the
	// widest stage, with the gates unmet, is a hiring decision made by a
	// controller nobody approved for one.
	ctx := context.Background()
	session := controlledSession(t, "screening")

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	ungated := drivingRollout()
	ungated.Screening = interview.ScreeningGates{}
	widest := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(registrySource{registry: registry}),
		rollout:   ungated,
	}

	document, err := widest.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	if len(document) != 0 {
		t.Fatalf("a screening session was controlled with every gate unmet: %v", document)
	}
}

// proposalAgainst builds a proposal bound to the state the projection reports.
func proposalAgainst(document map[string]any, content string) api.ProposalIn {
	cursor, _ := document["based_on_cursor"].(float64)
	if raw, ok := document["based_on_cursor"].(int); ok {
		cursor = float64(raw)
	}
	epoch, _ := document["connection_epoch"].(float64)
	if raw, ok := document["connection_epoch"].(int); ok {
		epoch = float64(raw)
	}
	digest, _ := document["expected_state_digest"].(string)
	stage, _ := document["stage_id"].(string)
	return api.ProposalIn{
		SchemaVersion:   interview.ProposalSchemaVersion,
		ProposalID:      "00000000-0000-7000-8000-00000000f001",
		ConnectionEpoch: int(epoch), BasedOnCursor: int(cursor),
		ExpectedStateDigest: digest,
		Action:              string(interview.ActionAskQuestion),
		StageID:             stage,
		Content:             content,
		ReasonCode:          "NEXT_PLANNED_QUESTION",
		Route:               "interviewer-primary",
		Model:               "test-model",
	}
}
