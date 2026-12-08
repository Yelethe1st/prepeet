package progression_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// Whether the candidate asked a question. Recognition usually punctuates
// questions, so a question mark settles it. But a recognizer can return a
// segment with no sentence punctuation at all, and then the first word is
// the only evidence: an unpunctuated "how does the team decide" is a
// question, and an unpunctuated "i think you covered it" is not. Once a
// segment is punctuated and has no question mark, it was heard as a
// statement, whatever word it opens with.

func invitedThenAnswered(answer string) progression.SessionTranscript {
	return progression.SessionTranscript{ClosingReached: true, Utterances: []progression.Utterance{
		spoke(1, "interviewer", "Do you have any questions for me?", 0, 2_000),
		spoke(2, "candidate", answer, 3_000, 6_000),
	}}
}

func TestAnUnpunctuatedAnswerIsReadByItsFirstWord(t *testing.T) {
	for answer, want := range map[string]string{
		"how does the team decide what to build next":   progression.RequirementAchieved,
		"Could you say more about the on call rotation": progression.RequirementAchieved,
		"is the role remote":                            progression.RequirementAchieved,
		"i think you covered everything thanks":         progression.RequirementNotDemonstrated,
		"no that is all from me":                        progression.RequirementNotDemonstrated,
		// Nothing a word could be read from.
		"40 50": progression.RequirementNotDemonstrated,
	} {
		t.Run(answer, func(t *testing.T) {
			if got := judged(t, "questions", invitedThenAnswered(answer)).Outcome; got != want {
				t.Fatalf("%q judged %s, want %s", answer, got, want)
			}
		})
	}
}

func TestAPunctuatedStatementIsNotAQuestionWhateverItOpensWith(t *testing.T) {
	for _, answer := range []string{
		"Is that it. I am happy with what we covered.",
		"What a great conversation!",
	} {
		t.Run(answer, func(t *testing.T) {
			if got := judged(t, "questions", invitedThenAnswered(answer)).Outcome; got != progression.RequirementNotDemonstrated {
				t.Fatalf("%q judged %s, want not demonstrated", answer, got)
			}
		})
	}
}
