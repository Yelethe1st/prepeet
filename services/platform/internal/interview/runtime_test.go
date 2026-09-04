package interview_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-06: runtime state is a fold, and its properties are what make the
// controller resumable.
//
// The model held stage, topic, coverage and turn state in process memory, so
// a worker restart lost the interview's position and the model was asked to
// remember what it had already done. Go owns the fold because Go owns the
// events, the cursor, the epoch and the seal; Python builds the model's
// context as a projection of the snapshot it is handed.
//
// Three properties matter more than any individual transition, and each has
// a test below: the same inputs give the same state, a snapshot plus the
// events after it equals a replay from zero, and a snapshot whose digest
// does not match is discarded rather than trusted.

// runtimePlan is a bound plan the fold can run: role coverage already
// resolved, because binding happens at composition and the fold reads the
// plan the session actually runs.
func runtimePlan(t *testing.T) interview.Plan {
	t.Helper()
	plan, err := interview.ParsePlan(encode(t))
	if err != nil {
		t.Fatalf("the fixture plan does not parse: %v", err)
	}
	return plan
}

// at builds one accepted event at a sequence, with a payload.
func at(sequence int, kind string, payload string, offset time.Duration) interview.ControlEvent {
	return interview.ControlEvent{
		EventID: "evt-" + kind, Epoch: 1, Sequence: sequence, Type: kind,
		Payload:    json.RawMessage(payload),
		OccurredAt: time.Date(2026, 9, 4, 10, 0, 0, 0, time.UTC).Add(offset),
	}
}

// aFullInterview is the event stream every test below folds, covering a
// connection, two answers, a loss, a resume and a leave.
func aFullInterview() []interview.ControlEvent {
	return []interview.ControlEvent{
		at(1, "connection.established", `{}`, 0),
		at(2, "transcript.segment.final",
			`{"speaker":"interviewer","text":"Tell me about a system you designed."}`, 2*time.Second),
		at(3, "transcript.segment.final",
			`{"speaker":"candidate","text":"I led the booking platform rebuild."}`, 20*time.Second),
		at(4, "turn.boundary", `{"speaker":"candidate"}`, 25*time.Second),
		at(5, "transcript.segment.final",
			`{"speaker":"interviewer","text":"What did you trade off?"}`, 30*time.Second),
		at(6, "transcript.segment.final",
			`{"speaker":"candidate","text":"Consistency, for read latency."}`, 50*time.Second),
		at(7, "turn.boundary", `{"speaker":"candidate"}`, 55*time.Second),
		at(8, "connection.lost", `{}`, 60*time.Second),
		at(9, "connection.resumed", `{}`, 130*time.Second),
		at(10, "interruption", `{"cause":"connection_lost","duration_ms":70000}`, 130*time.Second),
		at(11, "session.leave", `{}`, 200*time.Second),
	}
}

func TestTheFoldAnswersWhereTheInterviewHasReached(t *testing.T) {
	state, err := interview.Fold(interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}, aFullInterview())
	if err != nil {
		t.Fatalf("folding: %v", err)
	}

	if state.FoldedCursor != 11 {
		t.Fatalf("folded cursor = %d, want the last accepted sequence", state.FoldedCursor)
	}
	if state.ConnectionEpoch != 1 {
		t.Fatalf("epoch = %d", state.ConnectionEpoch)
	}
	if state.QuestionsAsked != 2 {
		t.Fatalf("questions asked = %d, want the two the interviewer asked", state.QuestionsAsked)
	}
	if state.CandidateTurns != 2 {
		t.Fatalf("candidate turns = %d", state.CandidateTurns)
	}
	if state.InterruptionCount != 1 {
		t.Fatalf("interruptions = %d", state.InterruptionCount)
	}
	if state.Phase != interview.PhaseEnding {
		t.Fatalf("phase = %s, want ending after the candidate left", state.Phase)
	}

	// Reconnection never spends the candidate's time (ICT-09's floor, which
	// the fold has to hold before anything can enforce it): the 70 seconds
	// between the loss and the resume are excluded.
	if state.ActiveTimeMS != 130_000 {
		t.Fatalf("active time = %dms, want the 200 seconds elapsed less the 70 spent disconnected",
			state.ActiveTimeMS)
	}
}

func TestTheSameInputsFoldToTheSameState(t *testing.T) {
	// The property the whole design rests on. A fold that is not a function
	// of its inputs cannot be snapshotted, cannot be replayed, and cannot be
	// explained to a candidate afterwards.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}
	first, err := interview.Fold(inputs, aFullInterview())
	if err != nil {
		t.Fatalf("first fold: %v", err)
	}
	second, err := interview.Fold(inputs, aFullInterview())
	if err != nil {
		t.Fatalf("second fold: %v", err)
	}
	if first.Digest() != second.Digest() {
		t.Fatalf("two folds of one stream disagree:\n%s\n%s", first.Digest(), second.Digest())
	}

	// And a different stream is a different state, or the digest would be
	// agreeing about nothing.
	shorter, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("short fold: %v", err)
	}
	if shorter.Digest() == first.Digest() {
		t.Fatal("a shorter stream produced the same digest, so the digest covers nothing")
	}
}

func TestASnapshotPlusTheEventsAfterItEqualsAReplayFromZero(t *testing.T) {
	// The property that makes snapshots an acceleration rather than a second
	// source of truth. If it did not hold, a resumed session and a replayed
	// one would be different interviews.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}
	events := aFullInterview()

	whole, err := interview.Fold(inputs, events)
	if err != nil {
		t.Fatalf("whole: %v", err)
	}

	for cut := 0; cut <= len(events); cut++ {
		snapshot, err := interview.Fold(inputs, events[:cut])
		if err != nil {
			t.Fatalf("folding the first %d: %v", cut, err)
		}
		resumed, err := interview.Resume(inputs, snapshot, events[cut:])
		if err != nil {
			t.Fatalf("resuming from %d: %v", cut, err)
		}
		if resumed.Digest() != whole.Digest() {
			t.Fatalf("resuming from cursor %d gave a different interview:\n%+v\nwant\n%+v",
				cut, resumed, whole)
		}
	}
}

func TestASnapshotThatDoesNotMatchItsDigestIsRefused(t *testing.T) {
	// A snapshot is a cache of a computation. One that has been edited, or
	// written by a version that folded differently, is not a faster route to
	// the same answer; it is a different answer wearing the same name.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}
	snapshot, err := interview.Fold(inputs, aFullInterview()[:4])
	if err != nil {
		t.Fatalf("fold: %v", err)
	}

	tampered := snapshot
	tampered.QuestionsAsked = 99
	if _, err := interview.Resume(inputs, tampered, nil); err == nil {
		t.Fatal("a tampered snapshot was resumed from")
	}

	// A snapshot from a different bundle is refused too: the same events
	// against different pins are a different interview, and resuming across
	// them would silently change what the session was composed to run.
	other := inputs
	other.BundleDigest = "sha256:somethingelse"
	if _, err := interview.Resume(other, snapshot, nil); err == nil {
		t.Fatal("a snapshot from another bundle was resumed from")
	}
}

func TestAnEventBeforeTheSnapshotIsRefusedRatherThanFoldedTwice(t *testing.T) {
	// Resuming with events the snapshot already folded would count the same
	// answer twice, which is the exact failure a cursor exists to prevent.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}
	events := aFullInterview()
	snapshot, err := interview.Fold(inputs, events[:6])
	if err != nil {
		t.Fatalf("fold: %v", err)
	}
	if _, err := interview.Resume(inputs, snapshot, events[4:]); err == nil {
		t.Fatal("events the snapshot had already folded were folded again")
	}
}

func TestTheFoldRefusesAStreamThatWentBackwards(t *testing.T) {
	// Sequences are assigned by the server and are contiguous by
	// construction. A stream that is not is a bug upstream, and folding it
	// anyway would produce a state nobody can reproduce.
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}
	events := aFullInterview()
	events[3], events[4] = events[4], events[3]
	if _, err := interview.Fold(inputs, events); err == nil {
		t.Fatal("an out-of-order stream was folded")
	}
}

func TestTheFoldTracksTheStageAgainstThePlansOwnLimits(t *testing.T) {
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}

	// The opening stage allows exactly one question, so the second one
	// belongs to the stage after it. The fold advances on the plan's own
	// numbers rather than on anything the model said.
	state, err := interview.Fold(inputs, aFullInterview()[:5])
	if err != nil {
		t.Fatalf("fold: %v", err)
	}
	if state.Stage.ID != "competencies" {
		t.Fatalf("stage = %q, want the coverage stage the second question entered",
			state.Stage.ID)
	}
	if state.Stage.Index != 1 {
		t.Fatalf("stage index = %d", state.Stage.Index)
	}
	if state.Stage.QuestionsAsked != 1 {
		t.Fatalf("questions in this stage = %d, want only the one asked since entering it",
			state.Stage.QuestionsAsked)
	}
	if state.Stage.EnteredAtCursor != 5 {
		t.Fatalf("entered at cursor %d", state.Stage.EnteredAtCursor)
	}
}

func TestAnInterviewThatHasNotStartedFoldsToItsOpening(t *testing.T) {
	state, err := interview.Fold(interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}, nil)
	if err != nil {
		t.Fatalf("folding nothing: %v", err)
	}
	if state.Phase != interview.PhaseAwaitingOpening {
		t.Fatalf("phase = %s", state.Phase)
	}
	if state.Stage.ID != "intro" || state.FoldedCursor != 0 {
		t.Fatalf("state = %+v", state)
	}
	// Zero is not the same as unknown: an empty fold is a real state with a
	// real digest, which is what lets a session snapshot before it starts.
	if state.Digest() == "" {
		t.Fatal("the opening state has no digest")
	}
}

func TestConnectionLossPausesAndAResumeReturnsToDeciding(t *testing.T) {
	inputs := interview.RuntimeInputs{
		SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t),
	}
	events := aFullInterview()

	paused, err := interview.Fold(inputs, events[:8])
	if err != nil {
		t.Fatalf("fold: %v", err)
	}
	if paused.Phase != interview.PhasePaused {
		t.Fatalf("phase after a lost connection = %s", paused.Phase)
	}

	resumed, err := interview.Fold(inputs, events[:9])
	if err != nil {
		t.Fatalf("fold: %v", err)
	}
	if resumed.Phase == interview.PhasePaused {
		t.Fatal("a resumed connection is still paused")
	}
}
