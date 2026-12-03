package main

import (
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
)

// What the operator reads before and after an erasure. The plan must say
// what goes and what stays, and must not offer the next command while a
// session is still running.

func samplePlan(running int64) privacy.Plan {
	return privacy.Plan{
		RequestID: "01a2387b-42fd-7000-98ef-5508e3739fa5", PersonID: "person-1",
		Erase: []privacy.Area{
			{Area: "practice sessions", Amount: 4},
			{Area: "practice sessions still running", Amount: running},
		},
		Keep: []privacy.Area{{Area: "screening interviews (an employer's hiring record)", Amount: 1}},
	}
}

func TestAPlanSaysWhatGoesAndWhatStays(t *testing.T) {
	out := planLines(samplePlan(0))
	for _, want := range []string{"Will erase:", "4  practice sessions", "Will keep:",
		"employer's hiring record", "consent", "opsctl privacy erase 01a2387b"} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan lacks %q:\n%s", want, out)
		}
	}
}

func TestAPlanWithARunningSessionSaysToWait(t *testing.T) {
	out := planLines(samplePlan(1))
	if !strings.Contains(out, "WAIT") || strings.Contains(out, "Run: opsctl privacy erase") {
		t.Fatalf("a running session's plan offers the erase:\n%s", out)
	}
}

func TestAReportSaysWhatWasErased(t *testing.T) {
	out := reportLines(privacy.Report{
		RequestID: "r-1", Erased: []privacy.Area{{Area: "goals", Amount: 2}}, Objects: 7,
	})
	if !strings.Contains(out, "2  goals") || !strings.Contains(out, "7  stored files") {
		t.Fatalf("report:\n%s", out)
	}
}

func TestPlanAndEraseTakeOneRequestID(t *testing.T) {
	for _, args := range [][]string{{}, {"a", "b"}, {"not-an-id"}} {
		if _, err := requestArgument(args, "erase"); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	if got, err := requestArgument([]string{"01a2387b-42fd-7000-98ef-5508e3739fa5"}, "plan"); err != nil || got == "" {
		t.Fatalf("a request id was refused: %v", err)
	}
}
