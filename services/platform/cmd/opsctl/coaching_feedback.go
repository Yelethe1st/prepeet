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
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/operations"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// What candidates said about the coaching they were shown (ART-09, QUA-06).
//
// ART-09 built the table and recorded, honestly, that the read had nowhere
// to run from: both database roles are NOBYPASSRLS and the only policy
// scoped to one candidate, so a query counting rejections across
// candidates returned an empty result rather than an error. A report that
// silently answers "none" is worse than no report, because somebody will
// believe it.
//
// This is that read, on the path the ticket named and the controller's
// own measurements already use: a select-only operator policy, audited
// before it opens, so a read across candidates is a read a named person
// made.
//
// The rate is the measurement. An individual rejection says nothing on its
// own and is deliberately not actionable on its own: "this was harsh" and
// "this did not describe me" arrive as the same thumb, and only the second
// is a quality signal. What this prints is a rate per artifact version,
// which is the thing a person can act on.

// minimumVerdicts is how many answers a rate needs before it is worth
// reading. Below it the numbers describe the handful of people who
// answered rather than the coaching, and a hundred percent of two is the
// most misleading figure this table can produce.
const minimumVerdicts = 10

func showCoachingFeedback(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	days := 30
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
			"feedback is a read a named person makes")
	}

	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	console := operations.NewConsole(pool, wiring.NewBacklog(outbox.New(pool)))
	acting := operations.Operator{UserID: operator, RequestID: id.New().String()}
	if err := console.Observe(ctx, acting, "evaluation.insight_feedback",
		fmt.Sprintf("coaching feedback over %d day(s)", days)); err != nil {
		return err
	}

	rates, err := evaluation.NewStore(pool).InsightFeedbackSince(ctx, operator, since)
	if err != nil {
		return err
	}
	fmt.Print(renderFeedback(rates, days))
	return nil
}

// renderFeedback prints the rates, thin ones marked rather than hidden.
//
// Marked rather than dropped, because "nobody has answered about this
// artifact" is itself worth seeing: an insight nobody responds to is a
// different problem from one everybody rejects, and hiding the first would
// make the table look healthier the less anybody used it.
func renderFeedback(rates []evaluation.InsightRate, days int) string {
	var out strings.Builder
	fmt.Fprintf(&out, "coaching feedback, last %d day(s)\n\n", days)
	if len(rates) == 0 {
		out.WriteString("  no verdicts in this window.\n\n")
		out.WriteString("  This means nobody pressed a thumb, not that the coaching was right.\n")
		return out.String()
	}

	sorted := append([]evaluation.InsightRate(nil), rates...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Verdicts >= minimumVerdicts && sorted[j].Verdicts >= minimumVerdicts {
			return sorted[i].Share() > sorted[j].Share()
		}
		return sorted[i].Verdicts > sorted[j].Verdicts
	})

	fmt.Fprintf(&out, "  %-18s %-10s %-22s %8s %10s %s\n",
		"artifact", "policy", "insight", "verdicts", "unhelpful", "share")
	for _, rate := range sorted {
		name := rate.Kind
		if rate.Dimension != "" {
			name = rate.Kind + "/" + rate.Dimension
		}
		share := fmt.Sprintf("%.0f%%", rate.Share()*100)
		if rate.Verdicts < minimumVerdicts {
			// Not a percentage yet. A hundred percent of two is the most
			// misleading number this table can produce.
			share = "too few"
		}
		fmt.Fprintf(&out, "  %-18s %-10s %-22s %8d %10d %s\n",
			short(rate.ArtifactDigest), rate.PolicyVersion, name,
			rate.Verdicts, rate.Unhelpful, share)
	}

	out.WriteString("\nA thumbs down means \"this did not describe me\", which is a quality\n")
	out.WriteString("signal about an artifact version. It does not mean the coaching was\n")
	out.WriteString("harsh, and an individual verdict is not actionable on its own.\n")
	return out.String()
}

// short is a digest at the length a person compares by eye.
func short(digest string) string {
	trimmed := strings.TrimPrefix(digest, "sha256:")
	if len(trimmed) > 16 {
		return trimmed[:16]
	}
	return trimmed
}
