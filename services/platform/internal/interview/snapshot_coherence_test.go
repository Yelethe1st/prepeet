package interview_test

import (
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// A snapshot the digest alone would let through. The digest catches an edit
// made after the fact; it does not catch a writer that changed the state and
// recomputed the digest over it. So a resumed interview also checks the
// snapshot against what the fold could ever have produced, and each forged
// snapshot below carries a digest that matches its contents. Refused, the
// interview is rebuilt from the event stream rather than continued from a
// clock or a question count nobody earned.

func foldedSnapshot(t *testing.T) (interview.RuntimeInputs, interview.RuntimeState) {
	t.Helper()
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: runtimePlan(t)}
	state, err := interview.Fold(inputs, aFullInterview()[:6])
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	return inputs, state
}

func TestASnapshotWithAMatchingDigestIsStillRefusedWhenNoFoldCouldHaveMadeIt(t *testing.T) {
	for name, forge := range map[string]func(*interview.RuntimeState){
		"it ends before it begins": func(s *interview.RuntimeState) {
			s.LastEventMS = s.FirstEventMS - 1
		},
		"negative active time":  func(s *interview.RuntimeState) { s.ActiveTimeMS = -1 },
		"negative disconnected": func(s *interview.RuntimeState) { s.DisconnectedMS = -1 },
		"the stage asked more than the interview": func(s *interview.RuntimeState) {
			s.Stage.QuestionsAsked = s.QuestionsAsked + 1
		},
		"the stage was entered after the cursor": func(s *interview.RuntimeState) {
			s.Stage.EnteredAtCursor = s.FoldedCursor + 1
		},
		"more active time than has elapsed": func(s *interview.RuntimeState) {
			s.ActiveTimeMS = s.LastEventMS - s.FirstEventMS + 1
		},
	} {
		t.Run(name, func(t *testing.T) {
			inputs, snapshot := foldedSnapshot(t)
			forge(&snapshot)
			snapshot.StateDigest = snapshot.Digest()

			if _, err := interview.Resume(inputs, snapshot, nil); !errors.Is(err, interview.ErrSnapshotMismatch) {
				t.Fatalf("err = %v, want the forged snapshot refused", err)
			}
		})
	}
}

func TestASnapshotWithNoDigestIsRefused(t *testing.T) {
	inputs, snapshot := foldedSnapshot(t)
	snapshot.StateDigest = ""
	if _, err := interview.Resume(inputs, snapshot, nil); !errors.Is(err, interview.ErrSnapshotMismatch) {
		t.Fatalf("err = %v, want a snapshot that proves nothing refused", err)
	}
}

func TestAnHonestSnapshotResumes(t *testing.T) {
	// The control: every refusal above is about the forgery, not about
	// snapshots in general.
	inputs, snapshot := foldedSnapshot(t)
	resumed, err := interview.Resume(inputs, snapshot, nil)
	if err != nil {
		t.Fatalf("an untouched snapshot was refused: %v", err)
	}
	if resumed.StateDigest != snapshot.StateDigest {
		t.Fatalf("resumed to %s from %s with nothing to fold", resumed.StateDigest, snapshot.StateDigest)
	}
}
