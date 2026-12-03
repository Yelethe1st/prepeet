//go:build integration

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// PRG-06's metrics against real PostgreSQL, through the adapter the API
// serves: outcomes the candidate's sessions recorded, measured into one
// series per comparable set, with sessions in another shape kept apart.

func TestMetricsAreMeasuredFromTheCandidatesOwnOutcomes(t *testing.T) {
	ctx := context.Background()
	owner := newRequirementOwner(t)
	adapter := personalAdapter()
	adapter.catalogue = fixedCatalogue{catalogue: catalog.Catalogue{
		Roles:  []catalog.Role{{ID: "rl_swe", Title: "Senior Backend Engineer"}},
		Shapes: []catalog.Shape{{ID: "shape_behavioural", Name: "Behavioural"}},
	}}
	created, err := adapter.CreateRequirement(ctx, owner, "I want to open with a proper greeting")
	if err != nil {
		t.Fatal(err)
	}
	requirements, err := progression.NewStore(usagePool).Requirements(ctx, practiceOwner(owner))
	if err != nil || len(requirements) != 1 {
		t.Fatalf("requirements = %+v, %v", requirements, err)
	}
	requirement := requirements[0]

	record := func(shape string, demonstrated, opportunity bool) {
		t.Helper()
		var findings []progression.CriterionFinding
		if opportunity {
			findings = []progression.CriterionFinding{{
				CriterionID: requirement.Criteria[0].ID, Demonstrated: demonstrated, Evidence: []string{"turn:3"},
			}}
		}
		outcome := progression.Judge(requirement, findings, opportunity, time.Now().UTC())
		outcome.SessionID = id.New().String()
		outcome.RoleID, outcome.ShapeID = "rl_swe", shape
		if err := progression.NewStore(usagePool).RecordOutcome(ctx, practiceOwner(owner), outcome); err != nil {
			t.Fatalf("recording: %v", err)
		}
	}
	record("shape_behavioural", true, true)
	record("shape_behavioural", false, true)
	record("shape_behavioural", false, false) // no fair chance
	record("shape_technical", true, true)

	metrics, err := adapter.RequirementMetrics(ctx, owner)
	if err != nil {
		t.Fatalf("metrics: %v", err)
	}
	if len(metrics) != 2 {
		t.Fatalf("metrics = %+v, want the two shapes as two series", metrics)
	}
	behavioural := metrics[0]
	if behavioural.ShapeID != "shape_behavioural" {
		behavioural = metrics[1]
	}
	if behavioural.RequirementID != created.ID || behavioural.Assessed != 2 || behavioural.NotAssessable != 1 ||
		behavioural.Achieved != 1 || behavioural.NotDemonstrated != 1 {
		t.Fatalf("behavioural = %+v", behavioural)
	}
	if behavioural.Rate == nil || *behavioural.Rate != 0.5 || behavioural.Sufficiency != progression.EvidenceInsufficient {
		t.Fatalf("rate and sufficiency = %+v", behavioural)
	}
	if behavioural.EvidenceStanding != progression.EvidenceFresh || behavioural.Definition == "" {
		t.Fatalf("evidence and definition = %+v", behavioural)
	}
	if behavioural.RoleTitle != "Senior Backend Engineer" || behavioural.ShapeTitle != "Behavioural" {
		t.Fatalf("names = %q, %q", behavioural.RoleTitle, behavioural.ShapeTitle)
	}
	// A shape the catalogue no longer offers is named by its identifier
	// rather than dropped: the sessions still happened.
	technical := metrics[0]
	if technical.ShapeID != "shape_technical" {
		technical = metrics[1]
	}
	if technical.ShapeTitle != "shape_technical" {
		t.Fatalf("an unknown shape reads %q", technical.ShapeTitle)
	}

	// Another candidate has none of it.
	stranger, err := adapter.RequirementMetrics(ctx, newRequirementOwner(t))
	if err != nil || len(stranger) != 0 {
		t.Fatalf("a stranger reads %+v, %v", stranger, err)
	}
}

func TestMetricsWhoseNamesCannotBeReadFail(t *testing.T) {
	// Failing is better than inventing names, and better than silently
	// showing identifiers as though the catalogue had none.
	ctx := context.Background()
	owner := newRequirementOwner(t)
	adapter := personalAdapter()
	if _, err := adapter.CreateRequirement(ctx, owner, "I want to open with a proper greeting"); err != nil {
		t.Fatal(err)
	}
	requirements, err := progression.NewStore(usagePool).Requirements(ctx, practiceOwner(owner))
	if err != nil {
		t.Fatal(err)
	}
	outcome := progression.Judge(requirements[0], nil, false, time.Now().UTC())
	outcome.SessionID, outcome.RoleID, outcome.ShapeID = id.New().String(), "rl_swe", "shape_case"
	if err := progression.NewStore(usagePool).RecordOutcome(ctx, practiceOwner(owner), outcome); err != nil {
		t.Fatal(err)
	}
	adapter.catalogue = fixedCatalogue{err: errors.New("registry unavailable")}
	if _, err := adapter.RequirementMetrics(ctx, owner); err == nil {
		t.Fatal("metrics were answered without the catalogue")
	}
}
