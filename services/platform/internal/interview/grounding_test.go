package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Practice grounded in the job somebody is preparing for and the work they
// have actually done.
//
// This is a practice-only capability and the reason is the whole design. In
// screening, two candidates for one role must sit comparable interviews, so
// letting a job description or a CV steer the questions would build inequality
// into the product. In practice nobody is compared to anybody: the person is
// rehearsing for one specific job, and an interview that ignores which job and
// ignores what they have done is a worse rehearsal for no gain.
//
// The property most of this file protects is negative. A CV is unverified
// self-report, extracted with a confidence score and correctable by the person
// it describes. It may decide what somebody is asked about. It may never become
// evidence about them, and above all a mismatch between what a CV claims and
// what somebody says in an interview must never be recorded as a finding: that
// is the system accusing somebody of misrepresenting themselves on the strength
// of its own extraction.

func cvFacts() []interview.GroundingFact {
	return []interview.GroundingFact{
		{Kind: "role", Value: "Staff Engineer at Northwind", Confidence: 0.9},
		{Kind: "achievement", Value: "Led the payments migration", Confidence: 0.8},
		{Kind: "skill", Value: "Distributed systems", Confidence: 0.95},
	}
}

func TestTheJobDescriptionReordersCoverageAndNeverRemovesIt(t *testing.T) {
	// The decision that keeps practice honest. Emphasis is order, so a short
	// interview covers what the job cares about first and a full one still
	// covers everything. Dropping a competency because a job advert did not
	// mention it would quietly narrow the rehearsal, and the person would have
	// no way to know what they were not asked.
	emphasis := interview.Emphasis(
		[]string{"collaboration", "systems-design", "communication"},
		[]string{"we need someone strong on distributed systems and system design"},
	)

	if len(emphasis) != 3 {
		t.Fatalf("emphasis dropped an item: %v", emphasis)
	}
	if emphasis[0] != "systems-design" {
		t.Fatalf("order = %v; the job's own words did not lead", emphasis)
	}
	// Everything the role owes is still there, in a stable order.
	seen := map[string]bool{}
	for _, item := range emphasis {
		seen[item] = true
	}
	for _, want := range []string{"collaboration", "systems-design", "communication"} {
		if !seen[want] {
			t.Fatalf("%q was removed by the job description", want)
		}
	}
}

func TestAJobDescriptionMentioningNothingLeavesTheOrderAlone(t *testing.T) {
	// A job advert full of benefits and no competencies must not shuffle the
	// interview into an arbitrary order that looks meaningful.
	items := []string{"collaboration", "systems-design", "communication"}

	emphasis := interview.Emphasis(items, []string{"free lunch and a great culture"})

	for index := range items {
		if emphasis[index] != items[index] {
			t.Fatalf("order = %v, want the plan's own %v", emphasis, items)
		}
	}
}

func TestEmphasisIsDeterministic(t *testing.T) {
	// Two sessions from one job description order identically, or the same
	// person practising twice gets two different interviews and cannot tell
	// why.
	items := []string{"collaboration", "systems-design", "communication"}
	text := []string{"system design and collaboration both matter here"}

	first := interview.Emphasis(items, text)
	second := interview.Emphasis(items, text)

	for index := range first {
		if first[index] != second[index] {
			t.Fatalf("%v then %v", first, second)
		}
	}
}

func TestGroundingReachesTheModelAsThingsToAskAbout(t *testing.T) {
	// The useful half. An interviewer who has read your CV asks about the
	// payments migration by name, which is most of what makes a rehearsal feel
	// like the real thing.
	grounding := interview.BuildGrounding(interview.GroundingInputs{
		Mode:  "practice",
		Facts: cvFacts(),
		JobRequirements: []string{
			"experience running large migrations",
		},
	})

	if len(grounding.MayAskAbout) == 0 {
		t.Fatal("nothing from the CV reached the model")
	}
	joined := strings.Join(grounding.MayAskAbout, " ")
	if !strings.Contains(joined, "payments migration") {
		t.Fatalf("may ask about = %v", grounding.MayAskAbout)
	}
	if len(grounding.JobAsksFor) == 0 {
		t.Fatal("the job description reached nothing")
	}
}

func TestGroundingCarriesAnExplicitProhibitionRatherThanTrustingTheModel(t *testing.T) {
	// The rule is stated to the model as well as enforced after it. A model
	// told the rule can comply; one that is only refused afterwards has
	// already spent a turn, and the turn it spent was one where it questioned
	// somebody's honesty.
	grounding := interview.BuildGrounding(interview.GroundingInputs{
		Mode: "practice", Facts: cvFacts(),
	})

	joined := strings.ToLower(strings.Join(grounding.Rules, " "))
	for _, must := range []string{"unverified", "never", "contradict"} {
		if !strings.Contains(joined, must) {
			t.Fatalf("the rules do not say %q: %v", must, grounding.Rules)
		}
	}
}

func TestScreeningIsNeverGrounded(t *testing.T) {
	// The property that keeps screening comparable. Two candidates for one job
	// must sit the same interview, and an interview shaped by one candidate's
	// CV is by construction not the same interview.
	grounding := interview.BuildGrounding(interview.GroundingInputs{
		Mode: "screening", Facts: cvFacts(),
		JobRequirements: []string{"experience running large migrations"},
	})

	if len(grounding.MayAskAbout) != 0 {
		t.Fatalf("a screening interview was grounded in a CV: %v", grounding.MayAskAbout)
	}
	if len(grounding.JobAsksFor) != 0 {
		t.Fatalf("a screening interview was steered by job text: %v", grounding.JobAsksFor)
	}
	if grounding.Reason == "" {
		t.Fatal("the refusal to ground is silent, so nobody can tell it was deliberate")
	}
}

func TestALowConfidenceFactIsNotOfferedAsSomethingTheyDid(t *testing.T) {
	// An extraction the reader is unsure of, asked about as established fact,
	// is an interviewer telling somebody about their own career and getting it
	// wrong. Cheap to avoid and memorably bad when it happens.
	grounding := interview.BuildGrounding(interview.GroundingInputs{
		Mode: "practice",
		Facts: []interview.GroundingFact{
			{Kind: "achievement", Value: "Ran the whole company", Confidence: 0.2},
		},
	})

	if len(grounding.MayAskAbout) != 0 {
		t.Fatalf("a doubtful reading was offered as fact: %v", grounding.MayAskAbout)
	}
}

func TestACorrectedFactIsPreferredOverWhatWasExtracted(t *testing.T) {
	// The candidate has already told us the extraction was wrong. Asking them
	// about the uncorrected version would be ignoring them to their face.
	grounding := interview.BuildGrounding(interview.GroundingInputs{
		Mode: "practice",
		Facts: []interview.GroundingFact{
			{
				Kind: "role", Value: "Junior Engineer at Northwind",
				Corrected: "Staff Engineer at Northwind", Confidence: 0.9,
			},
		},
	})

	joined := strings.Join(grounding.MayAskAbout, " ")
	if strings.Contains(joined, "Junior") {
		t.Fatalf("the uncorrected reading was used: %v", grounding.MayAskAbout)
	}
	if !strings.Contains(joined, "Staff Engineer") {
		t.Fatalf("the correction was not used: %v", grounding.MayAskAbout)
	}
}

func TestGroundingIsBoundedSoItCannotCrowdOutTheInterview(t *testing.T) {
	// A CV with two hundred bullet points would otherwise fill the model's
	// context with somebody's history and leave no room for the conversation
	// they are actually having.
	many := make([]interview.GroundingFact, 0, 200)
	for index := 0; index < 200; index++ {
		many = append(many, interview.GroundingFact{
			Kind: "achievement", Value: "Did a thing", Confidence: 0.9,
		})
	}

	grounding := interview.BuildGrounding(interview.GroundingInputs{
		Mode: "practice", Facts: many,
	})

	if len(grounding.MayAskAbout) > interview.MaxGroundingFacts {
		t.Fatalf("%d facts reached the model", len(grounding.MayAskAbout))
	}
}

func TestGroundingNeverCarriesAnythingThatReadsAsAJudgement(t *testing.T) {
	// A CV fact is a thing to ask about. The moment the projection carries a
	// field that looks like an assessment of it, somebody downstream will read
	// it as one, and the assessment will have been made by an extractor.
	grounding := interview.BuildGrounding(interview.GroundingInputs{
		Mode: "practice", Facts: cvFacts(),
		JobRequirements: []string{"experience running large migrations"},
	})

	rendered := strings.ToLower(strings.Join(
		append(append([]string{}, grounding.MayAskAbout...), grounding.JobAsksFor...), " "))
	for _, forbidden := range []string{
		"strong", "weak", "gap", "missing", "lacks", "match", "fit", "score",
	} {
		if strings.Contains(rendered, forbidden) {
			t.Fatalf("grounding carried a judgement word %q: %s", forbidden, rendered)
		}
	}
}
