package interview

import (
	"fmt"
	"sort"
	"time"
)

// Practice composition that reads the candidate's own history (PRC-06).
//
// practice-mode.md asks that prior gaps inform future practice composition,
// that every recommendation explain which observations caused it, and that
// targeting never become the whole interview. Those pull against each other,
// and the resolution is the same one Emphasis reached for job text: this moves
// order and never membership.
//
// Every shipped plan reaches all four of the role's competencies, so the worst
// a wrong reading costs somebody is the sequence they were asked in, and a
// short interview reaches what they are weakest at before the clock runs out.
// Dropping a competency because the candidate did well at it once would narrow
// the rehearsal, and they would have no way to know what they were not asked.
//
// Practice only, and the reason is the whole design rather than caution. In
// screening two candidates for one role must sit comparable interviews, so an
// interview ordered by one candidate's history is by construction not the same
// interview. The refusal is stated rather than silent, for the same reason
// Grounding states its own.

// TargetingVersion names the rules a session's order was decided under, so two
// practice interviews composed differently are distinguishable afterwards.
const TargetingVersion = "practice-targeting-1"

// MinObservationsForTargeting is how much history moves an order at all.
//
// Sparse history produces cautious suggestions rather than invented trends,
// which practice-mode.md asks for directly. Two readings of one competency are
// not a pattern, and reordering somebody's interview on them would tell them
// the system knows something about them that it does not. Three is the
// smallest number where a weakest is not simply the only one.
const MinObservationsForTargeting = 3

// CompetencyStanding is one competency's history as the tracker reads it.
//
// Counts rather than a list, because what decides an order is how much has
// been measured and what it said, never the evidence itself. Evidence belongs
// to the session it came from.
type CompetencyStanding struct {
	CompetencyID string
	// Assessed is how many readings placed a band.
	Assessed int
	// Unassessed is how many readings could not place one. Kept apart from
	// Assessed because a thin session is not a low result, and an order that
	// treated it as one would punish somebody for an interview that did not
	// reach them.
	Unassessed int
	// Band is the most recent placed band, empty when nothing placed one.
	Band string
	// ObservedAt is the most recent reading of any kind.
	ObservedAt time.Time
	// BandAt is when Band was read. Separate from ObservedAt because a
	// session that reached a competency and could not place it is a reading
	// that happened and not a standing that moved, and among competencies at
	// the same band the useful one to reach is the one whose reading is
	// oldest. Freshness is how the rest of the product already talks about
	// evidence, so it is how this separates a tie.
	BandAt time.Time
}

// Targeting is the order a practice session reaches its competencies in, and
// why each one sits where it does.
type Targeting struct {
	Version string
	Order   []string
	// Reasons explains each competency's placement in the candidate's own
	// terms, so the screen that shows an order can say what caused it.
	// Empty when nothing was decided.
	Reasons map[string]string
	// Reason says why the order was left alone, when it was.
	Reason string
}

// need ranks how much a competency wants the next opportunity. Lower is
// sooner.
const (
	needNeverMeasured = iota
	needNotPlaceable
	needIncomparable
	needPlaced
)

// TargetOrder decides which competency a practice session reaches first.
//
// items is the plan's own order, which is the catalogue's, which is the order
// somebody wrote the role's competencies in. That order stands wherever this
// has nothing to say, so a candidate with no history sits exactly the
// interview the plan describes.
func TargetOrder(mode string, items []string, bands []string, standings []CompetencyStanding) Targeting {
	order := make([]string, len(items))
	copy(order, items)
	untargeted := func(reason string) Targeting {
		return Targeting{Version: TargetingVersion, Order: order, Reason: reason}
	}

	if mode != "practice" {
		return untargeted("Screening interviews are composed from the plan alone, so two " +
			"candidates for one role are asked about the same things in the same order.")
	}

	readings := 0
	standing := make(map[string]CompetencyStanding, len(standings))
	for _, entry := range standings {
		standing[entry.CompetencyID] = entry
		readings += entry.Assessed + entry.Unassessed
	}
	if readings < MinObservationsForTargeting {
		return untargeted(fmt.Sprintf(
			"This interview follows the plan's own order. Ordering it around what you "+
				"are weakest at needs %d measured competencies and your sessions have "+
				"produced %d so far.", MinObservationsForTargeting, readings))
	}

	rank := make(map[string]int, len(bands))
	for position, band := range bands {
		rank[band] = position
	}

	reasons := make(map[string]string, len(order))
	need := make(map[string]int, len(order))
	within := make(map[string]int, len(order))
	for _, id := range order {
		entry, measured := standing[id]
		switch {
		case !measured || entry.Assessed+entry.Unassessed == 0:
			need[id] = needNeverMeasured
			reasons[id] = "No session has measured this yet, so this one reaches it first."
		case entry.Band == "":
			need[id] = needNotPlaceable
			reasons[id] = "Your sessions have reached this and none has produced enough to " +
				"place it. That is a thin conversation rather than a low result."
		default:
			place, comparable := rank[entry.Band]
			if !comparable {
				// A reading taken against a scale that has since moved cannot
				// be ranked against one taken against this scale. Calling it
				// the weakest would turn a rubric migration into a judgement
				// about the person.
				need[id] = needIncomparable
				reasons[id] = fmt.Sprintf(
					"This was measured at %q, which is not on the scale this interview "+
						"uses, so the two readings cannot be compared.", entry.Band)
				break
			}
			need[id] = needPlaced
			within[id] = place
			reasons[id] = fmt.Sprintf("Your own sessions put this at %s.", entry.Band)
		}
	}

	// Stable throughout, so anything this cannot separate keeps the plan's own
	// order rather than an order nobody chose.
	sort.SliceStable(order, func(a, b int) bool {
		first, second := order[a], order[b]
		if need[first] != need[second] {
			return need[first] < need[second]
		}
		if within[first] != within[second] {
			return within[first] < within[second]
		}
		// The same band twice is separated by which reading is oldest,
		// because evidence goes stale and the candidate is already told that
		// it does. For a placed band that is when the band was read; for
		// everything else there is no band, so it is the last reading of any
		// kind.
		if need[first] == needPlaced {
			return standing[first].BandAt.Before(standing[second].BandAt)
		}
		return standing[first].ObservedAt.Before(standing[second].ObservedAt)
	})

	return Targeting{Version: TargetingVersion, Order: order, Reasons: reasons}
}
