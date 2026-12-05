package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// studyMembership answers whether a session is in the engine comparison
// (ICT-21). The candidate context's store satisfies it.
type studyMembership interface {
	InEngineStudy(ctx context.Context, userID, sessionID string) (bool, error)
}

// outsideStudy runs next only for sessions outside the engine comparison.
//
// DEC-41 keeps every study session out of skills, progression, goals and
// readiness, whichever arm it ran on: the native arm is an interview the
// controller did not govern, and an ungoverned interview must not become
// evidence about a person. Wrapping the handlers that write a person's record
// keeps the rule in one place rather than in each of them.
//
// Only practice is asked: screening is never in the study, and the study
// record is the candidate's own, so it is not read on an employer's path. A
// read that fails fails the event, which is retried, rather than letting a
// study session into progression for good.
func outsideStudy(study studyMembership, next outbox.HandlerFunc) outbox.HandlerFunc {
	return func(ctx context.Context, event outbox.Pending) error {
		if event.Purpose != "practice" {
			return next(ctx, event)
		}
		var payload struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf("decoding %s: %w", event.Type, err)
		}
		in, err := study.InEngineStudy(ctx, event.Actor.ID, payload.SessionID)
		if err != nil {
			return fmt.Errorf("reading whether the session is in the engine study: %w", err)
		}
		if in {
			return nil
		}
		return next(ctx, event)
	}
}
