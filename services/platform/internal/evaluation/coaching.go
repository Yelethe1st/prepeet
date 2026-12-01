package evaluation

// Coaching: PRC-02's deterministic floor, coaching-2.
//
// Coaching is derived, never stored: a pure function of the sealed input
// and the stored evidence, so it re-derives identically forever and a
// better coach replaces it behind the same shape. The rules are the
// spec's, made structural: every statement carries the exact quote it is
// about, and a rewrite is assembled ONLY from the candidate's own
// sentences plus visibly bracketed questions - the floor cannot invent a
// fact because it has no vocabulary to invent one with. ValidateCoaching
// is the gate that outlives the floor: when a model writes the rewrite,
// the same arithmetic holds it to the candidate's words.
//
// coaching-2 says only what the span and its competency support. coaching-1
// told every supporting span it was "a concrete, measured outcome" and every
// gap that it was named "honestly", whatever the words were. A span's kind is
// the extractor's reading, and a model-backed extractor can call a sentence
// supporting with no outcome in it, so the kind alone justifies neither
// claim. Each statement now names the competency it was read against, says
// it was read that way rather than that it is so, and mentions a figure only
// when the quote contains one.

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// CoachingVersion names this derivation on every review.
const CoachingVersion = "coaching-2"

// Review is one session's coaching, answer by answer.
type Review struct {
	SessionID       string           `json:"session_id"`
	CoachingVersion string           `json:"coaching_version"`
	Answers         []AnswerCoaching `json:"answers"`
}

// AnswerCoaching is one evidenced candidate turn's coaching.
type AnswerCoaching struct {
	Sequence  int             `json:"sequence"`
	Strengths []CoachingPoint `json:"strengths"`
	Gaps      []CoachingPoint `json:"gaps"`
	// Rewrite is empty when there is nothing useful to change: a strong
	// answer earns silence, never filler.
	Rewrite []RewritePart `json:"rewrite"`
	// RewriteSource says who arranged the rewrite: this floor, or a model
	// whose arrangement passed ValidateCoaching for this answer.
	RewriteSource string `json:"rewrite_source"`
}

// Who arranged an answer's rewrite.
const (
	RewriteByFloor = "floor"
	RewriteByModel = "model"
)

// CoachingPoint is one statement about one exact quote.
type CoachingPoint struct {
	Statement string `json:"statement"`
	Quote     string `json:"quote"`
}

// RewritePart is one piece of a suggested answer: the candidate's own
// words, or a bracketed question standing where information is missing.
type RewritePart struct {
	Kind string `json:"kind"` // quote | placeholder
	Text string `json:"text"`
}

// The floor's placeholder questions. Questions on purpose: missing
// information is something to ask, never something to invent.
const (
	askOutcome   = "[What changed as a result? Add the number, the time saved, or what the outcome was.]"
	askGrounding = "[Which project or moment shows this? Name it, and what happened.]"
)

// Coach derives coaching-2 for every candidate turn that produced
// evidence. Turns without evidence get nothing: coaching that traces to
// nothing said would be the filler this feature exists to refuse.
func Coach(input SealedInput, spans []StoredSpan) Review {
	bySequence := map[int][]StoredSpan{}
	for _, span := range spans {
		bySequence[span.SegmentSequence] = append(bySequence[span.SegmentSequence], span)
	}
	turns := map[int]Turn{}
	for _, turn := range input.Turns {
		turns[turn.Sequence] = turn
	}
	names := map[string]string{}
	for _, competency := range input.Competencies {
		names[competency.ID] = competency.Name
	}

	sequences := make([]int, 0, len(bySequence))
	for sequence := range bySequence {
		sequences = append(sequences, sequence)
	}
	sort.Ints(sequences)

	answers := make([]AnswerCoaching, 0, len(sequences))
	for _, sequence := range sequences {
		turn, present := turns[sequence]
		if !present || turn.Speaker != "candidate" {
			continue
		}
		answer := AnswerCoaching{
			Sequence:      sequence,
			Strengths:     []CoachingPoint{},
			Gaps:          []CoachingPoint{},
			Rewrite:       []RewritePart{},
			RewriteSource: RewriteByFloor,
		}
		needsOutcome, needsGrounding, measured := false, false, false
		for _, span := range bySequence[sequence] {
			competency := names[span.CompetencyID]
			if competency == "" {
				competency = span.CompetencyID
			}
			figure := quotesAFigure(span.Quote)
			switch span.Kind {
			case "supporting":
				statement := fmt.Sprintf("This was read as evidence of %s.", competency)
				if figure {
					statement += " It includes a specific figure; keep it when you tell this again."
					measured = true
				} else {
					statement += " If there was a result you could put a number or an outcome on, say it."
				}
				answer.Strengths = append(answer.Strengths, CoachingPoint{Statement: statement, Quote: span.Quote})
			case "claim_unverified":
				answer.Gaps = append(answer.Gaps, CoachingPoint{
					Statement: fmt.Sprintf("This was read as a claim about %s with no example a listener could check. Ground it in one specific moment.", competency),
					Quote:     span.Quote,
				})
				answer.Rewrite = append(answer.Rewrite, RewritePart{Kind: "quote", Text: span.Quote})
				needsGrounding = true
			case "gap":
				answer.Gaps = append(answer.Gaps, CoachingPoint{
					Statement: fmt.Sprintf("This was read as where your experience of %s runs out. Decide in advance which nearby example you would offer.", competency),
					Quote:     span.Quote,
				})
			case "contradictory":
				answer.Gaps = append(answer.Gaps, CoachingPoint{
					Statement: fmt.Sprintf("This was read as conflicting with something you said elsewhere about %s. Settle which version is precise before the next interview.", competency),
					Quote:     span.Quote,
				})
			}
		}
		// An answer that made claims without a single quoted figure is
		// missing its ending; the rewrite asks for it rather than writing
		// one. A supporting span with no figure in it does not count:
		// supporting is the extractor's reading, not a measurement.
		if needsGrounding && !measured {
			needsOutcome = true
		}
		if needsGrounding {
			answer.Rewrite = append(answer.Rewrite, RewritePart{Kind: "placeholder", Text: askGrounding})
		}
		if needsOutcome {
			answer.Rewrite = append(answer.Rewrite, RewritePart{Kind: "placeholder", Text: askOutcome})
		}
		answers = append(answers, answer)
	}
	return Review{SessionID: input.SessionID, CoachingVersion: CoachingVersion, Answers: answers}
}

// quotesAFigure reports whether a quote states a number, which is the only
// thing that licenses calling it measured.
func quotesAFigure(quote string) bool {
	return strings.ContainsAny(quote, "0123456789") ||
		strings.Contains(strings.ToLower(quote), "percent")
}

// ErrCoachingUnpreserving refuses coaching that does not trace to the
// candidate's own words.
var ErrCoachingUnpreserving = errors.New(
	"evaluation: COACHING_UNPRESERVING: a coaching statement does not trace to what was said")

// ValidateCoaching holds a review to the sealed input: every statement's
// quote and every rewrite quote-part must be an exact substring of its own
// turn, and a placeholder must be a bracketed question with no digits - a
// number inside a placeholder is a fact wearing brackets. One violation
// refuses the whole review.
func ValidateCoaching(input SealedInput, review Review) error {
	turns := map[int]Turn{}
	for _, turn := range input.Turns {
		turns[turn.Sequence] = turn
	}
	for _, answer := range review.Answers {
		turn, present := turns[answer.Sequence]
		if !present || turn.Speaker != "candidate" {
			return fmt.Errorf("%w: answer %d coaches a turn that is not the candidate's", ErrCoachingUnpreserving, answer.Sequence)
		}
		for _, point := range append(append([]CoachingPoint{}, answer.Strengths...), answer.Gaps...) {
			if point.Quote == "" || !strings.Contains(turn.Text, point.Quote) {
				return fmt.Errorf("%w: answer %d quotes words not in its turn", ErrCoachingUnpreserving, answer.Sequence)
			}
		}
		quoted := false
		for _, part := range answer.Rewrite {
			switch part.Kind {
			case "quote":
				quoted = true
				// Empty is a substring of everything, so it would pass the
				// containment test while saying nothing of the candidate's.
				if strings.TrimSpace(part.Text) == "" || !strings.Contains(turn.Text, part.Text) {
					return fmt.Errorf("%w: answer %d's rewrite contains words the candidate never said", ErrCoachingUnpreserving, answer.Sequence)
				}
			case "placeholder":
				if !strings.HasPrefix(part.Text, "[") || !strings.HasSuffix(part.Text, "]") ||
					!strings.Contains(part.Text, "?") || strings.ContainsAny(part.Text, "0123456789") {
					return fmt.Errorf("%w: answer %d's placeholder is not a bracketed question", ErrCoachingUnpreserving, answer.Sequence)
				}
			default:
				return fmt.Errorf("%w: answer %d has a rewrite part of unknown kind %q", ErrCoachingUnpreserving, answer.Sequence, part.Kind)
			}
		}
		// A rewrite of nothing but questions is not the candidate's answer
		// rearranged; it is a questionnaire wearing its name.
		if len(answer.Rewrite) > 0 && !quoted {
			return fmt.Errorf("%w: answer %d's rewrite has none of the candidate's words", ErrCoachingUnpreserving, answer.Sequence)
		}
	}
	return nil
}
