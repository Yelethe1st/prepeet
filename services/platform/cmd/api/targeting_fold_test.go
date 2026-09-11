package main

import (
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

/*
Folding an append-only history into one standing per competency.

The rows are the record and this is a read over them, so the only interesting
questions are which band counts and which readings count as readings. Both have
a wrong answer that looks right until somebody improves: taking the first band
seen rather than the most recent one ranks a candidate on the session they have
already moved past.
*/

func observation(id, competency, status, band string, ago time.Duration) progression.Observation {
	return progression.Observation{
		ID:           id,
		CompetencyID: competency,
		Status:       status,
		Band:         band,
		ObservedAt:   time.Now().Add(-ago),
	}
}

func standingFor(t *testing.T, competency string, observations []progression.Observation) interviewStanding {
	t.Helper()
	for _, standing := range standingsOf(observations) {
		if standing.CompetencyID == competency {
			return interviewStanding{
				Assessed:   standing.Assessed,
				Unassessed: standing.Unassessed,
				Band:       standing.Band,
				ObservedAt: standing.ObservedAt,
			}
		}
	}
	t.Fatalf("no standing for %q", competency)
	return interviewStanding{}
}

type interviewStanding struct {
	Assessed   int
	Unassessed int
	Band       string
	ObservedAt time.Time
}

func TestTheMostRecentPlacedBandIsTheOneThatCounts(t *testing.T) {
	// Somebody who was developing in July and strong in September is strong.
	// Reading the history in insertion order and keeping the first band seen
	// would rank them on a session they have already moved past, and the
	// order they practise in would never catch up with them.
	standing := standingFor(t, "systems-design", []progression.Observation{
		observation("o-1", "systems-design", "assessed", "developing", 60*24*time.Hour),
		observation("o-2", "systems-design", "assessed", "strong", time.Hour),
	})

	if standing.Band != "strong" {
		t.Errorf("band = %q, want strong: the most recent reading is the standing", standing.Band)
	}
	if standing.Assessed != 2 {
		t.Errorf("assessed = %d, want 2", standing.Assessed)
	}
}

func TestAThinReadingAfterAPlacedOneDoesNotEraseTheBand(t *testing.T) {
	// A session that could not place a competency says nothing about it, so
	// the last thing that actually placed one still stands. Treating the
	// silence as a new standing would drop somebody to unknown for having
	// had one thin conversation.
	standing := standingFor(t, "collaboration", []progression.Observation{
		observation("o-1", "collaboration", "assessed", "solid", 48*time.Hour),
		observation("o-2", "collaboration", "unassessed", "", time.Hour),
	})

	if standing.Band != "solid" {
		t.Errorf("band = %q, want solid", standing.Band)
	}
	if standing.Unassessed != 1 || standing.Assessed != 1 {
		t.Errorf("assessed=%d unassessed=%d, want 1 and 1", standing.Assessed, standing.Unassessed)
	}
}

func TestACorrectionDoesNotSupplyTheBandItCorrects(t *testing.T) {
	// A superseded row still happened, so it counts as a reading. What it
	// stops doing is supplying the band, because a correction exists exactly
	// because the earlier reading was wrong about that.
	standing := standingFor(t, "technical-communication", []progression.Observation{
		observation("o-1", "technical-communication", "assessed", "strong", 24*time.Hour),
		func() progression.Observation {
			corrected := observation("o-2", "technical-communication", "assessed", "solid", time.Hour)
			corrected.Supersedes = "o-1"
			return corrected
		}(),
	})

	if standing.Band != "solid" {
		t.Errorf("band = %q, want the correction's solid", standing.Band)
	}
}

func TestACorrectionWinsEvenWhenItIsDatedToTheSessionItCorrects(t *testing.T) {
	// A correction is written after the fact and may carry the date of the
	// session it is correcting rather than the date somebody noticed. Picking
	// the band by timestamp alone then hands it back to the row that was
	// corrected, which is the one reading everybody already agreed was wrong.
	standing := standingFor(t, "systems-design", []progression.Observation{
		observation("o-1", "systems-design", "assessed", "strong", time.Hour),
		func() progression.Observation {
			corrected := observation("o-2", "systems-design", "assessed", "solid", 2*time.Hour)
			corrected.Supersedes = "o-1"
			return corrected
		}(),
	})

	if standing.Band != "solid" {
		t.Errorf("band = %q, want the correction's solid: the superseded reading "+
			"supplied the band because it happened to carry the later date",
			standing.Band)
	}
}
