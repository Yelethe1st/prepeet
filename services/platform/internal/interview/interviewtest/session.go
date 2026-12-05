// Package interviewtest builds interview values for tests (T-18, PLT-10's
// last box).
//
// A test should state what matters to it and inherit the rest. The practice
// session was written out field by field in suite after suite, each choosing
// its own identifier scheme and blueprint name; here it is built once, with a
// fresh identifier every time so two tests can never collide on one, and a
// test names only what its assertion depends on. Like net/http/httptest, it
// is ordinary code that only tests import.
package interviewtest

import (
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// DefaultBlueprint is the blueprint a session is built with unless a test
// names one.
const DefaultBlueprint = "bp_test"

// Option changes one thing about a built session.
type Option func(*interview.Session)

// Blueprint builds the session against a named blueprint.
func Blueprint(blueprintID string) Option {
	return func(session *interview.Session) { session.BlueprintID = blueprintID }
}

// Practice is a new practice session for a candidate: a fresh identifier,
// practice mode, no tenant, and the default blueprint unless changed.
func Practice(candidateID string, options ...Option) interview.Session {
	session := interview.Session{
		ID:          id.New().String(),
		Mode:        "practice",
		CandidateID: candidateID,
		BlueprintID: DefaultBlueprint,
	}
	for _, option := range options {
		option(&session)
	}
	return session
}
