package candidate_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// ICT-21's counterbalancing: each participant takes both arms in turn,
// starting from the arm they were enrolled with, so order effects (the first
// interview of the day feels different from the second) fall on both arms
// alike rather than on whichever arm everyone met first.

func TestTheArmsAlternateFromTheEnrolledFirstArm(t *testing.T) {
	cases := []struct {
		first    string
		assigned int
		want     string
	}{
		{candidate.ArmNative, 0, candidate.ArmNative},
		{candidate.ArmNative, 1, candidate.ArmComposed},
		{candidate.ArmNative, 2, candidate.ArmNative},
		{candidate.ArmComposed, 0, candidate.ArmComposed},
		{candidate.ArmComposed, 1, candidate.ArmNative},
		{candidate.ArmComposed, 7, candidate.ArmNative},
	}
	for _, c := range cases {
		if got := candidate.NextStudyArm(c.first, c.assigned); got != c.want {
			t.Errorf("NextStudyArm(%q, %d) = %q, want %q", c.first, c.assigned, got, c.want)
		}
	}
}

func TestAnUnknownFirstArmIsNeverReadAsNative(t *testing.T) {
	// Unreachable through the store, which refuses it at enrolment. Here so
	// that if it ever were reached, nobody's voice goes to a vendor on the
	// strength of a value nobody chose.
	for assigned := 0; assigned < 4; assigned++ {
		if got := candidate.NextStudyArm("hybrid", assigned); got != candidate.ArmComposed {
			t.Fatalf("NextStudyArm(hybrid, %d) = %q", assigned, got)
		}
	}
}
