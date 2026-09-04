package interview_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// Answering a candidate's question, from approved words only.
//
// People ask things mid-interview. How long is left, whether they can have a
// moment, what happens next, who to contact about their data. Refusing all of
// it is unhelpful and slightly inhuman; letting the model answer freely turns
// an interview into an autonomous agent making commitments on behalf of a
// company, and "the recruiter said the salary was" is a sentence nobody wants
// to litigate.
//
// So there is a pinned pack of approved answers. The model chooses which entry
// applies and Go verifies the digest, the validity window, the mode and the
// topic before a single word of it is spoken. When nothing applies there is a
// pinned way to say so.

func aPack() interview.KnowledgePack {
	return interview.KnowledgePack{
		SchemaVersion: interview.KnowledgeSchemaVersion,
		Entries: []interview.KnowledgeEntry{
			{
				ID: "process.next_steps", Topics: []string{"process"},
				Content:      "The team reviews every interview and comes back to you within a week.",
				AllowedModes: []string{"practice", "screening"},
			},
			{
				ID: "support.accommodations", Topics: []string{"accommodations", "support"},
				Content:      "You can ask for more time at any point, and it will not count against you.",
				AllowedModes: []string{"practice", "screening"},
			},
			{
				ID: "practice.coaching", Topics: []string{"coaching"},
				Content:      "You will get feedback on this session as soon as it is scored.",
				AllowedModes: []string{"practice"},
			},
		},
		DeferTemplate: "That is not something I can answer here, but the team can.",
	}
}

func TestAnApprovedAnswerIsServedWhenItApplies(t *testing.T) {
	pack := aPack().Sealed()

	answer, err := pack.Answer("process.next_steps", interview.KnowledgeRequest{
		Mode: "screening", Topic: "process", At: time.Now(), Digest: pack.Digest,
	})
	if err != nil {
		t.Fatalf("an applicable entry was refused: %v", err)
	}
	if !strings.Contains(answer, "within a week") {
		t.Fatalf("answer = %q", answer)
	}
}

func TestTheModelChoosesAnEntryAndNeverTheWords(t *testing.T) {
	// The whole containment. A model that could write the answer would be
	// making commitments on a company's behalf, and the first time it
	// invented a start date somebody would be holding the company to it.
	pack := aPack().Sealed()

	answer, err := pack.Answer("support.accommodations", interview.KnowledgeRequest{
		Mode: "practice", Topic: "accommodations", At: time.Now(), Digest: pack.Digest,
	})
	if err != nil {
		t.Fatalf("answering: %v", err)
	}
	// Byte-identical to what was approved, never a paraphrase.
	if answer != aPack().Entries[1].Content {
		t.Fatalf("the served answer is not the approved wording: %q", answer)
	}
}

func TestAnEntryOutsideItsModeIsRefused(t *testing.T) {
	// Practice coaches and screening does not. An entry approved for one
	// mode reaching the other is the same leak as the coaching rules, in a
	// place nobody would think to look.
	pack := aPack().Sealed()

	_, err := pack.Answer("practice.coaching", interview.KnowledgeRequest{
		Mode: "screening", Topic: "coaching", At: time.Now(), Digest: pack.Digest,
	})
	if err == nil {
		t.Fatal("a practice-only answer was served in a screening interview")
	}
	if !strings.Contains(err.Error(), "screening") {
		t.Fatalf("the refusal does not say why: %v", err)
	}
}

func TestAnEntryOutsideItsValidityWindowIsRefused(t *testing.T) {
	// Approved answers go stale. "We will come back to you within a week"
	// stops being true when the process changes, and an interview still
	// saying it is making a promise nobody approved any more.
	past := time.Now().Add(-72 * time.Hour)
	expired := aPack()
	until := time.Now().Add(-24 * time.Hour)
	expired.Entries[0].ValidFrom = &past
	expired.Entries[0].ValidUntil = &until
	pack := expired.Sealed()

	if _, err := pack.Answer("process.next_steps", interview.KnowledgeRequest{
		Mode: "practice", Topic: "process", At: time.Now(), Digest: pack.Digest,
	}); err == nil {
		t.Fatal("an expired answer was served")
	}

	// And one that has not started yet.
	future := aPack()
	soon := time.Now().Add(24 * time.Hour)
	future.Entries[0].ValidFrom = &soon
	ahead := future.Sealed()
	if _, err := ahead.Answer("process.next_steps", interview.KnowledgeRequest{
		Mode: "practice", Topic: "process", At: time.Now(), Digest: ahead.Digest,
	}); err == nil {
		t.Fatal("an answer that is not yet approved was served")
	}
}

func TestAnEntryOffTheTopicAskedAboutIsRefused(t *testing.T) {
	// The topic check is what stops a model reaching for a plausible entry
	// when nothing fits. An approved answer about accommodations, served to
	// somebody asking about pay, is a non-answer delivered confidently.
	pack := aPack().Sealed()

	if _, err := pack.Answer("support.accommodations", interview.KnowledgeRequest{
		Mode: "practice", Topic: "compensation", At: time.Now(), Digest: pack.Digest,
	}); err == nil {
		t.Fatal("an entry was served for a topic it does not cover")
	}
}

func TestAPackWhoseDigestDoesNotMatchIsRefusedWhole(t *testing.T) {
	// The pack is pinned into the bundle. One that has been edited since is
	// not the pack the tenant approved, and serving anything from it is
	// serving unapproved words.
	pack := aPack().Sealed()

	if _, err := pack.Answer("process.next_steps", interview.KnowledgeRequest{
		Mode: "practice", Topic: "process", At: time.Now(), Digest: "sha256:somethingelse",
	}); err == nil {
		t.Fatal("a pack that did not match its pin was served from")
	}
}

func TestAnUnknownEntryDefersRatherThanImprovising(t *testing.T) {
	// The pinned way to say "not here". Without it the model would answer
	// the gap itself, which is the behaviour the pack exists to prevent.
	pack := aPack().Sealed()

	_, err := pack.Answer("compensation.salary_band", interview.KnowledgeRequest{
		Mode: "practice", Topic: "compensation", At: time.Now(), Digest: pack.Digest,
	})
	if err == nil {
		t.Fatal("an entry nobody approved was served")
	}
	if pack.DeferTemplate == "" {
		t.Fatal("there is no approved way to say the answer is not available")
	}
}

func TestAPackWithNoDeferTemplateCannotBePinned(t *testing.T) {
	// A pack with no way to decline is one where every gap is a moment the
	// model has to fill, and it will.
	incomplete := aPack()
	incomplete.DeferTemplate = ""

	if err := incomplete.Sealed().Verify(); err == nil {
		t.Fatal("a pack with no defer template was accepted")
	}
}

func TestExcludedTopicsCannotBePinnedIntoAPack(t *testing.T) {
	// Compensation, legal promises and application status are excluded
	// unless explicitly governed. Refused at publication rather than at the
	// moment somebody asks, because by then the words are already approved
	// and the person answering has no reason to doubt them.
	for _, topic := range []string{
		"compensation", "salary", "legal", "employment_terms", "application_status",
	} {
		t.Run(topic, func(t *testing.T) {
			pack := aPack()
			pack.Entries[0].Topics = []string{topic}

			err := pack.Sealed().Verify()
			if err == nil {
				t.Fatalf("a %s entry was pinned", topic)
			}
			if !strings.Contains(err.Error(), topic) {
				t.Fatalf("the refusal does not name it: %v", err)
			}
		})
	}
}

func TestEveryDiscourseActHasAControllerResponse(t *testing.T) {
	// The model reads what the candidate was doing; the controller decides
	// what happens. Leaving any of these to the model would let a
	// classification become a decision, which is the whole boundary.
	for intent, expected := range map[interview.Intent]interview.DiscourseResponse{
		interview.IntentClarificationRequest:  interview.RespondRephrase,
		interview.IntentRepeatRequest:         interview.RespondRepeat,
		interview.IntentContinueThinking:      interview.RespondExtendSilence,
		interview.IntentInformationalQuestion: interview.RespondAnswerFromPack,
		interview.IntentDecline:               interview.RespondAcknowledgeAndMoveOn,
		interview.IntentCorrection:            interview.RespondSupersedeMemory,
		interview.IntentOffTopic:              interview.RespondRedirectOnce,
		interview.IntentStopRequest:           interview.RespondStopImmediately,
		interview.IntentUnsafeOrEmergency:     interview.RespondEscalate,
		interview.IntentUnresolved:            interview.RespondClarifyOrAbstain,
	} {
		t.Run(string(intent), func(t *testing.T) {
			if got := interview.RespondTo(intent); got != expected {
				t.Fatalf("%s -> %s, want %s", intent, got, expected)
			}
		})
	}
}

func TestAStopRequestIsNotOptimisedAround(t *testing.T) {
	// Somebody asking to stop is asking to stop. A controller that weighed
	// that against remaining coverage would be deciding whether to honour a
	// request the candidate is entitled to make.
	if interview.RespondTo(interview.IntentStopRequest) != interview.RespondStopImmediately {
		t.Fatal("a stop request is negotiable")
	}
	if !interview.IsDeterministic(interview.IntentStopRequest) {
		t.Fatal("a stop request is treated as advisory")
	}
	// And an emergency is never improvised on.
	if interview.RespondTo(interview.IntentUnsafeOrEmergency) != interview.RespondEscalate {
		t.Fatal("the interviewer improvises on unsafe content")
	}
	if !interview.IsDeterministic(interview.IntentUnsafeOrEmergency) {
		t.Fatal("unsafe content is treated as advisory")
	}
}

func TestEverythingElseIsAdvisory(t *testing.T) {
	// The model reading an answer as off-topic is a suggestion, and the
	// controller may disagree. Only the two above override optimisation,
	// because only those two are about somebody's safety or their consent.
	for _, intent := range []interview.Intent{
		interview.IntentAnswer, interview.IntentOffTopic, interview.IntentDecline,
		interview.IntentClarificationRequest,
	} {
		if interview.IsDeterministic(intent) {
			t.Fatalf("%s overrides the controller", intent)
		}
	}
}
