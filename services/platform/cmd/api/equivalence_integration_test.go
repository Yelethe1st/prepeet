//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// Criterion 17 against a real database: equivalent required opportunity within
// a campaign, computed from what the interviews actually did.
//
// The comparison itself is proven in unit tests against records built by hand.
// What only a database can show is that those records can be built at all: the
// plan resolved from each session's own pinned bundle, the coverage folded
// from each session's own durable events, and the whole thing readable under
// the tenant's scope by somebody deciding whether a campaign's outcomes can
// stand.
//
// Without this the comparison is a function nobody can call, which is the
// failure this epic has repeated: a contract built with no producer behind it.

// coveredSession runs one screening interview far enough to have coverage.
//
// The campaign is passed in rather than made here, because equivalence is a
// question about candidates under one campaign and a fixture that gave each
// session its own would compare every interview against nothing.
func composedSession(
	t *testing.T, campaignID, planDigest, catalogueDigest string,
) interview.Session {
	t.Helper()
	seedAgentCandidate(t)
	ctx := context.Background()
	store := interview.NewStore(usagePool)
	actor := interview.Actor{ID: agentCandidate, Type: "user"}

	config, err := json.Marshal(map[string]any{
		"role": "rl_swe", "persona": "per_ama", "minutes": 25,
	})
	if err != nil {
		t.Fatalf("encoding the config: %v", err)
	}
	session := interview.Session{
		ID: id.New().String(), Mode: "screening", CandidateID: agentCandidate,
		BlueprintID: "bp_brief", Config: config,
		TenantID: usageTenant, CampaignID: campaignID,
	}
	if err := store.Create(ctx, session, actor); err != nil {
		t.Fatalf("creating: %v", err)
	}
	created, err := store.Get(ctx, session.ID, "screening", agentCandidate, usageTenant)
	if err != nil {
		t.Fatalf("reading back: %v", err)
	}
	composing, err := store.Transition(ctx, created, interview.StateComposing,
		interview.Effects{}, actor)
	if err != nil {
		t.Fatalf("to composing: %v", err)
	}
	body, err := json.Marshal(map[string]any{"pinned_inputs": []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	}})
	if err != nil {
		t.Fatalf("encoding the bundle: %v", err)
	}
	ready, err := store.Transition(ctx, composing, interview.StateReady, interview.Effects{
		BundleRef: "bundles/" + session.ID, BundleDigest: "sha256:bundle",
		BundleRevision: 1, BundleBody: body,
	}, actor)
	if err != nil {
		t.Fatalf("to ready: %v", err)
	}
	return ready
}

// coveredSession composes an interview and then runs it far enough to have
// coverage.
func coveredSession(
	t *testing.T, campaignID, planDigest, catalogueDigest string, offered []string,
) interview.Session {
	t.Helper()
	ctx := context.Background()
	store := interview.NewStore(usagePool)
	events := interview.NewEvents(store)
	actor := interview.Actor{ID: agentCandidate, Type: "user"}

	session := composedSession(t, campaignID, planDigest, catalogueDigest)
	live, err := store.Get(ctx, session.ID, "screening", agentCandidate, usageTenant)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	connecting, err := store.Transition(ctx, live, interview.StateConnecting, interview.Effects{}, actor)
	if err != nil {
		t.Fatalf("to connecting: %v", err)
	}
	if _, err := events.BeginAttempt(ctx, connecting); err != nil {
		t.Fatalf("epoch: %v", err)
	}

	control := make([]interview.ControlEvent, 0, len(offered))
	for _, item := range offered {
		payload, err := json.Marshal(map[string]any{"kind": "offered", "item_id": item})
		if err != nil {
			t.Fatalf("encoding the coverage fact: %v", err)
		}
		control = append(control, interview.ControlEvent{
			EventID: id.New().String(), Type: "runtime.coverage.updated",
			Payload: payload, OccurredAt: time.Now(),
		})
	}
	if len(control) > 0 {
		if _, err := events.IngestAsService(ctx, session.ID, "screening",
			agentCandidate, usageTenant, control); err != nil {
			t.Fatalf("recording coverage: %v", err)
		}
	}
	return session
}

func equivalenceInterviews() interviewAdapter {
	registry := content.NewStore(usagePool)
	store := interview.NewStore(usagePool)
	return interviewAdapter{
		rollout:  drivingRollout(),
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}
}

func TestACampaignsOpportunityIsComputableFromWhatItsInterviewsDid(t *testing.T) {
	planDigest := publishPlan(t, "2.7.0")
	catalogueDigest := publishCatalogue(t, "9.7.0", "Senior Backend Engineer")
	ctx := context.Background()

	campaign := agentCampaign(t)
	first := coveredSession(t, campaign, planDigest, catalogueDigest, []string{"systems-design"})
	second := coveredSession(t, campaign, planDigest, catalogueDigest, []string{"systems-design"})

	report, err := equivalenceInterviews().CampaignEquivalence(ctx, usageTenant, first.CampaignID)
	if err != nil {
		t.Fatalf("comparing: %v", err)
	}

	if report.Version != interview.EquivalenceVersion {
		t.Fatalf("version = %q", report.Version)
	}
	if report.Sessions < 2 {
		t.Fatalf("%d sessions; both interviews should have been read", report.Sessions)
	}
	if !report.Comparable {
		t.Fatalf("two interviews on one plan were not comparable: %+v", report.Divergences)
	}
	if !report.Equivalent {
		t.Fatalf("two identical interviews diverged: %+v", report.Divergences)
	}
	_ = second
}

func TestAnItemOneCandidateWasAskedAboutAndAnotherWasNotIsFoundFromRealEvents(t *testing.T) {
	// The finding the criterion exists for, from durable events rather than
	// from a hand-built record. The plan binds two of the role's competencies;
	// one interview offered both and the other offered one, and nothing
	// recorded why.
	planDigest := publishPlan(t, "2.8.0")
	catalogueDigest := publishCatalogue(t, "9.8.0", "Senior Backend Engineer")
	ctx := context.Background()

	campaign := agentCampaign(t)
	whole := coveredSession(t, campaign, planDigest, catalogueDigest, []string{"systems-design"})
	partial := coveredSession(t, campaign, planDigest, catalogueDigest, nil)

	report, err := equivalenceInterviews().CampaignEquivalence(ctx, usageTenant, whole.CampaignID)
	if err != nil {
		t.Fatalf("comparing: %v", err)
	}

	if report.Equivalent {
		t.Fatalf("an unequal campaign passed: %+v", report)
	}
	found := false
	for _, divergence := range report.Divergences {
		if divergence.Kind != interview.DivergenceRequiredItemMissed {
			continue
		}
		for _, sessionID := range divergence.SessionIDs {
			if sessionID == partial.ID {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("the interview that missed an item was not named: %+v", report.Divergences)
	}
}

func TestAnotherTenantsCampaignIsNotComparable(t *testing.T) {
	// Row-level security through the equivalence read. A campaign belongs to
	// one tenant, and a fairness report is exactly the kind of document
	// somebody would most want to read about a competitor's hiring.
	planDigest := publishPlan(t, "2.9.0")
	catalogueDigest := publishCatalogue(t, "9.9.0", "Senior Backend Engineer")
	ctx := context.Background()

	session := coveredSession(t, agentCampaign(t), planDigest, catalogueDigest,
		[]string{"systems-design"})

	report, err := equivalenceInterviews().CampaignEquivalence(ctx, id.New().String(), session.CampaignID)
	if err != nil {
		t.Fatalf("reading as another tenant: %v", err)
	}
	if report.Sessions != 0 {
		t.Fatalf("another tenant read %d interviews", report.Sessions)
	}
	// And it does not answer "equivalent" about a campaign it cannot see. A
	// report that proves nothing must never read as one that proves
	// everything is fine.
	if report.Equivalent || report.Comparable {
		t.Fatalf("an unreadable campaign reported as fine: %+v", report)
	}
}

func TestACandidateWhoHasNotSatDownYetIsNotCountedAsTreatedUnequally(t *testing.T) {
	// A campaign is usually read while it is still being run. An invitation
	// that nobody has accepted yet is not an interview somebody was denied,
	// and counting it would make every campaign report unfair until its last
	// candidate had finished. A check that always fails is a check nobody
	// reads, and this one exists to be read.
	planDigest := publishPlan(t, "2.10.0")
	catalogueDigest := publishCatalogue(t, "9.10.0", "Senior Backend Engineer")
	ctx := context.Background()

	campaign := agentCampaign(t)
	coveredSession(t, campaign, planDigest, catalogueDigest, []string{"systems-design"})
	coveredSession(t, campaign, planDigest, catalogueDigest, []string{"systems-design"})
	// Composed and waiting: a real row in the campaign that never connected.
	composedSession(t, campaign, planDigest, catalogueDigest)

	report, err := equivalenceInterviews().CampaignEquivalence(ctx, usageTenant, campaign)
	if err != nil {
		t.Fatalf("comparing: %v", err)
	}

	if report.Sessions != 2 {
		t.Fatalf("%d sessions counted; the waiting candidate was treated as an interview",
			report.Sessions)
	}
	if !report.Equivalent {
		t.Fatalf("a waiting candidate made the campaign unfair: %+v", report.Divergences)
	}
}
