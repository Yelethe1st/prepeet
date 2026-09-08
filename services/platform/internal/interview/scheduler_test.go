package interview_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The eight constraints the specification lists for the scheduler, one test
// each, plus the property that makes them worth having: the same inputs give
// the same schedule, whoever the candidate is.
//
// NextRequired was Owed()[0]. That satisfied "required first" and nothing
// else, and the other seven were either enforced elsewhere, held by
// convention, or absent. A decision now says which rule produced it, so a
// reviewer reads why the interview went where it went and a test can check
// each rule alone.

func limit(n int) *int { return &n }

func schedulerPlan() interview.Plan {
	return interview.Plan{
		Stages: []interview.Stage{
			{ID: "depth", Kind: interview.StageCoverage, MaxFollowUpsPerTopic: limit(2),
				CoverageItems: []interview.CoverageItem{
					{ID: "design", Required: true, Priority: 2},
					{ID: "debugging", Required: true, Priority: 1},
					{ID: "mentoring", Required: false, Priority: 1},
					{ID: "hiring", Required: false, Priority: 2},
				}},
		},
	}
}

func running() interview.TimeStanding {
	return interview.TimeStanding{Threshold: interview.ThresholdRunning, CanAsk: true, RemainingMS: 600_000}
}

func decide(ledger *interview.Coverage, standing interview.TimeStanding) interview.Schedule {
	return interview.Decide(interview.ScheduleInputs{
		Ledger: ledger, Stage: schedulerPlan().Stages[0], Standing: standing,
	})
}

func TestEveryRequiredItemIsReachedBeforeAnyOptionalOne(t *testing.T) {
	// Rule 1. An item still owed its first chance outranks every optional
	// deep dive, however interesting the optional one is to the model.
	ledger := interview.NewCoverage(schedulerPlan())

	schedule := decide(ledger, running())

	if schedule.NextRequired != "debugging" {
		t.Fatalf("next = %q, want the required item with the lowest priority number", schedule.NextRequired)
	}
	if schedule.NextOptional != "" {
		t.Fatalf("an optional item was scheduled while required ones are owed: %q", schedule.NextOptional)
	}
	if schedule.Rule != interview.RuleRequiredFirst {
		t.Fatalf("rule = %s", schedule.Rule)
	}
}

func TestOptionalItemsFollowThePinnedPriorityAndNotAnImpression(t *testing.T) {
	// Rule 7. With every required opportunity given, optional items come in
	// the order the plan pinned. The scheduler has no other input to order
	// them by, which is the point: a model's sense that the candidate would
	// be more interesting on hiring than mentoring is not an input.
	ledger := interview.NewCoverage(schedulerPlan())
	for _, id := range []string{"design", "debugging"} {
		if err := ledger.Offered(id, 1); err != nil {
			t.Fatal(err)
		}
	}

	schedule := decide(ledger, running())

	if schedule.NextRequired != "" {
		t.Fatalf("something required is still scheduled: %q", schedule.NextRequired)
	}
	if schedule.NextOptional != "mentoring" {
		t.Fatalf("optional = %q, want the one with priority 1", schedule.NextOptional)
	}
	if schedule.Rule != interview.RuleOptionalByPriority {
		t.Fatalf("rule = %s", schedule.Rule)
	}
}

func TestFollowUpsAreBoundedPerItemBeforeTheModelSpendsThem(t *testing.T) {
	// Rules 2 and 3 together. The stage says how many probes an item may
	// take; the schedule tells the model how many remain so it can spend
	// them rather than be refused for them, and one item cannot monopolize
	// the interview by being interesting.
	ledger := interview.NewCoverage(schedulerPlan())
	if err := ledger.Offered("debugging", 1); err != nil {
		t.Fatal(err)
	}
	if err := ledger.FollowedUp("debugging"); err != nil {
		t.Fatal(err)
	}

	schedule := decide(ledger, running())

	if schedule.FollowUpsRemaining["debugging"] != 1 {
		t.Fatalf("remaining = %d, want the stage's 2 less the 1 spent", schedule.FollowUpsRemaining["debugging"])
	}
	if _, listed := schedule.FollowUpsRemaining["design"]; listed {
		t.Fatal("an item never offered has no follow-ups to spend and should not be listed")
	}
	if err := ledger.FollowedUp("debugging"); err != nil {
		t.Fatal(err)
	}
	if remaining := decide(ledger, running()).FollowUpsRemaining["debugging"]; remaining != 0 {
		t.Fatalf("remaining after the limit = %d, want 0", remaining)
	}
}

func TestTheClosingReserveIsProtectedWhateverIsOwed(t *testing.T) {
	// Rule 4. Inside the reserve nothing new is opened, even with every
	// required item outstanding. The reserve is for closing.
	ledger := interview.NewCoverage(schedulerPlan())
	reserve := interview.TimeStanding{Threshold: interview.ThresholdCloseReserve, MustWrapUp: true}

	schedule := decide(ledger, reserve)

	if schedule.NextRequired != "" || schedule.NextOptional != "" {
		t.Fatalf("something was scheduled inside the reserve: %+v", schedule)
	}
	if schedule.Rule != interview.RuleReserveProtected {
		t.Fatalf("rule = %s", schedule.Rule)
	}
}

func TestADeclinedItemIsOfferedOneAlternativeAndThenClosedAsTheirChoice(t *testing.T) {
	// Rule 5. The first decline earns one respectful alternative; the
	// second is an answer, recorded as the candidate's own choice rather
	// than as a gap.
	ledger := interview.NewCoverage(schedulerPlan())
	if err := ledger.Offered("debugging", 1); err != nil {
		t.Fatal(err)
	}
	if err := ledger.Declined("debugging"); err != nil {
		t.Fatal(err)
	}

	once := decide(ledger, running())
	if once.NextRequired != "debugging" || once.Rule != interview.RuleDeclinedOnceAlternative {
		t.Fatalf("after one decline: %+v, want the one alternative", once)
	}

	if err := ledger.Declined("debugging"); err != nil {
		t.Fatal(err)
	}
	twice := decide(ledger, running())
	if twice.NextRequired == "debugging" {
		t.Fatal("a twice-declined item was scheduled again")
	}
	for _, entry := range ledger.Items() {
		if entry.ID == "debugging" {
			if entry.Status != interview.CoverageUnreached || entry.UnreachedReason != interview.UnreachedDeclined {
				t.Fatalf("debugging = %s/%s, want unreached by the candidate's choice", entry.Status, entry.UnreachedReason)
			}
			if entry.Explanation == "" {
				t.Fatal("the decline carries no explanation for a reviewer")
			}
		}
	}
}

func TestTooLittleTimeForARealOpportunityOpensNothing(t *testing.T) {
	// Rule 1's "subject to time". An opportunity that cannot be taken is not
	// an opportunity, and would be recorded as one.
	ledger := interview.NewCoverage(schedulerPlan())
	tight := running()
	tight.RemainingMS = interview.MinimumOpportunityMS - 1

	schedule := decide(ledger, tight)

	if schedule.NextRequired != "" {
		t.Fatalf("%q was scheduled with %dms left", schedule.NextRequired, tight.RemainingMS)
	}
	if schedule.Rule != interview.RuleNoTimeForOpportunity {
		t.Fatalf("rule = %s", schedule.Rule)
	}
}

func TestAnInterruptedInterviewRecordsWhyEachItemWasNotReached(t *testing.T) {
	// Rule 6. An item the interview never got to says what happened to it,
	// and the explanation reads as something that happened to the interview.
	ledger := interview.NewCoverage(schedulerPlan())
	if err := ledger.Unreached("design", interview.UnreachedInterruption); err != nil {
		t.Fatal(err)
	}
	for _, entry := range ledger.Items() {
		if entry.ID != "design" {
			continue
		}
		if entry.UnreachedReason != interview.UnreachedInterruption || entry.Explanation == "" {
			t.Fatalf("design = %+v", entry)
		}
	}
	if next := decide(ledger, running()).NextRequired; next == "design" {
		t.Fatal("an item closed by interruption was scheduled again")
	}
}

func TestTheScheduleIsAFunctionOfTheLedgerAndNothingAboutThePerson(t *testing.T) {
	// Rule 8. Two candidates on one campaign with the same ledger, stage
	// and clock get the same next opportunity, in the same words. This is
	// what makes equivalence measurable rather than hoped for; the scheduler
	// has no input in which a candidate could differ.
	first := interview.NewCoverage(schedulerPlan())
	second := interview.NewCoverage(schedulerPlan())
	for _, ledger := range []*interview.Coverage{first, second} {
		if err := ledger.Offered("debugging", 3); err != nil {
			t.Fatal(err)
		}
		if err := ledger.FollowedUp("debugging"); err != nil {
			t.Fatal(err)
		}
	}

	a, b := decide(first, running()), decide(second, running())

	if a.NextRequired != b.NextRequired || a.Rule != b.Rule || a.Reason != b.Reason {
		t.Fatalf("two identical interviews were scheduled differently:\n%+v\n%+v", a, b)
	}
	if a.NextRequired != "design" {
		t.Fatalf("next = %q", a.NextRequired)
	}
}

func TestEveryDecisionSaysWhy(t *testing.T) {
	// A rule with no reason is a number in a log. The reason is what a
	// reviewer reads, and it has to be there for every branch.
	ledger := interview.NewCoverage(schedulerPlan())
	standings := map[string]interview.TimeStanding{
		"running": running(),
		"reserve": {Threshold: interview.ThresholdCloseReserve, MustWrapUp: true},
		"tight":   {Threshold: interview.ThresholdRunning, CanAsk: true, RemainingMS: 1_000},
	}
	for name, standing := range standings {
		if schedule := decide(ledger, standing); schedule.Rule == "" || schedule.Reason == "" {
			t.Fatalf("%s: rule=%q reason=%q", name, schedule.Rule, schedule.Reason)
		}
	}
}
