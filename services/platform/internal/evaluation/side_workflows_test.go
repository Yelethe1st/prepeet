package evaluation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// Delivery analysis and the coaching rewrite each run as their own workflow
// beside the evaluation. Neither may block or fail the evaluation, so each
// owns its retries: a capability that stumbles is tried again a bounded
// number of times, one that refuses for good is not retried at all, and
// either way the outcome is this workflow's alone.

type sideWorkflow struct {
	run      func(workflow.Context, evaluation.EvidenceInput) error
	activity string
	register func(*testsuite.TestWorkflowEnvironment)
}

func sideWorkflows() map[string]sideWorkflow {
	return map[string]sideWorkflow{
		"delivery analysis": {
			run: evaluation.ArticulationWorkflow, activity: "AnalyzeAndStore",
			register: func(env *testsuite.TestWorkflowEnvironment) {
				var activities *evaluation.ArticulationActivities
				env.RegisterActivity(activities.AnalyzeAndStore)
			},
		},
		"coaching rewrite": {
			run: evaluation.CoachingWorkflow, activity: "RewriteAndStore",
			register: func(env *testsuite.TestWorkflowEnvironment) {
				var activities *evaluation.CoachingActivities
				env.RegisterActivity(activities.RewriteAndStore)
			},
		},
	}
}

func sideEnvironment(side sideWorkflow) *testsuite.TestWorkflowEnvironment {
	env := (&testsuite.WorkflowTestSuite{}).NewTestWorkflowEnvironment()
	side.register(env)
	return env
}

func TestASideWorkflowRetriesAStumbleAndThenCompletes(t *testing.T) {
	for name, side := range sideWorkflows() {
		t.Run(name, func(t *testing.T) {
			env := sideEnvironment(side)
			env.OnActivity(side.activity, mock.Anything, evidenceInput).
				Return("", errors.New("the capability timed out")).Twice()
			env.OnActivity(side.activity, mock.Anything, evidenceInput).Return("stored", nil).Once()

			env.ExecuteWorkflow(side.run, evidenceInput)

			if !env.IsWorkflowCompleted() || env.GetWorkflowError() != nil {
				t.Fatalf("a transient failure was not retried to completion: %v", env.GetWorkflowError())
			}
			env.AssertExpectations(t)
		})
	}
}

func TestASideWorkflowGivesUpAfterABoundedNumberOfAttempts(t *testing.T) {
	for name, side := range sideWorkflows() {
		t.Run(name, func(t *testing.T) {
			env := sideEnvironment(side)
			attempts := 0
			env.OnActivity(side.activity, mock.Anything, evidenceInput).
				Return(func(_ context.Context, _ evaluation.EvidenceInput) (string, error) {
					attempts++
					return "", errors.New("the capability is down")
				})

			env.ExecuteWorkflow(side.run, evidenceInput)

			if env.GetWorkflowError() == nil {
				t.Fatal("a capability that never answers was reported as a success")
			}
			if attempts != 5 {
				t.Fatalf("attempts = %d, want the five the policy allows", attempts)
			}
		})
	}
}

func TestASideWorkflowDoesNotRetryARefusal(t *testing.T) {
	for name, side := range sideWorkflows() {
		t.Run(name, func(t *testing.T) {
			env := sideEnvironment(side)
			refusal := temporal.NewNonRetryableApplicationError("the rewrite changed a fact", "REFUSED", nil)
			env.OnActivity(side.activity, mock.Anything, evidenceInput).Return("", refusal).Once()

			env.ExecuteWorkflow(side.run, evidenceInput)

			if env.GetWorkflowError() == nil {
				t.Fatal("a refusal was reported as a success")
			}
			env.AssertExpectations(t)
		})
	}
}
