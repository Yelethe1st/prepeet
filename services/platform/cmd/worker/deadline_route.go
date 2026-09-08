package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	sdkclient "go.temporal.io/sdk/client"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// startDeadlineTimer turns a session_started announcement into the running
// deadline workflow: criterion 12's enforcement half.
//
// One timer per session, identified by it, so a redelivered announcement
// joins the running timer rather than starting a second. It starts from the
// same event that starts recording because that is the moment the clock the
// deadline measures begins: a timer started at composition would be timing
// an interview nobody had joined yet.
func startDeadlineTimer(workflows sdkclient.Client) outbox.HandlerFunc {
	return func(ctx context.Context, event outbox.Pending) error {
		var payload struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf("decoding %s: %w", event.Type, err)
		}

		_, err := workflows.ExecuteWorkflow(ctx, sdkclient.StartWorkflowOptions{
			ID:                    fmt.Sprintf("deadline-%s", payload.SessionID),
			TaskQueue:             interview.TaskQueue,
			WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		}, interview.DeadlineWorkflow, interview.DeadlineInput{
			SessionID:   payload.SessionID,
			Mode:        event.Purpose,
			CandidateID: event.Actor.ID,
			TenantID:    event.TenantID,
			ActorID:     event.Actor.ID,
		})

		// A timer already running for this session is the outcome a
		// redelivery wanted, not a failure to report.
		var started *serviceerror.WorkflowExecutionAlreadyStarted
		if errors.As(err, &started) {
			return nil
		}
		return err
	}
}

// pinnedPlans resolves the plan a session is pinned to, for the deadline.
//
// The same registry read the API's own boundPlan makes, without the
// role-competency binding that follows it there: the deadline reads the
// plan's time and nothing else, and binding competencies to compute a
// ceiling would be work done to be thrown away. The bundle is the authority
// on which plan, exactly as it is for every other reader.
type pinnedPlans struct {
	sessions *interview.Store
	registry *content.Store
}

func (p pinnedPlans) PlanFor(ctx context.Context, session interview.Session) (interview.Plan, error) {
	bundle, err := p.sessions.Bundle(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
	if err != nil {
		return interview.Plan{}, err
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return interview.Plan{}, fmt.Errorf("decoding the bundle: %w", err)
	}
	for _, pin := range pinned.PinnedInputs {
		if pin.ArtifactType != "plan" {
			continue
		}
		artifact, err := p.registry.GetByDigest(ctx, pin.Digest, session.TenantID)
		if err != nil {
			return interview.Plan{}, fmt.Errorf("resolving the pinned plan: %w", err)
		}
		return interview.ParsePlan(artifact.Body)
	}
	return interview.Plan{}, errors.New("the session pins no plan")
}

// both runs two handlers for one event, in order, and stops at the first
// failure so the outbox retries the pair.
//
// The router allows one handler per event type, and session_started now has
// two consumers. Both are idempotent - egress converges on the unique
// (session, track) row and the timer rejects a duplicate workflow id - so a
// retry after the first succeeded and the second failed redoes nothing.
func both(first, second outbox.HandlerFunc) outbox.HandlerFunc {
	switch {
	case first == nil:
		return second
	case second == nil:
		return first
	}
	return func(ctx context.Context, event outbox.Pending) error {
		if err := first(ctx, event); err != nil {
			return err
		}
		return second(ctx, event)
	}
}
