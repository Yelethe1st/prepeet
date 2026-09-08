package interview

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/interview/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
)

// The reader criterion 20 was missing.
//
// Every measure was written at the seal and read by nothing, so "monitored
// with rollback" described a table. This is the aggregate an operator reads
// before deciding whether the stage stays where it is, and the recommendation
// is computed here rather than in the tool that prints it so a test can hold
// it to the objectives directly.
//
// Nothing here names a candidate. The rows are per session and the summary is
// across them, and the specification's rule stands: these numbers judge the
// controller and never the person.

// MeasuredSession is one sealed session's measurement as the reader sees it.
//
// The measures added after a session was sealed are pointers, and nil means
// the session predates the measure. Reading nil as zero would make every old
// interview a perfect one, so the summary counts what was measured separately
// from what it measured.
type MeasuredSession struct {
	SessionID    string
	Mode         string
	ModelVersion string
	SealedBy     SealOrigin
	MeasuredAt   time.Time

	QuestionsAsked    int
	FallbackQuestions int
	Interruptions     int
	DecisionsMeasured int
	MedianDecisionMS  int64
	SlowestDecisionMS int64
	ProposalsJudged   int
	ProposalsRefused  int
	ProposalsStale    int
	Reconnections     int
	CorrectionsAfter  int
	InputTokens       *int
	OutputTokens      *int
	UnknownUsage      int

	RequiredItems      *int
	RequiredReached    *int
	ClosedByTime       *int
	Reconstructions    *int
	RouteFallbacks     *int
	SkippedDisclosures *int
	DuplicateQuestions *int
	UnapprovedSpoken   *int
	// Breaches is nil where the session was never checked, and empty where
	// it was checked and met.
	Breaches []ObjectiveBreach
}

// MeasuredSince reads every measured session since a moment.
//
// Under an operator's identity rather than a tenant's or a candidate's: this
// is the aggregate across the deployment, opened by a select-only policy for
// a named person. It answers counts and durations and never content.
func (s *Store) MeasuredSince(ctx context.Context, operatorID string, since time.Time) ([]MeasuredSession, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: beginning the measurements read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetOperator(ctx, tx, operatorID); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).LoopMetricsSince(ctx, since)
	if err != nil {
		return nil, fmt.Errorf("interview: reading the measurements: %w", err)
	}
	sessions := make([]MeasuredSession, 0, len(rows))
	for _, row := range rows {
		measured := MeasuredSession{
			SessionID: row.SessionID, Mode: row.Mode, ModelVersion: row.ModelVersion,
			SealedBy: SealOrigin(row.SealedBy), MeasuredAt: row.MeasuredAt,
			QuestionsAsked: int(row.QuestionsAsked), FallbackQuestions: int(row.FallbackQuestions),
			Interruptions: int(row.Interruptions), DecisionsMeasured: int(row.DecisionsMeasured),
			MedianDecisionMS: row.MedianDecisionMs, SlowestDecisionMS: row.SlowestDecisionMs,
			ProposalsJudged: int(row.ProposalsJudged), ProposalsRefused: int(row.ProposalsRefused),
			ProposalsStale: int(row.ProposalsStale), Reconnections: int(row.Reconnections),
			CorrectionsAfter: int(row.CorrectionsAfterAction), UnknownUsage: int(row.ProposalsWithUnknownUsage),
			InputTokens: tokensFrom(row.InputTokens), OutputTokens: tokensFrom(row.OutputTokens),
			RequiredItems: optional(row.RequiredItems), RequiredReached: optional(row.RequiredReached),
			ClosedByTime: optional(row.ClosedByTime), Reconstructions: optional(row.Reconstructions),
			RouteFallbacks: optional(row.RouteFallbacks), SkippedDisclosures: optional(row.SkippedDisclosures),
			DuplicateQuestions: optional(row.DuplicateSpokenQuestions), UnapprovedSpoken: optional(row.UnapprovedSpokenQuestions),
		}
		if len(row.ObjectiveBreaches) > 0 {
			var breaches []ObjectiveBreach
			if err := json.Unmarshal(row.ObjectiveBreaches, &breaches); err == nil {
				if breaches == nil {
					breaches = []ObjectiveBreach{}
				}
				measured.Breaches = breaches
			}
		}
		sessions = append(sessions, measured)
	}
	return sessions, nil
}

func optional(value pgtype.Int4) *int {
	if !value.Valid {
		return nil
	}
	count := int(value.Int32)
	return &count
}

// Summary is the aggregate an operator reads.
type Summary struct {
	Sessions         int
	Controlled       int
	Checked          int
	QuestionsAsked   int
	Fallbacks        int
	RouteFallbacks   int
	Interruptions    int
	Reconnections    int
	Reconstructions  int
	CorrectionsAfter int
	ProposalsJudged  int
	ProposalsRefused int
	ProposalsStale   int
	// Latency across sessions: the median of each session's median, and
	// the 95th percentile of each session's slowest decision, because the
	// tail across a deployment is made of the turns candidates noticed.
	MedianDecisionMS int64
	TailDecisionMS   int64
	// Coverage across the sessions that measured it.
	RequiredItems   int
	RequiredReached int
	ClosedByTime    int
	// The three that must be zero, summed.
	SkippedDisclosures int
	DuplicateQuestions int
	UnapprovedSpoken   int
	// Cost, and how much of it is known.
	InputTokens  *int
	OutputTokens *int
	UnknownUsage int
	// Opportunity fairness, provisionally the platform's fairness measure
	// (DEC-19): of the sessions whose plan named required opportunities,
	// how many gave every one of them. A comparison across candidates'
	// conduct by the system, not across outcomes, and needing no data about
	// who the candidates are.
	OpportunityMeasured int
	OpportunityFull     int
	// BreachesByObjective is how many sessions breached each objective.
	BreachesByObjective map[string]int
	// EndingsByOrigin is how interviews ended.
	EndingsByOrigin map[SealOrigin]int
}

// Summarize folds measured sessions into the aggregate.
func Summarize(sessions []MeasuredSession) Summary {
	summary := Summary{
		BreachesByObjective: map[string]int{},
		EndingsByOrigin:     map[SealOrigin]int{},
	}
	var medians, slowest []int64
	for _, s := range sessions {
		summary.Sessions++
		summary.QuestionsAsked += s.QuestionsAsked
		summary.Fallbacks += s.FallbackQuestions
		summary.Interruptions += s.Interruptions
		summary.Reconnections += s.Reconnections
		summary.CorrectionsAfter += s.CorrectionsAfter
		summary.ProposalsJudged += s.ProposalsJudged
		summary.ProposalsRefused += s.ProposalsRefused
		summary.ProposalsStale += s.ProposalsStale
		summary.UnknownUsage += s.UnknownUsage
		summary.EndingsByOrigin[s.SealedBy]++
		if s.ProposalsJudged > 0 {
			summary.Controlled++
		}
		if s.DecisionsMeasured > 0 {
			medians = append(medians, s.MedianDecisionMS)
			slowest = append(slowest, s.SlowestDecisionMS)
		}
		if s.InputTokens != nil {
			summary.InputTokens = addTokens(summary.InputTokens, *s.InputTokens)
		}
		if s.OutputTokens != nil {
			summary.OutputTokens = addTokens(summary.OutputTokens, *s.OutputTokens)
		}
		summary.RequiredItems += deref(s.RequiredItems)
		summary.RequiredReached += deref(s.RequiredReached)
		if s.RequiredItems != nil && *s.RequiredItems > 0 {
			summary.OpportunityMeasured++
			if deref(s.RequiredReached) == *s.RequiredItems {
				summary.OpportunityFull++
			}
		}
		summary.ClosedByTime += deref(s.ClosedByTime)
		summary.Reconstructions += deref(s.Reconstructions)
		summary.RouteFallbacks += deref(s.RouteFallbacks)
		summary.SkippedDisclosures += deref(s.SkippedDisclosures)
		summary.DuplicateQuestions += deref(s.DuplicateQuestions)
		summary.UnapprovedSpoken += deref(s.UnapprovedSpoken)
		if s.Breaches != nil {
			summary.Checked++
			for _, breach := range s.Breaches {
				summary.BreachesByObjective[breach.Objective.ID]++
			}
		}
	}
	summary.MedianDecisionMS = percentile(medians, 50)
	summary.TailDecisionMS = percentile(slowest, 95)
	return summary
}

func deref(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

// percentile is the nearest-rank percentile of the values, zero for none.
func percentile(values []int64, p int) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a] < sorted[b] })
	rank := (p*len(sorted) + 99) / 100
	if rank < 1 {
		rank = 1
	}
	return sorted[rank-1]
}

// Recommendation is what the reader tells an operator to do.
type Recommendation struct {
	// Rollback is whether the stage should come down.
	Rollback bool
	// Reasons are why, one per finding, in the terms an operator acts in.
	Reasons []string
	// Lever is the exact thing to change. Rolling back is a configuration
	// change and not a code change, and the reader says which one.
	Lever string
}

// tailTargetMS is the p95 target for deciding the next action, from the
// service objectives, and the one latency objective the aggregate can speak
// to.
const tailTargetMS = 1_500

// Recommend answers whether the measurements say to roll back.
//
// Any breach of an objective that must be zero is a rollback: there is no
// acceptable frequency for asking somebody the same question twice, speaking
// words nothing approved, or skipping a disclosure the interview owed. A tail
// past its target is a rollback too. Nothing here is a judgement about a
// candidate, and a summary with nothing measured recommends nothing rather
// than recommending that all is well.
func Recommend(summary Summary) Recommendation {
	recommendation := Recommendation{Lever: "set PREPEET_CONTROLLER_STAGE=current-only and restart the api"}
	if summary.Sessions == 0 {
		recommendation.Reasons = append(recommendation.Reasons,
			"no sessions have been measured, so nothing is known either way")
		return recommendation
	}
	for _, objective := range Objectives() {
		if objective.Kind != ObjectiveNever {
			continue
		}
		if count := summary.BreachesByObjective[objective.ID]; count > 0 {
			recommendation.Rollback = true
			recommendation.Reasons = append(recommendation.Reasons, fmt.Sprintf(
				"%d session(s) breached %q, and the target is never", count, objective.ID))
		}
	}
	if summary.TailDecisionMS > tailTargetMS {
		recommendation.Rollback = true
		recommendation.Reasons = append(recommendation.Reasons, fmt.Sprintf(
			"the slowest decision at p95 is %dms against a %dms target", summary.TailDecisionMS, tailTargetMS))
	}
	if summary.Checked < summary.Sessions {
		recommendation.Reasons = append(recommendation.Reasons, fmt.Sprintf(
			"%d of %d sessions predate the objective checker and say nothing about the three zeros",
			summary.Sessions-summary.Checked, summary.Sessions))
	}
	if !recommendation.Rollback {
		recommendation.Reasons = append(recommendation.Reasons, "no objective is breached in the window")
	}
	return recommendation
}
