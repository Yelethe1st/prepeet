package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// DEC-41 at the command line: what enrolling somebody in the engine
// comparison must say before it reaches the store. The store's own refusals,
// the append-only record and the owner scoping are tested against
// PostgreSQL in internal/candidate.

const participant = "00000000-0000-7000-8000-0000000000c1"

func TestAStudyCommandReadsWhatEachActionNeeds(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want studyCommand
	}{
		{"standing", []string{participant},
			studyCommand{action: "show", userID: participant}},
		{"enrol", []string{"enrol", participant, "native", "signed", "form", "17"},
			studyCommand{action: "enrol", userID: participant, firstArm: "native", note: "signed form 17"}},
		{"withdraw", []string{"withdraw", participant, "asked", "to", "stop"},
			studyCommand{action: "withdraw", userID: participant, note: "asked to stop"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseStudy(c.args)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("parsed %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestAStudyCommandThatCannotBeReadIsRefusedInWords(t *testing.T) {
	cases := []struct {
		name string
		args []string
		says string
	}{
		{"nothing", nil, "a person's user id"},
		{"not a person", []string{"amara"}, "user id"},
		{"enrol without an arm", []string{"enrol", participant}, "composed or native"},
		{"enrol with an unknown arm", []string{"enrol", participant, "hybrid", "form"}, "composed or native"},
		{"enrol without the consent", []string{"enrol", participant, "native"}, "written consent"},
		{"withdraw without a reason", []string{"withdraw", participant}, "how they asked"},
		{"withdraw nobody", []string{"withdraw"}, "a person's user id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := parseStudy(c.args)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("err = %v, want it to say %q", err, c.says)
			}
		})
	}
}

func TestAStudyCommandWithoutAnOperatorIsRefusedBeforeConnecting(t *testing.T) {
	t.Setenv("PREPEET_OPERATOR", "")
	err := studyCommandRun(context.Background(), nil, []string{"enrol", participant, "native", "form"})
	if err == nil || !strings.Contains(err.Error(), "PREPEET_OPERATOR") {
		t.Fatalf("err = %v", err)
	}
}

func TestStudyLinesSayWhereSomebodyStands(t *testing.T) {
	enrolledAt := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	withdrawnAt := enrolledAt.Add(48 * time.Hour)

	never := studyLines(participant, candidate.StudyEnrolment{})
	if !strings.Contains(never, "not enrolled") {
		t.Fatalf("never enrolled:\n%s", never)
	}

	in := studyLines(participant, candidate.StudyEnrolment{
		Enrolled: true, FirstArm: "native", ConsentReference: "form 17",
		OperatorID: "op-1", EnrolledAt: &enrolledAt,
	})
	for _, want := range []string{"enrolled", "first arm native", "form 17", "op-1", "2026-12-05"} {
		if !strings.Contains(in, want) {
			t.Fatalf("enrolled lines lack %q:\n%s", want, in)
		}
	}

	out := studyLines(participant, candidate.StudyEnrolment{
		FirstArm: "native", ConsentReference: "form 17", OperatorID: "op-1",
		EnrolledAt: &enrolledAt, WithdrawnAt: &withdrawnAt,
	})
	if !strings.Contains(out, "withdrawn 2026-12-07") {
		t.Fatalf("withdrawn lines:\n%s", out)
	}
}
