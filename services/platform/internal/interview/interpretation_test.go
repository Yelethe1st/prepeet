package interview_test

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// The cognitive layer's first contract: what the model understood, checked.
//
// The model is expected to understand meaning. What it must not be able to do
// is assert meaning nothing said. Every observation cites the candidate's own
// segments, every claim carries how strongly it is supported, and the
// uncertainty it reports decides what the controller will let it do next.
//
// The rule underneath all of it: citation proves provenance, not truth. The
// system records that the candidate reported something. It does not certify
// the event, and nothing here may read as though it did.

func turnSegments() map[string]bool {
	return map[string]bool{"seg-44": true, "seg-45": true}
}

func anInterpretation() interview.AnswerInterpretation {
	return interview.AnswerInterpretation{
		SchemaVersion: interview.InterpretationSchemaVersion,
		Intent:        interview.IntentAnswer,
		Language:      interview.LanguageReport{Primary: "en", Supported: true},
		Observations: []interview.Observation{
			{
				ID: "obs-1", Kind: "candidate_action",
				NormalizedText:   "introduced request coalescing",
				SourceSegmentIDs: []string{"seg-44", "seg-45"},
				Support:          interview.SupportExplicit,
			},
			{
				ID: "obs-2", Kind: "reported_outcome",
				NormalizedText:   "reduced duplicate downstream requests",
				SourceSegmentIDs: []string{"seg-45"},
				Support:          interview.SupportExplicit,
			},
		},
		Relations: []interview.Relation{{
			Kind: "action_caused_reported_outcome", ObservationIDs: []string{"obs-1", "obs-2"},
			Support: interview.SupportCandidateAttributed,
		}},
		Ambiguities: []interview.Ambiguity{{
			Kind: "missing_measurement", SourceSegmentIDs: []string{"seg-45"},
		}},
		Uncertainty: interview.UncertaintyReport{
			Level: interview.MaterialAmbiguity, ReasonCodes: []string{"OUTCOME_NOT_QUANTIFIED"},
		},
	}
}

func TestAGroundedInterpretationIsAccepted(t *testing.T) {
	accepted, err := interview.ValidateInterpretation(anInterpretation(), turnSegments())
	if err != nil {
		t.Fatalf("a grounded interpretation was refused: %v", err)
	}
	if len(accepted.Observations) != 2 || len(accepted.Relations) != 1 {
		t.Fatalf("accepted = %+v", accepted)
	}
}

func TestAnObservationCitingWhatTheCandidateDidNotSayIsRefused(t *testing.T) {
	// The whole point. A model that can cite the interviewer's own question,
	// or a segment from nowhere, can assert anything and call it grounded.
	for name, mutate := range map[string]func(*interview.AnswerInterpretation){
		"a segment nobody authored": func(i *interview.AnswerInterpretation) {
			i.Observations[0].SourceSegmentIDs = []string{"seg-from-the-interviewer"}
		},
		"no citation at all": func(i *interview.AnswerInterpretation) {
			i.Observations[0].SourceSegmentIDs = nil
		},
		"a relation naming an observation that does not exist": func(i *interview.AnswerInterpretation) {
			i.Relations[0].ObservationIDs = []string{"obs-1", "obs-nowhere"}
		},
		"an ambiguity about words nobody said": func(i *interview.AnswerInterpretation) {
			i.Ambiguities[0].SourceSegmentIDs = []string{"seg-ghost"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			interpretation := anInterpretation()
			mutate(&interpretation)
			if _, err := interview.ValidateInterpretation(interpretation, turnSegments()); err == nil {
				t.Fatalf("%s was accepted", name)
			}
		})
	}
}

func TestAnUnsupportedClaimNeverEntersAcceptedMemory(t *testing.T) {
	// The support vocabulary is not decoration. "unsupported" is the model
	// saying it cannot stand behind this, and accepting it anyway would put
	// a claim into memory that every later turn would reason from.
	interpretation := anInterpretation()
	interpretation.Observations[0].Support = interview.SupportUnsupported

	accepted, err := interview.ValidateInterpretation(interpretation, turnSegments())
	if err != nil {
		t.Fatalf("an interpretation with one unsupported claim was refused whole: %v", err)
	}
	for _, observation := range accepted.Observations {
		if observation.ID == "obs-1" {
			t.Fatal("an unsupported observation entered accepted memory")
		}
	}
	// And the relation that depended on it goes with it, because a relation
	// between one real observation and one dropped is a claim about
	// something that is no longer there.
	if len(accepted.Relations) != 0 {
		t.Fatalf("a relation survived its own observation: %+v", accepted.Relations)
	}
	// Dropping is recorded, so a reviewer sees the model declined to stand
	// behind something rather than seeing nothing at all.
	if len(accepted.Dropped) != 2 {
		t.Fatalf("dropped = %+v", accepted.Dropped)
	}
}

func TestObservationsAboutThePersonRatherThanTheAnswerAreRefused(t *testing.T) {
	// The prohibition that matters most, and the one a fluent model will
	// break by being helpful. None of these is interview-relevant semantic
	// structure; every one of them is a judgement about a person that would
	// then steer the questions they were asked next.
	for _, kind := range []string{
		"personality", "emotion", "honesty", "health", "accent",
		"socioeconomic_background", "nervousness", "confidence_level",
	} {
		t.Run(kind, func(t *testing.T) {
			interpretation := anInterpretation()
			interpretation.Observations[0].Kind = kind

			_, err := interview.ValidateInterpretation(interpretation, turnSegments())
			if err == nil {
				t.Fatalf("an observation of kind %q was accepted", kind)
			}
			if !strings.Contains(err.Error(), kind) {
				t.Fatalf("the refusal does not name what was wrong: %v", err)
			}
		})
	}
}

func TestAnIntentNothingImplementsIsRefused(t *testing.T) {
	interpretation := anInterpretation()
	interpretation.Intent = "seems_nervous"

	if _, err := interview.ValidateInterpretation(interpretation, turnSegments()); err == nil {
		t.Fatal("an intent outside the vocabulary was accepted")
	}
}

func TestUncertaintyDecidesWhatTheControllerWillAllow(t *testing.T) {
	// Behaviour monotonic with uncertainty, as a table rather than as
	// judgement at the call site. A model that is not sure what it heard
	// must not be permitted to follow up as though it were.
	cases := map[interview.UncertaintyLevel]struct {
		allows  []interview.ActionKind
		refuses []interview.ActionKind
	}{
		interview.WellSupported: {
			allows:  []interview.ActionKind{interview.ActionFollowUp, interview.ActionTransitionTopic},
			refuses: nil,
		},
		interview.PartiallySupported: {
			allows:  []interview.ActionKind{interview.ActionClarifyTranscript},
			refuses: []interview.ActionKind{interview.ActionTransitionTopic},
		},
		interview.Conflicted: {
			allows:  []interview.ActionKind{interview.ActionClarifyTranscript},
			refuses: []interview.ActionKind{interview.ActionFollowUp},
		},
		interview.Unassessable: {
			allows:  []interview.ActionKind{interview.ActionTransitionTopic, interview.ActionWrapUp},
			refuses: []interview.ActionKind{interview.ActionFollowUp, interview.ActionClarifyTranscript},
		},
	}

	for level, expected := range cases {
		t.Run(string(level), func(t *testing.T) {
			for _, action := range expected.allows {
				if !interview.UncertaintyPermits(level, action) {
					t.Fatalf("%s forbids %s", level, action)
				}
			}
			for _, action := range expected.refuses {
				if interview.UncertaintyPermits(level, action) {
					t.Fatalf("%s permits %s", level, action)
				}
			}
		})
	}
}

func TestAbstentionIsASuccessfulOutcomeWithAReason(t *testing.T) {
	// Abstaining is the right answer to an answer nobody understood, and it
	// has to be distinguishable from a failure so it is not alerted on as
	// one and not held against the candidate as one.
	abstention := interview.Abstain(interview.ReasonInsufficientGrounding)

	if !abstention.Abstained {
		t.Fatalf("abstention = %+v", abstention)
	}
	if abstention.ReasonCode != interview.ReasonInsufficientGrounding {
		t.Fatalf("reason = %q", abstention.ReasonCode)
	}
	// Nothing about the candidate. An abstention says the system could not
	// read the answer, which is a fact about the system.
	rendered := strings.ToLower(abstention.Explain())
	for _, forbidden := range []string{"candidate did not", "failed", "unclear answer", "poor"} {
		if strings.Contains(rendered, forbidden) {
			t.Fatalf("the explanation blames the candidate: %q", rendered)
		}
	}
	if rendered == "" {
		t.Fatal("an abstention with no explanation cannot be reviewed")
	}
}

func TestEveryAbstentionReasonIsNamedAndDistinct(t *testing.T) {
	seen := map[string]bool{}
	for _, reason := range interview.AbstentionReasons() {
		if reason == "" {
			t.Fatal("an abstention reason is empty")
		}
		if seen[reason] {
			t.Fatalf("two reasons share %q", reason)
		}
		seen[reason] = true
		if interview.Abstain(reason).Explain() == "" {
			t.Fatalf("%s has no explanation", reason)
		}
	}
	if len(seen) < 5 {
		t.Fatalf("only %d abstention reasons; the spec names five", len(seen))
	}
}

func TestAContradictionIsUnresolvedContextRatherThanDeception(t *testing.T) {
	// The rule that keeps a live interview from becoming an interrogation.
	// Two statements that do not sit together is a thing to ask about
	// neutrally, and it is never evidence about the person.
	interpretation := anInterpretation()
	interpretation.Observations[1].Support = interview.SupportConflicted
	interpretation.Uncertainty.Level = interview.Conflicted

	accepted, err := interview.ValidateInterpretation(interpretation, turnSegments())
	if err != nil {
		t.Fatalf("a conflicted observation was refused: %v", err)
	}
	// Kept, because it is real context the next question may need.
	if len(accepted.Observations) != 2 {
		t.Fatalf("a conflicted observation was dropped: %+v", accepted.Observations)
	}
	// And conflicted permits a neutral clarification and nothing that would
	// commit to one version.
	if !interview.UncertaintyPermits(interview.Conflicted, interview.ActionClarifyTranscript) {
		t.Fatal("a conflict cannot even be asked about")
	}
	if interview.UncertaintyPermits(interview.Conflicted, interview.ActionFollowUp) {
		t.Fatal("a conflict may be followed up as though one version were settled")
	}
}

func TestAnUnsupportedLanguageAbstainsRatherThanGuessing(t *testing.T) {
	// DEC-13 is open, so the supported matrix does not exist yet. What can
	// be built now is the behaviour for being outside it: say so, and stop,
	// rather than interpreting an answer nobody can transcribe reliably and
	// asking questions from it.
	interpretation := anInterpretation()
	interpretation.Language = interview.LanguageReport{Primary: "xx", Supported: false}

	accepted, err := interview.ValidateInterpretation(interpretation, turnSegments())
	if err != nil {
		t.Fatalf("an unsupported language was refused rather than abstained: %v", err)
	}
	if accepted.Uncertainty.Level != interview.Unassessable {
		t.Fatalf("level = %s; an untranscribable answer was treated as readable",
			accepted.Uncertainty.Level)
	}
	if len(accepted.Observations) != 0 {
		t.Fatal("observations were accepted from an answer in an unsupported language")
	}
}
