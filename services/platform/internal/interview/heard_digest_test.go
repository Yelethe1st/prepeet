package interview_test

import (
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// What the interviewer acted on, kept apart from what evaluation used
// (criterion 18).
//
// A directive recorded the state hash as its acted-on digest. The state hash
// moves with every folded event including the interviewer's own, so it could
// never be compared with anything a reviewer holds. The heard digest is the
// transcript's own identity at the cursor the proposal was computed from, by
// the same function that digests the sealed transcript: the two differ
// exactly when a correction arrived after the interviewer had already acted.

func said(sequence int, speaker, text string) interview.ControlEvent {
	return at(sequence, "transcript.segment.final",
		`{"speaker":"`+speaker+`","text":"`+text+`","start_ms":1000,"end_ms":2000,"confidence":0.9,`+
			`"words":[{"w":"x","start_ms":1000,"end_ms":2000,"confidence":0.9}]}`,
		time.Duration(sequence)*5*time.Second)
}

func corrected(sequence, supersedes int, text string) interview.ControlEvent {
	return at(sequence, "transcript.segment.corrected",
		`{"speaker":"candidate","text":"`+text+`","start_ms":1000,"end_ms":2000,"confidence":1,`+
			`"supersedes_sequence":`+itoa(supersedes)+`}`,
		time.Duration(sequence)*5*time.Second)
}

func itoa(n int) string {
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	if digits == "" {
		return "0"
	}
	return digits
}

func TestACorrectionAfterTheActionChangesTheRecordAndNotWhatWasHeard(t *testing.T) {
	events := []interview.ControlEvent{
		said(1, "interviewer", "Tell me about the migration."),
		said(2, "candidate", "I led it for five engineers."),
		at(3, "turn.boundary", `{"speaker":"candidate"}`, 15*time.Second),
	}
	actedOn, err := interview.HeardDigest(events, 1, 3)
	if err != nil {
		t.Fatal(err)
	}

	// The interviewer acts at cursor 3. A correction lands afterwards.
	later := append(events, corrected(4, 2, "I led it for fifteen engineers."))
	final, err := interview.HeardDigest(later, 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := interview.HeardDigest(later, 1, 3)
	if err != nil {
		t.Fatal(err)
	}

	if actedOn == final {
		t.Fatal("the correction did not change the record's identity")
	}
	if actedOn != unchanged {
		t.Fatal("the correction rewrote what the interviewer had heard at the time it acted")
	}
}

func TestACorrectionBeforeTheActionIsWhatTheInterviewerHeard(t *testing.T) {
	// The other direction. A correction that landed before the proposal was
	// computed is part of what was heard, and the digest says so.
	events := []interview.ControlEvent{
		said(1, "interviewer", "Tell me about the migration."),
		said(2, "candidate", "I led it for five engineers."),
		corrected(3, 2, "I led it for fifteen engineers."),
		at(4, "turn.boundary", `{"speaker":"candidate"}`, 20*time.Second),
	}
	withCorrection, err := interview.HeardDigest(events, 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	withoutCorrection, err := interview.HeardDigest(events[:2], 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if withCorrection == withoutCorrection {
		t.Fatal("a correction the interviewer heard before acting is missing from what it acted on")
	}
}

func TestACorrectionBeforeAcceptanceInvalidatesTheProposal(t *testing.T) {
	// The specification's rule for the in-between case: a correction that
	// arrives after the proposal was computed and before it is accepted
	// moves the cursor, and the proposal is refused as stale so the model
	// recomputes against the corrected text rather than acting on the old.
	plan := unobligatedPlan(t)
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:b", Plan: plan}
	before := []interview.ControlEvent{
		said(1, "interviewer", "Tell me about the migration."),
		said(2, "candidate", "I led it for five engineers."),
		at(3, "turn.boundary", `{"speaker":"candidate"}`, 15*time.Second),
	}
	computedAgainst, err := interview.Fold(inputs, before)
	if err != nil {
		t.Fatal(err)
	}
	proposal := proposalIn(computedAgainst, interview.ActionAskQuestion, computedAgainst.Stage.ID,
		"What did you weigh?")

	now, err := interview.Fold(inputs, append(before, corrected(4, 2, "I led it for fifteen engineers.")))
	if err != nil {
		t.Fatal(err)
	}
	outcome := interview.Validation{Inputs: inputs, State: now, Mode: "practice"}.Validate(proposal)

	if outcome.Result != interview.ProposalStaleRecompute || outcome.ReasonCode != interview.RefusalStaleCursor {
		t.Fatalf("outcome = %s %s, want a stale refusal that makes the model recompute",
			outcome.Result, outcome.ReasonCode)
	}
}
