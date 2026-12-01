package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// Personal requirements judged when a practice evaluation completes (PRG-06).
//
// The one place that may see interview, evaluation and progression together,
// as with the competency observations beside it (ADR-0005). The session's
// config holds the requirements pinned at creation; the sealed input holds
// what was said; the seal says how the interview ended. requirements-judge-1
// reads them, and progression records one outcome per requirement, which is
// idempotent per session and requirement, so a redelivered event converges.

// sealedFetcher reads the sealed evaluation input from object storage.
type sealedFetcher interface {
	Fetch(ctx context.Context, key objectstore.Key) ([]byte, error)
}

// judgeRequirements records an outcome for every requirement a practice
// session pinned. A session that pinned none costs one config read.
func judgeRequirements(sessions *interview.Store, completer *interview.Completer,
	documents sealedFetcher, history *progression.Store, now func() time.Time,
) outbox.HandlerFunc {
	return func(ctx context.Context, event outbox.Pending) error {
		if event.Purpose != "practice" {
			// Personal requirements are practice's alone; screening has no
			// candidate-chosen criteria and must not grow any.
			return nil
		}
		var payload struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf("decoding %s: %w", event.Type, err)
		}
		session, err := sessions.Get(ctx, payload.SessionID, event.Purpose, event.Actor.ID, event.TenantID)
		if err != nil {
			return err
		}
		if len(pinnedOf(session.Config)) == 0 {
			return nil
		}

		receipt, err := completer.SealOf(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
		if err != nil {
			return fmt.Errorf("reading how the session ended: %w", err)
		}
		key, err := objectstore.SealedInputKey(session.Mode, session.TenantID, session.CandidateID, session.ID)
		if err != nil {
			return err
		}
		body, err := documents.Fetch(ctx, key)
		if err != nil {
			return fmt.Errorf("fetching the sealed input: %w", err)
		}
		sealed, err := evaluation.DecodeSealedInput(body)
		if err != nil {
			return err
		}

		owner := progression.Owner{Mode: session.Mode, CandidateID: session.CandidateID}
		// A requirement erased since the session began has nothing to record
		// against: erasure removed it and everything recorded with it, and
		// recording a result now would undo that.
		kept, err := history.Requirements(ctx, owner)
		if err != nil {
			return err
		}
		exists := make(map[string]bool, len(kept))
		for _, requirement := range kept {
			exists[requirement.ID] = true
		}
		for _, outcome := range requirementOutcomes(session.ID, session.Config, sealed, string(receipt.SealedBy), now()) {
			if !exists[outcome.RequirementID] {
				continue
			}
			if err := history.RecordOutcome(ctx, owner, outcome); err != nil {
				return err
			}
		}
		return nil
	}
}

// pinnedSessionConfig is the part of a session's config the judge reads.
type pinnedSessionConfig struct {
	Role         string `json:"role"`
	Shape        string `json:"shape"`
	Requirements []struct {
		RequirementID string                  `json:"requirement_id"`
		Version       int                     `json:"version"`
		Intent        string                  `json:"intent"`
		Criteria      []progression.Criterion `json:"criteria"`
	} `json:"requirements"`
}

func pinnedOf(config []byte) []progression.PersonalRequirement {
	var decoded pinnedSessionConfig
	if err := json.Unmarshal(config, &decoded); err != nil {
		return nil
	}
	pinned := make([]progression.PersonalRequirement, 0, len(decoded.Requirements))
	for _, requirement := range decoded.Requirements {
		pinned = append(pinned, progression.PersonalRequirement{
			ID: requirement.RequirementID, Intent: requirement.Intent,
			Version: requirement.Version, Criteria: requirement.Criteria,
		})
	}
	return pinned
}

// requirementOutcomes judges every pinned requirement against the sealed
// transcript. Pure, so the composition is tested without a worker.
func requirementOutcomes(sessionID string, config []byte, sealed evaluation.SealedInput,
	sealedBy string, at time.Time,
) []progression.RequirementOutcome {
	pinned := pinnedOf(config)
	if len(pinned) == 0 {
		return nil
	}
	var basis pinnedSessionConfig
	_ = json.Unmarshal(config, &basis)

	transcript := progression.SessionTranscript{
		// Only an interview that reached an ordinary end had a place for a
		// closing: the candidate ending it, the interviewer finishing, or a
		// retake's one answer landing. One that broke, ran out of time or
		// was abandoned left no room, and is not the candidate's omission.
		ClosingReached: sealedBy == string(interview.SealByCandidate) ||
			sealedBy == string(interview.SealByInterviewer) ||
			sealedBy == string(interview.SealByRetake),
	}
	for _, turn := range sealed.Turns {
		transcript.Utterances = append(transcript.Utterances, progression.Utterance{
			Sequence: turn.Sequence, Speaker: turn.Speaker, Text: turn.Text,
			StartMS: turn.StartMs, EndMS: turn.EndMs,
		})
	}

	outcomes := make([]progression.RequirementOutcome, 0, len(pinned))
	for _, requirement := range pinned {
		outcome := progression.JudgeSession(requirement, transcript, at)
		outcome.SessionID = sessionID
		outcome.RoleID = basis.Role
		outcome.ShapeID = basis.Shape
		outcomes = append(outcomes, outcome)
	}
	return outcomes
}
