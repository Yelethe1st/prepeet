//go:build integration

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-13 where the pieces meet: the projection built from a session's own
// pinned plan and pinned catalogue, against a real registry.
//
// The unit tests prove the projection is correct given a plan. What only a
// database can show is that the plan the model is briefed against is the one
// the session was composed with, resolved by digest, with its role coverage
// bound to the role's actual competencies. Every part of that chain was built
// by a different ticket, and this is the first place all of it runs at once.

// planBody20 is a plan whose coverage comes from the role, as every shipped
// plan does: one shape runs for eight roles, so the plan cannot name them.
const planBody20 = `{
  "schema_version": "2.0",
  "shape": "shape_technical",
  "time": {"target_minutes": 25, "close_reserve_seconds": 120, "max_overrun_seconds": 300},
  "stages": [
    {"id": "intro", "kind": "opening", "min_questions": 1, "max_questions": 1},
    {"id": "depth", "kind": "coverage", "min_questions": 2, "max_questions": 7,
     "max_follow_ups_per_topic": 3,
     "coverage_from_role": {"required": true, "minimum_opportunities_each": 1, "max_items": 2,
       "exploration_dimensions": ["specific_example", "candidate_action", "reasoning", "tradeoffs", "outcome"]}},
    {"id": "their_questions", "kind": "candidate_questions", "min_questions": 0, "max_questions": 1},
    {"id": "close", "kind": "closing", "min_questions": 0, "max_questions": 0}
  ],
  "fallback_templates": {
    "opening": "Welcome. Tell me about a piece of work you led.",
    "specific_example": "Could you ground that in one specific example?",
    "candidate_action": "What part did you personally own?",
    "reasoning": "What led you to that decision?",
    "tradeoffs": "What alternatives did you weigh?",
    "outcome": "What happened as a result?",
    "close": "Thank you. Your interview is complete."
  }
}`

// publishPlan publishes one plan artifact and answers its digest.
func publishPlan(t *testing.T, version string) string {
	t.Helper()
	ctx := context.Background()
	registry := content.NewStore(usagePool)
	seedBriefAuthors(t)

	draft, err := registry.CreateDraft(ctx, content.Draft{
		Type: "plan", Reference: "plan/shape_technical", Version: version,
		SchemaVersion: "2.0", Body: json.RawMessage(planBody20), CreatedBy: briefAuthor,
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

func TestTheModelIsBriefedAgainstTheSessionsOwnPinnedPlan(t *testing.T) {
	planDigest := publishPlan(t, "2.1.0")
	catalogueDigest := publishCatalogue(t, "9.0.0", "Senior Backend Engineer")

	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session := briefSession(t, mode, []map[string]string{
			{"artifact_type": "plan", "digest": planDigest},
			{"artifact_type": "catalogue", "digest": catalogueDigest},
		})

		store := interview.NewStore(usagePool)
		registry := content.NewStore(usagePool)
		adapter := interviewAdapter{
			rollout:  drivingRollout(),
			sessions: store, events: interview.NewEvents(store), registry: registry,
			catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		}

		document, err := adapter.ControllerContext(ctx, session.ID, agentCandidate)
		if err != nil {
			t.Fatalf("projecting: %v", err)
		}

		if document["schema_version"] != interview.ContextSchemaVersion {
			t.Fatalf("schema = %v", document["schema_version"])
		}
		// The opening stage, because nothing has been asked yet.
		if document["stage_id"] != "intro" {
			t.Fatalf("stage = %v", document["stage_id"])
		}
		// The role's competencies, bound from the pinned catalogue. The plan
		// never named them, and could not have: one shape runs for every
		// role the catalogue offers.
		coverage, ok := document["coverage"].([]any)
		if !ok || len(coverage) == 0 {
			t.Fatalf("coverage = %v; the role's competencies did not bind", document["coverage"])
		}
		first := coverage[0].(map[string]any)
		if first["id"] != "systems-design" {
			t.Fatalf("first item = %v, want the role's own competency", first["id"])
		}
		// max_items 2, so two of the role's competencies and not more: the
		// plan's published feasibility was judged against that bound.
		if len(coverage) != 1 {
			t.Fatalf("%d items bound from a role with one competency", len(coverage))
		}
		if document["next_required"] != "systems-design" {
			t.Fatalf("next required = %v", document["next_required"])
		}
	})
}

func TestTheProjectionFollowsTheConversation(t *testing.T) {
	planDigest := publishPlan(t, "2.2.0")
	catalogueDigest := publishCatalogue(t, "9.1.0", "Senior Backend Engineer")

	ctx := context.Background()
	session := briefSession(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	})
	store := interview.NewStore(usagePool)
	events := interview.NewEvents(store)
	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		rollout:  drivingRollout(),
		sessions: store, events: events, registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}

	// The interview starts and the opening question is asked.
	live, err := store.Get(ctx, session.ID, "practice", agentCandidate, "")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	connecting, err := store.Transition(ctx, live, interview.StateConnecting, interview.Effects{},
		interview.Actor{ID: agentCandidate, Type: "user"})
	if err != nil {
		t.Fatalf("to connecting: %v", err)
	}
	if _, err := events.BeginAttempt(ctx, connecting); err != nil {
		t.Fatalf("epoch: %v", err)
	}
	if _, err := events.IngestAsService(ctx, session.ID, "practice", agentCandidate, "",
		[]interview.ControlEvent{{
			EventID: id.New().String(), Type: "transcript.segment.final",
			Payload: json.RawMessage(`{"speaker":"interviewer","text":"Tell me about a system you designed.",
				"start_ms":0,"end_ms":2000,"confidence":0.99,
				"words":[{"w":"Tell","start_ms":0,"end_ms":200,"confidence":0.99}]}`),
			OccurredAt: time.Now(),
		}}); err != nil {
		t.Fatalf("the opening question: %v", err)
	}

	document, err := adapter.ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	// The opening stage allows one question and has asked it, so the next
	// one belongs to the coverage stage. A model told it was still in intro
	// would propose into a stage with no room and be refused.
	if document["stage_id"] != "depth" {
		t.Fatalf("stage = %v after the opening question", document["stage_id"])
	}
	// And the question already asked comes back, so a repeat is something
	// the model can avoid rather than be refused for.
	asked, ok := document["recent_questions"].([]any)
	if !ok || len(asked) != 1 || asked[0] != "Tell me about a system you designed." {
		t.Fatalf("recent questions = %v", document["recent_questions"])
	}
	// The words to use if the provider stops answering, for the dimensions
	// this stage can actually explore.
	fallbacks, ok := document["fallbacks"].(map[string]any)
	if !ok || fallbacks["tradeoffs"] == nil || fallbacks["close"] == nil {
		t.Fatalf("fallbacks = %v", document["fallbacks"])
	}
}

func TestASessionWhosePlanIsNotPinnedIsRefusedRatherThanImprovised(t *testing.T) {
	// A bundle with no plan is a session the controller cannot run. Making
	// one up would be an interview nobody designed, run against a candidate
	// who believes they are being assessed against a published plan.
	catalogueDigest := publishCatalogue(t, "9.2.0", "Senior Backend Engineer")
	session := briefSession(t, "practice", []map[string]string{
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	})
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		rollout:  drivingRollout(),
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}

	if _, err := adapter.ControllerContext(context.Background(), session.ID, agentCandidate); err == nil {
		t.Fatal("a session with no pinned plan was projected anyway")
	}
}

func TestSeveralRecognitionFinalsBecomeOneAnswerInTheProjection(t *testing.T) {
	// The failure this closes, end to end. A provider finalizing a pausing
	// candidate three times used to produce three answers, so the interviewer
	// replied to a third of a sentence and the model followed up on it.
	//
	// Assembly runs over the durable events rather than in the agent's
	// memory, so a worker that picked this session up mid-answer sees the
	// same turn.
	planDigest := publishPlan(t, "2.3.0")
	catalogueDigest := publishCatalogue(t, "9.3.0", "Senior Backend Engineer")

	ctx := context.Background()
	session := briefSession(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	})
	store := interview.NewStore(usagePool)
	events := interview.NewEvents(store)

	live, err := store.Get(ctx, session.ID, "practice", agentCandidate, "")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	connecting, err := store.Transition(ctx, live, interview.StateConnecting, interview.Effects{},
		interview.Actor{ID: agentCandidate, Type: "user"})
	if err != nil {
		t.Fatalf("to connecting: %v", err)
	}
	if _, err := events.BeginAttempt(ctx, connecting); err != nil {
		t.Fatalf("epoch: %v", err)
	}

	// One answer, recognized in three pieces with a thinking pause inside
	// it: 800ms, which is under the two-second tolerance.
	pieces := []struct {
		text       string
		start, end int
	}{
		{"I led the booking rebuild", 3000, 5000},
		{"and we split the read path", 5800, 7600},
		{"from the write path", 8200, 9600},
	}
	for _, piece := range pieces {
		payload := fmt.Sprintf(
			`{"speaker":"candidate","text":%q,"start_ms":%d,"end_ms":%d,"confidence":0.94,
			  "words":[{"w":"x","start_ms":%d,"end_ms":%d,"confidence":0.94}]}`,
			piece.text, piece.start, piece.end, piece.start, piece.start+100)
		if _, err := events.IngestAsService(ctx, session.ID, "practice", agentCandidate, "",
			[]interview.ControlEvent{{
				EventID: id.New().String(), Type: "transcript.segment.final",
				Payload: json.RawMessage(payload), OccurredAt: time.Now(),
			}}); err != nil {
			t.Fatalf("seeding %q: %v", piece.text, err)
		}
	}

	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		rollout:  drivingRollout(),
		sessions: store, events: events, registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}
	document, err := adapter.ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	turn, ok := document["last_candidate_turn"].(map[string]any)
	if !ok {
		t.Fatalf("no assembled turn in the projection: %v", document["last_candidate_turn"])
	}
	want := "I led the booking rebuild and we split the read path from the write path"
	if turn["text"] != want {
		t.Fatalf("assembled %q, want the whole answer", turn["text"])
	}
	ids, ok := turn["segment_ids"].([]any)
	if !ok || len(ids) != 3 {
		t.Fatalf("segment ids = %v; the turn must point at every final it was built from", turn["segment_ids"])
	}

	// And the pacing the agent waits by is the platform's number rather than
	// one compiled into the agent.
	pacing, ok := document["pacing"].(map[string]any)
	if !ok || pacing["version"] != interview.PacingPolicyVersion {
		t.Fatalf("pacing = %v", document["pacing"])
	}
}

func TestReleasingPushToTalkClosesTheTurnAtThatMoment(t *testing.T) {
	// The signal the assembler was built for and nothing produced. A
	// candidate letting go of the key has said they are finished, and
	// waiting out a silence threshold after that is making somebody who
	// told us wait to be believed.
	planDigest := publishPlan(t, "2.4.0")
	catalogueDigest := publishCatalogue(t, "9.4.0", "Senior Backend Engineer")

	ctx := context.Background()
	session := briefSession(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	})
	store := interview.NewStore(usagePool)
	events := interview.NewEvents(store)

	live, err := store.Get(ctx, session.ID, "practice", agentCandidate, "")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	connecting, err := store.Transition(ctx, live, interview.StateConnecting, interview.Effects{},
		interview.Actor{ID: agentCandidate, Type: "user"})
	if err != nil {
		t.Fatalf("to connecting: %v", err)
	}
	if _, err := events.BeginAttempt(ctx, connecting); err != nil {
		t.Fatalf("epoch: %v", err)
	}

	// One answer and a release, with no silence long enough to end it: only
	// the release can close this turn.
	if _, err := events.IngestAsService(ctx, session.ID, "practice", agentCandidate, "",
		[]interview.ControlEvent{
			{
				EventID: id.New().String(), Type: "transcript.segment.final",
				Payload: json.RawMessage(`{"speaker":"candidate","text":"That is my answer.",
					"start_ms":0,"end_ms":1800,"confidence":0.95,
					"words":[{"w":"That","start_ms":0,"end_ms":200,"confidence":0.95}]}`),
				OccurredAt: time.Now(),
			},
			{
				EventID: id.New().String(), Type: "candidate.push_to_talk_released",
				Payload: json.RawMessage(`{}`), OccurredAt: time.Now(),
			},
		}); err != nil {
		t.Fatalf("seeding: %v", err)
	}

	registry := content.NewStore(usagePool)
	adapter := interviewAdapter{
		rollout:  drivingRollout(),
		sessions: store, events: events, registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}
	document, err := adapter.ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	turn, ok := document["last_candidate_turn"].(map[string]any)
	if !ok {
		t.Fatalf("the release did not close a turn: %v", document["last_candidate_turn"])
	}
	if turn["text"] != "That is my answer." {
		t.Fatalf("text = %v", turn["text"])
	}
	// Recorded as the deliberate ending it was, not as a silence timeout.
	// The difference matters to the next question: somebody who said they
	// were done has finished, and somebody who trailed off may not have.
	if turn["completion_kind"] != string(interview.CompletedByPushToTalk) {
		t.Fatalf("completion = %v", turn["completion_kind"])
	}

	// And the same answer reaches the conversation a resumed worker reads,
	// closed, because the release ended it.
	conversation, ok := document["conversation"].([]any)
	if !ok || len(conversation) != 1 {
		t.Fatalf("conversation = %v", document["conversation"])
	}
	entry, _ := conversation[0].(map[string]any)
	if entry["speaker"] != "candidate" || entry["text"] != "That is my answer." || entry["open"] == true {
		t.Fatalf("conversation entry = %v", entry)
	}
}

func TestExtendedThinkingTimeSurvivesARestart(t *testing.T) {
	// The accessibility requirement the spec names: extended-thinking-time
	// policy persists through reconnect and agent restart.
	//
	// It survives by construction rather than by being saved. The pacing is
	// resolved from the fulfilled accommodation on every request, so a
	// worker picking the session up computes the same policy from the same
	// durable row and there is no in-memory copy to be lost with the process
	// that held it. The test proves that by reading it from two adapters,
	// which is what a restart looks like from the database's side.
	planDigest := publishPlan(t, "2.5.0")
	catalogueDigest := publishCatalogue(t, "9.5.0", "Senior Backend Engineer")

	ctx := context.Background()
	session := briefSession(t, "screening", []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	})

	// Somebody asks for extra time, it is granted, and it is applied to this
	// session.
	recruit := recruiting.NewStore(usagePool)
	request, err := recruiting.NewAccommodationRequest(recruiting.AccommodationRequestInput{
		TenantID: usageTenant, CampaignID: session.CampaignID, CandidateID: agentCandidate,
		Adjustment: recruiting.AdjustmentExtraTime, Phase: recruiting.PhasePreparation,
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
		t.Fatalf("applying: %v", err)
	}

	registry := content.NewStore(usagePool)
	adapterOf := func() interviewAdapter {
		store := interview.NewStore(usagePool)
		return interviewAdapter{
			rollout:  drivingRollout(),
			sessions: store, events: interview.NewEvents(store), registry: registry,
			catalogue:      catalog.NewService(wiring.NewRegistry(registry)),
			accommodations: recruiting.NewStore(usagePool),
		}
	}

	first, err := adapterOf().ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	pacing, ok := first["pacing"].(map[string]any)
	if !ok {
		t.Fatalf("pacing = %v", first["pacing"])
	}
	factor, _ := pacing["accommodation_factor"].(float64)
	if factor <= 1 {
		t.Fatalf("accommodation factor = %v; the granted extra time did not reach the pacing", factor)
	}

	// A different adapter, which is what the next worker is. Same answer,
	// because the answer was never held in the first one.
	second, err := adapterOf().ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting after the restart: %v", err)
	}
	after, _ := second["pacing"].(map[string]any)
	if after["accommodation_factor"] != pacing["accommodation_factor"] {
		t.Fatalf("the accommodation did not survive the restart: %v then %v",
			pacing["accommodation_factor"], after["accommodation_factor"])
	}
}

func TestPushToTalkTurnsOffAutomaticInterruption(t *testing.T) {
	// Push-to-talk replaces the open microphone with a control the candidate
	// holds. Once it is on, every audio threshold over that microphone is
	// measuring something the candidate did not intend as speech, so
	// automatic barge-in has to go off with it.
	//
	// Leaving it on is not a cosmetic bug. Somebody who asked for push-to-talk
	// usually asked because their environment makes an open microphone
	// unworkable, and an interviewer that keeps cutting itself off on room
	// noise is the exact interview they said they could not sit.
	//
	// The deliberate press still interrupts. DecideBargeIn ranks it above a
	// disabled mode for that reason: switching off the automatic kind must not
	// take away the only kind this candidate has.
	planDigest := publishPlan(t, "2.6.0")
	catalogueDigest := publishCatalogue(t, "9.6.0", "Senior Backend Engineer")

	ctx := context.Background()
	session := briefSession(t, "screening", []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	})

	registry := content.NewStore(usagePool)
	adapterOf := func() interviewAdapter {
		store := interview.NewStore(usagePool)
		return interviewAdapter{
			rollout:  drivingRollout(),
			sessions: store, events: interview.NewEvents(store), registry: registry,
			catalogue:      catalog.NewService(wiring.NewRegistry(registry)),
			accommodations: recruiting.NewStore(usagePool),
		}
	}

	// Before the accommodation: the default, which interrupts.
	before, err := adapterOf().ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	unaccommodated, ok := before["barge_in"].(map[string]any)
	if !ok {
		t.Fatalf("barge_in = %v", before["barge_in"])
	}
	if unaccommodated["mode"] != string(interview.BargeInStop) {
		t.Fatalf("the default does not interrupt at all: %v", unaccommodated)
	}
	if unaccommodated["from_accommodation"] != false {
		t.Fatalf("the default claims to be an accommodation: %v", unaccommodated)
	}

	recruit := recruiting.NewStore(usagePool)
	request, err := recruiting.NewAccommodationRequest(recruiting.AccommodationRequestInput{
		TenantID: usageTenant, CampaignID: session.CampaignID, CandidateID: agentCandidate,
		Adjustment: recruiting.AdjustmentPushToTalk, Phase: recruiting.PhasePreparation,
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
		t.Fatalf("applying: %v", err)
	}

	after, err := adapterOf().ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting after the accommodation: %v", err)
	}
	accommodated, ok := after["barge_in"].(map[string]any)
	if !ok {
		t.Fatalf("barge_in = %v", after["barge_in"])
	}
	if accommodated["mode"] != string(interview.BargeInDisabled) {
		t.Fatalf("push-to-talk left automatic interruption on: %v", accommodated)
	}
	if accommodated["from_accommodation"] != true {
		t.Fatalf("the agent cannot tell this is a need rather than a style: %v", accommodated)
	}
}

func TestAPracticeSessionIsGroundedInItsOwnJobDescription(t *testing.T) {
	// The advert rides the session config, so a replay months later resolves
	// the words the interview was actually prepared against rather than
	// whatever the person's saved description says by then.
	planDigest := publishPlan(t, "2.11.0")
	catalogueDigest := publishCatalogue(t, "9.11.0", "Senior Backend Engineer")

	ctx := context.Background()
	// Written at creation, because a trigger makes the config immutable
	// afterwards. That immutability is the point: a replay months later
	// resolves the words the interview was actually prepared against rather
	// than whatever the person's saved description says by then.
	session := briefSessionWith(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	}, map[string]any{
		"job_description": "We need someone who has run large database migrations\n" +
			"and can explain the trade-offs to a non-technical audience.",
	})

	registry := content.NewStore(usagePool)
	store := interview.NewStore(usagePool)
	adapter := interviewAdapter{
		rollout:  drivingRollout(),
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}

	document, err := adapter.ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	grounding, ok := document["grounding"].(map[string]any)
	if !ok {
		t.Fatalf("grounding = %v", document["grounding"])
	}
	asks, _ := grounding["job_asks_for"].([]any)
	if len(asks) == 0 {
		t.Fatalf("the job description reached nothing: %v", grounding)
	}
	// The rules travel with the material they bound, never separately.
	rules, _ := grounding["rules"].([]any)
	if len(rules) == 0 {
		t.Fatal("grounded material arrived without the rules that bound it")
	}
}

func TestAScreeningSessionIsNeverGroundedHoweverMuchIsStored(t *testing.T) {
	// The practice-only rule, at the surface a screening agent actually reads.
	// A screening interview shaped by one candidate's documents is not the
	// same interview as another candidate's, and screening candidates are
	// compared to each other.
	planDigest := publishPlan(t, "2.12.0")
	catalogueDigest := publishCatalogue(t, "9.12.0", "Senior Backend Engineer")

	ctx := context.Background()
	session := briefSessionWith(t, "screening", []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	}, map[string]any{
		"job_description": "We need someone who has run large database migrations.",
	})

	registry := content.NewStore(usagePool)
	store := interview.NewStore(usagePool)
	adapter := interviewAdapter{
		rollout:  drivingRollout(),
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}

	document, err := adapter.ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}

	grounding, _ := document["grounding"].(map[string]any)
	if asks, _ := grounding["job_asks_for"].([]any); len(asks) != 0 {
		t.Fatalf("a screening interview was steered by job text: %v", asks)
	}
	if about, _ := grounding["may_ask_about"].([]any); len(about) != 0 {
		t.Fatalf("a screening interview was grounded in documents: %v", about)
	}
	// And says why, so the absence is a refusal rather than a failure.
	if reason, _ := grounding["reason"].(string); reason == "" {
		t.Fatalf("the refusal to ground is silent: %v", grounding)
	}
}
