package evaluation_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// coaching-1, and now coaching-2: PRC-02's deterministic floor. Every statement carries the
// exact quote it is about, the rewrite is assembled ONLY from the
// candidate's own sentences plus visibly bracketed questions, and a turn
// with nothing useful to say gets nothing - never filler.

func coachingInput() evaluation.SealedInput {
	return evaluation.SealedInput{
		SessionID: "ses-1",
		Competencies: []evaluation.Competency{
			{ID: "systems-design", Name: "Systems design"},
		},
		Turns: []evaluation.Turn{
			{
				Sequence: 3, Speaker: "candidate",
				Text:    "I redesigned the checkout systems design. Latency dropped 40 percent.",
				StartMs: 5000, EndMs: 20000,
			},
			{
				Sequence: 5, Speaker: "candidate",
				Text:    "I am usually good at systems design tradeoffs.",
				StartMs: 30000, EndMs: 40000,
			},
		},
	}
}

func coachingSpans() []evaluation.StoredSpan {
	return []evaluation.StoredSpan{
		{ID: "sp-1", Span: evaluation.Span{
			CompetencyID: "systems-design", Kind: "supporting", SegmentSequence: 3,
			Quote:     "I redesigned the checkout systems design. Latency dropped 40 percent.",
			CharStart: 0, CharEnd: 70, StartMs: 5000, EndMs: 20000,
			ExtractionVersion: "evidence-1",
		}},
		{ID: "sp-2", Span: evaluation.Span{
			CompetencyID: "systems-design", Kind: "claim_unverified", SegmentSequence: 5,
			Quote:     "I am usually good at systems design tradeoffs.",
			CharStart: 0, CharEnd: 46, StartMs: 30000, EndMs: 40000,
			ExtractionVersion: "evidence-1",
		}},
	}
}

func TestEveryCoachingStatementCarriesItsQuote(t *testing.T) {
	review := evaluation.Coach(coachingInput(), coachingSpans())

	if len(review.Answers) != 2 {
		t.Fatalf("answers = %d, want one per evidenced candidate turn", len(review.Answers))
	}
	for _, answer := range review.Answers {
		for _, point := range append(answer.Strengths, answer.Gaps...) {
			if point.Quote == "" {
				t.Fatalf("a coaching statement with no quote: %+v", point)
			}
			turn := turnBySequence(t, coachingInput(), answer.Sequence)
			if !strings.Contains(turn.Text, point.Quote) {
				t.Fatalf("the quote is not in the turn: %q", point.Quote)
			}
		}
	}
}

func TestTheRewriteNeverAddsAFact(t *testing.T) {
	review := evaluation.Coach(coachingInput(), coachingSpans())

	claim := answerBySequence(t, review, 5)
	if len(claim.Rewrite) == 0 {
		t.Fatal("an unverified claim earns a rewrite: the claim plus the question that would ground it")
	}
	turn := turnBySequence(t, coachingInput(), 5)
	sawPlaceholder := false
	for _, part := range claim.Rewrite {
		switch part.Kind {
		case "quote":
			if !strings.Contains(turn.Text, part.Text) {
				t.Fatalf("the rewrite contains words the candidate never said: %q", part.Text)
			}
		case "placeholder":
			sawPlaceholder = true
			if !strings.HasPrefix(part.Text, "[") || !strings.HasSuffix(part.Text, "]") {
				t.Fatalf("a placeholder must be visibly bracketed: %q", part.Text)
			}
			if !strings.Contains(part.Text, "?") {
				t.Fatalf("missing information is a question, never an invented fact: %q", part.Text)
			}
		default:
			t.Fatalf("unknown rewrite part kind %q", part.Kind)
		}
	}
	if !sawPlaceholder {
		t.Fatal("the missing outcome must appear as a placeholder question")
	}
}

func TestAStrongAnswerGetsNoFillerRewrite(t *testing.T) {
	review := evaluation.Coach(coachingInput(), coachingSpans())

	strong := answerBySequence(t, review, 3)
	if len(strong.Rewrite) != 0 {
		t.Fatalf("a supported answer with no gaps got a rewrite: %+v", strong.Rewrite)
	}
	if len(strong.Strengths) == 0 {
		t.Fatal("the supported answer's strength went unstated")
	}
}

func TestCoachingIsDeterministic(t *testing.T) {
	first := evaluation.Coach(coachingInput(), coachingSpans())
	second := evaluation.Coach(coachingInput(), coachingSpans())
	if !reflect.DeepEqual(first, second) {
		t.Fatal("two runs over the same session disagree")
	}
}

func TestTheCoachingGateRefusesInventedWords(t *testing.T) {
	// The gate is what outlives coaching-1: when a model writes the
	// rewrite, this is what still holds it to the candidate's own words.
	input := coachingInput()
	honest := evaluation.Coach(input, coachingSpans())
	if err := evaluation.ValidateCoaching(input, honest); err != nil {
		t.Fatalf("honest coaching refused: %v", err)
	}

	cases := map[string]func(review *evaluation.Review){
		"a rewrite sentence the candidate never said": func(review *evaluation.Review) {
			review.Answers[0].Rewrite = []evaluation.RewritePart{
				{Kind: "quote", Text: "I single-handedly saved the company."},
			}
		},
		"a fact smuggled into a placeholder": func(review *evaluation.Review) {
			review.Answers[1].Rewrite = append(review.Answers[1].Rewrite,
				evaluation.RewritePart{Kind: "placeholder", Text: "[The project saved 2 million dollars]"})
		},
		"a statement quoting words not in its turn": func(review *evaluation.Review) {
			review.Answers[0].Strengths[0].Quote = "something else entirely"
		},
	}
	for name, corrupt := range cases {
		t.Run(name, func(t *testing.T) {
			tampered := evaluation.Coach(input, coachingSpans())
			corrupt(&tampered)
			if err := evaluation.ValidateCoaching(input, tampered); !errors.Is(err, evaluation.ErrCoachingUnpreserving) {
				t.Fatalf("%s = %v, want ErrCoachingUnpreserving", name, err)
			}
		})
	}
}

func turnBySequence(t *testing.T, input evaluation.SealedInput, sequence int) evaluation.Turn {
	t.Helper()
	for _, turn := range input.Turns {
		if turn.Sequence == sequence {
			return turn
		}
	}
	t.Fatalf("no turn %d", sequence)
	return evaluation.Turn{}
}

func answerBySequence(t *testing.T, review evaluation.Review, sequence int) evaluation.AnswerCoaching {
	t.Helper()
	for _, answer := range review.Answers {
		if answer.Sequence == sequence {
			return answer
		}
	}
	t.Fatalf("no answer for turn %d", sequence)
	return evaluation.AnswerCoaching{}
}

// coaching-2: a statement says only what the span and its competency
// support. coaching-1 told every supporting span it was "a concrete,
// measured outcome" and every gap that it was named "honestly", whatever the
// words were. Evidence extraction decides a span's kind, and a model-backed
// extractor can call a sentence supporting with no outcome in it at all, so
// the kind alone justifies neither claim. The statement now names the
// competency the span was read against, says it was read that way rather
// than that it is so, and mentions a figure only when the quote has one.

func spanOf(kind, quote string) evaluation.StoredSpan {
	return evaluation.StoredSpan{ID: "sp", Span: evaluation.Span{
		CompetencyID: "systems-design", Kind: kind, SegmentSequence: 7, Quote: quote,
		CharStart: 0, CharEnd: len(quote), ExtractionVersion: "evidence-model-1",
	}}
}

func coachOne(t *testing.T, kind, quote string) evaluation.AnswerCoaching {
	t.Helper()
	input := coachingInput()
	input.Turns = append(input.Turns, evaluation.Turn{Sequence: 7, Speaker: "candidate", Text: quote})
	return answerBySequence(t, evaluation.Coach(input, []evaluation.StoredSpan{spanOf(kind, quote)}), 7)
}

func TestASupportingSpanWithNoFigureIsNotCalledMeasured(t *testing.T) {
	answer := coachOne(t, "supporting", "I worked closely with the platform team on the queue design.")

	statement := answer.Strengths[0].Statement
	if strings.Contains(strings.ToLower(statement), "measured") {
		t.Fatalf("a span with no figure was told it was measured: %q", statement)
	}
	if !strings.Contains(statement, "Systems design") {
		t.Fatalf("the statement does not say what it was evidence of: %q", statement)
	}
}

func TestAFigureIsMentionedOnlyWhenTheQuoteHasOne(t *testing.T) {
	with := coachOne(t, "supporting", "Latency dropped 40 percent after the change.")
	without := coachOne(t, "supporting", "The change made the checkout faster.")

	if !strings.Contains(with.Strengths[0].Statement, "figure") {
		t.Fatalf("a quoted figure went unremarked: %q", with.Strengths[0].Statement)
	}
	if strings.Contains(without.Strengths[0].Statement, "includes a specific figure") {
		t.Fatalf("a figure was claimed for a quote with none: %q", without.Strengths[0].Statement)
	}
}

func TestAGapIsDescribedWithoutJudgingTheCandidate(t *testing.T) {
	answer := coachOne(t, "gap", "I have not worked on distributed systems at that scale.")

	statement := strings.ToLower(answer.Gaps[0].Statement)
	for _, judgement := range []string{"honest", "admit"} {
		if strings.Contains(statement, judgement) {
			t.Fatalf("the gap statement characterises the candidate (%q): %q", judgement, statement)
		}
	}
	if !strings.Contains(answer.Gaps[0].Statement, "Systems design") {
		t.Fatalf("the gap does not say which competency it is about: %q", answer.Gaps[0].Statement)
	}
}

func TestEveryStatementSaysItIsAReadingNotAVerdict(t *testing.T) {
	for _, kind := range []string{"supporting", "claim_unverified", "gap", "contradictory"} {
		answer := coachOne(t, kind, "I led the migration of the billing service.")
		for _, point := range append(answer.Strengths, answer.Gaps...) {
			if !strings.Contains(point.Statement, "was read as") {
				t.Fatalf("%s: the statement presents the extractor's reading as fact: %q", kind, point.Statement)
			}
		}
	}
}

func TestAnUnmeasuredStrengthDoesNotExcuseAMissingOutcome(t *testing.T) {
	// coaching-1 skipped the outcome question whenever the answer had any
	// supporting span, on the assumption that supporting meant measured.
	quote := "I worked with the team on it. I am good at systems design tradeoffs."
	input := coachingInput()
	input.Turns = append(input.Turns, evaluation.Turn{Sequence: 7, Speaker: "candidate", Text: quote})
	review := evaluation.Coach(input, []evaluation.StoredSpan{
		spanOf("supporting", "I worked with the team on it."),
		spanOf("claim_unverified", "I am good at systems design tradeoffs."),
	})

	answer := answerBySequence(t, review, 7)
	asked := false
	for _, part := range answer.Rewrite {
		if part.Kind == "placeholder" && strings.Contains(part.Text, "What changed as a result?") {
			asked = true
		}
	}
	if !asked {
		t.Fatalf("no outcome was asked for, though nothing in the answer measured one: %+v", answer.Rewrite)
	}
	if err := evaluation.ValidateCoaching(input, review); err != nil {
		t.Fatalf("the review fails its own gate: %v", err)
	}
}

func TestTheReviewNamesTheCoachThatWroteIt(t *testing.T) {
	if review := evaluation.Coach(coachingInput(), coachingSpans()); review.CoachingVersion != "coaching-2" {
		t.Fatalf("coaching version = %q; the wording changed, so the name must", review.CoachingVersion)
	}
}
