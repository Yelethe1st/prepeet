package interview_test

import (
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

/*
Practice composition that reads the candidate's own history.

practice-mode.md asks for three things together and they pull against each
other: prior gaps should inform the next session, every recommendation must
explain which observations caused it, and targeting must never become the whole
interview. The resolution is that this moves order and never membership. A plan
covers all four of the role's competencies whatever this says, so the worst a
wrong reading costs somebody is the sequence they were asked in.

The other standing rule is that sparse history produces caution rather than an
invented trend, which is why a candidate with one session gets the plan's own
order and is told why.
*/

const (
	systems       = "systems-design"
	debugging     = "debugging-incident-response"
	collaboration = "collaboration"
	communication = "technical-communication"
)

var scale = []string{"developing", "solid", "strong"}

func plan() []string {
	return []string{systems, debugging, collaboration, communication}
}

func seen(id, band string, ago time.Duration) interview.CompetencyStanding {
	standing := interview.CompetencyStanding{
		CompetencyID: id,
		ObservedAt:   time.Now().Add(-ago),
	}
	if band == "" {
		standing.Unassessed = 1
		return standing
	}
	standing.Assessed = 1
	standing.Band = band
	standing.BandAt = standing.ObservedAt
	return standing
}

func TestTheWeakestCompetencyIsReachedFirst(t *testing.T) {
	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "strong", time.Hour),
		seen(debugging, "developing", time.Hour),
		seen(collaboration, "solid", time.Hour),
		seen(communication, "strong", time.Hour),
	})

	if got := targeting.Order[0]; got != debugging {
		t.Errorf("first = %q, want %q: the band the candidate's own sessions put "+
			"lowest is the one a short interview should reach", got, debugging)
	}
	if got := targeting.Order[1]; got != collaboration {
		t.Errorf("second = %q, want %q", got, collaboration)
	}
	if targeting.Version != interview.TargetingVersion {
		t.Errorf("version = %q", targeting.Version)
	}
}

func TestSomethingNobodyHasMeasuredComesBeforeAnythingMeasured(t *testing.T) {
	// A competency with no reading is not a competency doing badly, but it is
	// the one the candidate knows least about, and a session that reaches it
	// turns an absence into an answer. A low band at least already has one.
	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "developing", time.Hour),
		seen(debugging, "developing", time.Hour),
		seen(collaboration, "solid", time.Hour),
	})

	if got := targeting.Order[0]; got != communication {
		t.Errorf("first = %q, want the unmeasured %q", got, communication)
	}
	if reason := targeting.Reasons[communication]; reason == "" {
		t.Error("the unmeasured competency was moved to the front with no reason given")
	}
}

func TestAReadingNobodyCouldPlaceOutranksAPlacedOne(t *testing.T) {
	// Reached and not placeable is a thin session, not a weak candidate. It
	// sits between never measured and measured, because the conversation has
	// already been there once and did not produce enough.
	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "developing", time.Hour),
		seen(debugging, "solid", time.Hour),
		seen(collaboration, "", time.Hour),
		seen(communication, "strong", time.Hour),
	})

	order := index(targeting.Order)
	if order[collaboration] >= order[systems] {
		t.Errorf("order = %v: a reading nobody could place should be reached before "+
			"a placed low band", targeting.Order)
	}
}

func TestTheOlderReadingIsReachedFirstWhenTheBandIsTheSame(t *testing.T) {
	// Evidence goes stale, and the candidate is told that it does. Two equal
	// bands are separated by which band was read longest ago.
	//
	// The band's own date, not the competency's. A session that reached a
	// competency and could not place it is a reading that happened and not a
	// standing that moved, and counting it would keep resetting the clock on
	// a standing nobody has actually confirmed since.
	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "solid", 2*time.Hour),
		seen(debugging, "solid", 90*24*time.Hour),
		seen(collaboration, "solid", time.Hour),
		seen(communication, "solid", time.Hour),
	})

	if got := targeting.Order[0]; got != debugging {
		t.Errorf("first = %q, want %q: the oldest equal reading", got, debugging)
	}
}

func TestSparseHistoryLeavesThePlanAloneAndSaysSo(t *testing.T) {
	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "developing", time.Hour),
		seen(debugging, "strong", time.Hour),
	})

	if !reflect.DeepEqual(targeting.Order, plan()) {
		t.Errorf("order = %v, want the plan's own: two readings is not a trend",
			targeting.Order)
	}
	if targeting.Reason == "" {
		t.Error("the order was left alone and nothing says why")
	}
	if len(targeting.Reasons) != 0 {
		t.Errorf("reasons = %v: nothing was decided, so nothing is explained",
			targeting.Reasons)
	}
}

func TestScreeningIsNeverTargeted(t *testing.T) {
	// The same reason grounding is practice only. Two candidates for one role
	// must sit comparable interviews, and an interview ordered by one person's
	// history is by construction not the same interview.
	targeting := interview.TargetOrder("screening", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "developing", time.Hour),
		seen(debugging, "strong", time.Hour),
		seen(collaboration, "solid", time.Hour),
		seen(communication, "strong", time.Hour),
	})

	if !reflect.DeepEqual(targeting.Order, plan()) {
		t.Errorf("order = %v: screening was reordered by a candidate's own history",
			targeting.Order)
	}
	if targeting.Reason == "" {
		t.Error("screening carries no stated reason for refusing to target")
	}
}

func TestOrderMovesAndMembershipNever(t *testing.T) {
	// The property the whole design rests on. Dropping a competency because
	// the candidate did well at it once would narrow the rehearsal, and they
	// would have no way to know what they were not asked.
	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "strong", time.Hour),
		seen(debugging, "strong", time.Hour),
		seen(collaboration, "strong", time.Hour),
		seen(communication, "developing", time.Hour),
	})

	got := append([]string(nil), targeting.Order...)
	want := plan()
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("membership changed: %v against %v", got, want)
	}
}

func TestABandOffTheScaleIsAnUnknownRatherThanTheLowestBand(t *testing.T) {
	// A reading taken against a scale that has since moved cannot be ranked
	// against one taken against this scale, so it is not ranked among the
	// bands at all. It sits with the other unknowns, ahead of every placed
	// band including the weakest.
	//
	// That ordering was chosen rather than fallen into. The alternative is to
	// treat it as a band and rank it, which turns a rubric migration into a
	// judgement about the person. The cost of this choice is that a migration
	// reorders everybody's next interview once, and it corrects itself the
	// first time the competency is measured again.
	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "exceptional", time.Hour),
		seen(debugging, "developing", time.Hour),
		seen(collaboration, "strong", time.Hour),
		seen(communication, "strong", time.Hour),
	})

	order := index(targeting.Order)
	if order[systems] > order[debugging] {
		t.Errorf("order = %v: a reading that cannot be compared was ranked behind a "+
			"placed band, which means it was treated as a band", targeting.Order)
	}
	reason := targeting.Reasons[systems]
	if reason == "" || !strings.Contains(reason, "cannot be compared") {
		t.Errorf("reason = %q: an incomparable reading must say so rather than "+
			"read as a weak one", reason)
	}
}

func TestEveryCompetencyReachedByHistoryCarriesItsOwnReason(t *testing.T) {
	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "developing", time.Hour),
		seen(debugging, "solid", time.Hour),
		seen(collaboration, "", time.Hour),
	})

	for _, id := range plan() {
		if targeting.Reasons[id] == "" {
			t.Errorf("%s was placed with nothing said about why", id)
		}
	}
}

func index(order []string) map[string]int {
	at := make(map[string]int, len(order))
	for position, id := range order {
		at[id] = position
	}
	return at
}

func TestAThinSessionDoesNotRefreshAStandingItCouldNotPlace(t *testing.T) {
	// Both were last placed at solid, one of them months ago. A thin session
	// touched the stale one yesterday and placed nothing. The stale standing
	// is still the stale one, and it is the one this interview should reach.
	stale := seen(debugging, "solid", 120*24*time.Hour)
	stale.Unassessed = 1
	stale.ObservedAt = time.Now().Add(-time.Hour)

	targeting := interview.TargetOrder("practice", plan(), scale, []interview.CompetencyStanding{
		seen(systems, "solid", 2*time.Hour),
		stale,
		seen(collaboration, "solid", time.Hour),
		seen(communication, "solid", time.Hour),
	})

	if got := targeting.Order[0]; got != debugging {
		t.Errorf("first = %q, want %q: a session that placed nothing refreshed a "+
			"standing it could not confirm", got, debugging)
	}
}
