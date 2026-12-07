package main

import (
	"strings"
	"testing"
	"time"
)

// ADR-0026, decision 3: a deploy is refused once a reachable standard library
// advisory has had a fixed Go release available for more than 14 days. Pull
// requests keep reporting without failing; only the deploy policy reads dates.

var deployDay = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func stdlibReport(published string) string {
	return configLine +
		osvLine("GO-2026-0100", published) +
		calledFinding("GO-2026-0100", "v1.26.12", "stdlib", "Parse")
}

func decideDeploy(t *testing.T, report string, policy deployPolicy) deployVerdict {
	t.Helper()
	decided, err := gate(strings.NewReader(report))
	if err != nil {
		t.Fatalf("gate() returned error: %v", err)
	}
	return decided.deploy(policy)
}

func TestAStdlibFixOlderThanTheGraceRefusesTheDeploy(t *testing.T) {
	t.Parallel()

	verdict := decideDeploy(t, stdlibReport("2026-12-01T00:00:00Z"), deployPolicy{Now: deployDay})

	if !verdict.Refused {
		t.Fatalf("a fix 19 days old did not refuse the deploy:\n%s", verdict.Report)
	}
	for _, want := range []string{"GO-2026-0100", "1.26.12", "make toolchain-bump"} {
		if !strings.Contains(verdict.Report, want) {
			t.Errorf("refusal does not name %q:\n%s", want, verdict.Report)
		}
	}
}

func TestAStdlibFixInsideTheGraceIsReportedNotRefused(t *testing.T) {
	t.Parallel()

	verdict := decideDeploy(t, stdlibReport("2026-12-10T00:00:00Z"), deployPolicy{Now: deployDay})

	if verdict.Refused {
		t.Fatalf("a fix 10 days old refused the deploy:\n%s", verdict.Report)
	}
	if !strings.Contains(verdict.Report, "GO-2026-0100") {
		t.Errorf("the pending advisory was not reported:\n%s", verdict.Report)
	}
}

// Exactly 14 days is still inside: "more than 14 days" is the ADR's wording.
func TestTheGraceIsInclusiveOfItsLastDay(t *testing.T) {
	t.Parallel()

	published := deployDay.Add(-deployGrace).Format(time.RFC3339)
	verdict := decideDeploy(t, stdlibReport(published), deployPolicy{Now: deployDay})

	if verdict.Refused {
		t.Fatalf("a fix exactly 14 days old refused the deploy:\n%s", verdict.Report)
	}
}

// A date the gate cannot read is not a date inside the grace. Treating it as
// fresh would let an advisory the database dated oddly pass forever.
func TestAnAdvisoryWithNoDateRefuses(t *testing.T) {
	t.Parallel()

	report := configLine + calledFinding("GO-2026-0101", "v1.26.12", "stdlib", "Parse")
	verdict := decideDeploy(t, report, deployPolicy{Now: deployDay})

	if !verdict.Refused {
		t.Fatalf("an undated advisory passed the deploy:\n%s", verdict.Report)
	}
	if !strings.Contains(verdict.Report, "no publication date") {
		t.Errorf("refusal does not say the date was missing:\n%s", verdict.Report)
	}
}

// The override is explicit and logged: it passes, and the output says who
// passed it and why, so the monthly operations check can find every use.
func TestAnOverridePassesAndIsLogged(t *testing.T) {
	t.Parallel()

	policy := deployPolicy{Now: deployDay, Override: "incident 42, bump PR #310 open"}
	verdict := decideDeploy(t, stdlibReport("2026-11-01T00:00:00Z"), policy)

	if verdict.Refused {
		t.Fatalf("the override did not pass the deploy:\n%s", verdict.Report)
	}
	for _, want := range []string{"OVERRIDE", "incident 42, bump PR #310 open", "GO-2026-0100"} {
		if !strings.Contains(verdict.Report, want) {
			t.Errorf("override log does not name %q:\n%s", want, verdict.Report)
		}
	}
}

// The override covers the toolchain only. A called dependency vulnerability
// is refused on every build already, and the deploy is not where that changes.
func TestAnOverrideDoesNotPassADependencyVulnerability(t *testing.T) {
	t.Parallel()

	report := configLine + calledFinding("GO-2025-0200", "v1.2.3", "github.com/example/lib", "Parse")
	verdict := decideDeploy(t, report, deployPolicy{Now: deployDay, Override: "urgent"})

	if !verdict.Refused {
		t.Fatalf("the override passed a called dependency vulnerability:\n%s", verdict.Report)
	}
}

func TestACleanReportDeploys(t *testing.T) {
	t.Parallel()

	verdict := decideDeploy(t, configLine, deployPolicy{Now: deployDay})

	if verdict.Refused {
		t.Fatalf("a clean report refused the deploy:\n%s", verdict.Report)
	}
}

// An unreachable standard library advisory is a fact about the graph, as it is
// on pull requests, and does not hold a deploy.
func TestAnUncalledStdlibAdvisoryDoesNotRefuse(t *testing.T) {
	t.Parallel()

	report := configLine + osvLine("GO-2026-0102", "2026-01-01T00:00:00Z") + uncalledFinding("GO-2026-0102", "stdlib")
	verdict := decideDeploy(t, report, deployPolicy{Now: deployDay})

	if verdict.Refused {
		t.Fatalf("an uncalled stdlib advisory refused the deploy:\n%s", verdict.Report)
	}
}

func osvLine(id, published string) string {
	return `{"osv":{"id":"` + id + `","published":"` + published + `"}}` + "\n"
}
