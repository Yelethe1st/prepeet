package interview_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Turn assembly, written down once so two languages can agree about it.
//
// Assembly has to happen in the agent. The model is asked what to say next,
// and asking it once per recognized fragment asks it to answer half a
// sentence: the candidate says "we migrated the payments service", draws
// breath, and the interviewer follows up on a noun phrase. The server's own
// assembler cannot prevent that, because by then the question has been asked.
//
// So the policy exists twice, in Go for the record and in Python for the live
// loop, and two implementations of one behaviour drift. The usual answer is a
// comment asking people to keep them in step, which holds until somebody
// widens the silence tolerance in one language and a candidate with an
// accommodation gets cut off mid-thought in the other. This is the other
// answer, and the same one barge-in uses: the cases live in a file, Go
// generates it from AssembleTurns, Python asserts against the same file, and a
// divergence is a red test in whichever language moved.
//
// Regenerate with: go test ./internal/interview/ -run TurnAssemblyTable -update

var updateTurnTable = flag.Bool("update-turns", false, "rewrite the turn assembly table")

// turnTablePath is repository-relative because Python reads the same file.
const turnTablePath = "../../../../packages/contracts/interaction/turn-assembly.json"

// turnSignal mirrors SpeechSignal with the JSON names the file uses.
//
// The Go struct carries no tags because nothing serialised it: signals are
// measured in the agent and folded on the server from events, and neither
// crosses the wire in this shape. Naming them here rather than tagging the
// domain type keeps that true.
type turnSignal struct {
	Kind       string  `json:"kind"`
	SegmentID  string  `json:"segment_id,omitempty"`
	Text       string  `json:"text,omitempty"`
	StartMS    int64   `json:"start_ms,omitempty"`
	EndMS      int64   `json:"end_ms,omitempty"`
	AtMS       int64   `json:"at_ms,omitempty"`
	Confidence float64 `json:"confidence,omitempty"`
}

func (s turnSignal) toGo() interview.SpeechSignal {
	return interview.SpeechSignal{
		Kind:      interview.SignalKind(s.Kind),
		SegmentID: s.SegmentID, Text: s.Text,
		StartMS: s.StartMS, EndMS: s.EndMS, AtMS: s.AtMS,
		Confidence: s.Confidence,
	}
}

type turnCase struct {
	// Name says what the case is for, so a failure names the behaviour that
	// broke rather than an index into an array.
	Name    string                    `json:"name"`
	Policy  interview.PacingPolicy    `json:"policy"`
	Signals []turnSignal              `json:"signals"`
	Expect  []interview.CandidateTurn `json:"expect"`
}

type turnTable struct {
	PacingVersion string     `json:"pacing_version"`
	Generator     string     `json:"generator"`
	Cases         []turnCase `json:"cases"`
}

// standardPacing is the unaccommodated policy the cases are built on.
func standardPacing() interview.PacingPolicy {
	return interview.PacingPolicy{
		Version:              interview.PacingPolicyVersion,
		SilenceToleranceMS:   2_000,
		MaximumAnswerMS:      180_000,
		FlushAfterDoneMS:     1_500,
		AccommodationFactor:  1,
		PersonaPatienceScale: 1,
	}
}

// patientPacing is the same policy with an accommodation and a patient
// persona, which is where the two languages most need to agree: this is the
// candidate for whom a wrong tolerance means being cut off mid-sentence.
func patientPacing() interview.PacingPolicy {
	policy := standardPacing()
	policy.AccommodationFactor = 2
	policy.PersonaPatienceScale = 1.5
	return policy
}

func turnFinal(id, text string, start, end int64, confidence float64) turnSignal {
	return turnSignal{
		Kind: string(interview.SignalFinalSegment), SegmentID: id, Text: text,
		StartMS: start, EndMS: end, Confidence: confidence,
	}
}

func turnMoment(kind interview.SignalKind, at int64) turnSignal {
	return turnSignal{Kind: string(kind), AtMS: at}
}

// turnEstimate is the classifier's reading that the answer ending at segment
// is finished, with the given probability (ICT-18).
func turnEstimate(segment string, probability float64) turnSignal {
	return turnSignal{
		Kind: string(interview.SignalEndOfTurnEstimate), SegmentID: segment, Confidence: probability,
	}
}

// semanticTablePacing switches the semantic close on over the standard policy.
func semanticTablePacing() interview.PacingPolicy {
	policy := standardPacing()
	policy.SemanticCloseFloorMS = 600
	policy.SemanticCloseThreshold = 0.8
	return policy
}

func semanticExplicitPacing() interview.PacingPolicy {
	policy := semanticTablePacing()
	policy.TurnMode = interview.TurnModeExplicit
	return policy
}

func semanticShadowPacing() interview.PacingPolicy {
	policy := semanticTablePacing()
	policy.SemanticCloseShadow = true
	return policy
}

func turnCases() []turnCase {
	build := func(name string, policy interview.PacingPolicy, signals []turnSignal) turnCase {
		real := make([]interview.SpeechSignal, 0, len(signals))
		for _, signal := range signals {
			real = append(real, signal.toGo())
		}
		return turnCase{
			Name: name, Policy: policy, Signals: signals,
			Expect: interview.AssembleTurns(real, policy),
		}
	}

	return []turnCase{
		build("two fragments inside the tolerance are one answer", standardPacing(),
			[]turnSignal{
				turnFinal("s1", "we migrated the payments service", 1_000, 3_000, 0.95),
				turnMoment(interview.SignalSilence, 4_000),
				turnFinal("s2", "over about four months", 4_500, 6_000, 0.95),
				turnMoment(interview.SignalSilence, 8_500),
			}),

		build("a silence longer than the tolerance ends the answer", standardPacing(),
			[]turnSignal{
				turnFinal("s1", "we migrated the payments service", 1_000, 3_000, 0.95),
				turnMoment(interview.SignalSilence, 5_100),
				turnFinal("s2", "that was the hardest part", 6_000, 7_000, 0.95),
				turnMoment(interview.SignalSilence, 9_500),
			}),

		build("the same gap is one answer for an accommodated candidate", patientPacing(),
			[]turnSignal{
				turnFinal("s1", "we migrated the payments service", 1_000, 3_000, 0.95),
				turnMoment(interview.SignalSilence, 5_100),
				turnFinal("s2", "over about four months", 6_000, 7_000, 0.95),
				turnMoment(interview.SignalSilence, 14_000),
			}),

		build("releasing push-to-talk ends the answer immediately", standardPacing(),
			[]turnSignal{
				turnFinal("s1", "I think that is everything", 1_000, 2_000, 0.9),
				turnMoment(interview.SignalPushToTalkReleased, 2_100),
			}),

		build("saying done ends the answer immediately", standardPacing(),
			[]turnSignal{
				turnFinal("s1", "that is my answer", 1_000, 2_000, 0.9),
				turnMoment(interview.SignalDoneAnswering, 2_050),
			}),

		build("silence during a disconnection does not end the answer", standardPacing(),
			[]turnSignal{
				turnFinal("s1", "we migrated the payments service", 1_000, 3_000, 0.95),
				turnMoment(interview.SignalConnectionLost, 3_500),
				turnMoment(interview.SignalSilence, 40_000),
				turnMoment(interview.SignalConnectionResumed, 41_000),
				turnFinal("s2", "sorry, I dropped out", 42_000, 43_000, 0.9),
				turnMoment(interview.SignalSilence, 45_500),
			}),

		build("a doubtful fragment is flagged and kept", standardPacing(),
			[]turnSignal{
				turnFinal("s1", "we migrated the", 1_000, 2_000, 0.4),
				turnFinal("s2", "payments service", 2_100, 3_000, 0.95),
				turnMoment(interview.SignalSilence, 5_500),
			}),

		build("an answer past the maximum is closed and says so",
			interview.PacingPolicy{
				Version: interview.PacingPolicyVersion, SilenceToleranceMS: 2_000,
				MaximumAnswerMS: 4_000, FlushAfterDoneMS: 1_500,
				AccommodationFactor: 1, PersonaPatienceScale: 1,
			},
			[]turnSignal{
				turnFinal("s1", "so there are several things", 1_000, 3_000, 0.95),
				turnFinal("s2", "and also this other thing", 3_100, 6_000, 0.95),
			}),

		build("silence with nothing said produces no answer at all", standardPacing(),
			[]turnSignal{
				turnMoment(interview.SignalSilence, 5_000),
				turnMoment(interview.SignalSilence, 30_000),
			}),

		build("an empty recognition opens nothing", standardPacing(),
			[]turnSignal{
				turnFinal("s1", "   ", 1_000, 2_000, 0.9),
				turnMoment(interview.SignalSilence, 5_000),
			}),

		build("the stream ending closes the answer in progress", standardPacing(),
			[]turnSignal{
				turnFinal("s1", "and then we shipped it", 1_000, 2_000, 0.95),
			}),

		build("in explicit mode a long silence is a pause and not an ending", explicitPacing(),
			[]turnSignal{
				turnFinal("s1", "we migrated the payments service", 1_000, 3_000, 0.95),
				turnMoment(interview.SignalSilence, 60_000),
				turnFinal("s2", "and it took four months", 61_000, 62_000, 0.95),
				turnMoment(interview.SignalSilence, 120_000),
			}),

		build("a confident reading closes a finished answer at the floor", semanticTablePacing(),
			[]turnSignal{
				turnFinal("s1", "I would ship it behind a flag", 1_000, 3_000, 0.95),
				turnEstimate("s1", 0.9),
				turnMoment(interview.SignalSilence, 3_600),
				turnFinal("s2", "and the next answer starts here", 4_000, 5_000, 0.95),
				turnMoment(interview.SignalSilence, 7_500),
			}),

		build("a doubtful reading waits the whole tolerance", semanticTablePacing(),
			[]turnSignal{
				turnFinal("s1", "the first thing I", 1_000, 3_000, 0.95),
				turnEstimate("s1", 0.5),
				turnMoment(interview.SignalSilence, 3_600),
				turnFinal("s2", "would do is measure", 4_000, 5_000, 0.95),
				turnMoment(interview.SignalSilence, 7_500),
			}),

		build("a reading of earlier words closes nothing", semanticTablePacing(),
			[]turnSignal{
				turnFinal("s1", "I led the migration", 1_000, 3_000, 0.95),
				turnFinal("s2", "and then we", 3_200, 4_000, 0.95),
				turnEstimate("s1", 0.99),
				turnMoment(interview.SignalSilence, 4_600),
				turnMoment(interview.SignalSilence, 6_500),
			}),

		build("in explicit mode a confident reading closes nothing", semanticExplicitPacing(),
			[]turnSignal{
				turnFinal("s1", "and that is the whole story", 1_000, 3_000, 0.95),
				turnEstimate("s1", 1),
				turnMoment(interview.SignalSilence, 60_000),
				turnMoment(interview.SignalDoneAnswering, 60_500),
			}),

		build("in shadow a confident reading closes nothing", semanticShadowPacing(),
			[]turnSignal{
				turnFinal("s1", "that is all", 1_000, 3_000, 0.95),
				turnEstimate("s1", 0.95),
				turnMoment(interview.SignalSilence, 3_600),
				turnMoment(interview.SignalSilence, 5_000),
			}),

		build("in explicit mode saying done still ends the answer", explicitPacing(),
			[]turnSignal{
				turnFinal("s1", "that is everything", 1_000, 2_000, 0.9),
				turnMoment(interview.SignalSilence, 30_000),
				turnMoment(interview.SignalDoneAnswering, 30_500),
			}),
	}
}

// explicitPacing is the accommodation for somebody for whom a pause is not an
// answer ending: silence never closes a turn, only they do.
func explicitPacing() interview.PacingPolicy {
	policy := standardPacing()
	policy.TurnMode = interview.TurnModeExplicit
	return policy
}

func TestTurnAssemblyTableMatchesTheSharedFile(t *testing.T) {
	table := turnTable{
		PacingVersion: interview.PacingPolicyVersion,
		Generator: "services/platform/internal/interview/turn_table_test.go; " +
			"regenerate with go test ./internal/interview/ -run TurnAssemblyTable -update-turns",
		Cases: turnCases(),
	}
	rendered, err := json.MarshalIndent(table, "", "  ")
	if err != nil {
		t.Fatalf("rendering: %v", err)
	}
	rendered = append(rendered, '\n')

	path := filepath.Clean(turnTablePath)
	if *updateTurnTable {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("making the directory: %v", err)
		}
		if err := os.WriteFile(path, rendered, 0o644); err != nil {
			t.Fatalf("writing: %v", err)
		}
		return
	}

	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the shared table: %v; regenerate with -update-turns", err)
	}
	if string(onDisk) != string(rendered) {
		t.Fatalf("the shared turn table disagrees with AssembleTurns.\n" +
			"Go moved and the file did not, or the file was edited by hand. " +
			"Regenerate with -update-turns, and expect the Python mirror to " +
			"fail next until it follows.")
	}
}

func TestEveryCaseInTheTableIsDistinct(t *testing.T) {
	// A table with two copies of one case looks larger than it is, and the
	// behaviour nobody covered is invisible in both languages at once.
	seen := map[string]bool{}
	for _, c := range turnCases() {
		if seen[c.Name] {
			t.Fatalf("two cases named %q", c.Name)
		}
		seen[c.Name] = true
	}
	if len(seen) < 10 {
		t.Fatalf("only %d cases; the mirror is worth as much as its coverage", len(seen))
	}
}
