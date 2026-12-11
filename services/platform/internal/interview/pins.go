package interview

import (
	"encoding/json"
	"fmt"
)

// PinnedInput is one artifact a session was composed against, as its bundle
// records it.
//
// The bundle is this context's record (Store.Bundle reads it), and the shape
// of its pins was decoded by a private copy in six adapters across the api and
// the worker. One field added to the composer's output would have had to be
// added six times, and a copy that missed it would read empty without saying
// so. Read here, the shape is stated once.
type PinnedInput struct {
	ArtifactType string `json:"artifact_type"`
	Reference    string `json:"reference"`
	Version      string `json:"version"`
	Digest       string `json:"digest"`
}

// Pins is everything a bundle pinned, in the order the composer wrote it.
type Pins []PinnedInput

// DecodePins reads the pins out of a session bundle.
//
// A bundle with no pins decodes to none rather than to an error: which absent
// pin matters, and what it means, is each caller's decision. A brief with no
// catalogue refuses; an interruption style with no catalogue falls back to the
// default.
func DecodePins(bundle []byte) (Pins, error) {
	var decoded struct {
		PinnedInputs Pins `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &decoded); err != nil {
		return nil, fmt.Errorf("interview: decoding the bundle's pins: %w", err)
	}
	return decoded.PinnedInputs, nil
}

// Find answers the first pin of an artifact type, and whether there was one.
//
// The first, because that is what every caller that wanted a single pin
// already took; the composer pins one of each type a plan needs.
func (p Pins) Find(artifactType string) (PinnedInput, bool) {
	for _, pin := range p {
		if pin.ArtifactType == artifactType {
			return pin, true
		}
	}
	return PinnedInput{}, false
}
