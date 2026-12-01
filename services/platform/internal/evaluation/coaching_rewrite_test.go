package evaluation_test

import (
	"reflect"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// A model's rewrite, held to the candidate's words answer by answer.
//
// The floor's gate, ValidateCoaching, is the one that decides. A model
// rewrite that passes it replaces the floor's for that answer; one that does
// not leaves the floor's standing for that answer alone, because one invented
// word in one answer is no reason to take a good rewrite of another away.

func floorReview() evaluation.Review {
	return evaluation.Coach(coachingInput(), coachingSpans())
}

func TestEveryFloorRewriteSaysItIsTheFloors(t *testing.T) {
	for _, answer := range floorReview().Answers {
		if answer.RewriteSource != evaluation.RewriteByFloor {
			t.Fatalf("answer %d: source = %q", answer.Sequence, answer.RewriteSource)
		}
	}
}

func TestAModelRewriteInTheCandidatesWordsReplacesTheFloors(t *testing.T) {
	model := []evaluation.RewrittenAnswer{{Sequence: 5, Rewrite: []evaluation.RewritePart{
		{Kind: "placeholder", Text: "[Which decision shows this?]"},
		{Kind: "quote", Text: "good at systems design tradeoffs"},
	}}}
	review := evaluation.ApplyRewrite(coachingInput(), floorReview(), model)

	answer := review.Answers[1]
	if answer.RewriteSource != evaluation.RewriteByModel ||
		!reflect.DeepEqual(answer.Rewrite, model[0].Rewrite) {
		t.Fatalf("the model's rewrite should stand: %+v", answer)
	}
	if len(answer.Gaps) == 0 {
		t.Fatal("the statements are the floor's and must be untouched")
	}
	if err := evaluation.ValidateCoaching(coachingInput(), review); err != nil {
		t.Fatalf("the merged review must pass the gate: %v", err)
	}
	if review.Answers[0].RewriteSource != evaluation.RewriteByFloor {
		t.Fatal("an answer the model did not rewrite keeps the floor's")
	}
}

func TestAnInventedWordKeepsTheFloorForThatAnswerOnly(t *testing.T) {
	floor := floorReview()
	model := []evaluation.RewrittenAnswer{
		{Sequence: 3, Rewrite: []evaluation.RewritePart{
			{Kind: "quote", Text: "Latency dropped 40 percent."},
		}},
		{Sequence: 5, Rewrite: []evaluation.RewritePart{
			{Kind: "quote", Text: "I am usually good at Kafka."},
		}},
	}
	review := evaluation.ApplyRewrite(coachingInput(), floor, model)

	if review.Answers[0].RewriteSource != evaluation.RewriteByModel {
		t.Fatal("the honest rewrite of another answer should stand")
	}
	if review.Answers[1].RewriteSource != evaluation.RewriteByFloor ||
		!reflect.DeepEqual(review.Answers[1].Rewrite, floor.Answers[1].Rewrite) {
		t.Fatalf("an invented word should leave the floor's rewrite: %+v", review.Answers[1])
	}
}

func TestAnEmptyModelRewriteIsAJudgementThatNothingShouldChange(t *testing.T) {
	model := []evaluation.RewrittenAnswer{{Sequence: 5, Rewrite: []evaluation.RewritePart{}}}
	review := evaluation.ApplyRewrite(coachingInput(), floorReview(), model)
	if review.Answers[1].RewriteSource != evaluation.RewriteByModel || len(review.Answers[1].Rewrite) != 0 {
		t.Fatalf("silence for a clear answer is an answer: %+v", review.Answers[1])
	}
}

func TestARewriteOfATurnThatWasNotCoachedIsIgnored(t *testing.T) {
	model := []evaluation.RewrittenAnswer{{Sequence: 9, Rewrite: []evaluation.RewritePart{
		{Kind: "quote", Text: "anything"},
	}}}
	review := evaluation.ApplyRewrite(coachingInput(), floorReview(), model)
	if len(review.Answers) != 2 {
		t.Fatalf("a rewrite cannot add an answer: %d", len(review.Answers))
	}
	for _, answer := range review.Answers {
		if answer.RewriteSource != evaluation.RewriteByFloor {
			t.Fatalf("nothing should have changed: %+v", answer)
		}
	}
}

func TestTheGateRefusesAnEmptyQuoteAndARewriteOfOnlyQuestions(t *testing.T) {
	for name, rewrite := range map[string][]evaluation.RewritePart{
		"empty quote":    {{Kind: "quote", Text: ""}},
		"only questions": {{Kind: "placeholder", Text: "[What happened?]"}},
	} {
		review := floorReview()
		review.Answers[1].Rewrite = rewrite
		if err := evaluation.ValidateCoaching(coachingInput(), review); err == nil {
			t.Fatalf("%s: the gate let it through", name)
		}
	}
}

func TestARewriteDocumentDecodes(t *testing.T) {
	answers, err := evaluation.DecodeRewrite([]byte(`{"schema_version":"coaching-rewrite-1",
		"answers":[{"sequence":5,"rewrite":[{"kind":"quote","text":"good at"}]}]}`))
	if err != nil || len(answers) != 1 || answers[0].Sequence != 5 || answers[0].Rewrite[0].Text != "good at" {
		t.Fatalf("answers = %+v, err = %v", answers, err)
	}
	for name, body := range map[string]string{
		"empty":          `{}`,
		"nothing at all": ``,
	} {
		answers, err := evaluation.DecodeRewrite([]byte(body))
		if err != nil || len(answers) != 0 {
			t.Fatalf("%s: no rewrite is no answers, got %+v %v", name, answers, err)
		}
	}
	if _, err := evaluation.DecodeRewrite([]byte(`{"schema_version":"coaching-rewrite-9","answers":[]}`)); err == nil {
		t.Fatal("a schema this code does not know must not be read as if it did")
	}
	if _, err := evaluation.DecodeRewrite([]byte(`not json`)); err == nil {
		t.Fatal("bytes that are not a document must be refused")
	}
}
