package interview_test

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"go.temporal.io/sdk/testsuite"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The deadline workflow's decisions, under Temporal's test environment.
//
// The control flow is what is asserted: that the timer sleeps for the least
// time the ceiling could take, looks again rather than trusting the sleep,
// and ends the interview only when the active clock says so. The activities'
// behaviour against the database is the integration suite's subject.

var deadlineInput = interview.DeadlineInput{
	SessionID:   "00000000-0000-7000-8000-0000000000d1",
	Mode:        "practice",
	CandidateID: "00000000-0000-7000-8000-0000000000d2",
	ActorID:     "00000000-0000-7000-8000-0000000000d2",
}

func deadlineEnvironment(t *testing.T) *testsuite.TestWorkflowEnvironment {
	t.Helper()
	suite := &testsuite.WorkflowTestSuite{}
	env := suite.NewTestWorkflowEnvironment()
	var activities *interview.DeadlineActivities
	env.RegisterActivity(activities.RemainingUntilDeadline)
	env.RegisterActivity(activities.EnforceDeadline)
	return env
}

func TestTheDeadlineWaitsOutTheCeilingThenEndsTheInterview(t *testing.T) {
	env := deadlineEnvironment(t)

	env.OnActivity("RemainingUntilDeadline", mock.Anything, deadlineInput).
		Return(interview.DeadlineCheck{Running: true, RemainingSeconds: 1_500}, nil).Once()
	env.OnActivity("RemainingUntilDeadline", mock.Anything, deadlineInput).
		Return(interview.DeadlineCheck{Running: true}, nil).Once()
	env.OnActivity("EnforceDeadline", mock.Anything, deadlineInput).Return(true, nil).Once()

	env.ExecuteWorkflow(interview.DeadlineWorkflow, deadlineInput)

	if !env.IsWorkflowCompleted() || env.GetWorkflowError() != nil {
		t.Fatalf("workflow did not complete cleanly: %v", env.GetWorkflowError())
	}
	env.AssertExpectations(t)
}

func TestTheDeadlineStandsDownWhenTheInterviewAlreadyEnded(t *testing.T) {
	// The ordinary case. Most interviews end by the model wrapping up or the
	// candidate completing, and the timer must then touch nothing.
	env := deadlineEnvironment(t)

	env.OnActivity("RemainingUntilDeadline", mock.Anything, deadlineInput).
		Return(interview.DeadlineCheck{Running: false}, nil)

	env.ExecuteWorkflow(interview.DeadlineWorkflow, deadlineInput)

	if !env.IsWorkflowCompleted() || env.GetWorkflowError() != nil {
		t.Fatalf("workflow did not complete cleanly: %v", env.GetWorkflowError())
	}
	env.AssertNotCalled(t, "EnforceDeadline", mock.Anything, mock.Anything)
}

func TestAPausedInterviewPushesTheDeadlineOut(t *testing.T) {
	// The property that makes this a timer on the candidate's clock rather
	// than the wall clock. The sleep elapsed, but the candidate spent part of
	// it disconnected, so the ceiling is not reached: enforcing answers
	// "not yet" and the timer looks again rather than ending an interview
	// for the platform's own outage.
	env := deadlineEnvironment(t)

	env.OnActivity("RemainingUntilDeadline", mock.Anything, deadlineInput).
		Return(interview.DeadlineCheck{Running: true}, nil).Once()
	env.OnActivity("EnforceDeadline", mock.Anything, deadlineInput).Return(false, nil).Once()
	env.OnActivity("RemainingUntilDeadline", mock.Anything, deadlineInput).
		Return(interview.DeadlineCheck{Running: true, RemainingSeconds: 40}, nil).Once()
	env.OnActivity("RemainingUntilDeadline", mock.Anything, deadlineInput).
		Return(interview.DeadlineCheck{Running: true}, nil).Once()
	env.OnActivity("EnforceDeadline", mock.Anything, deadlineInput).Return(true, nil).Once()

	env.ExecuteWorkflow(interview.DeadlineWorkflow, deadlineInput)

	if !env.IsWorkflowCompleted() || env.GetWorkflowError() != nil {
		t.Fatalf("workflow did not complete cleanly: %v", env.GetWorkflowError())
	}
	env.AssertExpectations(t)
}
