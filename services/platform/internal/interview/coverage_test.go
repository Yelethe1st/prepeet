package interview_test

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-12: coverage is opportunity, never score.
//
// The controller needs to know where to go next, and the obvious way to know
// is to keep a running sense of how the candidate is doing. That is exactly
// what it must not do. A live judgement of the candidate would reach the
// evaluation pipeline through a side door, would be computed from partial
// evidence by a component with no rubric, and would shape which questions the
// candidate was asked next on the basis of an assessment nobody reviewed.
//
// So the ledger records what was offered, what was reached, what was explored,
// and why anything was not. Every one of those is a fact about the interview.
// The last test in this file reads the whole implementation and refuses any
// vocabulary that could be read as a band.

func coverageLedger(t *testing.T) *interview.Coverage {
	t.Helper()
	return interview.NewCoverage(runtimePlan(t))
}

func TestEveryRequiredItemStartsOwedAndUnreached(t *testing.T) {
	ledger := coverageLedger(t)

	items := ledger.Items()
	if len(items) != 1 {
		t.Fatalf("%d items, want the plan's own", len(items))
	}
	if items[0].ID != "systems-design" || !items[0].Required {
		t.Fatalf("item = %+v", items[0])
	}
	if items[0].Status != interview.CoverageNotStarted {
		t.Fatalf("status = %s, want not started", items[0].Status)
	}
	if len(ledger.Owed()) != 1 {
		t.Fatalf("owed = %v", ledger.Owed())
	}
}

func TestOfferingAndReachingAreSeparateFacts(t *testing.T) {
	// The distinction the whole ledger rests on. Asking is the interview's
	// doing; answering is the candidate's. Collapsing them would let an
	// unanswered question count as coverage, or a question never asked look
	// like a candidate who had nothing to say.
	ledger := coverageLedger(t)

	if err := ledger.Offered("systems-design", 5); err != nil {
		t.Fatalf("offering: %v", err)
	}
	if got := ledger.Items()[0].Status; got != interview.CoverageOpportunityOffered {
		t.Fatalf("status = %s after asking", got)
	}
	if len(ledger.Owed()) != 0 {
		t.Fatal("an item that has had its opportunity is still owed one")
	}

	if err := ledger.Responded("systems-design", 7); err != nil {
		t.Fatalf("responding: %v", err)
	}
	if got := ledger.Items()[0].Status; got != interview.CoverageResponseReceived {
		t.Fatalf("status = %s after the candidate answered", got)
	}
}

func TestAnExplorationUpdateMustCiteWhatTheCandidateSaid(t *testing.T) {
	// The rule that keeps the model from marking its own homework. An
	// exploration claim grounded in the interviewer's own question would say
	// a dimension was covered because it was asked about.
	ledger := coverageLedger(t)
	mustOffer(t, ledger, "systems-design", 5)
	mustRespond(t, ledger, "systems-design", 7)

	candidateSegments := map[string]bool{"seg-7": true}

	refused := ledger.Explored(interview.CoverageUpdate{
		ItemID: "systems-design", Dimension: "tradeoffs",
		Status: interview.ExplorationAddressed, EvidenceSegmentIDs: []string{"seg-5"},
	}, candidateSegments)
	if refused == nil {
		t.Fatal("an exploration grounded in the interviewer's own question was accepted")
	}
	if !strings.Contains(refused.Error(), "seg-5") {
		t.Fatalf("the refusal does not name the segment: %v", refused)
	}

	// And the dimension is not quietly marked anyway, which is the failure
	// mode a refusal is supposed to prevent.
	if ledger.Explorations("systems-design")["tradeoffs"] != "" {
		t.Fatal("a refused update marked the dimension explored")
	}

	if err := ledger.Explored(interview.CoverageUpdate{
		ItemID: "systems-design", Dimension: "tradeoffs",
		Status: interview.ExplorationAddressed, EvidenceSegmentIDs: []string{"seg-7"},
	}, candidateSegments); err != nil {
		t.Fatalf("a grounded update was refused: %v", err)
	}
	if ledger.Explorations("systems-design")["tradeoffs"] != interview.ExplorationAddressed {
		t.Fatal("a grounded update did not land")
	}
}

func TestAnUpdateNamingSomethingThePlanDoesNotOweIsRefused(t *testing.T) {
	ledger := coverageLedger(t)
	mustOffer(t, ledger, "systems-design", 5)
	mustRespond(t, ledger, "systems-design", 7)
	segments := map[string]bool{"seg-7": true}

	cases := map[string]interview.CoverageUpdate{
		"an item the plan never mentioned": {
			ItemID: "ghost", Dimension: "tradeoffs",
			Status: interview.ExplorationAddressed, EvidenceSegmentIDs: []string{"seg-7"},
		},
		"a dimension the item does not explore": {
			ItemID: "systems-design", Dimension: "vibes",
			Status: interview.ExplorationAddressed, EvidenceSegmentIDs: []string{"seg-7"},
		},
		"a status outside the vocabulary": {
			ItemID: "systems-design", Dimension: "tradeoffs",
			Status: "excellent", EvidenceSegmentIDs: []string{"seg-7"},
		},
		"an addressed claim citing nothing": {
			ItemID: "systems-design", Dimension: "tradeoffs",
			Status: interview.ExplorationAddressed,
		},
	}

	for name, update := range cases {
		t.Run(name, func(t *testing.T) {
			if err := ledger.Explored(update, segments); err == nil {
				t.Fatalf("%s was accepted", name)
			}
		})
	}
}

func TestAnInvalidTransitionIsRefusedRatherThanReordered(t *testing.T) {
	// A response before an opportunity, or exploration before a response, is
	// a claim about an interview that did not happen in that order. Quietly
	// filling in the missing step would put an opportunity in the record
	// that the candidate was never given.
	ledger := coverageLedger(t)

	if err := ledger.Responded("systems-design", 7); err == nil {
		t.Fatal("a response landed on an item that was never asked about")
	}
	if err := ledger.Explored(interview.CoverageUpdate{
		ItemID: "systems-design", Dimension: "tradeoffs",
		Status: interview.ExplorationAddressed, EvidenceSegmentIDs: []string{"seg-7"},
	}, map[string]bool{"seg-7": true}); err == nil {
		t.Fatal("an exploration landed on an item the candidate never answered")
	}
	if ledger.Items()[0].Status != interview.CoverageNotStarted {
		t.Fatal("a refused transition moved the item anyway")
	}
}

func TestAnUnreachedItemCarriesTheReasonItWasNotReached(t *testing.T) {
	// The obligation this ticket shares with evaluation's NOT_DISCUSSED: an
	// unreached item is the plan's gap, or the clock's, or the network's,
	// and never the candidate's silence. A bare count would be read as a
	// statement about the person.
	for name, closing := range map[string]struct {
		reason interview.UnreachedReason
		says   string
	}{
		"the clock ran out":      {interview.UnreachedTimeExpired, "time"},
		"the connection dropped": {interview.UnreachedInterruption, "interruption"},
		// "chose", not "declined": the explanation says what the
		// candidate decided rather than labelling them as having
		// declined something, which reads as a shortfall.
		"the candidate moved on": {interview.UnreachedDeclined, "chose"},
		"the plan never got to it": {
			interview.UnreachedNotScheduled, "schedule"},
	} {
		t.Run(name, func(t *testing.T) {
			ledger := coverageLedger(t)
			if err := ledger.Unreached("systems-design", closing.reason); err != nil {
				t.Fatalf("closing: %v", err)
			}
			item := ledger.Items()[0]
			if item.Status != interview.CoverageUnreached {
				t.Fatalf("status = %s", item.Status)
			}
			if item.UnreachedReason != closing.reason {
				t.Fatalf("reason = %s", item.UnreachedReason)
			}
			// The reason renders as process, in words a reviewer reads
			// without inferring anything about the candidate.
			rendered := strings.ToLower(item.UnreachedReason.Explain())
			if !strings.Contains(rendered, closing.says) {
				t.Fatalf("the explanation %q does not say what happened", rendered)
			}
			if strings.Contains(rendered, "candidate did not") ||
				strings.Contains(rendered, "failed") {
				t.Fatalf("the explanation reads as the candidate's fault: %q", rendered)
			}
		})
	}
}

func TestRequiredOpportunityIsScheduledBeforeOptionalDepth(t *testing.T) {
	// Fair opportunity, as arithmetic rather than as an instruction in a
	// prompt. An item still owed its first chance outranks a deeper probe of
	// one already covered, whatever the conversation is doing.
	plan := runtimePlan(t)
	ledger := interview.NewCoverage(plan)

	// Two items, one required and one not, neither reached.
	if next := ledger.NextRequired(); next != "systems-design" {
		t.Fatalf("next = %q, want the unreached required item", next)
	}
	mustOffer(t, ledger, "systems-design", 5)
	if next := ledger.NextRequired(); next != "" {
		t.Fatalf("next = %q, want nothing owed once every required item has had its chance", next)
	}
}

func TestTheLedgerCarriesNothingReadableAsAScore(t *testing.T) {
	// Read the whole implementation, because this is a property of the
	// vocabulary and not of any one function. Coverage sits one short step
	// from the evaluation pipeline, and a status called "strong" or a field
	// called "score" would be through that door before anybody noticed.
	source := readFile(t, "coverage.go")

	forbidden := regexp.MustCompile(
		`(?i)\b(score|scored|scoring|band|banded|rating|rated|rank|ranked|ranking|` +
			`strong|weak|good|poor|excellent|percentile|grade|graded|pass|fail)\b`)

	for index, line := range strings.Split(string(source), "\n") {
		// Prose that names what the ledger must not be is the point of the
		// file, so a line that forbids the word is allowed to contain it.
		if strings.Contains(line, "never") || strings.Contains(line, "not") ||
			strings.Contains(line, "must") || strings.Contains(line, "would") {
			continue
		}
		if match := forbidden.FindString(line); match != "" {
			t.Fatalf("coverage.go:%d uses %q: %s", index+1, match, strings.TrimSpace(line))
		}
	}

	// And the serialized ledger, which is what actually reaches a surface.
	ledger := coverageLedger(t)
	mustOffer(t, ledger, "systems-design", 5)
	body, err := json.Marshal(ledger.Items())
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	if match := forbidden.FindString(string(body)); match != "" {
		t.Fatalf("the serialized ledger carries %q: %s", match, body)
	}
}

func mustOffer(t *testing.T, ledger *interview.Coverage, item string, cursor int) {
	t.Helper()
	if err := ledger.Offered(item, cursor); err != nil {
		t.Fatalf("offering %s: %v", item, err)
	}
}

func mustRespond(t *testing.T, ledger *interview.Coverage, item string, cursor int) {
	t.Helper()
	if err := ledger.Responded(item, cursor); err != nil {
		t.Fatalf("responding for %s: %v", item, err)
	}
}
