//go:build integration

package evaluation_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The candidates and the operator this file's rate tests use. Their own
// identifiers, so the counts cannot pick up rows another suite wrote.
const (
	feedbackCandidate      = "00000000-0000-7000-8000-0000000000fb"
	otherFeedbackCandidate = "00000000-0000-7000-8000-0000000000fc"
	feedbackOperator       = "00000000-0000-7000-8000-0000000000fd"
)

// ART-09 against real PostgreSQL. The three properties that matter are
// structural rather than conventional, so each is attacked rather than
// assumed: one verdict per insight and changeable, practice only, and
// nobody else's to read or write.

func verdict(key string, helpful bool) evaluation.InsightVerdict {
	return evaluation.InsightVerdict{
		Kind: evaluation.InsightStrength, Key: key, Dimension: "precision",
		Helpful: helpful, ArtifactDigest: "sha256:coaching-v1", PolicyVersion: "articulation-practice-v1",
	}
}

func TestAVerdictIsOncePerInsightAndChangeable(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	ref := evaluation.SessionRef{SessionID: id.New().String(), Mode: "practice", CandidateID: evidenceCandidate}

	if err := store.RecordInsightFeedback(ctx, ref, verdict("precision", false)); err != nil {
		t.Fatalf("first verdict: %v", err)
	}
	// The same person, the same sentence, the other thumb. This must correct
	// the row rather than leave two opinions to be counted separately.
	if err := store.RecordInsightFeedback(ctx, ref, verdict("precision", true)); err != nil {
		t.Fatalf("second verdict: %v", err)
	}

	got, err := store.InsightFeedbackFor(ctx, ref)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("want one verdict after pressing both thumbs, got %d", len(got))
	}
	if !got[0].Helpful {
		t.Fatal("the later verdict did not win")
	}
}

func TestVerdictsOnDifferentInsightsCoexist(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	ref := evaluation.SessionRef{SessionID: id.New().String(), Mode: "practice", CandidateID: evidenceCandidate}

	for _, key := range []string{"precision", "pace", "structure"} {
		if err := store.RecordInsightFeedback(ctx, ref, verdict(key, false)); err != nil {
			t.Fatalf("verdict on %s: %v", key, err)
		}
	}

	got, err := store.InsightFeedbackFor(ctx, ref)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("want three verdicts on three insights, got %d", len(got))
	}
}

// The practice-only guarantee, attacked. A screening session must not be
// able to carry a verdict at all: the candidate rating their own assessment
// is a channel for pressure, so it is refused before the database and has no
// policy that would let it through if it were not.
func TestAScreeningSessionCannotCarryAVerdict(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	ref := evaluation.SessionRef{
		SessionID: id.New().String(), Mode: "screening",
		CandidateID: evidenceCandidate, TenantID: id.New().String(),
	}

	err := store.RecordInsightFeedback(ctx, ref, verdict("precision", true))
	if err == nil {
		t.Fatal("a screening session recorded a verdict")
	}
	if !strings.Contains(err.Error(), "practice only") {
		t.Fatalf("want a refusal naming the reason, got %v", err)
	}
}

// The same attack one level down, with the domain guard bypassed: even if a
// caller reached the table directly under a tenant scope, the policy matches
// nothing, because there is deliberately no tenant policy on this table.
func TestATenantScopeSeesNoVerdicts(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	owner := evaluation.SessionRef{SessionID: id.New().String(), Mode: "practice", CandidateID: evidenceCandidate}

	if err := store.RecordInsightFeedback(ctx, owner, verdict("precision", false)); err != nil {
		t.Fatalf("store: %v", err)
	}

	tenantScope := evaluation.SessionRef{
		SessionID: owner.SessionID, Mode: "screening",
		CandidateID: evidenceCandidate, TenantID: id.New().String(),
	}
	got, err := store.InsightFeedbackFor(ctx, tenantScope)
	if err != nil {
		t.Fatalf("read under a tenant scope: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("a tenant scope read %d of the candidate's verdicts", len(got))
	}

	// The row has to be there, or the emptiness above proves nothing: an
	// attack that matches zero rows because there were none to match is not
	// evidence that the policy did anything.
	own, err := store.InsightFeedbackFor(ctx, owner)
	if err != nil {
		t.Fatalf("read as the owner: %v", err)
	}
	if len(own) != 1 {
		t.Fatalf("the row the tenant scope was denied does not exist: owner sees %d", len(own))
	}
}

// Another candidate's verdicts are not this candidate's to read. The row
// exists and the session id is known; only the policy stands between them.
func TestAnotherCandidateCannotReadTheseVerdicts(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	owner := evaluation.SessionRef{SessionID: id.New().String(), Mode: "practice", CandidateID: evidenceCandidate}

	if err := store.RecordInsightFeedback(ctx, owner, verdict("precision", false)); err != nil {
		t.Fatalf("store: %v", err)
	}

	stranger := evaluation.SessionRef{
		SessionID: owner.SessionID, Mode: "practice", CandidateID: id.New().String(),
	}
	got, err := store.InsightFeedbackFor(ctx, stranger)
	if err != nil {
		t.Fatalf("read as a stranger: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("a stranger read %d verdicts about somebody else's session", len(got))
	}

	// Same reason as above: the owner still sees it, so what the stranger
	// met was the policy and not an empty table.
	own, err := store.InsightFeedbackFor(ctx, owner)
	if err != nil {
		t.Fatalf("read as the owner: %v", err)
	}
	if len(own) != 1 {
		t.Fatalf("the row the stranger was denied does not exist: owner sees %d", len(own))
	}
}

func TestAnUnknownInsightKindIsRefusedBeforeTheDatabase(t *testing.T) {
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	ref := evaluation.SessionRef{SessionID: id.New().String(), Mode: "practice", CandidateID: evidenceCandidate}

	err := store.RecordInsightFeedback(ctx, ref, evaluation.InsightVerdict{
		Kind: "vibe", Key: "precision", Helpful: true,
	})
	if err == nil {
		t.Fatal("an unknown kind was accepted")
	}
	// Named, rather than surfacing a constraint violation that says
	// "insight_feedback_insight_kind_check" and nothing a caller can act on.
	if !strings.Contains(err.Error(), "unknown insight kind") {
		t.Fatalf("want the kind named, got %v", err)
	}
}

func TestTheOperatorReadAnswersRatesAndNamesNobody(t *testing.T) {
	// ART-09's third box. The finding it replaces: both roles are
	// NOBYPASSRLS and the only policy scoped to one candidate, so a query
	// counting rejections across candidates matched zero rows and answered
	// "none" rather than failing.
	ctx := context.Background()
	store := evaluation.NewStore(pool)
	digest := "sha256:" + strings.Repeat("e", 64)

	// Two candidates, three verdicts, one artifact version.
	for i, verdict := range []struct {
		candidate string
		key       string
		helpful   bool
	}{
		{feedbackCandidate, "structure", false},
		{feedbackCandidate, "fluency", true},
		{otherFeedbackCandidate, "structure", false},
	} {
		session := id.New().String()
		ref := evaluation.SessionRef{
			SessionID: session, Mode: "practice", CandidateID: verdict.candidate,
		}
		if err := store.RecordInsightFeedback(ctx, ref, evaluation.InsightVerdict{
			Kind: evaluation.InsightPriority, Key: verdict.key, Dimension: verdict.key,
			Helpful: verdict.helpful, ArtifactDigest: digest,
			PolicyVersion: "articulation-practice-v1",
			InputDigest:   fmt.Sprintf("sha256:input-%d", i),
		}); err != nil {
			t.Fatalf("recording %d: %v", i, err)
		}
	}

	rates, err := store.InsightFeedbackSince(ctx, feedbackOperator, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("reading rates: %v", err)
	}
	byDimension := map[string]evaluation.InsightRate{}
	for _, rate := range rates {
		if rate.ArtifactDigest == digest {
			byDimension[rate.Dimension] = rate
		}
	}
	structure, present := byDimension["structure"]
	if !present {
		t.Fatalf("the read answered nothing about an artifact two people judged: %+v", rates)
	}
	// Across candidates: this is the whole point of the read, and the
	// reason it needs an operator identity rather than a candidate's.
	if structure.Verdicts != 2 || structure.Unhelpful != 2 || structure.Share() != 1 {
		t.Fatalf("structure = %+v", structure)
	}
	if fluency := byDimension["fluency"]; fluency.Verdicts != 1 || fluency.Unhelpful != 0 {
		t.Fatalf("fluency = %+v", fluency)
	}
	// Names nobody. The row is a count against a digest, and a session or
	// a candidate on it would make an individual verdict actionable.
	rendered := fmt.Sprintf("%+v", rates)
	for _, forbidden := range []string{feedbackCandidate, otherFeedbackCandidate} {
		if strings.Contains(rendered, forbidden) {
			t.Fatalf("the rates name a candidate: %s", rendered)
		}
	}
}

func TestTheRateReadRefusesAnUnnamedOperator(t *testing.T) {
	// An empty identity would match no rows and answer "no feedback",
	// which is the silent wrong answer the whole read exists to avoid.
	if _, err := evaluation.NewStore(pool).InsightFeedbackSince(
		context.Background(), "", time.Now().Add(-time.Hour)); err == nil {
		t.Fatal("an unnamed operator read the feedback")
	}
}

func TestACandidateScopeStillCannotReadAcrossCandidates(t *testing.T) {
	// The operator policy is additive, not a widening of the candidate's.
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, feedbackCandidate); err != nil {
		t.Fatal(err)
	}
	var visible int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM evaluation.insight_feedback WHERE candidate_id <> $1`,
		feedbackCandidate).Scan(&visible); err != nil {
		t.Fatalf("counting: %v", err)
	}
	if visible != 0 {
		t.Fatalf("a candidate scope read %d of somebody else's verdicts", visible)
	}
}
