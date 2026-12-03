package main

import (
	"context"
	"errors"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// The candidate's own confidence for one practice session (PRG-06).
//
// Composed here because it needs two contexts: interview proves the
// session is the caller's own practice session, and progression stores the
// rating, in its own table and apart from every evaluated reading.

// errNoProgression says the adapter was built without the progression
// store, which would leave a rating with nowhere to go.
var errNoProgression = errors.New("confidence: no progression store is configured")

// Confidence answers the caller's own ratings for one of their practice
// sessions.
func (a interviewAdapter) Confidence(ctx context.Context, userID, sessionID string) (api.ConfidenceView, error) {
	// IAM-06: proven practice first. The progression read below is keyed
	// to the person, not the session's mode, so without this a screening
	// session's identifier would read as one with no answers.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.ConfidenceView{}, err
	}
	if a.history == nil {
		return api.ConfidenceView{}, errNoProgression
	}
	reports, err := a.history.SessionSelfReports(ctx, progression.Owner{Mode: "practice", CandidateID: userID}, sessionID)
	if err != nil {
		return api.ConfidenceView{}, err
	}
	var view api.ConfidenceView
	for _, report := range reports {
		rating := &api.SelfRatingView{Rating: report.Rating, ReportedAt: report.ReportedAt}
		if report.Phase == progression.SelfReportBefore {
			view.Before = rating
		} else {
			view.After = rating
		}
	}
	return view, nil
}

// RecordConfidence records or corrects one phase's rating and answers both.
func (a interviewAdapter) RecordConfidence(ctx context.Context, userID, sessionID, phase string, rating int) (api.ConfidenceView, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.ConfidenceView{}, err
	}
	if a.history == nil {
		return api.ConfidenceView{}, errNoProgression
	}
	report, err := progression.NewSelfReport(sessionID, phase, rating, time.Now().UTC())
	if err != nil {
		return api.ConfidenceView{}, api.ErrConfidenceInvalid
	}
	if err := a.history.RecordSelfReport(ctx, progression.Owner{Mode: "practice", CandidateID: userID}, report); err != nil {
		return api.ConfidenceView{}, err
	}
	return a.Confidence(ctx, userID, sessionID)
}
