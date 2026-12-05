package interviewtest_test

import (
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview/interviewtest"
)

func TestAPracticeSessionInheritsEverythingATestDoesNotName(t *testing.T) {
	session := interviewtest.Practice("00000000-0000-7000-8000-0000000000c1")

	if session.Mode != "practice" || session.TenantID != "" ||
		session.CandidateID != "00000000-0000-7000-8000-0000000000c1" ||
		session.BlueprintID != interviewtest.DefaultBlueprint || session.ID == "" {
		t.Fatalf("built %+v", session)
	}
}

func TestEverySessionGetsItsOwnIdentifier(t *testing.T) {
	// A shared identifier is how two tests in one package end up colliding.
	first, second := interviewtest.Practice("c"), interviewtest.Practice("c")
	if first.ID == second.ID {
		t.Fatal("two built sessions share an identifier")
	}
}

func TestATestCanNameTheBlueprint(t *testing.T) {
	if got := interviewtest.Practice("c", interviewtest.Blueprint("bp_erase")).BlueprintID; got != "bp_erase" {
		t.Fatalf("blueprint = %q", got)
	}
}
