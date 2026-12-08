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
				env.RegisterActivity(activities.RecordGaveUp)
				// Asserted by its own test below; here it only has to answer.
				env.OnActivity("RecordGaveUp", mock.Anything, evidenceInput, mock.Anything).Return(nil).Maybe()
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

// When delivery analysis gives up, the screen has to be told. Without a
// final record the last word is a retryable failure (or, for a dropped
// connection, nothing at all), which the delivery screen reads as "still
// working" and polls forever. So a workflow that ends without an analysis
// records why, as a failure that will not be retried.

func TestDeliveryThatGivesUpRecordsAFinalFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		code string
	}{
		"retries exhausted":   {errors.New("connection reset"), "DELIVERY_ANALYSIS_FAILED"},
		"refused outright":    {temporal.NewNonRetryableApplicationError("no", "FAILURE_CODE_UNASSESSABLE_INPUT", nil), "FAILURE_CODE_UNASSESSABLE_INPUT"},
		"retryable code kept": {temporal.NewApplicationError("slow", "FAILURE_CODE_PROVIDER_TIMEOUT"), "FAILURE_CODE_PROVIDER_TIMEOUT"},
	} {
		t.Run(name, func(t *testing.T) {
			env := (&testsuite.WorkflowTestSuite{}).NewTestWorkflowEnvironment()
			var activities *evaluation.ArticulationActivities
			env.RegisterActivity(activities.AnalyzeAndStore)
			env.RegisterActivity(activities.RecordGaveUp)
			env.OnActivity("AnalyzeAndStore", mock.Anything, evidenceInput).Return("", tc.err)
			env.OnActivity("RecordGaveUp", mock.Anything, evidenceInput, tc.code).Return(nil).Once()

			env.ExecuteWorkflow(evaluation.ArticulationWorkflow, evidenceInput)

			if env.GetWorkflowError() == nil {
				t.Fatal("a delivery that never arrived was reported as a success")
			}
			env.AssertExpectations(t)
		})
	}
}

func TestDeliveryThatSucceedsRecordsNoFailure(t *testing.T) {
	env := (&testsuite.WorkflowTestSuite{}).NewTestWorkflowEnvironment()
	var activities *evaluation.ArticulationActivities
	env.RegisterActivity(activities.AnalyzeAndStore)
	env.RegisterActivity(activities.RecordGaveUp)
	env.OnActivity("AnalyzeAndStore", mock.Anything, evidenceInput).Return("assessable", nil)

	env.ExecuteWorkflow(evaluation.ArticulationWorkflow, evidenceInput)

	if env.GetWorkflowError() != nil {
		t.Fatalf("workflow: %v", env.GetWorkflowError())
	}
	env.AssertNotCalled(t, "RecordGaveUp", mock.Anything, mock.Anything, mock.Anything)
}
