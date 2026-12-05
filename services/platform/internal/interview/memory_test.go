package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Semantic memory: a projection over accepted facts, not a chat history.
//
// A provider's conversation history is whatever tokens happened to be sent,
// held by the provider, in an order nobody chose, and lost when the route
// changes. Treating it as the interview's memory means a model that
// contradicts itself after a reconnect and a system that cannot say what it
// believed at any moment.
//
// So memory is derived: rebuildable from the transcript and the accepted
// interpretations, versioned by the interpreter that produced it, and
// discarded rather than trusted when its citations no longer resolve. It is
// advisory throughout. Evaluation never reads it and returns to the accepted
// transcript, because a paraphrase is not evidence about a person.

func acceptedAt(cursor int, id, text string, support interview.Support) interview.AcceptedObservation {
	return interview.AcceptedObservation{
		ID: id, Kind: "candidate_action", NormalizedText: text,
		SourceSegmentIDs: []string{"seg-1"}, Support: support, AtCursor: cursor,
	}
}

func memory(t *testing.T) interview.SemanticMemory {
	t.Helper()
	return interview.BuildMemory(interview.MemoryInputs{
		ThroughCursor: 91,
		Derivation: interview.MemoryDerivation{
			ModelRoute: "route-a", ModelRevision: "pinned-revision",
			PromptVersion:      "interview-cognition-3",
			InterpreterVersion: interview.InterpretationSchemaVersion,
		},
		AskedQuestions: []string{"Tell me about a system you designed."},
		Observations: []interview.AcceptedObservation{
			acceptedAt(44, "obs-1", "introduced request coalescing", interview.SupportExplicit),
			acceptedAt(45, "obs-2", "reduced duplicate downstream requests", interview.SupportExplicit),
		},
		Ambiguities:       []interview.Ambiguity{{Kind: "missing_measurement", SourceSegmentIDs: []string{"seg-1"}}},
		CandidateSegments: map[string]bool{"seg-1": true},
	})
}

func TestMemoryIsAProjectionThatSaysWhatProducedIt(t *testing.T) {
	held := memory(t)

	if held.SchemaVersion != interview.MemorySchemaVersion {
		t.Fatalf("schema = %q", held.SchemaVersion)
	}
	if held.ThroughCursor != 91 {
		t.Fatalf("through cursor = %d", held.ThroughCursor)
	}
	// The derivation is the whole reason this is safe to keep. Without it a
	// projection built by one interpreter is indistinguishable from one
	// built by another, and a changed interpreter silently keeps old beliefs.
	if held.Derivation.InterpreterVersion == "" || held.Derivation.ModelRoute == "" {
		t.Fatalf("derivation = %+v", held.Derivation)
	}
	if held.Digest == "" {
		t.Fatal("a projection with no digest cannot be checked before it is trusted")
	}
	if len(held.AcceptedObservations) != 2 {
		t.Fatalf("observations = %+v", held.AcceptedObservations)
	}
}

func TestTheSameFactsBuildTheSameMemory(t *testing.T) {
	// Rebuildable means deterministic. If two builds of one interview
	// disagreed, the projection would be a second record rather than a view
	// of the first, and the model would believe whichever it was handed.
	first, second := memory(t), memory(t)
	if first.Digest != second.Digest {
		t.Fatal("two builds of one interview produced different memory")
	}
	// And more facts is different memory, or the digest covers nothing.
	more := interview.BuildMemory(interview.MemoryInputs{
		ThroughCursor:     92,
		Derivation:        interview.MemoryDerivation{InterpreterVersion: interview.InterpretationSchemaVersion},
		CandidateSegments: map[string]bool{"seg-1": true},
	})
	if more.Digest == memory(t).Digest {
		t.Fatal("different facts produced the same digest")
	}
}

func TestAnObservationWhoseCitationsHaveGoneIsDropped(t *testing.T) {
	// A correction or a redaction can take a segment away. An observation
	// still pointing at it is a belief about words that are no longer in the
	// record, and carrying it forward would let the model reason from
	// something a reviewer cannot find.
	held := interview.BuildMemory(interview.MemoryInputs{
		ThroughCursor: 91,
		Derivation:    interview.MemoryDerivation{InterpreterVersion: interview.InterpretationSchemaVersion},
		Observations: []interview.AcceptedObservation{
			acceptedAt(44, "obs-1", "still grounded", interview.SupportExplicit),
			{
				ID: "obs-gone", Kind: "candidate_action", NormalizedText: "cited words that vanished",
				SourceSegmentIDs: []string{"seg-removed"}, Support: interview.SupportExplicit,
			},
		},
		CandidateSegments: map[string]bool{"seg-1": true},
	})

	if len(held.AcceptedObservations) != 1 || held.AcceptedObservations[0].ID != "obs-1" {
		t.Fatalf("observations = %+v", held.AcceptedObservations)
	}
	if len(held.Dropped) != 1 {
		t.Fatalf("the drop was not recorded: %+v", held.Dropped)
	}
}

func TestASelfCorrectionSupersedesWithoutErasing(t *testing.T) {
	// The candidate saying "actually, it was two quarters" replaces what the
	// model believes going forward. It does not erase what they first said,
	// and it does not erase what the interviewer already acted on: both are
	// things that happened.
	held := interview.BuildMemory(interview.MemoryInputs{
		ThroughCursor: 91,
		Derivation:    interview.MemoryDerivation{InterpreterVersion: interview.InterpretationSchemaVersion},
		Observations: []interview.AcceptedObservation{
			acceptedAt(44, "obs-1", "it took one quarter", interview.SupportExplicit),
			{
				ID: "obs-2", Kind: "correction", NormalizedText: "it took two quarters",
				SourceSegmentIDs: []string{"seg-1"}, Support: interview.SupportExplicit,
				Supersedes: "obs-1", AtCursor: 60,
			},
		},
		CandidateSegments: map[string]bool{"seg-1": true},
	})

	if len(held.AcceptedObservations) != 1 || held.AcceptedObservations[0].ID != "obs-2" {
		t.Fatalf("the correction did not supersede: %+v", held.AcceptedObservations)
	}
	if len(held.SupersededObservations) != 1 || held.SupersededObservations[0].ID != "obs-1" {
		t.Fatalf("the original was erased rather than superseded: %+v", held.SupersededObservations)
	}
	// The original is still readable, because what the interviewer acted on
	// at the time is part of the record of the interview.
	if held.SupersededObservations[0].NormalizedText != "it took one quarter" {
		t.Fatalf("superseded = %+v", held.SupersededObservations[0])
	}
}

func TestMemoryBuiltByAnotherInterpreterIsRefused(t *testing.T) {
	// A projection is only meaningful under the interpreter that built it. A
	// new one may read the same words differently, and keeping the old
	// beliefs would mean the model reasoning from conclusions the current
	// system would not have drawn.
	held := memory(t)
	held.Derivation.InterpreterVersion = "answer-interpretation-0"

	if err := interview.VerifyMemory(held); err == nil {
		t.Fatal("memory from another interpreter was trusted")
	}
}

func TestTamperedMemoryIsRefusedAndRebuilt(t *testing.T) {
	held := memory(t)
	held.AcceptedObservations[0].NormalizedText = "something nobody said"

	err := interview.VerifyMemory(held)
	if err == nil {
		t.Fatal("edited memory was trusted")
	}
	if !strings.Contains(err.Error(), "digest") {
		t.Fatalf("the refusal does not say what failed: %v", err)
	}
	// Rebuilding is always available, which is what makes refusing cheap.
	if interview.VerifyMemory(memory(t)) != nil {
		t.Fatal("a freshly built projection does not verify")
	}
}

func TestTheContextOrderPutsWhatCannotBeTruncatedFirst(t *testing.T) {
	// The ordering is a safety property rather than a preference. If a long
	// interview overflows, what gets dropped must never be the rules that
	// constrain the model: an interview that silently loses its own
	// prohibitions is worse than one that fails to start.
	sections := interview.ContextOrder()

	if len(sections) < 7 {
		t.Fatalf("%d sections; the spec names seven", len(sections))
	}
	if !sections[0].Mandatory || sections[0].Name != "policy_and_schema" {
		t.Fatalf("first section = %+v", sections[0])
	}
	// The four the spec says cannot be truncated.
	mandatory := map[string]bool{}
	for _, section := range sections {
		if section.Mandatory {
			mandatory[section.Name] = true
		}
	}
	for _, name := range []string{
		"policy_and_schema", "controller_state", "plan_and_coverage", "current_turn",
	} {
		if !mandatory[name] {
			t.Fatalf("%q is truncatable, and the spec says it is not", name)
		}
	}
	// Older excerpts are last and optional, because they are the thing
	// worth losing when something has to go.
	last := sections[len(sections)-1]
	if last.Mandatory || last.Name != "older_excerpts" {
		t.Fatalf("last section = %+v", last)
	}
}

func TestABudgetThatCannotHoldTheRulesIsRefusedRatherThanTrimmed(t *testing.T) {
	// Never silently omit the rules that constrain the model. A context that
	// cannot fit them is one to fail loudly, so the answer is a larger route
	// or a fallback rather than an interview running without its own limits.
	sections := interview.ContextOrder()
	costs := map[string]int{}
	needed := 0
	for _, section := range sections {
		costs[section.Name] = 100
		if section.Mandatory {
			needed += 100
		}
	}

	if _, err := interview.FitContext(sections, costs, needed-1); err == nil {
		t.Fatal("a budget too small for the mandatory sections was accepted")
	}

	// With room, the optional sections are dropped from the end.
	kept, err := interview.FitContext(sections, costs, needed+100)
	if err != nil {
		t.Fatalf("fitting: %v", err)
	}
	if len(kept) != len(mandatoryNames(sections))+1 {
		t.Fatalf("kept %d sections", len(kept))
	}
	for _, section := range kept {
		if section.Name == "older_excerpts" {
			t.Fatal("the most droppable section survived a tight budget")
		}
	}
}

func mandatoryNames(sections []interview.ContextSection) []string {
	var names []string
	for _, section := range sections {
		if section.Mandatory {
			names = append(names, section.Name)
		}
	}
	return names
}

func TestMemoryIsAdvisoryAndNeverEvidence(t *testing.T) {
	// Stated as a test because it is the boundary that keeps a paraphrase
	// out of a hiring decision. Memory holds normalized text the model
	// wrote; evaluation reads what the candidate actually said.
	held := memory(t)

	for _, observation := range held.AcceptedObservations {
		if len(observation.SourceSegmentIDs) == 0 {
			t.Fatalf("%s cites nothing, so evaluation could not return to the source",
				observation.ID)
		}
	}
	if !held.Advisory {
		t.Fatal("the projection does not declare itself advisory")
	}
}
