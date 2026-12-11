//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The rollout stage, enforced where a session becomes controlled.
//
// The stage decides whether the controller may turn a proposal into sound, and
// for most of this file's life that decision was made by a function nothing
// called: rollout.go computed it correctly, opsctl printed it, and no path
// from a model to a candidate's ears consulted it. The file's own comment
// claimed the opposite - "the one function that authorizes speech refuses" -
// which is the worst version of the defect, because it is the sentence a
// reviewer would rely on instead of checking.
//
// The gate belongs at the projection rather than deeper in. A session is
// controlled exactly when the agent holds one, so withholding it runs the loop
// that already works; refusing further in would leave an agent proposing into
// refusals with a candidate sitting in the room waiting for a question.

// gateFixture numbers this file's published artifacts.
//
// Each publication is a new version of the same reference, and the registry
// holds one row per (reference, version) across the whole package. A fixed
// version here would collide with the next test that published one, and the
// failure arrives as a duplicate key from three layers down rather than as
// "two tests wanted the same artifact".
var gateFixture atomic.Int64

// controlledSession seeds a connected session pinned to a plan the
// controller can read.
func controlledSession(t *testing.T, mode string) interview.Session {
	t.Helper()
	n := gateFixture.Add(1)
	return connected(t, briefSession(t, mode, []map[string]string{
		{"artifact_type": "plan", "digest": publishPlan(t, fmt.Sprintf("2.90%d.0", n))},
		{"artifact_type": "catalogue", "digest": publishCatalogue(
			t, fmt.Sprintf("9.90%d.0", n), "Senior Backend Engineer")},
	}))
}

// connected opens the session's first connection attempt.
//
// Without one the session is at epoch zero and the timeline refuses every
// service-side fact - coverage, obligations - with ErrNoAttempt, and the
// adapters that record them deliberately swallow that. A test against a
// never-connected session then passes for everything that does not need a
// fact to land and fails silently for everything that does.
func connected(t *testing.T, session interview.Session) interview.Session {
	t.Helper()
	ctx := context.Background()
	store := interview.NewStore(usagePool)
	live, err := store.Get(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	connecting, err := store.Transition(ctx, live, interview.StateConnecting, interview.Effects{},
		interview.Actor{ID: session.CandidateID, Type: "user"})
	if err != nil {
		t.Fatalf("to connecting: %v", err)
	}
	if _, err := interview.NewEvents(store).BeginAttempt(ctx, connecting); err != nil {
		t.Fatalf("beginning the attempt: %v", err)
	}
	attempted, err := store.Get(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
	if err != nil {
		t.Fatalf("re-reading: %v", err)
	}
	return attempted
}

// drivingRollout is the policy a test that wants a controlled session declares.
//
// Spelled out at every call site rather than defaulted, because the zero value
// is off and that is the point: an adapter built without saying what stage it
// runs at has nobody's decision behind it, and a test that did not have to say
// would be asserting behaviour no deployment has.
func drivingRollout() interview.RolloutPolicy {
	return interview.RolloutPolicy{
		Version: interview.RolloutStageVersion,
		Stage:   interview.RolloutGeneral,
		// Every screening gate met, because "the controller is driving" is
		// not a fact about the stage alone: at the screening stages the gates
		// are part of the decision, and a helper that named the stage and
		// left them unmet would silently mean "driving for practice only".
		// The test that is about the gates supplies its own policy.
		Screening: interview.ScreeningGates{
			PlanApproved:                true,
			RouteApprovedForScreening:   true,
			JurisdictionDetermined:      true,
			FairnessMeasurementApproved: true,
			EquivalenceReporting:        true,
		},
	}
}

func TestShadowServesNoProjectionSoTheInterviewRunsTheLoopItAlwaysRan(t *testing.T) {
	ctx := context.Background()
	session := controlledSession(t, "practice")

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	shadow := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout: interview.RolloutPolicy{
			Version: interview.RolloutStageVersion, Stage: interview.RolloutShadow,
		},
	}

	document, err := shadow.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting under shadow: %v", err)
	}
	if len(document) != 0 {
		t.Fatalf("shadow served a projection, so the session would be controlled: %v", document)
	}
}

func TestTheSameSessionIsControlledOnceTheStageAdmitsIt(t *testing.T) {
	// The other half, and the one that stops the gate from being a way to
	// break the controller and call it safe. Same session, same everything,
	// one stage apart.
	ctx := context.Background()
	session := controlledSession(t, "practice")

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	driving := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}

	document, err := driving.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	if len(document) == 0 {
		t.Fatal("the stage admits this session and it was served no projection")
	}
}

func TestAProposalIsRefusedOnceTheStageStopsAdmittingIt(t *testing.T) {
	// Defence in depth, and the reason rollback works at all. An agent holds
	// a projection issued before the stage moved; without this it would keep
	// speaking under a permission the deployment has withdrawn, and rolling
	// back would mean waiting out every live session.
	ctx := context.Background()
	session := controlledSession(t, "practice")

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	driving := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}
	document, err := driving.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	rolledBack := driving
	rolledBack.rollout = interview.RolloutPolicy{
		Version: interview.RolloutStageVersion, Stage: interview.RolloutShadow,
	}

	outcome, err := rolledBack.SubmitProposal(ctx, session.ID, session.CandidateID,
		proposalAgainst(document, "What did you weigh in that decision?"))
	if err != nil {
		t.Fatalf("proposing: %v", err)
	}

	if outcome.ReasonCode != interview.RefusalControllerNotDriving {
		t.Fatalf("reason = %q, want the rollout's own code", outcome.ReasonCode)
	}
	if outcome.Result != string(interview.ProposalTerminal) {
		t.Fatalf("result = %q; a stage does not change mid-session, so recomputing would not help",
			outcome.Result)
	}
	// The distinction the code exists for: this is not the proposal's fault.
	// A shadow session recording its refusals as content or staleness problems
	// would be unreadable as the measurement shadow is for.
	if outcome.Detail == "" {
		t.Fatal("the refusal says nothing about which stage refused it")
	}
}

func TestScreeningIsNeverReachedByWideningSomethingElse(t *testing.T) {
	// The second negative guarantee in rollout.go, asserted against the
	// adapter rather than the decision function. A screening session under the
	// widest stage, with the gates unmet, is a hiring decision made by a
	// controller nobody approved for one.
	ctx := context.Background()
	session := controlledSession(t, "screening")

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	ungated := drivingRollout()
	ungated.Screening = interview.ScreeningGates{}
	widest := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   ungated,
	}

	document, err := widest.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	if len(document) != 0 {
		t.Fatalf("a screening session was controlled with every gate unmet: %v", document)
	}
}

// proposalAgainst builds a proposal bound to the state the projection reports.
func proposalAgainst(document map[string]any, content string) api.ProposalIn {
	cursor, _ := document["based_on_cursor"].(float64)
	if raw, ok := document["based_on_cursor"].(int); ok {
		cursor = float64(raw)
	}
	epoch, _ := document["connection_epoch"].(float64)
	if raw, ok := document["connection_epoch"].(int); ok {
		epoch = float64(raw)
	}
	digest, _ := document["expected_state_digest"].(string)
	stage, _ := document["stage_id"].(string)
	return api.ProposalIn{
		SchemaVersion: interview.ProposalSchemaVersion,
		// Fresh per call. AcceptDirective is idempotent on this id, so a fixed
		// one handed the second test the first test's directive row, which
		// belonged to another session.
		ProposalID:      id.New().String(),
		ConnectionEpoch: int(epoch), BasedOnCursor: int(cursor),
		ExpectedStateDigest: digest,
		Action:              string(interview.ActionAskQuestion),
		StageID:             stage,
		Content:             content,
		ReasonCode:          "NEXT_PLANNED_QUESTION",
		Route:               "interviewer-primary",
		Model:               "test-model",
	}
}

// A ducking persona reaches the audio, which it could not before.
//
// interactionPolicy emitted exactly two modes: the platform default, which
// stops, and disabled, from the push-to-talk accommodation. Nothing produced
// "duck", so half of criterion 13 was a branch in the decision table with no
// way to reach it - and the agent's own ducking test passed while the audio
// played unchanged, because only a stop touched it.
//
// The persona is where it belongs. The catalogue already describes interruption
// in prose ("Interrupts less politely than Ama"), and inferring behaviour from
// that sentence would make a copy edit change what a candidate hears.

// duckingCatalogue publishes a catalogue whose persona ducks.
func duckingCatalogue(t *testing.T, version string) string {
	t.Helper()
	return personaCatalogue(t, version, string(interview.BargeInDuck))
}

// personaCatalogue publishes a catalogue whose one persona declares the given
// interruption style, whatever that string is.
func personaCatalogue(t *testing.T, version, interruption string) string {
	t.Helper()
	ctx := context.Background()
	registry := content.NewStore(usagePool)
	seedBriefAuthors(t)

	body := json.RawMessage(fmt.Sprintf(`{
	  "disciplines": [{"id": "software-engineering", "name": "Software engineering"}],
	  "shapes": [{"id": "shape_technical", "name": "Technical deep-dive", "description": "Verbal reasoning.", "minutes": [25, 40]}],
	  "personas": [{"id": "per_ama", "name": "Ama", "style": "Warm and structured", "voice": "Mid-tone",
	                "description": "Opens with context.", "best_for": "First sessions", "shapes": [],
	                "interruption": %q}],
	  "roles": [{"id": "rl_swe", "discipline": "software-engineering", "title": "Senior Backend Engineer",
	             "organisation": "Product company", "competencies": ["Systems design"], "shapes": ["shape_technical"]}]
	}`, interruption))

	draft, err := registry.CreateDraft(ctx, content.Draft{
		Type: "catalogue", Reference: catalog.Reference, Version: version,
		SchemaVersion: "1.0", Body: body, CreatedBy: briefAuthor,
	})
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	step := draft
	for _, to := range []content.Status{content.StatusValidating, content.StatusApproved} {
		if step, err = registry.Transition(ctx, step, to); err != nil {
			t.Fatalf("walking to %s: %v", to, err)
		}
	}
	published, err := registry.Publish(ctx, step, briefReviewer)
	if err != nil {
		t.Fatalf("publishing: %v", err)
	}
	return published.Digest
}

func TestAPersonaThatDucksProjectsADuckingPolicy(t *testing.T) {
	ctx := context.Background()
	n := gateFixture.Add(1)
	session := briefSession(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": publishPlan(t, fmt.Sprintf("2.91%d.0", n))},
		{"artifact_type": "catalogue", "digest": duckingCatalogue(t, fmt.Sprintf("9.91%d.0", n))},
	})

	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}

	document, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	policy, ok := document["barge_in"].(map[string]any)
	if !ok {
		t.Fatalf("no interruption policy in the projection: %v", document["barge_in"])
	}
	if policy["mode"] != string(interview.BargeInDuck) {
		t.Fatalf("mode = %v, want duck", policy["mode"])
	}
	// The thresholds are still the platform's. A persona chooses how it
	// interrupts, not how loud somebody has to be before it counts.
	if policy["minimum_speech_ms"] != float64(interview.DefaultBargeInPolicy().MinimumSpeechMS) {
		t.Fatalf("the persona moved a threshold: %v", policy["minimum_speech_ms"])
	}
}

func TestAPersonaCannotSwitchInterruptionOffForEverybody(t *testing.T) {
	// Disabling automatic interruption is an accessibility decision about one
	// candidate. A persona that could adopt it as a style would take the
	// ability to interrupt away from everybody who picked that persona, and
	// none of them would know why the interviewer could not be stopped.
	//
	// The same path also has to reject a value nobody recognises. A typo in a
	// catalogue must leave the platform default rather than resolving to
	// something, because the something it would resolve to is whatever the
	// zero value of a mode happens to mean.
	ctx := context.Background()
	for _, style := range []string{"disabled", "gentle"} {
		t.Run(style, func(t *testing.T) {
			n := gateFixture.Add(1)
			session := briefSession(t, "practice", []map[string]string{
				{"artifact_type": "plan", "digest": publishPlan(t, fmt.Sprintf("2.92%d.0", n))},
				{"artifact_type": "catalogue", "digest": personaCatalogue(
					t, fmt.Sprintf("9.92%d.0", n), style)},
			})

			store := interview.NewStore(usagePool)
			registry := content.NewStore(usagePool)
			adapter := interviewAdapter{
				sessions: store, events: interview.NewEvents(store), registry: registry,
				catalogue: catalog.NewService(wiring.NewRegistry(registry)),
				rollout:   drivingRollout(),
			}

			document, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
			if err != nil {
				t.Fatalf("projecting: %v", err)
			}
			policy, ok := document["barge_in"].(map[string]any)
			if !ok {
				t.Fatalf("no interruption policy: %v", document["barge_in"])
			}
			if policy["mode"] != string(interview.DefaultBargeInPolicy().Mode) {
				t.Fatalf("a persona set interruption to %q and got mode %v",
					style, policy["mode"])
			}
		})
	}
}

// Criteria 4 and 5 on the live path: the snapshot is read, and a restarted
// worker is handed what it owes.

func TestARestartedWorkerIsHandedTheDirectiveStillOwed(t *testing.T) {
	// The directive was persisted before the previous worker started to
	// speak. A new worker that asked the model for an opening would decide
	// again from a state the interview had moved past, so the projection
	// carries the directive instead.
	ctx := context.Background()
	session := controlledSession(t, "practice")
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}
	before, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	if _, present := before["pending_directive"]; present {
		t.Fatal("a fresh session owes nothing and the projection says otherwise")
	}

	outcome, err := adapter.SubmitProposal(ctx, session.ID, session.CandidateID,
		proposalAgainst(before, "Tell me about a piece of work you led."))
	if err != nil || outcome.Directive == nil {
		t.Fatalf("accepting: %v %+v", err, outcome)
	}

	// The worker dies here, before claiming. The next one joins.
	after, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting again: %v", err)
	}
	owed, ok := after["pending_directive"].(map[string]any)
	if !ok {
		t.Fatalf("the resuming worker was told nothing was owed: %v", after["pending_directive"])
	}
	if owed["directive_id"] != outcome.Directive.DirectiveID {
		t.Fatalf("owed = %v, want %s", owed["directive_id"], outcome.Directive.DirectiveID)
	}
	if owed["content"] != "Tell me about a piece of work you led." {
		t.Fatalf("content = %v", owed["content"])
	}
	if owed["status"] != "accepted" {
		t.Fatalf("status = %v", owed["status"])
	}
}

func TestSpeechADeadWorkerLeftInFlightIsRecordedAndReleased(t *testing.T) {
	// The deadlock. A directive stays 'speaking' if the process speaking it
	// dies; the unique index then refuses every new directive and a resuming
	// worker cannot claim the old one because only 'accepted' claims. Nothing
	// can move, and the candidate sits in silence until a grace window ends
	// an interview that was never dropped.
	ctx := context.Background()
	session := controlledSession(t, "practice")
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}
	document, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	outcome, err := adapter.SubmitProposal(ctx, session.ID, session.CandidateID,
		proposalAgainst(document, "Tell me about a piece of work you led."))
	if err != nil || outcome.Directive == nil {
		t.Fatalf("accepting: %v %+v", err, outcome)
	}
	if _, err := adapter.ReportSpeech(ctx, session.ID, session.CandidateID,
		outcome.Directive.DirectiveID, "started", ""); err != nil {
		t.Fatalf("claiming: %v", err)
	}
	// And the worker dies mid-sentence.

	// Not stale yet: another worker may be alive and mid-sentence, and the
	// projection says so rather than handing the question to a second voice.
	document, err = adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	if owed, ok := document["pending_directive"].(map[string]any); !ok || owed["status"] != "speaking" {
		t.Fatalf("a live claim was not reported as speaking: %v", document["pending_directive"])
	}

	// Past the bound, observed through the projection itself rather than by
	// calling the store: the projection is the only thing a resuming worker
	// reads, so it is the projection that has to do the releasing. A
	// negative bound is "anything started before an hour from now", which
	// is every row; it stands in for two minutes passing.
	later := adapter
	later.speechAbandonedAfter = -time.Hour
	document, err = later.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	if _, present := document["pending_directive"]; present {
		t.Fatalf("released speech is still reported as owed: %v", document["pending_directive"])
	}
	// The record says what is known, which is nothing about what was heard.
	if _, found, _ := store.DirectiveInFlight(ctx, session); found {
		t.Fatal("the directive is still in flight")
	}
	// And the interview can move again.
	next, err := later.SubmitProposal(ctx, session.ID, session.CandidateID,
		proposalAgainst(document, "What was the hardest decision in that work?"))
	if err != nil {
		t.Fatalf("proposing after release: %v", err)
	}
	if next.Directive == nil {
		t.Fatalf("the interview is still deadlocked: %+v", next)
	}
}

func TestATamperedSnapshotIsRefusedAndTheStreamStillAnswers(t *testing.T) {
	// The verified-resume path, running where it never ran before. A
	// snapshot the fold cannot trust is refused, and the durable stream is
	// always available and always correct, so the projection is unchanged
	// rather than failed.
	ctx := context.Background()
	session := controlledSession(t, "practice")
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}
	honest, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	// A snapshot claiming a state the stream never produced. The digest is
	// what catches it: an edited snapshot cannot recompute its own.
	forged := interview.RuntimeState{
		SchemaVersion: interview.RuntimeSchemaVersion,
		SessionID:     session.ID, BundleDigest: session.BundleDigest,
		Phase: interview.PhaseListening, CandidateTurns: 40, FoldedCursor: 0,
		StateDigest: "sha256:not-what-this-state-folds-to",
	}
	if err := store.SaveRuntimeSnapshot(ctx, session, forged); err != nil {
		t.Fatalf("planting the snapshot: %v", err)
	}

	served, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting over a forged snapshot: %v", err)
	}
	if served["expected_state_digest"] != honest["expected_state_digest"] {
		t.Fatalf("the forged snapshot was believed: %v", served["expected_state_digest"])
	}
	if served["phase"] != honest["phase"] {
		t.Fatalf("phase = %v, want %v", served["phase"], honest["phase"])
	}
}

func TestAnHonestSnapshotResumesToTheSameStateTheStreamFoldsTo(t *testing.T) {
	// The equivalence criterion 4 is about: snapshot plus tail is the whole
	// stream. Observed through the projection, which is the only reader.
	ctx := context.Background()
	session := controlledSession(t, "practice")
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}
	before, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	outcome, err := adapter.SubmitProposal(ctx, session.ID, session.CandidateID,
		proposalAgainst(before, "Tell me about a piece of work you led."))
	if err != nil || outcome.Directive == nil {
		t.Fatalf("accepting: %v %+v", err, outcome)
	}
	// SubmitProposal wrote a snapshot. It is now read on every projection.
	if _, found, err := store.RuntimeSnapshot(ctx, session); err != nil || !found {
		t.Fatalf("no snapshot after an accepted directive: %v found=%v", err, found)
	}

	resumed, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting from the snapshot: %v", err)
	}
	runtime := interview.RuntimeInputs{
		SessionID: session.ID, BundleDigest: session.BundleDigest,
	}
	runtime.Plan, err = adapter.boundPlan(ctx, session)
	if err != nil {
		t.Fatalf("binding the plan: %v", err)
	}
	events, err := adapter.events.Replay(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		t.Fatalf("replaying: %v", err)
	}
	folded, err := interview.Fold(runtime, events)
	if err != nil {
		t.Fatalf("folding: %v", err)
	}
	if resumed["expected_state_digest"] != folded.StateDigest {
		t.Fatalf("resumed digest %v, full fold %v", resumed["expected_state_digest"], folded.StateDigest)
	}
}

// Criterion 17 on the live path: the obligation is enforced by the server and
// discharged in the record.

// obligatedPlanBody is planBody20 with the opening owing a disclosure and its
// words pinned, which is the shape every proposed plan now has.
const obligatedPlanBody = `{
  "schema_version": "2.0",
  "shape": "shape_technical",
  "time": {"target_minutes": 25, "close_reserve_seconds": 120, "max_overrun_seconds": 300},
  "stages": [
    {"id": "intro", "kind": "opening", "min_questions": 1, "max_questions": 1,
     "required_obligations": ["recording-reminder"]},
    {"id": "depth", "kind": "coverage", "min_questions": 2, "max_questions": 7,
     "max_follow_ups_per_topic": 3,
     "coverage_from_role": {"required": true, "minimum_opportunities_each": 1, "max_items": 2,
       "exploration_dimensions": ["specific_example", "candidate_action", "reasoning", "tradeoffs", "outcome"]}},
    {"id": "their_questions", "kind": "candidate_questions", "min_questions": 0, "max_questions": 1},
    {"id": "close", "kind": "closing", "min_questions": 0, "max_questions": 0,
     "required_obligations": ["completion-explanation"]}
  ],
  "fallback_templates": {
    "opening": "Welcome. Tell me about a piece of work you led.",
    "specific_example": "Could you ground that in one specific example?",
    "candidate_action": "What part did you personally own?",
    "reasoning": "What led you to that decision?",
    "tradeoffs": "What alternatives did you weigh?",
    "outcome": "What happened as a result?",
    "close": "Thank you. Your interview is complete.",
    "recording-reminder": "Before we begin: this interview is being recorded and transcribed.",
    "completion-explanation": "That is the end of the interview. What happens next is on the page you return to."
  }
}`

func publishObligatedPlan(t *testing.T, version string) string {
	t.Helper()
	ctx := context.Background()
	registry := content.NewStore(usagePool)
	seedBriefAuthors(t)
	draft, err := registry.CreateDraft(ctx, content.Draft{
		Type: "plan", Reference: "plan/shape_technical", Version: version,
		SchemaVersion: "2.0", Body: json.RawMessage(obligatedPlanBody), CreatedBy: briefAuthor,
	})
	if err != nil {
		t.Fatalf("drafting: %v", err)
	}
	step := draft
	for _, to := range []content.Status{content.StatusValidating, content.StatusApproved} {
		if step, err = registry.Transition(ctx, step, to); err != nil {
			t.Fatalf("walking to %s: %v", to, err)
		}
	}
	published, err := registry.Publish(ctx, step, briefReviewer)
	if err != nil {
		t.Fatalf("publishing: %v", err)
	}
	return published.Digest
}

func TestADisclosureOwedIsEnforcedByTheServerAndDischargedInTheRecord(t *testing.T) {
	ctx := context.Background()
	n := gateFixture.Add(1)
	session := connected(t, briefSession(t, "screening", []map[string]string{
		{"artifact_type": "plan", "digest": publishObligatedPlan(t, fmt.Sprintf("2.93%d.0", n))},
		{"artifact_type": "catalogue", "digest": publishCatalogue(t, fmt.Sprintf("9.93%d.0", n), "Senior Backend Engineer")},
	}))
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}

	document, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	owed, ok := document["obligations_owed"].([]any)
	if !ok || len(owed) != 2 {
		t.Fatalf("owed = %v, want the opening's and the closing's", document["obligations_owed"])
	}
	first, _ := owed[0].(map[string]any)
	pinned, _ := first["text"].(string)
	if first["id"] != "recording-reminder" || pinned == "" {
		t.Fatalf("first owed = %v", first)
	}

	// A paraphrase is refused; the pinned words are accepted.
	paraphrase := proposalAgainst(document, "Just so you know, this is being recorded.")
	paraphrase.Action = string(interview.ActionGiveObligedDisclosure)
	paraphrase.ObligationID = "recording-reminder"
	refused, err := adapter.SubmitProposal(ctx, session.ID, session.CandidateID, paraphrase)
	if err != nil {
		t.Fatalf("proposing the paraphrase: %v", err)
	}
	if refused.ReasonCode != interview.RefusalDisclosureNotVerbatim {
		t.Fatalf("a paraphrase was answered %q", refused.ReasonCode)
	}

	verbatim := proposalAgainst(document, pinned)
	verbatim.Action = string(interview.ActionGiveObligedDisclosure)
	verbatim.ObligationID = "recording-reminder"
	accepted, err := adapter.SubmitProposal(ctx, session.ID, session.CandidateID, verbatim)
	if err != nil || accepted.Directive == nil {
		t.Fatalf("the pinned words were refused: %v %+v", err, accepted)
	}
	beforeSpeech, err := adapter.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatal(err)
	}
	stillOwed, _ := beforeSpeech["obligations_owed"].([]any)
	if len(stillOwed) != 2 {
		t.Fatal("acceptance incorrectly counted as delivered speech")
	}
	if _, err := adapter.ReportSpeech(ctx, session.ID, session.CandidateID, accepted.Directive.DirectiveID, "started", ""); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]any{
		"speaker": "interviewer", "text": pinned, "start_ms": 0, "end_ms": 1000,
		"confidence": 1, "action": "give_obliged_disclosure", "obligation_id": "recording-reminder",
		"words": []map[string]any{{"w": pinned, "start_ms": 0, "end_ms": 1000, "confidence": 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.events.IngestAsService(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID,
		[]interview.ControlEvent{{EventID: id.New().String(), Type: "transcript.segment.final", Payload: payload, OccurredAt: time.Now().UTC()}}); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ReportSpeech(ctx, session.ID, session.CandidateID, accepted.Directive.DirectiveID, "completed", pinned); err != nil {
		t.Fatal(err)
	}

	// Discharged in the record: the next projection no longer owes it, from
	// a fresh adapter, which is what a restarted worker sees.
	again := interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		rollout:   drivingRollout(),
	}
	document, err = again.ControllerContext(ctx, session.ID, session.CandidateID)
	if err != nil {
		t.Fatalf("projecting again: %v", err)
	}
	owed, _ = document["obligations_owed"].([]any)
	for _, raw := range owed {
		if entry, _ := raw.(map[string]any); entry["id"] == "recording-reminder" {
			t.Fatal("a disclosure that was given is still owed after a restart")
		}
	}
	if len(owed) != 1 {
		t.Fatalf("owed after the opening's = %v, want only the closing's", owed)
	}
}

// Criterion 19 on the live path: captions and the alternative path are
// interaction policy, resolved from the accommodation on every projection,
// and so survive a restart by construction.

func fulfilled(t *testing.T, session interview.Session, adjustment recruiting.Adjustment) {
	t.Helper()
	ctx := context.Background()
	recruit := recruiting.NewStore(usagePool)
	request, err := recruiting.NewAccommodationRequest(recruiting.AccommodationRequestInput{
		TenantID: usageTenant, CampaignID: session.CampaignID, CandidateID: agentCandidate,
		Adjustment: adjustment, Phase: recruiting.PhasePreparation,
	})
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}
	stored, err := recruit.RequestAccommodation(ctx, request)
	if err != nil {
		t.Fatalf("requesting: %v", err)
	}
	decision, err := recruiting.NewAccommodationDecision(stored.ID, true, id.New().String())
	if err != nil {
		t.Fatalf("building the decision: %v", err)
	}
	if err := recruit.DecideAccommodation(ctx, usageTenant, session.CampaignID, decision); err != nil {
		t.Fatalf("granting: %v", err)
	}
	if _, err := recruit.FulfilAccommodation(ctx, usageTenant, stored.ID, session.ID); err != nil {
		t.Fatalf("fulfilling: %v", err)
	}
}

func accommodatedAdapter() interviewAdapter {
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	return interviewAdapter{
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue:      catalog.NewService(wiring.NewRegistry(registry)),
		accommodations: recruiting.NewStore(usagePool),
		rollout:        drivingRollout(),
	}
}

func TestCaptionsSlowTheVoiceAndWidenTheSilenceAndSurviveARestart(t *testing.T) {
	ctx := context.Background()
	session := controlledSession(t, "screening")
	fulfilled(t, session, recruiting.AdjustmentCaptions)

	var seen []map[string]any
	for range 2 {
		// Two adapters, which is what a restart looks like from the
		// database's side: nothing in memory carries over.
		document, err := accommodatedAdapter().ControllerContext(ctx, session.ID, session.CandidateID)
		if err != nil {
			t.Fatalf("projecting: %v", err)
		}
		seen = append(seen, document)
	}
	for _, document := range seen {
		speech, _ := document["speech"].(map[string]any)
		if speech["rate"] != interview.CaptionsRate || speech["from_accommodation"] != true {
			t.Fatalf("speech = %v, want the captions rate from the accommodation", speech)
		}
		pacing, _ := document["pacing"].(map[string]any)
		if pacing["accommodation_factor"] != interview.CaptionsFactor {
			t.Fatalf("pacing factor = %v, want %v", pacing["accommodation_factor"], interview.CaptionsFactor)
		}
	}
}

func TestTheAlternativePathMakesTheEndingTheCandidatesAndSurvivesARestart(t *testing.T) {
	ctx := context.Background()
	session := controlledSession(t, "screening")
	fulfilled(t, session, recruiting.AdjustmentAlternativePath)

	for range 2 {
		document, err := accommodatedAdapter().ControllerContext(ctx, session.ID, session.CandidateID)
		if err != nil {
			t.Fatalf("projecting: %v", err)
		}
		pacing, _ := document["pacing"].(map[string]any)
		if pacing["turn_mode"] != string(interview.TurnModeExplicit) {
			t.Fatalf("turn mode = %v, want explicit: a pause is a pause for this candidate", pacing["turn_mode"])
		}
		bargeIn, _ := document["barge_in"].(map[string]any)
		if bargeIn["mode"] != string(interview.BargeInDisabled) || bargeIn["from_accommodation"] != true {
			t.Fatalf("barge-in = %v, want disabled by the accommodation", bargeIn)
		}
	}
}
