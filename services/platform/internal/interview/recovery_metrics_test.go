package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ADR-0030: after two refused proposals the agent proposes the plan's own
// question once, on its own route. The judgements on that route say how often
// a model's proposals were refused twice in a row, and how often the plan's
// question was refused as well, which is a candidate left in silence. Counted
// so a rising rate is a signal about the model route rather than something
// the recovery quietly hides.

func TestRecoveriesAreCountedFromTheirRoute(t *testing.T) {
	t.Parallel()

	recovery := func(result interview.ProposalResult) interview.ProposalJudgement {
		return interview.ProposalJudgement{Result: string(result), Route: interview.RouteRecovery}
	}
	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
		Judgements: []interview.ProposalJudgement{
			// The model's two refused proposals are not recoveries.
			{Result: string(interview.ProposalTerminal), Route: "interviewer-primary", ReasonCode: "REPEATED_QUESTION"},
			{Result: string(interview.ProposalTerminal), Route: "interviewer-primary", ReasonCode: "REPEATED_QUESTION"},
			recovery(interview.ProposalAccepted),
			// Stale, then proposed again as it stood and accepted.
			recovery(interview.ProposalStaleRecompute),
			recovery(interview.ProposalAccepted),
			// Refused: the candidate was left in silence.
			recovery(interview.ProposalTerminal),
		},
	}, nil)

	got := metrics.RefusalRecovery
	if got == nil {
		t.Fatal("no recovery line")
	}
	if *got != (interview.RecoveryCounts{Proposed: 4, Asked: 2, Stale: 1, Refused: 1}) {
		t.Fatalf("recovery = %+v", *got)
	}
	// Still counted as proposals like any other, so the quality line's
	// totals are unchanged by the recovery having its own line.
	if metrics.ProposalsJudged != 6 || metrics.ProposalsRefused != 3 || metrics.ProposalsStale != 1 {
		t.Fatalf("judged=%d refused=%d stale=%d", metrics.ProposalsJudged, metrics.ProposalsRefused, metrics.ProposalsStale)
	}
}

func TestASessionWithNoRecoveryHasNoRecoveryLine(t *testing.T) {
	t.Parallel()

	metrics := interview.MeasureLoop(interview.LoopInputs{
		SessionID: "ses-1", Mode: "practice",
		Judgements: []interview.ProposalJudgement{
			{Result: string(interview.ProposalAccepted), Route: "interviewer-primary"},
		},
	}, nil)
	if metrics.RefusalRecovery != nil {
		t.Fatalf("recovery = %+v, want nil: none needed, not measured and zero", metrics.RefusalRecovery)
	}
}
