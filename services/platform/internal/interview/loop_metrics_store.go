package interview

import (
	"context"
	"encoding/json"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/interview/db"
)

// Writing a session's loop measurement, split out of Completer.measure so each
// write is one named step and measure stays within ADR-0027's ratchet.
//
// All of it runs in the caller's transaction: the counts, the quality line,
// the outcomes and the turn steps land together or not at all.

// writeLoopMetrics writes every part of one session's measurement.
func writeLoopMetrics(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	for _, write := range []func(context.Context, *db.Queries, Session, LoopMetrics) error{
		insertLoopCounts, recordLoopQuality, recordLoopOutcomes, recordTurnSteps, recordSemanticClose,
		recordPromptCache,
		recordSpeculation,
		recordRefusalRecovery,
	} {
		if err := write(ctx, q, session, metrics); err != nil {
			return err
		}
	}
	return nil
}

// insertLoopCounts writes the counts every measured session has.
func insertLoopCounts(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	return q.InsertLoopMetrics(ctx, db.InsertLoopMetricsParams{
		SessionID: session.ID, CandidateID: session.CandidateID, TenantID: session.TenantID,
		Mode: metrics.Mode, Shape: metrics.Shape,
		PlanReference: metrics.PlanReference, PlanDigest: metrics.PlanDigest,
		ModelVersion: metrics.ModelVersion, SealedBy: string(metrics.SealedBy),
		QuestionsAsked:         int32(metrics.QuestionsAsked),
		CandidateTurns:         int32(metrics.CandidateTurns),
		CandidateFinalSegments: int32(metrics.CandidateFinalSegments),
		FallbackQuestions:      int32(metrics.FallbackQuestions),
		Interruptions:          int32(metrics.Interruptions),
		ActiveSeconds:          int32(metrics.ActiveSeconds),
		DecisionsMeasured:      int32(metrics.DecisionsMeasured),
		MedianDecisionMs:       metrics.MedianDecisionMS,
		SlowestDecisionMs:      metrics.SlowestDecisionMS,
		ModelEndDidNotSeal:     metrics.ModelEndDidNotSeal,
	})
}

// recordLoopQuality writes the controller's quality line.
func recordLoopQuality(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	// The quality line, written separately so a session measured before it
	// existed keeps its counts and simply has no quality: back-filling
	// zeroes would read as a perfect run.
	return q.RecordLoopQuality(ctx, db.RecordLoopQualityParams{
		SessionID:                session.ID,
		ProposalsJudged:          int32(metrics.ProposalsJudged),
		ProposalsAccepted:        int32(metrics.ProposalsAccepted),
		ProposalsStale:           int32(metrics.ProposalsStale),
		ProposalsRefused:         int32(metrics.ProposalsRefused),
		TurnsClosedBySilence:     int32(metrics.TurnsClosedBySilence),
		TurnsClosedByExplicitEnd: int32(metrics.TurnsClosedByExplicitEnd),
		BargeIns:                 int32(metrics.BargeIns),
		Reconnections:            int32(metrics.Reconnections),
		OverranTargetSeconds:     int32(metrics.OverranTargetSeconds),
		ClosingReserveBreach:     metrics.ClosingReserveBreach,
		CorrectionsAfterAction:   int32(metrics.CorrectionsAfterAction),
		InputTokens:              nullableTokens(metrics.InputTokens),
		OutputTokens:             nullableTokens(metrics.OutputTokens),
		// The count travels with the totals, because a total without it
		// cannot be told from a floor under one.
		ProposalsWithUnknownUsage: int32(metrics.ProposalsWithUnknownUsage),
	})
}

// recordLoopOutcomes writes the coverage and objective outcomes.
func recordLoopOutcomes(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	breaches, err := json.Marshal(metrics.ObjectiveBreaches)
	if err != nil {
		return err
	}
	return q.RecordLoopOutcomes(ctx, db.RecordLoopOutcomesParams{
		SessionID:                 session.ID,
		RequiredItems:             int32(metrics.RequiredItems),
		RequiredReached:           int32(metrics.RequiredReached),
		ClosedByTime:              int32(metrics.ClosedByTime),
		Reconstructions:           int32(metrics.Reconstructions),
		RouteFallbacks:            int32(metrics.RouteFallbacks),
		SkippedDisclosures:        int32(metrics.SkippedDisclosures),
		DuplicateSpokenQuestions:  int32(metrics.DuplicateSpokenQuestions),
		UnapprovedSpokenQuestions: int32(metrics.UnapprovedSpokenQuestions),
		ObjectiveBreaches:         breaches,
	})
}

// recordTurnSteps writes where each reply's time went (ICT-16). Nothing is
// written for a session whose agent recorded no timings, so it stays null:
// unmeasured, rather than measured and empty.
func recordTurnSteps(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	if len(metrics.TurnSteps) == 0 {
		return nil
	}
	steps, err := json.Marshal(metrics.TurnSteps)
	if err != nil {
		return err
	}
	return q.RecordTurnSteps(ctx, db.RecordTurnStepsParams{SessionID: session.ID, TurnSteps: steps})
}

// recordSemanticClose writes how the semantic close behaved (ICT-18). Nothing
// is written for a session the classifier never acted in, so it stays null.
func recordSemanticClose(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	if metrics.SemanticClose == nil {
		return nil
	}
	counts, err := json.Marshal(metrics.SemanticClose)
	if err != nil {
		return err
	}
	return q.RecordSemanticClose(ctx, db.RecordSemanticCloseParams{SessionID: session.ID, SemanticClose: counts})
}

// recordPromptCache writes what the prompt cache served (ICT-20). Nothing is
// written for a session whose route reported no counts, so it stays null.
func recordPromptCache(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	if metrics.PromptCache == nil {
		return nil
	}
	counts, err := json.Marshal(metrics.PromptCache)
	if err != nil {
		return err
	}
	return q.RecordPromptCache(ctx, db.RecordPromptCacheParams{SessionID: session.ID, PromptCache: counts})
}

// recordSpeculation writes how speculation fared (ICT-19). Nothing is written
// for a session that never speculated, so it stays null.
func recordSpeculation(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	if metrics.Speculation == nil {
		return nil
	}
	counts, err := json.Marshal(metrics.Speculation)
	if err != nil {
		return err
	}
	return q.RecordSpeculation(ctx, db.RecordSpeculationParams{SessionID: session.ID, Speculation: counts})
}

// recordRefusalRecovery writes how recoveries after two refusals fared
// (ADR-0030). Nothing is written for a session that never needed one, so it
// stays null.
func recordRefusalRecovery(ctx context.Context, q *db.Queries, session Session, metrics LoopMetrics) error {
	if metrics.RefusalRecovery == nil {
		return nil
	}
	counts, err := json.Marshal(metrics.RefusalRecovery)
	if err != nil {
		return err
	}
	return q.RecordRefusalRecovery(ctx, db.RecordRefusalRecoveryParams{SessionID: session.ID, RefusalRecovery: counts})
}
