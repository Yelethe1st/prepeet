package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
)

// The boundary between the context that judges a plan and the one that
// decides what a workspace may do with it.
//
// The severity crosses as a bare string, because neither side may import the
// other. That makes a rename silent in the worst possible direction: the
// library reads "violation" to decide whether to refuse, so a severity it does
// not recognise reads as not-a-violation, and a plan that treats two roles
// unequally would be drafted, approved and published with nothing failing
// anywhere a developer looks.

func TestTheSeverityTheLibraryRefusesOnIsTheOneTheReviewProduces(t *testing.T) {
	// Asserted in the one place both vocabularies are visible. If interview
	// renames its severity, this fails; without it, the rename would silently
	// stop the library refusing anything at all.
	review := interview.PlanReview{
		Findings: []interview.PlanFinding{
			{Code: interview.PlanUnequalAcrossRoles, Severity: interview.PlanViolation},
		},
	}

	translated := tenantadmin.PlanReview{Findings: findingsFor(review)}

	if !translated.Blocked() {
		t.Fatalf("a violation did not block: %+v", translated.Findings)
	}
}

func TestAnObservationDoesNotBlock(t *testing.T) {
	// The other half of the same rename hazard, from the other direction: an
	// observation that started blocking would refuse plans nobody asked it to
	// refuse, and an author would have no way to publish a plan that is merely
	// a trade-off.
	review := interview.PlanReview{
		Findings: []interview.PlanFinding{
			{Code: interview.PlanCompetencyUnreached, Severity: interview.PlanObservation},
		},
	}

	translated := tenantadmin.PlanReview{Findings: findingsFor(review)}

	if translated.Blocked() {
		t.Fatalf("an observation blocked: %+v", translated.Findings)
	}
}

func TestEveryFindingCrossesWithItsCodeAndDetail(t *testing.T) {
	// The code is what a screen groups by and the detail is what an author
	// reads. A finding arriving with neither is a refusal somebody cannot act
	// on.
	review := interview.PlanReview{
		Findings: []interview.PlanFinding{
			{Code: "A", Severity: interview.PlanViolation, Detail: "the first thing"},
			{Code: "B", Severity: interview.PlanObservation, Detail: "the second thing"},
		},
	}

	findings := findingsFor(review)

	if len(findings) != 2 {
		t.Fatalf("findings = %+v", findings)
	}
	for index, want := range []string{"the first thing", "the second thing"} {
		if findings[index].Detail != want {
			t.Fatalf("detail %d = %q", index, findings[index].Detail)
		}
		if findings[index].Code == "" {
			t.Fatalf("finding %d crossed with no code", index)
		}
	}
	// Order survives, because the review sorts worst first and an author reads
	// the top of the list.
	if findings[0].Code != "A" {
		t.Fatalf("order = %+v", findings)
	}
}

func TestAnUnparseablePlanIsAnErrorRatherThanAnEmptyReview(t *testing.T) {
	// An empty review has no violations, so returning one for a body that is
	// not a plan at all would report it as fine.
	reviewer := newPlanReviewer(nil)

	_, err := reviewer.Review(context.Background(), json.RawMessage(`{"schema_version":"1.0"}`))

	if err == nil {
		t.Fatal("a plan at the wrong schema reviewed as usable")
	}
}
