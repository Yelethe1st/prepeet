package progression_test

import (
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// requirements-judge-1: what one session shows about each catalogue criterion.
//
// Every criterion is asked two separate questions, because Judge needs them
// apart: did this session give a fair chance to show it, and did the
// transcript show it. "We never asked" and "they did not" produce the same
// silence in a transcript and opposite outcomes, and a rule that answered
// only the second would mark a candidate down for an interview that never
// made room.

func spoke(sequence int, speaker, text string, startMS, endMS int) progression.Utterance {
	return progression.Utterance{Sequence: sequence, Speaker: speaker, Text: text, StartMS: startMS, EndMS: endMS}
}

// interview is a short ordinary practice session the cases vary.
func interview() progression.SessionTranscript {
	return progression.SessionTranscript{
		ClosingReached: true,
		Utterances: []progression.Utterance{
			spoke(1, "interviewer", "Welcome. Tell me about yourself.", 0, 3_000),
			spoke(2, "candidate", "Hello, thanks for having me.", 4_000, 6_000),
			spoke(3, "candidate", "I'm a backend engineer at a payments company, working on the ledger.", 6_000, 14_000),
			spoke(4, "interviewer", "Tell me about a hard technical decision.", 15_000, 18_000),
			spoke(5, "candidate", "We moved the ledger to event sourcing. We considered a plain audit table instead of "+
				"events, but rather than patch every writer we rebuilt the write path, and for example "+
				"reconciliation time dropped 40 percent within a quarter of the change going live.", 19_000, 70_000),
			spoke(6, "interviewer", "Do you have any questions for me?", 71_000, 73_000),
			spoke(7, "candidate", "How does the team decide what to work on next?", 74_000, 78_000),
			spoke(8, "interviewer", "Good question. That is all from me.", 79_000, 82_000),
			spoke(9, "candidate", "Thank you, I look forward to hearing about next steps.", 83_000, 87_000),
		},
	}
}

func criterion(id string) progression.PersonalRequirement {
	return progression.PersonalRequirement{
		ID: "req", Intent: id, Version: 1,
		Criteria: []progression.Criterion{{ID: id, Statement: id + ".", Observable: id}},
	}
}

func judged(t *testing.T, id string, transcript progression.SessionTranscript) progression.RequirementOutcome {
	t.Helper()
	return progression.JudgeSession(criterion(id), transcript, time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
}

func TestEachCriterionIsSeenWhenTheTranscriptShowsIt(t *testing.T) {
	for _, id := range []string{
		"greeting", "introduction", "answer-structure", "trade-offs",
		"evidence", "questions", "closing", "conciseness",
	} {
		t.Run(id, func(t *testing.T) {
			outcome := judged(t, id, interview())
			if outcome.Outcome != progression.RequirementAchieved {
				t.Fatalf("outcome = %s (missing %v, reason %q)", outcome.Outcome, outcome.Missing, outcome.Reason)
			}
			if len(outcome.Evidence) == 0 {
				t.Fatal("an achievement with nothing to point at is the claim this product must not make")
			}
		})
	}
}

func TestEachCriterionIsMissingWhenTheChanceWasThereAndNotTaken(t *testing.T) {
	flat := progression.SessionTranscript{
		ClosingReached: true,
		Utterances: []progression.Utterance{
			spoke(1, "interviewer", "Welcome. Tell me about yourself.", 0, 3_000),
			spoke(2, "candidate", "Right so basically there is a lot to say and I have done many things over the years "+
				"in a lot of places with a lot of people and it has all been interesting work overall.", 4_000, 200_000),
			spoke(3, "interviewer", "Do you have any questions for me?", 201_000, 203_000),
			spoke(4, "candidate", "No, I think that covers it.", 204_000, 206_000),
			spoke(5, "interviewer", "That is all from me.", 207_000, 209_000),
			spoke(6, "candidate", "Okay.", 210_000, 211_000),
		},
	}
	for _, id := range []string{
		"greeting", "introduction", "answer-structure", "trade-offs",
		"evidence", "questions", "closing", "conciseness",
	} {
		t.Run(id, func(t *testing.T) {
			outcome := judged(t, id, flat)
			if outcome.Outcome != progression.RequirementNotDemonstrated {
				t.Fatalf("outcome = %s (reason %q)", outcome.Outcome, outcome.Reason)
			}
			if len(outcome.NextActions) == 0 {
				t.Fatal("a missing criterion should say what to do next time")
			}
		})
	}
}

func TestACriterionTheSessionNeverMadeRoomForIsNotAssessable(t *testing.T) {
	cases := map[string]progression.SessionTranscript{
		// Nobody invited questions and none were asked.
		"questions": {ClosingReached: true, Utterances: []progression.Utterance{
			spoke(1, "interviewer", "Tell me about a project.", 0, 2_000),
			spoke(2, "candidate", "I built the billing service and it now handles every invoice we send.", 3_000, 20_000),
		}},
		// The interview broke before anybody could close it.
		"closing": {ClosingReached: false, Utterances: []progression.Utterance{
			spoke(1, "interviewer", "Tell me about a project.", 0, 2_000),
			spoke(2, "candidate", "I built the billing service.", 3_000, 6_000),
		}},
		// No answer long enough to have a structure, trade-offs or evidence.
		"answer-structure": {ClosingReached: true, Utterances: []progression.Utterance{
			spoke(1, "interviewer", "Ready?", 0, 1_000),
			spoke(2, "candidate", "Yes.", 2_000, 2_500),
		}},
		"trade-offs": {ClosingReached: true, Utterances: []progression.Utterance{
			spoke(1, "interviewer", "Ready?", 0, 1_000),
			spoke(2, "candidate", "Yes.", 2_000, 2_500),
		}},
		"evidence": {ClosingReached: true, Utterances: []progression.Utterance{
			spoke(1, "interviewer", "Ready?", 0, 1_000),
			spoke(2, "candidate", "Yes.", 2_000, 2_500),
		}},
		// The candidate never spoke at all.
		"greeting":     {ClosingReached: true, Utterances: []progression.Utterance{spoke(1, "interviewer", "Hello?", 0, 1_000)}},
		"introduction": {ClosingReached: true, Utterances: []progression.Utterance{spoke(1, "interviewer", "Hello?", 0, 1_000)}},
		"conciseness":  {ClosingReached: true, Utterances: []progression.Utterance{spoke(1, "interviewer", "Hello?", 0, 1_000)}},
	}
	for id, transcript := range cases {
		t.Run(id, func(t *testing.T) {
			outcome := judged(t, id, transcript)
			if outcome.Outcome != progression.RequirementNotAssessable || outcome.Reason != progression.NoFairOpportunity {
				t.Fatalf("outcome = %s, reason %q; a session that made no room is not a low result", outcome.Outcome, outcome.Reason)
			}
			if outcome.Score() != nil {
				t.Fatal("not assessable must score as nothing, never zero")
			}
		})
	}
}

func TestASpontaneousQuestionCountsWithoutAnInvitation(t *testing.T) {
	transcript := progression.SessionTranscript{ClosingReached: true, Utterances: []progression.Utterance{
		spoke(1, "interviewer", "Tell me about a project.", 0, 2_000),
		spoke(2, "candidate", "Before I do, what does the team work on day to day?", 3_000, 6_000),
	}}
	if outcome := judged(t, "questions", transcript); outcome.Outcome != progression.RequirementAchieved {
		t.Fatalf("outcome = %s", outcome.Outcome)
	}
}

func TestOneAnswerSpreadAcrossSegmentsIsOneAnswer(t *testing.T) {
	// The sealed transcript holds recognition segments. An answer split in
	// three is still one answer, so its length is the whole of it and its
	// first sentence is the first segment's.
	transcript := progression.SessionTranscript{ClosingReached: true, Utterances: []progression.Utterance{
		spoke(1, "interviewer", "Tell me about yourself.", 0, 2_000),
		spoke(2, "candidate", "I lead the data platform team.", 3_000, 50_000),
		spoke(3, "candidate", "We run the warehouse and the streaming jobs that feed it.", 50_000, 100_000),
		spoke(4, "candidate", "Most of my time goes on reliability and cost.", 100_000, 160_000),
	}}
	if outcome := judged(t, "conciseness", transcript); outcome.Outcome != progression.RequirementNotDemonstrated {
		t.Fatalf("a 157-second answer split in three was judged concise: %s", outcome.Outcome)
	}
}

func TestARequirementNeedsAChanceAtEveryCriterion(t *testing.T) {
	// A requirement is judged on all of its criteria together. If the session
	// made no room for one of them, the requirement as a whole was not given a
	// fair chance, and a partial result would blame the candidate for the gap.
	requirement := progression.PersonalRequirement{ID: "req", Intent: "greet and ask", Version: 3,
		Criteria: []progression.Criterion{
			{ID: "greeting", Statement: "Greet."},
			{ID: "questions", Statement: "Ask."},
		}}
	transcript := progression.SessionTranscript{ClosingReached: true, Utterances: []progression.Utterance{
		spoke(1, "interviewer", "Tell me about a project.", 0, 2_000),
		spoke(2, "candidate", "Hello. I built the billing service.", 3_000, 6_000),
	}}

	outcome := progression.JudgeSession(requirement, transcript, time.Now())
	if outcome.Outcome != progression.RequirementNotAssessable {
		t.Fatalf("outcome = %s", outcome.Outcome)
	}
	if outcome.CriterionVersion != 3 {
		t.Fatalf("the outcome must name the pinned version, got %d", outcome.CriterionVersion)
	}
}

func TestAnUnknownCriterionIsNotAssessable(t *testing.T) {
	// A criterion this judge has no rule for was pinned by a newer catalogue.
	// Not knowing how to look is not the candidate failing to show it.
	outcome := judged(t, "something-new", interview())
	if outcome.Outcome != progression.RequirementNotAssessable {
		t.Fatalf("outcome = %s", outcome.Outcome)
	}
}
