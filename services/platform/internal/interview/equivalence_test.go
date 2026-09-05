package interview_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Criterion 17: candidates under one campaign receive equivalent required
// opportunities and bounded adaptive follow-ups.
//
// The word is opportunity, not outcome. Two candidates who were both asked
// about systems design had equivalent opportunity whether or not one answered
// better, and nothing here may look at how they answered. The thing being
// compared is what the system offered them.
//
// The distinction that carries the whole design is between an inequality the
// system chose and one it recorded. A candidate whose connection dropped
// before the last competency did not get the same chance as everybody else,
// and that is a fact a reviewer must see. It is a different fact from an
// interview where the model simply never got there, and treating them alike
// would either bury a defect or accuse the system of one every time somebody's
// broadband failed.

func opportunity(sessionID string, offered map[string]int) interview.SessionOpportunity {
	return interview.SessionOpportunity{
		SessionID: sessionID, CandidateID: "cand-" + sessionID, Started: true,
		PlanDigest: "sha256:plan", PlanReference: "plan/shape_screen",
		RequiredItems: []string{"systems-design", "collaboration"},
		Offered:       offered,
		FollowUpLimit: 3,
	}
}

func TestTwoIdenticalInterviewsAreEquivalent(t *testing.T) {
	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1}),
	})

	if !report.Equivalent {
		t.Fatalf("identical interviews are not equivalent: %+v", report.Divergences)
	}
	if report.Sessions != 2 {
		t.Fatalf("sessions = %d", report.Sessions)
	}
}

func TestAnItemOfferedToOneCandidateAndNotAnotherIsADivergence(t *testing.T) {
	// The finding the criterion exists for. Two people applied for one job and
	// only one of them was asked to talk about how they work with others.
	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		opportunity("b", map[string]int{"systems-design": 1}),
	})

	if report.Equivalent {
		t.Fatal("a missing required item passed as equivalent")
	}
	found := false
	for _, divergence := range report.Divergences {
		if divergence.Kind == interview.DivergenceRequiredItemMissed &&
			divergence.ItemID == "collaboration" {
			found = true
			if divergence.Explanation == "" {
				t.Fatal("the divergence carries no explanation")
			}
			// Named, because the answer to "is this campaign fair" is useless
			// without "to whom".
			if len(divergence.SessionIDs) != 1 || divergence.SessionIDs[0] != "b" {
				t.Fatalf("sessions = %v", divergence.SessionIDs)
			}
		}
	}
	if !found {
		t.Fatalf("divergences = %+v", report.Divergences)
	}
}

func TestAnUnreachedItemWithARecordedReasonIsSeparatedFromOneWithout(t *testing.T) {
	// The distinction the whole design turns on. Both candidates missed an
	// item; one of them lost their connection. Reporting those identically
	// would either accuse the system of unfairness every time somebody's
	// broadband failed, or bury a real defect underneath the ones that have an
	// innocent explanation.
	dropped := opportunity("a", map[string]int{"systems-design": 1})
	dropped.Unreached = map[string]interview.UnreachedReason{
		"collaboration": interview.UnreachedInterruption,
	}
	silent := opportunity("b", map[string]int{"systems-design": 1})

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		dropped, silent,
		opportunity("c", map[string]int{"systems-design": 1, "collaboration": 1}),
	})

	byKind := map[interview.DivergenceKind][]string{}
	for _, divergence := range report.Divergences {
		byKind[divergence.Kind] = append(byKind[divergence.Kind], divergence.SessionIDs...)
	}
	explained := byKind[interview.DivergenceExplainedShortfall]
	unexplained := byKind[interview.DivergenceRequiredItemMissed]

	if len(explained) != 1 || explained[0] != "a" {
		t.Fatalf("explained = %v", explained)
	}
	if len(unexplained) != 1 || unexplained[0] != "b" {
		t.Fatalf("unexplained = %v", unexplained)
	}
	// Both are still divergences: the interview that dropped was not an equal
	// opportunity either, and a reviewer deciding on that candidate has to
	// know. Explained means explainable, not acceptable.
	if report.Equivalent {
		t.Fatal("an interruption made the campaign equivalent")
	}
}

func TestCandidatesRunningDifferentPlansAreNotComparableAtAll(t *testing.T) {
	// The most serious finding, and the one that makes every other number in
	// the report meaningless. Two people under one campaign given different
	// interviews cannot be compared on opportunity, because they were not
	// offered the same interview to have an opportunity within.
	other := opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1})
	other.PlanDigest = "sha256:different"

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		other,
	})

	if report.Equivalent {
		t.Fatal("two different interviews passed as equivalent")
	}
	if report.Comparable {
		t.Fatal("the report claims candidates on different plans can be compared")
	}
	first := report.Divergences[0]
	if first.Kind != interview.DivergencePlanDiffers {
		t.Fatalf("the most serious finding is not first: %+v", report.Divergences)
	}
}

func TestAdaptiveFollowUpsBeyondTheBoundAreADivergence(t *testing.T) {
	// "Bounded adaptive follow-ups" is the other half of the criterion. A
	// candidate probed nine times on one competency while everybody else was
	// probed twice did not have a harder interview by policy, they had one the
	// model found interesting, and the plan's bound exists to stop that.
	probed := opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1})
	probed.FollowUpsByItem = map[string]int{"systems-design": 9}

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		probed,
		opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1}),
	})

	found := false
	for _, divergence := range report.Divergences {
		if divergence.Kind == interview.DivergenceFollowUpsUnbounded {
			found = true
			if !strings.Contains(divergence.Explanation, "3") {
				t.Fatalf("the explanation does not name the bound: %q", divergence.Explanation)
			}
		}
	}
	if !found {
		t.Fatalf("divergences = %+v", report.Divergences)
	}
}

func TestAnEmptyCampaignIsNotSilentlyEquivalent(t *testing.T) {
	// A campaign nobody has sat is not a fair campaign, it is an unmeasured
	// one. Answering "equivalent" would let a report that proves nothing read
	// as a report that proves everything is fine, which is the worst possible
	// failure mode for a fairness check.
	report := interview.CompareOpportunity("camp-1", nil)

	if report.Equivalent {
		t.Fatal("a campaign with no interviews claims equivalence")
	}
	if report.Comparable {
		t.Fatal("nothing to compare, but the report says it compared")
	}
}

func TestOneInterviewIsNotEnoughToClaimEquivalence(t *testing.T) {
	// Equivalence is a relation between candidates. One candidate is trivially
	// equivalent to themselves, and reporting that as a pass would mean every
	// campaign is fair until its second interview.
	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
	})

	if report.Equivalent {
		t.Fatal("a campaign of one claims equivalence")
	}
	if report.Comparable {
		t.Fatal("one interview was compared against nothing")
	}
}

func TestTheReportCarriesNothingAboutHowAnybodyAnswered(t *testing.T) {
	// Criterion 11's sibling. An equivalence report is read by the same people
	// who decide on candidates, and a number about opportunity sitting next to
	// a number about quality would be read as one thing. There is no field
	// here for the second, and this is the test that keeps it that way.
	strong := opportunity("a", map[string]int{"systems-design": 3, "collaboration": 2})
	weak := opportunity("b", map[string]int{"systems-design": 3, "collaboration": 2})

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{strong, weak})

	if !report.Equivalent {
		t.Fatalf("equal opportunity read as unequal: %+v", report.Divergences)
	}
	for _, divergence := range report.Divergences {
		for _, word := range []string{"score", "better", "worse", "strong", "weak", "quality"} {
			if strings.Contains(strings.ToLower(divergence.Explanation), word) {
				t.Fatalf("an explanation judges the candidate: %q", divergence.Explanation)
			}
		}
	}
}

func TestMoreOpportunityThanRequiredIsNotADivergenceOnItsOwn(t *testing.T) {
	// Interviews are not identical and should not have to be. One candidate
	// answering briefly leaves room for a further question, and reporting that
	// as unfairness would push the system towards an interview that ignores
	// the person in it.
	//
	// The bound is what matters, not the count: within it, difference is the
	// interview adapting, which is what it is for.
	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 3, "collaboration": 1}),
		opportunity("b", map[string]int{"systems-design": 1, "collaboration": 2}),
	})

	if !report.Equivalent {
		t.Fatalf("an adapting interview read as unfair: %+v", report.Divergences)
	}
}

func TestASessionThatNeverStartedIsExcludedRatherThanCountedAsUnequal(t *testing.T) {
	// A candidate who was invited and has not sat down yet has not been
	// treated unequally; they have not been treated at all. Counting them
	// would make every campaign look unfair while it was still being run, and
	// a check that always fails is a check nobody reads.
	pending := opportunity("c", nil)
	pending.Started = false

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1}),
		pending,
	})

	if !report.Equivalent {
		t.Fatalf("an unstarted interview counted against the campaign: %+v", report.Divergences)
	}
	if report.Sessions != 2 {
		t.Fatalf("sessions = %d; the unstarted one was counted", report.Sessions)
	}
}

func TestTheReportIsDeterministic(t *testing.T) {
	// Two runs over the same campaign say the same thing, in the same order.
	// A report whose findings shuffle is one nobody can diff, and the question
	// it answers is almost always "has this got better since last week".
	sessions := []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1}),
		opportunity("b", map[string]int{"collaboration": 1}),
		opportunity("c", map[string]int{"systems-design": 1, "collaboration": 1}),
	}

	first := interview.CompareOpportunity("camp-1", sessions)
	second := interview.CompareOpportunity("camp-1", sessions)

	if len(first.Divergences) != len(second.Divergences) {
		t.Fatalf("%d then %d findings", len(first.Divergences), len(second.Divergences))
	}
	for index := range first.Divergences {
		// Rendered rather than compared field by field: a divergence names the
		// interviews it is about, and that list is where non-determinism would
		// actually show up.
		if fmt.Sprintf("%+v", first.Divergences[index]) !=
			fmt.Sprintf("%+v", second.Divergences[index]) {
			t.Fatalf("finding %d differs between runs", index)
		}
	}
}

func TestFindingsReadWorstFirst(t *testing.T) {
	// A reviewer reads the top of a list. Ordering findings by severity is
	// what puts the interview where somebody was simply never asked about a
	// competency above the one where their connection dropped, and both of
	// those above a probing bound that was exceeded.
	//
	// Not cosmetic: these reports are read when somebody is deciding whether a
	// campaign's outcomes can stand, and a real defect sitting below three
	// explainable shortfalls is one that gets skimmed past.
	dropped := opportunity("a", map[string]int{"systems-design": 1})
	dropped.Unreached = map[string]interview.UnreachedReason{
		"collaboration": interview.UnreachedInterruption,
	}
	probed := opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1})
	probed.FollowUpsByItem = map[string]int{"systems-design": 9}
	silent := opportunity("c", map[string]int{"systems-design": 1})

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		dropped, probed, silent,
	})

	kinds := make([]interview.DivergenceKind, 0, len(report.Divergences))
	for _, divergence := range report.Divergences {
		kinds = append(kinds, divergence.Kind)
	}
	want := []interview.DivergenceKind{
		interview.DivergenceRequiredItemMissed,
		interview.DivergenceFollowUpsUnbounded,
		interview.DivergenceExplainedShortfall,
	}
	if len(kinds) != len(want) {
		t.Fatalf("findings = %v", kinds)
	}
	for index := range want {
		if kinds[index] != want[index] {
			t.Fatalf("findings = %v, want %v", kinds, want)
		}
	}
}

func TestTheReportAnswersOneOfThreeExplicitStatuses(t *testing.T) {
	// A boolean cannot carry this. "Not equivalent" and "we could not tell"
	// lead to opposite actions: the first is a finding to act on, the second
	// is a measurement to repair, and a reader given only a false would treat
	// both as the first.
	for _, testCase := range []struct {
		name     string
		sessions []interview.SessionOpportunity
		want     interview.EquivalenceStatus
	}{
		{"nothing to compare", nil, interview.EquivalenceIndeterminate},
		{"one interview", []interview.SessionOpportunity{
			opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		}, interview.EquivalenceIndeterminate},
		{"identical interviews", []interview.SessionOpportunity{
			opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
			opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1}),
		}, interview.EquivalenceEquivalent},
		{"one candidate missed an item", []interview.SessionOpportunity{
			opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
			opportunity("b", map[string]int{"systems-design": 1}),
		}, interview.EquivalenceNotEquivalent},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			report := interview.CompareOpportunity("camp-1", testCase.sessions)
			if report.Status != testCase.want {
				t.Fatalf("status = %q, want %q", report.Status, testCase.want)
			}
		})
	}
}

func TestIncomparablePlansAreIndeterminateRatherThanUnequal(t *testing.T) {
	// Candidates on different plans were not treated unequally as far as
	// anybody can tell: nobody has measured them against each other, because
	// there is nothing to measure them within. Reporting "not equivalent"
	// would send somebody looking for a defect in a campaign whose real
	// problem is that its plan changed underneath it.
	other := opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1})
	other.PlanDigest = "sha256:different"

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		other,
	})

	if report.Status != interview.EquivalenceIndeterminate {
		t.Fatalf("status = %q", report.Status)
	}
	if report.Divergences[0].Cause != interview.CauseIncomparablePlans {
		t.Fatalf("cause = %q", report.Divergences[0].Cause)
	}
}

func TestEveryFindingNamesWhoOrWhatCausedIt(t *testing.T) {
	// The separation the report is read for. A reviewer deciding what to do
	// about a campaign needs to know whether the system shortchanged somebody,
	// whether their connection failed, or whether they chose to stop, because
	// those have three different remedies and only the first is a defect.
	dropped := opportunity("a", map[string]int{"systems-design": 1})
	dropped.Unreached = map[string]interview.UnreachedReason{
		"collaboration": interview.UnreachedInterruption,
	}
	declined := opportunity("b", map[string]int{"systems-design": 1})
	declined.Unreached = map[string]interview.UnreachedReason{
		"collaboration": interview.UnreachedDeclined,
	}
	shortchanged := opportunity("c", map[string]int{"systems-design": 1})
	whole := opportunity("d", map[string]int{"systems-design": 1, "collaboration": 1})

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		dropped, declined, shortchanged, whole,
	})

	causes := map[string]interview.DivergenceCause{}
	for _, divergence := range report.Divergences {
		for _, sessionID := range divergence.SessionIDs {
			causes[sessionID] = divergence.Cause
		}
	}
	if causes["a"] != interview.CauseTechnicalIncident {
		t.Fatalf("a interrupted session is caused by %q", causes["a"])
	}
	if causes["b"] != interview.CauseCandidateDecision {
		t.Fatalf("a declined item is caused by %q", causes["b"])
	}
	if causes["c"] != interview.CauseControllerOrPlan {
		t.Fatalf("an unexplained shortfall is caused by %q", causes["c"])
	}
}

func TestASessionThatCannotBeReadIsReportedRatherThanDropped(t *testing.T) {
	// Silently dropping an unreadable session makes the campaign look more
	// equivalent than anybody knows it to be, and the drop is invisible: the
	// count of compared sessions goes down and nothing says why.
	//
	// A campaign whose data cannot be read is not a fair campaign, it is an
	// unmeasured one, and that has to reach the person reading the report.
	unreadable := interview.SessionOpportunity{
		SessionID: "b", CandidateID: "cand-b", Started: true, Unreadable: true,
	}

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		opportunity("c", map[string]int{"systems-design": 1, "collaboration": 1}),
		unreadable,
	})

	found := false
	for _, divergence := range report.Divergences {
		if divergence.Cause == interview.CauseMissingData {
			found = true
			if len(divergence.SessionIDs) != 1 || divergence.SessionIDs[0] != "b" {
				t.Fatalf("sessions = %v", divergence.SessionIDs)
			}
		}
	}
	if !found {
		t.Fatalf("an unreadable session vanished: %+v", report)
	}
	// And the campaign cannot be called equivalent while part of it is
	// unreadable, however equivalent the readable part is.
	if report.Status == interview.EquivalenceEquivalent {
		t.Fatal("a campaign with unreadable sessions was reported equivalent")
	}
}

func TestEveryDivergenceCarriesAStableReasonCode(t *testing.T) {
	// The explanation is prose for a person and will be reworded. The code is
	// what a dashboard groups by and what an alert fires on, so it has to
	// survive the rewording.
	dropped := opportunity("a", map[string]int{"systems-design": 1})
	dropped.Unreached = map[string]interview.UnreachedReason{
		"collaboration": interview.UnreachedInterruption,
	}
	probed := opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1})
	probed.FollowUpsByItem = map[string]int{"systems-design": 9}

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		dropped, probed, opportunity("c", map[string]int{"systems-design": 1}),
	})

	if len(report.Divergences) == 0 {
		t.Fatal("nothing to check")
	}
	for _, divergence := range report.Divergences {
		if divergence.ReasonCode == "" {
			t.Errorf("%+v has no reason code", divergence)
		}
		if divergence.ReasonCode != strings.ToUpper(divergence.ReasonCode) {
			t.Errorf("reason code %q is not a stable constant", divergence.ReasonCode)
		}
		if divergence.Cause == "" {
			t.Errorf("%+v names no cause", divergence)
		}
	}
}

func TestTheReportNamesWhichPlanEachInterviewRan(t *testing.T) {
	// Provenance a reviewer needs and cannot get anywhere else on this screen.
	// "These candidates were offered the same interview" is a claim about a
	// specific plan at a specific version, and a report that does not say
	// which cannot be checked against anything later.
	//
	// One entry per distinct plan rather than per session: the question is how
	// many different interviews this campaign ran, and a list repeating the
	// same digest forty times answers it badly.
	other := opportunity("c", map[string]int{"systems-design": 1, "collaboration": 1})
	other.PlanDigest = "sha256:different"
	other.PlanReference = "plan/shape_screen"

	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		opportunity("b", map[string]int{"systems-design": 1, "collaboration": 1}),
		other,
	})

	if len(report.Plans) != 2 {
		t.Fatalf("plans = %+v, want the two distinct versions", report.Plans)
	}
	// Sorted by digest so two runs render identically.
	if report.Plans[0].Digest > report.Plans[1].Digest {
		t.Fatalf("plans are not in a stable order: %+v", report.Plans)
	}
	sessions := map[string][]string{}
	for _, plan := range report.Plans {
		sessions[plan.Digest] = plan.SessionIDs
	}
	if len(sessions["sha256:different"]) != 1 || sessions["sha256:different"][0] != "c" {
		t.Fatalf("the odd interview is not attributed: %+v", report.Plans)
	}
	if len(sessions["sha256:plan"]) != 2 {
		t.Fatalf("the shared plan does not name both interviews: %+v", report.Plans)
	}
}

func TestAnUnreadableSessionContributesNoPlanProvenance(t *testing.T) {
	// It ran something and nobody knows what. Inventing an entry for it would
	// put a plan in the provenance list that nothing resolved, which is worse
	// than the gap: a reviewer would take it as established.
	unreadable := interview.SessionOpportunity{
		SessionID: "b", CandidateID: "cand-b", Started: true, Unreadable: true,
		UnreadableReason: "the pinned plan digest resolves to nothing",
	}
	report := interview.CompareOpportunity("camp-1", []interview.SessionOpportunity{
		opportunity("a", map[string]int{"systems-design": 1, "collaboration": 1}),
		opportunity("c", map[string]int{"systems-design": 1, "collaboration": 1}),
		unreadable,
	})

	for _, plan := range report.Plans {
		for _, sessionID := range plan.SessionIDs {
			if sessionID == "b" {
				t.Fatalf("an unreadable session was attributed to plan %q", plan.Digest)
			}
		}
	}
	// But the session is still reported, so the gap is visible rather than
	// merely absent from the provenance.
	named := false
	for _, divergence := range report.Divergences {
		for _, sessionID := range divergence.SessionIDs {
			if sessionID == "b" {
				named = true
			}
		}
	}
	if !named {
		t.Fatal("the unreadable session appears nowhere at all")
	}
}
