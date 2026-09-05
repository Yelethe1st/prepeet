package interview_test

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The barge-in decision has to be made in two languages, so it is pinned in a
// file both of them read.
//
// Go owns the policy: it resolves the accommodation, it stores the record, and
// DecideBargeIn is the definition. But the decision runs once per audio frame
// while the interviewer is speaking, and a round trip to Go per frame is not an
// interruption, it is a delay. So the agent applies the rule locally, in
// Python, and there are now two implementations of one behaviour.
//
// Two implementations drift. The usual answer is a comment asking people to
// keep them in step, which works until the day somebody changes one threshold
// and a candidate with an accommodation gets interrupted anyway. This is the
// other answer: the cases live in a file, Go generates it from the real
// function, Python asserts against the same file, and a divergence is a red
// test in whichever language moved.
//
// Regenerate with: go test ./internal/interview/ -run BargeInDecisionTable -update

var updateTable = flag.Bool("update", false, "rewrite the barge-in decision table")

// bargeInTablePath is repository-relative because Python reads the same file.
const bargeInTablePath = "../../../../packages/contracts/interaction/barge-in-decisions.json"

type bargeInCase struct {
	// Name says what the case is for, so a failure names the behaviour that
	// broke rather than an index into an array.
	Name     string                    `json:"name"`
	Policy   interview.BargeInPolicy   `json:"policy"`
	Observed bargeInObservation        `json:"observed"`
	Expect   interview.BargeInDecision `json:"expect"`
}

// bargeInObservation mirrors SpeechObservation with the JSON names the file
// uses. The Go struct carries no tags because nothing serialised it until now,
// and adding them there would imply the observation itself travels, which it
// does not: it is measured in the agent and never leaves it.
type bargeInObservation struct {
	SpokenForMS              int64   `json:"spoken_for_ms"`
	Energy                   float64 `json:"energy"`
	InterviewerSpeakingForMS int64   `json:"interviewer_speaking_for_ms"`
	PushToTalk               bool    `json:"push_to_talk"`
}

func (o bargeInObservation) toGo() interview.SpeechObservation {
	return interview.SpeechObservation{
		SpokenForMS:              o.SpokenForMS,
		Energy:                   o.Energy,
		InterviewerSpeakingForMS: o.InterviewerSpeakingForMS,
		PushToTalk:               o.PushToTalk,
	}
}

type bargeInTable struct {
	PolicyVersion string        `json:"policy_version"`
	Generator     string        `json:"generator"`
	Cases         []bargeInCase `json:"cases"`
}

// defaultPolicy is the unaccommodated policy the adapter serves, taken from the
// domain rather than restated, so the table exercises the numbers a real
// interview runs under rather than round ones chosen to make the arithmetic
// easy. The first case's policy is therefore also how the agent learns what the
// default is: Python reads it out of the generated file.
func defaultPolicy() interview.BargeInPolicy {
	return interview.DefaultBargeInPolicy()
}

func disabledByAccommodation() interview.BargeInPolicy {
	policy := defaultPolicy()
	policy.Mode = interview.BargeInDisabled
	policy.FromAccommodation = true
	return policy
}

func duckingPersona() interview.BargeInPolicy {
	policy := defaultPolicy()
	policy.Mode = interview.BargeInDuck
	return policy
}

// bargeInCases are the situations both implementations must agree on.
//
// Every one of them is a boundary or a behaviour somebody depends on. There
// are no cases here that merely exercise the happy path twice: a table that
// grows by restating itself stops being read.
func bargeInCases() []bargeInCase {
	build := func(name string, policy interview.BargeInPolicy, observed bargeInObservation) bargeInCase {
		return bargeInCase{
			Name: name, Policy: policy, Observed: observed,
			Expect: interview.DecideBargeIn(policy, observed.toGo()),
		}
	}
	return []bargeInCase{
		build("clear speech well into the question interrupts",
			defaultPolicy(),
			bargeInObservation{SpokenForMS: 900, Energy: 0.4, InterviewerSpeakingForMS: 3_000}),

		build("a cough is too short to count",
			defaultPolicy(),
			bargeInObservation{SpokenForMS: 180, Energy: 0.9, InterviewerSpeakingForMS: 3_000}),

		build("background conversation is too quiet to count",
			defaultPolicy(),
			bargeInObservation{SpokenForMS: 2_000, Energy: 0.05, InterviewerSpeakingForMS: 3_000}),

		build("the opening of a question is protected",
			defaultPolicy(),
			bargeInObservation{SpokenForMS: 2_000, Energy: 0.9, InterviewerSpeakingForMS: 300}),

		build("the protected opening ends exactly at its bound",
			defaultPolicy(),
			bargeInObservation{SpokenForMS: 2_000, Energy: 0.9, InterviewerSpeakingForMS: 700}),

		build("speech exactly at the minimum counts as speech",
			defaultPolicy(),
			bargeInObservation{SpokenForMS: 400, Energy: 0.9, InterviewerSpeakingForMS: 3_000}),

		build("energy exactly at the minimum counts",
			defaultPolicy(),
			bargeInObservation{SpokenForMS: 900, Energy: 0.15, InterviewerSpeakingForMS: 3_000}),

		build("a ducking persona ducks rather than stopping",
			duckingPersona(),
			bargeInObservation{SpokenForMS: 900, Energy: 0.4, InterviewerSpeakingForMS: 3_000}),

		build("an accommodation against interruption is not overridden by loud speech",
			disabledByAccommodation(),
			bargeInObservation{SpokenForMS: 5_000, Energy: 0.99, InterviewerSpeakingForMS: 9_000}),

		build("push-to-talk interrupts even where automatic interruption is off",
			disabledByAccommodation(),
			bargeInObservation{PushToTalk: true}),

		build("push-to-talk interrupts inside the protected opening",
			defaultPolicy(),
			bargeInObservation{PushToTalk: true, InterviewerSpeakingForMS: 0}),

		build("push-to-talk interrupts with no measurable audio at all",
			defaultPolicy(),
			bargeInObservation{PushToTalk: true, SpokenForMS: 0, Energy: 0}),
	}
}

func TestBargeInDecisionTableMatchesTheSharedFile(t *testing.T) {
	table := bargeInTable{
		PolicyVersion: interview.BargeInPolicyVersion,
		Generator: "services/platform/internal/interview/bargein_table_test.go; " +
			"regenerate with go test ./internal/interview/ -run BargeInDecisionTable -update",
		Cases: bargeInCases(),
	}
	rendered, err := json.MarshalIndent(table, "", "  ")
	if err != nil {
		t.Fatalf("rendering: %v", err)
	}
	rendered = append(rendered, '\n')

	path := filepath.Clean(bargeInTablePath)
	if *updateTable {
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
		t.Fatalf("reading the shared table: %v", err)
	}
	if string(onDisk) != string(rendered) {
		t.Fatalf("the shared barge-in table is not what DecideBargeIn produces.\n" +
			"Python asserts against that file, so it is now testing behaviour Go " +
			"no longer has. Regenerate it with -update and read the diff: if a " +
			"decision flipped, somebody's interview changed.")
	}
}

func TestEveryDecisionInTheTableCarriesItsReason(t *testing.T) {
	// The reason is the record. A decision recorded as a bare boolean leaves a
	// reviewer months later with an interview that cut somebody off and no way
	// to find out what the system thought it heard.
	for _, testCase := range bargeInCases() {
		if testCase.Expect.Reason == "" {
			t.Errorf("%q decided with no reason", testCase.Name)
		}
		if testCase.Expect.PolicyVersion != interview.BargeInPolicyVersion {
			t.Errorf("%q is stamped %q", testCase.Name, testCase.Expect.PolicyVersion)
		}
	}
}

func TestTheTableCoversEveryMode(t *testing.T) {
	// A table that only exercises the default is one that would not notice a
	// mode being dropped. Ducking and disabled are the two somebody chose
	// deliberately, and disabled is the one an accommodation depends on.
	seen := map[interview.BargeInMode]bool{}
	for _, testCase := range bargeInCases() {
		seen[testCase.Policy.Mode] = true
	}
	for _, mode := range []interview.BargeInMode{
		interview.BargeInStop, interview.BargeInDuck, interview.BargeInDisabled,
	} {
		if !seen[mode] {
			t.Errorf("no case runs under %q", mode)
		}
	}
}
