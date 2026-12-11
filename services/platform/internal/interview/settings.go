package interview

import (
	"encoding/json"
	"fmt"
)

// SessionSettings is what a session was created with, as its config holds it.
//
// The config is this context's record, written once when the session is
// created, and its fields were read by an anonymous struct in eleven places
// across the api, the worker and this package, each declaring the one or two
// it wanted. A field renamed in one would have read empty in the others
// without saying so. Stated here, the names are written down once.
//
// Only the fields that mean something to an interview. A session's pinned
// personal requirements ride the same config but are progression's shape
// (progression.PinnedRequirement), and a retake's parent is read by RedoOf's
// own reader; each is decoded by whoever owns it.
type SessionSettings struct {
	Discipline     string `json:"discipline"`
	Role           string `json:"role"`
	Shape          string `json:"shape"`
	Minutes        int    `json:"minutes"`
	Persona        string `json:"persona"`
	JobDescription string `json:"job_description"`
}

// DecodeSettings reads a session's settings out of its config.
//
// The error is returned rather than absorbed, because the readers disagree
// about what an unreadable config means: a brief refuses to render, while an
// interruption style or a suggestion falls back to the default. Each decides.
func DecodeSettings(config []byte) (SessionSettings, error) {
	var settings SessionSettings
	if err := json.Unmarshal(config, &settings); err != nil {
		return SessionSettings{}, fmt.Errorf("interview: decoding the session settings: %w", err)
	}
	return settings, nil
}
