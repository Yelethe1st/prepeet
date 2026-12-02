//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
)

// IAM-06's other direction on the read side. Every candidate-facing practice
// route reads under the candidate's owner scope, and that scope admits the
// candidate's screening sessions as well as their practice ones (migration
// 0059). A practice read that trusted the scope alone would show a screening
// transcript, recording or evaluation outside the disclosure policy the
// employer's jurisdiction set (SCR-07), and a retake would branch a hiring
// interview into practice. Each must answer a screening session exactly as
// one that does not exist.

func TestThePracticeReadsDoNotReachAScreeningInterview(t *testing.T) {
	ctx := context.Background()
	setup, sessionID := readyScreening(t)
	adapter := liveAdapter()
	adapter.results = evaluation.NewStore(usagePool)
	candidate := setup.candidate

	reads := map[string]func() error{
		"session":    func() error { _, err := adapter.GetPractice(ctx, candidate, sessionID); return err },
		"transcript": func() error { _, err := adapter.Transcript(ctx, candidate, sessionID); return err },
		"recording":  func() error { _, err := adapter.Recording(ctx, candidate, sessionID); return err },
		"results":    func() error { _, err := adapter.Results(ctx, candidate, sessionID); return err },
		"review":     func() error { _, err := adapter.Review(ctx, candidate, sessionID); return err },
		"delivery":   func() error { _, err := adapter.Delivery(ctx, candidate, sessionID); return err },
		"requirement outcomes": func() error {
			_, err := adapter.RequirementOutcomes(ctx, candidate, sessionID)
			return err
		},
		"insight feedback": func() error {
			return adapter.RecordInsightFeedback(ctx, candidate, sessionID, api.InsightFeedbackInput{})
		},
		// A write, but on the same footing: a practice retake of a screening
		// answer would branch a hiring interview into the practice record.
		"retake": func() error { _, err := adapter.CreateRedo(ctx, candidate, sessionID, 1); return err },
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			if err := read(); !errors.Is(err, api.ErrSessionMissing) {
				t.Fatalf("err = %v, want the screening session answered as missing", err)
			}
		})
	}
}

func TestThePracticeHistoryListsNoScreeningInterview(t *testing.T) {
	ctx := context.Background()
	setup, sessionID := readyScreening(t)
	listed, err := liveAdapter().MySessions(ctx, setup.candidate)
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range listed {
		if session.ID == sessionID || session.Mode != "practice" {
			t.Fatalf("the practice history lists %s (%s)", session.ID, session.Mode)
		}
	}
}
