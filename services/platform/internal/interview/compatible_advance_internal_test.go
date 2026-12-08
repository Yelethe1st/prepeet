package interview

import "testing"

// ICT-19: every event type the timeline accepts has been decided, one way or
// the other, about whether it can belong to a candidate's turn. A new type
// added to the timeline fails here until somebody decides, because an
// undecided type silently treated as outside the turn is safe, and one
// silently treated as inside it would admit questions it should not.
func TestEveryTimelineEventTypeIsDecidedForTheCompatibleAdvance(t *testing.T) {
	t.Parallel()

	inside, outside := map[string]bool{}, map[string]bool{}
	for _, kind := range CandidateTurnEventTypes() {
		inside[kind] = true
	}
	for _, kind := range EventTypesOutsideACandidateTurn() {
		if inside[kind] {
			t.Errorf("%s is decided both ways", kind)
		}
		outside[kind] = true
	}
	for _, registry := range []map[string]bool{durableEventTypes, ephemeralEventTypes} {
		for kind := range registry {
			if !inside[kind] && !outside[kind] {
				t.Errorf("%s is accepted by the timeline and nobody has decided whether it belongs to a candidate turn", kind)
			}
		}
	}
	for kind := range inside {
		if !durableEventTypes[kind] {
			t.Errorf("%s is allowlisted and is not a durable event, so it can never be between two cursors", kind)
		}
	}
}
