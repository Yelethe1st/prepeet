package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/operations"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// showMetrics prints what the controller's sessions measured, and whether to
// roll back.
//
// A reader rather than a dashboard, because a dashboard is a deployment and
// this is a decision an operator makes at a terminal. The recommendation is
// the domain's own, so the tool cannot soften it; a rollback recommendation
// exits non-zero so a runbook step that calls this refuses to continue.
func showMetrics(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	days := 7
	for i := 0; i < len(args); i++ {
		if args[i] == "--days" && i+1 < len(args) {
			parsed, err := strconv.Atoi(args[i+1])
			if err != nil || parsed <= 0 {
				return fmt.Errorf("--days wants a positive number of days, not %q", args[i+1])
			}
			days = parsed
			i++
		}
	}
	operator := strings.TrimSpace(os.Getenv("PREPEET_OPERATOR"))
	if operator == "" {
		return fmt.Errorf("PREPEET_OPERATOR is required: a read across every candidate's " +
			"interview is a read a named person makes")
	}
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	// Audited before it is read, and bound to a real account by the audit
	// row's foreign key: an operator identity that names nobody fails here
	// rather than opening the read.
	console := operations.NewConsole(pool, wiring.NewBacklog(outbox.New(pool)))
	acting := operations.Operator{UserID: operator, RequestID: id.New().String()}
	if err := console.Observe(ctx, acting, "interview.loop_metrics",
		fmt.Sprintf("controller metrics over %d day(s)", days)); err != nil {
		return err
	}
	sessions, err := interview.NewStore(pool).MeasuredSince(ctx, operator, since)
	if err != nil {
		return err
	}
	summary := interview.Summarize(sessions)
	fmt.Print(renderSummary(summary, days))

	recommendation := interview.Recommend(summary)
	fmt.Println()
	for _, reason := range recommendation.Reasons {
		fmt.Printf("  %s\n", reason)
	}
	if recommendation.Rollback {
		return fmt.Errorf("roll back: %s", recommendation.Lever)
	}
	fmt.Println("hold: nothing here says to roll back. The lever, when it is needed:")
	fmt.Printf("  %s\n", recommendation.Lever)
	return nil
}

// renderSummary lays the aggregate out for a person, one measure per line and
// every rate beside the count it came from, so a rate over three sessions is
// not read as a rate over three hundred.
func renderSummary(summary interview.Summary, days int) string {
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	rate := func(part, whole int) string {
		if whole == 0 {
			return "n/a"
		}
		return fmt.Sprintf("%.0f%%", 100*float64(part)/float64(whole))
	}

	line("controller measurements, last %d day(s)", days)
	line("  sessions measured        %d (%d controlled, %d checked against objectives)",
		summary.Sessions, summary.Controlled, summary.Checked)
	line("  latency                  median decision %dms, p95 of slowest %dms",
		summary.MedianDecisionMS, summary.TailDecisionMS)
	line("  repetition               %d question(s) spoken twice", summary.DuplicateQuestions)
	line("  fallback                 %d template question(s), %d route fallback(s) of %d asked",
		summary.Fallbacks, summary.RouteFallbacks, summary.QuestionsAsked)
	line("  coverage                 %d of %d required opportunities given (%s), %d closed by time",
		summary.RequiredReached, summary.RequiredItems, rate(summary.RequiredReached, summary.RequiredItems),
		summary.ClosedByTime)
	line("  interruption             %d connection interruption(s), %d reconnection(s)",
		summary.Interruptions, summary.Reconnections)
	line("  reconstruction           %d agent restart(s) with state to rebuild", summary.Reconstructions)
	line("  refusals                 %d of %d proposals refused (%s), %d stale",
		summary.ProposalsRefused, summary.ProposalsJudged, rate(summary.ProposalsRefused, summary.ProposalsJudged),
		summary.ProposalsStale)
	line("  corrections after action %d", summary.CorrectionsAfter)
	line("  disclosures skipped      %d", summary.SkippedDisclosures)
	line("  unapproved utterances    %d", summary.UnapprovedSpoken)

	origins := make([]string, 0, len(summary.EndingsByOrigin))
	for origin, count := range summary.EndingsByOrigin {
		origins = append(origins, fmt.Sprintf("%s %d", origin, count))
	}
	sort.Strings(origins)
	line("  completion               %s", strings.Join(origins, ", "))

	switch {
	case summary.InputTokens == nil && summary.OutputTokens == nil:
		line("  cost                     not reported by any route")
	default:
		known := ""
		if summary.UnknownUsage > 0 {
			known = fmt.Sprintf(" (a floor: %d attempt(s) reported nothing)", summary.UnknownUsage)
		}
		line("  cost                     %d in, %d out tokens%s", deref(summary.InputTokens), deref(summary.OutputTokens), known)
	}
	// Opportunity fairness, the provisional measure DEC-19 chose so that a
	// number exists to act on: the system's conduct compared across
	// candidates, needing nothing about who they are. Outcome fairness
	// stays undefined and unmeasured, and the line says which this is.
	line("  fairness (opportunity)   %d of %d sessions received every required opportunity (%s); "+
		"outcome fairness undefined, no demographic data held",
		summary.OpportunityFull, summary.OpportunityMeasured, rate(summary.OpportunityFull, summary.OpportunityMeasured))

	if len(summary.BreachesByObjective) > 0 {
		ids := make([]string, 0, len(summary.BreachesByObjective))
		for id := range summary.BreachesByObjective {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		line("  objectives breached")
		for _, id := range ids {
			line("    %-34s %d session(s)", id, summary.BreachesByObjective[id])
		}
	}
	return out.String()
}

func deref(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}
