package progression

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

// requirements-judge-1: the deterministic floor that reads a session for the
// catalogue's criteria (PRG-06).
//
// Each criterion answers two questions separately, because Judge needs them
// apart: did this session give a fair chance to show it, and does the
// transcript show it. "We never asked" and "they did not" leave the same
// silence and mean opposite things, so a criterion the session never made
// room for is not assessable rather than missing.
//
// These are rules over words and timings, stated here so a candidate's
// result can be explained by pointing at a sentence. They are a floor, the
// way evidence-1 and coaching-2 are: a model reading would replace them
// behind the same two answers, and would have to be at least this honest
// about opportunity. A criterion this judge has no rule for is never
// guessed at; the requirement is reported not assessable.

// JudgeVersion names this reading of a session.
const JudgeVersion = "requirements-judge-1"

// Utterance is one stretch of the sealed transcript.
type Utterance struct {
	Sequence int
	Speaker  string
	Text     string
	StartMS  int
	EndMS    int
}

// SessionTranscript is what a session said, and how it ended.
type SessionTranscript struct {
	Utterances []Utterance
	// ClosingReached is whether the interview reached an ordinary end, the
	// only place a closing could have fitted. An interview that broke, ran
	// out of time or was abandoned gave nobody a chance to close it.
	ClosingReached bool
}

// The thresholds the rules use, named so a result can be explained.
const (
	// substantialWords is how long an answer has to be before it can be
	// asked to have a structure, a trade-off or an example.
	substantialWords = 20
	// headlineWords is the longest first sentence that still reads as a
	// point made before the detail.
	headlineWords = 20
	// conciseMS is the longest answer this judge reads as concise.
	conciseMS = 120_000
	// introductionMS is how long an introduction may run.
	introductionMS = 60_000
	// greetingWords is how far into the first answer a greeting may sit.
	greetingWords = 12
)

// answer is one candidate turn as a listener hears it: consecutive
// candidate stretches joined, because the sealed transcript holds
// recognition segments and an answer split in three is still one answer.
type answer struct {
	sequence int
	text     string
	startMS  int
	endMS    int
}

func (a answer) words() int       { return len(strings.Fields(a.text)) }
func (a answer) durationMS() int  { return a.endMS - a.startMS }
func (a answer) evidence() string { return fmt.Sprintf("turn:%d", a.sequence) }

func answersOf(transcript SessionTranscript) []answer {
	var answers []answer
	previousCandidate := false
	for _, utterance := range transcript.Utterances {
		if utterance.Speaker != "candidate" {
			previousCandidate = false
			continue
		}
		text := strings.TrimSpace(utterance.Text)
		if text == "" {
			continue
		}
		if previousCandidate && len(answers) > 0 {
			last := &answers[len(answers)-1]
			last.text += " " + text
			last.endMS = utterance.EndMS
			continue
		}
		answers = append(answers, answer{
			sequence: utterance.Sequence, text: text,
			startMS: utterance.StartMS, endMS: utterance.EndMS,
		})
		previousCandidate = true
	}
	return answers
}

// JudgeSession answers what one session says about one pinned requirement.
//
// The requirement had a fair chance only if every one of its criteria did:
// a partial result for a requirement half of which the session never made
// room for would blame the candidate for the gap.
func JudgeSession(requirement PersonalRequirement, transcript SessionTranscript, at time.Time) RequirementOutcome {
	answers := answersOf(transcript)
	opportunity := len(requirement.Criteria) > 0
	findings := make([]CriterionFinding, 0, len(requirement.Criteria))
	for _, criterion := range requirement.Criteria {
		finding, chance := observe(criterion.ID, transcript, answers)
		if !chance {
			opportunity = false
		}
		findings = append(findings, finding)
	}
	return Judge(requirement, findings, opportunity, at)
}

// observe reads one criterion: what was found, and whether there was a
// chance to find it.
func observe(criterionID string, transcript SessionTranscript, answers []answer) (CriterionFinding, bool) {
	finding := CriterionFinding{CriterionID: criterionID}
	shown := func(evidence ...answer) (CriterionFinding, bool) {
		finding.Demonstrated = true
		for _, one := range evidence {
			finding.Evidence = append(finding.Evidence, one.evidence())
		}
		return finding, true
	}
	substantial := make([]answer, 0, len(answers))
	for _, one := range answers {
		if one.words() >= substantialWords {
			substantial = append(substantial, one)
		}
	}

	switch criterionID {
	case "greeting":
		if len(answers) == 0 {
			return finding, false
		}
		first := answers[0]
		opening := strings.Join(firstWords(first.text, greetingWords), " ")
		if mentionsAny(opening, greetingCues) || hasWord(opening, "hi") || hasWord(opening, "hey") {
			return shown(first)
		}
		return finding, true

	case "introduction":
		if len(answers) == 0 {
			return finding, false
		}
		for _, one := range answers[:min(2, len(answers))] {
			if mentionsAny(one.text, introductionCues) && one.durationMS() <= introductionMS {
				return shown(one)
			}
		}
		return finding, true

	case "answer-structure":
		if len(substantial) == 0 {
			return finding, false
		}
		var headed []answer
		for _, one := range substantial {
			if leadsWithAPoint(one.text) {
				headed = append(headed, one)
			}
		}
		if len(headed)*2 >= len(substantial) {
			return shown(headed...)
		}
		return finding, true

	case "trade-offs":
		if len(substantial) == 0 {
			return finding, false
		}
		for _, one := range substantial {
			if mentionsAny(one.text, tradeOffCues) {
				return shown(one)
			}
		}
		return finding, true

	case "evidence":
		if len(substantial) == 0 {
			return finding, false
		}
		for _, one := range substantial {
			if mentionsAny(one.text, exampleCues) && (statesAFigure(one.text) || mentionsAny(one.text, resultCues)) {
				return shown(one)
			}
		}
		return finding, true

	case "questions":
		var asked []answer
		for _, one := range answers {
			if asksAQuestion(one.text) {
				asked = append(asked, one)
			}
		}
		if len(asked) > 0 {
			return shown(asked[0])
		}
		// Not asking is only missing if somebody made room for it.
		for _, utterance := range transcript.Utterances {
			if utterance.Speaker == "interviewer" && mentionsAny(utterance.Text, invitationCues) {
				return finding, true
			}
		}
		return finding, false

	case "closing":
		if !transcript.ClosingReached || len(answers) == 0 {
			return finding, false
		}
		last := answers[len(answers)-1]
		if mentionsAny(last.text, closingCues) {
			return shown(last)
		}
		return finding, true

	case "conciseness":
		if len(answers) == 0 {
			return finding, false
		}
		for _, one := range answers {
			if one.durationMS() > conciseMS {
				return finding, true
			}
		}
		return shown(answers...)
	}
	// No rule for this criterion: never guessed at.
	return finding, false
}

var (
	greetingCues = []string{"hello", "good morning", "good afternoon", "good evening",
		"nice to meet", "thanks for having", "thank you for having", "pleasure to meet"}
	introductionCues = []string{"i'm a ", "i am a ", "i'm an ", "i am an ", "i'm the ", "i am the ",
		"i work as", "i work at", "i work on", "my role", "i lead", "currently"}
	tradeOffCues = []string{"instead of", "rather than", "trade-off", "tradeoff", "trade off",
		"alternative", "we considered", "i considered", "the downside", "versus", " vs "}
	exampleCues    = []string{"for example", "for instance", "such as", "when we", "when i", "in one case"}
	resultCues     = []string{"reduced", "increased", "dropped", "saved", "cut ", "grew", "improved"}
	closingCues    = []string{"thank", "look forward", "next step", "excited", "keen", "appreciate"}
	invitationCues = []string{"any questions", "questions for me", "anything you'd like to ask",
		"anything you would like to ask", "what would you like to ask"}
)

func mentionsAny(text string, cues []string) bool {
	lowered := strings.ToLower(text)
	for _, cue := range cues {
		if strings.Contains(lowered, cue) {
			return true
		}
	}
	return false
}

func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && r != '\''
	})
}

func hasWord(text, word string) bool {
	for _, each := range words(text) {
		if each == word {
			return true
		}
	}
	return false
}

func firstWords(text string, count int) []string {
	fields := strings.Fields(text)
	return fields[:min(count, len(fields))]
}

func statesAFigure(text string) bool {
	return strings.ContainsAny(text, "0123456789") || strings.Contains(strings.ToLower(text), "percent")
}

// leadsWithAPoint reports whether an answer's first sentence is short and
// is followed by more: the point, then the detail.
func leadsWithAPoint(text string) bool {
	end := strings.IndexAny(text, ".!?")
	if end < 0 || end == len(strings.TrimRight(text, " "))-1 {
		return false
	}
	first := len(strings.Fields(text[:end]))
	return first >= 3 && first <= headlineWords
}

// asksAQuestion reports whether an answer contains a question. Recognition
// punctuates questions; an answer with no sentence punctuation at all is
// read by its first word instead.
func asksAQuestion(text string) bool {
	if strings.Contains(text, "?") {
		return true
	}
	if strings.ContainsAny(text, ".!") {
		return false
	}
	opening := words(text)
	if len(opening) == 0 {
		return false
	}
	switch opening[0] {
	case "what", "how", "why", "when", "where", "who", "which", "could", "can", "would",
		"is", "are", "do", "does", "will":
		return true
	}
	return false
}
