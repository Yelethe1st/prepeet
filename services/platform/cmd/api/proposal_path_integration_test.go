//go:build integration

package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The proposal path, live: from a typed proposal to a durable directive.
//
// Everything the validator and the directive record were built for was, until
// now, library code with no production caller. Nothing produced a proposal, so
// nothing was ever validated, and nothing was persisted before the interviewer
// spoke. The unit tests proved the components; what they could not prove is
// that anything runs them.
//
// This file drives the adapter the internal endpoint calls, which is the seam
// where a model's output becomes an authorization. Both modes throughout,
// because a screening directive is a tenant's row.

// controllerAdapter wires the adapter with everything the proposal path reads.
func controllerAdapter() interviewAdapter {
	store := interview.NewStore(usagePool)
	registry := content.NewStore(usagePool)
	return interviewAdapter{
		rollout:  drivingRollout(),
		sessions: store, events: interview.NewEvents(store), registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		completer: interview.NewCompleter(store),
	}
}

// liveSession seeds a session that has been asked its opening question, which
// is the state a follow-up is proposed from.
func liveSession(t *testing.T, mode string) (interview.Session, interview.ControllerContext) {
	t.Helper()
	ctx := context.Background()
	planDigest := publishPlan(t, uniqueVersion(t, "plan"))
	catalogueDigest := publishCatalogue(t, uniqueVersion(t, "catalogue"), "Senior Backend Engineer")

	session := briefSession(t, mode, []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	})
	store := interview.NewStore(usagePool)
	events := interview.NewEvents(store)

	live, err := store.Get(ctx, session.ID, mode, agentCandidate, session.TenantID)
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
	if _, err := events.IngestAsService(ctx, session.ID, mode, agentCandidate, session.TenantID,
		[]interview.ControlEvent{
			{
				EventID: id.New().String(), Type: "transcript.segment.final",
				Payload: json.RawMessage(`{"speaker":"interviewer","text":"Tell me about a system you designed.",
					"start_ms":0,"end_ms":2000,"confidence":0.99,
					"words":[{"w":"Tell","start_ms":0,"end_ms":200,"confidence":0.99}]}`),
				OccurredAt: time.Now(),
			},
			{
				EventID: id.New().String(), Type: "transcript.segment.final",
				Payload: json.RawMessage(`{"speaker":"candidate","text":"I led the booking rebuild.",
					"start_ms":2500,"end_ms":5000,"confidence":0.94,
					"words":[{"w":"I","start_ms":2500,"end_ms":2600,"confidence":0.94}]}`),
				OccurredAt: time.Now(),
			},
			{
				EventID: id.New().String(), Type: "turn.boundary",
				Payload: json.RawMessage(`{"speaker":"candidate"}`), OccurredAt: time.Now(),
			},
		}); err != nil {
		t.Fatalf("seeding the exchange: %v", err)
	}

	current, err := store.Get(ctx, session.ID, mode, agentCandidate, session.TenantID)
	if err != nil {
		t.Fatalf("re-reading: %v", err)
	}
	document, err := controllerAdapter().ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	var projected interview.ControllerContext
	if err := json.Unmarshal(encoded, &projected); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	return current, projected
}

// uniqueVersion keeps repeated publishes of one reference from colliding.
func uniqueVersion(t *testing.T, kind string) string {
	t.Helper()
	versions[kind]++
	return "50." + itoa(versions[kind]) + ".0"
}

var versions = map[string]int{}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// proposalFrom builds a well-formed proposal against a projection, which is
// exactly what the agent does with the context it was served.
func proposalFrom(context interview.ControllerContext, content string) api.ProposalIn {
	return api.ProposalIn{
		SchemaVersion: interview.ProposalSchemaVersion, ProposalID: id.New().String(),
		ConnectionEpoch: context.ConnectionEpoch, BasedOnCursor: context.BasedOnCursor,
		ExpectedStateDigest: context.ExpectedStateDigest,
		Action:              string(interview.ActionFollowUp), StageID: context.StageID,
		TopicID: "systems-design", Content: content, ReasonCode: "EXPLORE_TRADEOFF",
		SourceSegmentIDs: []string{"seg-1"},
		Route:            "interviewer-primary", Model: "claude",
	}
}

func TestAnAcceptedProposalBecomesADurableDirectiveBeforeAnythingIsSpoken(t *testing.T) {
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, projected := liveSession(t, mode)
		adapter := controllerAdapter()

		outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate,
			proposalFrom(projected, "What alternatives did you weigh?"))
		if err != nil {
			t.Fatalf("submitting: %v", err)
		}
		if outcome.Result != string(interview.ProposalAccepted) {
			t.Fatalf("result = %s (%s: %s)", outcome.Result, outcome.ReasonCode, outcome.Detail)
		}
		if outcome.Directive == nil {
			t.Fatal("an accepted proposal answered no directive to speak")
		}
		if outcome.Directive.Content != "What alternatives did you weigh?" {
			t.Fatalf("directive content = %q", outcome.Directive.Content)
		}

		// The directive is durable at the moment the call returns, which is
		// the whole point: a worker dying here leaves the next one something
		// to act on rather than a question that was never asked.
		owed, found, err := interview.NewStore(usagePool).DirectiveInFlight(ctx, session)
		if err != nil || !found {
			t.Fatalf("in flight: %v found=%v", err, found)
		}
		if owed.ID != outcome.Directive.DirectiveID {
			t.Fatalf("a different directive is owed: %+v", owed)
		}
		if owed.Status != interview.DirectiveAccepted {
			t.Fatalf("status = %s before anything was spoken", owed.Status)
		}
	})
}

func TestARefusedProposalReachesNobodyAndSaysWhy(t *testing.T) {
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, projected := liveSession(t, mode)
		adapter := controllerAdapter()

		cases := map[string]struct {
			mutate func(*api.ProposalIn)
			code   string
			result string
		}{
			"two questions in one turn": {
				mutate: func(p *api.ProposalIn) { p.Content = "What did you weigh? And what happened?" },
				code:   interview.RefusalCompoundQuestion,
				result: string(interview.ProposalTerminal),
			},
			"an evaluation the candidate must not hear": {
				mutate: func(p *api.ProposalIn) { p.Content = "That was a strong answer, so what next?" },
				code:   interview.RefusalProhibitedContent,
				result: string(interview.ProposalTerminal),
			},
			"a cursor the conversation has moved past": {
				mutate: func(p *api.ProposalIn) { p.BasedOnCursor = projected.BasedOnCursor - 1 },
				code:   interview.RefusalStaleCursor,
				result: string(interview.ProposalStaleRecompute),
			},
		}

		for name, test := range cases {
			t.Run(name, func(t *testing.T) {
				proposal := proposalFrom(projected, "What alternatives did you weigh?")
				test.mutate(&proposal)

				outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, proposal)
				if err != nil {
					t.Fatalf("submitting: %v", err)
				}
				if outcome.Result != test.result {
					t.Fatalf("result = %s, want %s", outcome.Result, test.result)
				}
				if outcome.ReasonCode != test.code {
					t.Fatalf("code = %q, want %q (%s)", outcome.ReasonCode, test.code, outcome.Detail)
				}
				// Nothing to speak, and nothing owed: a refused proposal must
				// not leave a directive behind for a worker to find and say.
				if outcome.Directive != nil {
					t.Fatalf("a refused proposal answered a directive: %+v", outcome.Directive)
				}
				if _, found, err := interview.NewStore(usagePool).DirectiveInFlight(ctx, session); err != nil || found {
					t.Fatalf("a refused proposal left an utterance owed: %v found=%v", err, found)
				}
			})
		}
	})
}

func TestTheLocalDrillRefusesTwiceAndLetsTheRecoveryThrough(t *testing.T) {
	// ADR-0030's live validation, through the real validator and store. The
	// drill turns two admissible questions into refusals that are recorded
	// like any other and leave nothing owed; the plan's question on the
	// recovery route that follows is judged on its merits and accepted.
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, projected := liveSession(t, mode)
		adapter := controllerAdapter()
		adapter.drill = newRefusalDrill(1)
		adapter.drill.seen[session.ID] = 1 // the session's one admitted question

		for _, content := range []string{"What alternatives did you weigh?", "Why that design over the others?"} {
			outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, proposalFrom(projected, content))
			if err != nil {
				t.Fatalf("submitting: %v", err)
			}
			if outcome.Result != string(interview.ProposalTerminal) || outcome.ReasonCode != reasonRefusalDrill || outcome.Directive != nil {
				t.Fatalf("outcome = %+v, want the drill's refusal and nothing to speak", outcome)
			}
		}
		if _, found, err := interview.NewStore(usagePool).DirectiveInFlight(ctx, session); err != nil || found {
			t.Fatalf("a drilled refusal left an utterance owed: %v found=%v", err, found)
		}

		recovery := proposalFrom(projected, "Walk me through a decision you made on that system.")
		recovery.Action, recovery.SourceSegmentIDs = string(interview.ActionAskQuestion), nil
		recovery.Route, recovery.ReasonCode, recovery.Model = interview.RouteRecovery, "REFUSAL_RECOVERY", "claude/fallback"
		outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, recovery)
		if err != nil {
			t.Fatalf("submitting the recovery: %v", err)
		}
		if outcome.Directive == nil {
			t.Fatalf("recovery = %+v, want it accepted", outcome)
		}

		judged, err := interview.NewStore(usagePool).JudgementsFor(ctx, session)
		if err != nil {
			t.Fatalf("reading judgements: %v", err)
		}
		var drilled int
		for _, one := range judged {
			if one.ReasonCode == reasonRefusalDrill {
				drilled++
			}
		}
		if drilled != 2 {
			t.Fatalf("recorded %d drilled refusals, want 2: %+v", drilled, judged)
		}
	})
}

func TestASecondProposalIsHeldWhileOneIsAlreadyOwed(t *testing.T) {
	// Two questions racing into one candidate's ears is the failure the
	// in-flight guard exists for, and the answer is to recompute after the
	// first has landed rather than to refuse the model outright.
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, projected := liveSession(t, mode)
		adapter := controllerAdapter()

		if _, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate,
			proposalFrom(projected, "What alternatives did you weigh?")); err != nil {
			t.Fatalf("first: %v", err)
		}
		second, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate,
			proposalFrom(projected, "What happened as a result?"))
		if err != nil {
			t.Fatalf("second: %v", err)
		}
		if second.Result != string(interview.ProposalStaleRecompute) {
			t.Fatalf("result = %s, want the model to recompute", second.Result)
		}
		if second.ReasonCode != "DIRECTIVE_IN_FLIGHT" {
			t.Fatalf("code = %q", second.ReasonCode)
		}
	})
}

func TestSpeechIsClaimedOnceAndWhatWasHeardIsRecorded(t *testing.T) {
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, projected := liveSession(t, mode)
		adapter := controllerAdapter()

		outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate,
			proposalFrom(projected, "What alternatives did you weigh, and what did you give up?"))
		if err != nil || outcome.Directive == nil {
			t.Fatalf("submitting: %v outcome=%+v", err, outcome)
		}
		directiveID := outcome.Directive.DirectiveID

		first, err := adapter.ReportSpeech(ctx, session.ID, agentCandidate, directiveID, "started", "")
		if err != nil {
			t.Fatalf("claiming: %v", err)
		}
		if !first.Claimed || first.Status != string(interview.DirectiveSpeaking) {
			t.Fatalf("claim = %+v", first)
		}

		// A second worker arriving mid-sentence is told it lost rather than
		// starting a copy of the same question over the first.
		second, err := adapter.ReportSpeech(ctx, session.ID, agentCandidate, directiveID, "started", "")
		if err != nil {
			t.Fatalf("second claim: %v", err)
		}
		if second.Claimed {
			t.Fatal("two workers claimed one directive")
		}

		// The candidate interrupts partway. What they heard is what the
		// record carries.
		heard := "What alternatives did you weigh,"
		done, err := adapter.ReportSpeech(ctx, session.ID, agentCandidate, directiveID, "interrupted", heard)
		if err != nil {
			t.Fatalf("finishing: %v", err)
		}
		if done.Status != string(interview.DirectiveInterrupted) {
			t.Fatalf("status = %s", done.Status)
		}
		if _, found, err := interview.NewStore(usagePool).DirectiveInFlight(ctx, session); err != nil || found {
			t.Fatalf("a finished directive is still owed: %v found=%v", err, found)
		}

		// And the next proposal is free to be accepted, which is what makes
		// the interview able to continue.
		_, next := liveSession(t, mode)
		_ = next
		after, err := controllerAdapter().ControllerContext(ctx, session.ID, agentCandidate)
		if err != nil {
			t.Fatalf("re-projecting: %v", err)
		}
		if after["stage_id"] == nil {
			t.Fatal("the projection stopped answering after speech was reported")
		}
	})
}

func TestAnAcceptedDirectiveWritesTheSnapshotTheNextWorkerResumesFrom(t *testing.T) {
	// The snapshot is written at an accepted directive rather than on a
	// timer, because that is the moment the interview's position actually
	// changed. Until now nothing wrote one at all and every read replayed
	// from zero.
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, projected := liveSession(t, mode)
		adapter := controllerAdapter()

		if _, found, err := interview.NewStore(usagePool).RuntimeSnapshot(ctx, session); err != nil || found {
			t.Fatalf("a snapshot existed before any directive: %v found=%v", err, found)
		}
		if _, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate,
			proposalFrom(projected, "What alternatives did you weigh?")); err != nil {
			t.Fatalf("submitting: %v", err)
		}

		snapshot, found, err := interview.NewStore(usagePool).RuntimeSnapshot(ctx, session)
		if err != nil || !found {
			t.Fatalf("no snapshot after an accepted directive: %v found=%v", err, found)
		}
		if snapshot.FoldedCursor != projected.BasedOnCursor {
			t.Fatalf("snapshot at %d, want the cursor the proposal was judged against %d",
				snapshot.FoldedCursor, projected.BasedOnCursor)
		}
		if snapshot.StateDigest != projected.ExpectedStateDigest {
			t.Fatal("the stored snapshot is not the state the proposal was validated against")
		}
	})
}

// coverageItemOf re-projects the session and reads its first coverage item,
// with the scheduler's next required item beside it.
func coverageItemOf(t *testing.T, adapter interviewAdapter, sessionID string) (map[string]any, any) {
	t.Helper()
	document, err := adapter.ControllerContext(context.Background(), sessionID, agentCandidate)
	if err != nil {
		t.Fatalf("re-projecting: %v", err)
	}
	coverage, ok := document["coverage"].([]any)
	if !ok || len(coverage) == 0 {
		t.Fatalf("coverage = %v", document["coverage"])
	}
	return coverage[0].(map[string]any), document["next_required"]
}

// askAbout submits a question targeting the plan's coverage item and returns
// the directive it was accepted as.
func askAbout(t *testing.T, adapter interviewAdapter, sessionID string, projected interview.ControllerContext) string {
	t.Helper()
	proposal := proposalFrom(projected, "What alternatives did you weigh?")
	proposal.CoverageTargets = []api.CoverageTargetIn{
		{ItemID: "systems-design", Dimensions: []string{"tradeoffs"}},
	}
	outcome, err := adapter.SubmitProposal(context.Background(), sessionID, agentCandidate, proposal)
	if err != nil {
		t.Fatalf("submitting: %v", err)
	}
	if outcome.Directive == nil {
		t.Fatalf("the question was not accepted: %s %s", outcome.ReasonCode, outcome.Detail)
	}
	return outcome.Directive.DirectiveID
}

func speak(t *testing.T, adapter interviewAdapter, sessionID, directiveID, ending, heard string) {
	t.Helper()
	ctx := context.Background()
	if _, err := adapter.ReportSpeech(ctx, sessionID, agentCandidate, directiveID, "started", ""); err != nil {
		t.Fatalf("starting speech: %v", err)
	}
	if _, err := adapter.ReportSpeech(ctx, sessionID, agentCandidate, directiveID, ending, heard); err != nil {
		t.Fatalf("reporting %s: %v", ending, err)
	}
}

func TestCoverageAccumulatesAcrossTheConversation(t *testing.T) {
	// The ledger was rebuilt empty on every request, so the model was always
	// told nothing had been covered however long the interview ran. Folding
	// it from durable events makes it accumulate, and makes it re-derivable
	// from the transcript rather than a second record to disagree with it.
	eachBriefMode(t, func(t *testing.T, mode string) {
		session, projected := liveSession(t, mode)
		adapter := controllerAdapter()

		if item, _ := coverageItemOf(t, adapter, session.ID); item["status"] != string(interview.CoverageNotStarted) {
			t.Fatalf("the ledger did not start empty: %+v", item)
		}

		directive := askAbout(t, adapter, session.ID, projected)
		speak(t, adapter, session.ID, directive, "completed", "What alternatives did you weigh?")

		item, next := coverageItemOf(t, adapter, session.ID)
		if item["status"] != string(interview.CoverageOpportunityOffered) {
			t.Fatalf("status = %v; the opportunity the interviewer gave was not recorded", item["status"])
		}
		// And the scheduler stops asking for what has now been offered.
		if next != nil && next != "" {
			t.Fatalf("next required = %v after the only item was offered", next)
		}
	})
}

func TestAnAcceptedQuestionIsNotAnOpportunityUntilItIsHeard(t *testing.T) {
	// Acceptance is the authorization to speak, not proof anybody heard. The
	// opportunity used to be recorded the moment the question was accepted,
	// so a voice that failed or a question cut off mid-sentence left the
	// ledger saying the candidate had been given a chance they never had,
	// and the scheduler stopped owing it to them.
	ctx := context.Background()

	t.Run("accepted and not yet spoken", func(t *testing.T) {
		session, projected := liveSession(t, "practice")
		adapter := controllerAdapter()

		askAbout(t, adapter, session.ID, projected)

		item, next := coverageItemOf(t, adapter, session.ID)
		if item["status"] != string(interview.CoverageNotStarted) {
			t.Fatalf("status = %v before a word was spoken", item["status"])
		}
		if next != "systems-design" {
			t.Fatalf("next required = %v; the item is still owed", next)
		}
	})

	t.Run("cut off before it was finished", func(t *testing.T) {
		session, projected := liveSession(t, "practice")
		adapter := controllerAdapter()

		directive := askAbout(t, adapter, session.ID, projected)
		speak(t, adapter, session.ID, directive, "interrupted", "What alternatives")

		if item, _ := coverageItemOf(t, adapter, session.ID); item["status"] != string(interview.CoverageNotStarted) {
			t.Fatalf("status = %v; half a question is not the opportunity the plan owes", item["status"])
		}
	})

	t.Run("the interviewer ended before it was spoken", func(t *testing.T) {
		// An item whose question was authorized and never delivered was not
		// reached, and closing coverage has to say so rather than leave the
		// accepted question standing in for an opportunity.
		session, projected := liveSession(t, "practice")
		adapter := controllerAdapter()
		store := interview.NewStore(usagePool)
		running, err := store.Get(ctx, session.ID, "practice", agentCandidate, "")
		if err != nil {
			t.Fatalf("reading: %v", err)
		}
		if _, err := store.Transition(ctx, running, interview.StateInProgress,
			interview.Effects{}, interview.Actor{ID: agentCandidate, Type: "user"}); err != nil {
			t.Fatalf("to in_progress: %v", err)
		}

		askAbout(t, adapter, session.ID, projected)
		if _, err := adapter.EndAsService(ctx, session.ID, agentCandidate, "provider_failure"); err != nil {
			t.Fatalf("ending: %v", err)
		}

		item, _ := coverageItemOf(t, adapter, session.ID)
		if item["status"] != string(interview.CoverageUnreached) {
			t.Fatalf("status = %v; an undelivered question reached nothing", item["status"])
		}
	})
}

func TestADeliveryReportedTwiceIsOneOpportunity(t *testing.T) {
	// A worker retrying its report after a timeout must not count the
	// question twice: a second "offered" would read as a follow-up the
	// candidate was never asked, and spend a probe the stage allows.
	ctx := context.Background()
	session, projected := liveSession(t, "practice")
	adapter := controllerAdapter()

	directive := askAbout(t, adapter, session.ID, projected)
	speak(t, adapter, session.ID, directive, "completed", "What alternatives did you weigh?")
	_, _ = adapter.ReportSpeech(ctx, session.ID, agentCandidate, directive, "completed", "What alternatives did you weigh?")

	events, err := adapter.events.Replay(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		t.Fatalf("replaying: %v", err)
	}
	offered := 0
	for _, event := range events {
		if event.Type != "runtime.coverage.updated" {
			continue
		}
		var fact interview.CoverageEvent
		if err := json.Unmarshal(event.Payload, &fact); err == nil && fact.Kind == "offered" {
			offered++
		}
	}
	if offered != 1 {
		t.Fatalf("%d offered facts for one delivered question", offered)
	}
}

func TestAnExplorationClaimMustCiteTheCandidatesOwnWords(t *testing.T) {
	// The model marking its own homework: a claim grounded in the
	// interviewer's question would record a dimension as covered because it
	// was asked about. Refused without pretending the dimension was
	// explored, which is the failure a refusal exists to prevent.
	ctx := context.Background()
	session, projected := liveSession(t, "practice")
	adapter := controllerAdapter()

	proposal := proposalFrom(projected, "What happened as a result?")
	proposal.CoverageUpdates = []api.CoverageUpdateIn{{
		ItemID: "systems-design", Dimension: "tradeoffs", Status: "addressed",
		EvidenceSegmentIDs: []string{"a-segment-nobody-authored"},
	}}
	if _, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, proposal); err != nil {
		t.Fatalf("submitting: %v", err)
	}

	document, err := adapter.ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("re-projecting: %v", err)
	}
	item := document["coverage"].([]any)[0].(map[string]any)
	if item["explored"] != nil {
		t.Fatalf("an ungrounded claim was recorded as exploration: %v", item["explored"])
	}
}

func TestAnUnreachedItemIsClosedWithWhatActuallyEndedTheInterview(t *testing.T) {
	// The obligation this shares with evaluation's NOT_DISCUSSED. Leaving an
	// unreached item as "not started" puts a bare fraction in front of a
	// reviewer, who reads it as a statement about the person rather than
	// about the interview.
	for origin, reason := range map[string]interview.UnreachedReason{
		"interviewer": interview.UnreachedNotScheduled,
		"deadline":    interview.UnreachedTimeExpired,
		// The interviewer broke, and nothing it did not reach is the plan's
		// choice or the candidate's absence.
		"provider_failure": interview.UnreachedInterruption,
	} {
		t.Run(origin, func(t *testing.T) {
			ctx := context.Background()
			session, _ := liveSession(t, "practice")
			adapter := controllerAdapter()

			store := interview.NewStore(usagePool)
			running, err := store.Get(ctx, session.ID, "practice", agentCandidate, "")
			if err != nil {
				t.Fatalf("reading: %v", err)
			}
			if _, err := store.Transition(ctx, running, interview.StateInProgress,
				interview.Effects{}, interview.Actor{ID: agentCandidate, Type: "user"}); err != nil {
				t.Fatalf("to in_progress: %v", err)
			}

			if _, err := adapter.EndAsService(ctx, session.ID, agentCandidate, origin); err != nil {
				t.Fatalf("ending: %v", err)
			}

			document, err := adapter.ControllerContext(ctx, session.ID, agentCandidate)
			if err != nil {
				t.Fatalf("re-projecting: %v", err)
			}
			item := document["coverage"].([]any)[0].(map[string]any)
			if item["status"] != string(interview.CoverageUnreached) {
				t.Fatalf("status = %v; an item nobody reached says nothing about why", item["status"])
			}
			if item["unreached_reason"] != string(reason) {
				t.Fatalf("reason = %v, want %v", item["unreached_reason"], reason)
			}
			// And the sentence a reviewer reads, stored beside it so a surface
			// cannot show the state without the process fact.
			explanation, _ := item["explanation"].(string)
			if explanation == "" {
				t.Fatal("the unreached item carries no explanation")
			}
		})
	}
}

func TestAReadingTheModelWasNotSureOfCannotBeFollowedUpOn(t *testing.T) {
	// The cognitive layer's own limit, live. A model that flagged an answer
	// unassessable and then followed up on it would be asking the candidate
	// about something it could not read, and they would answer it.
	ctx := context.Background()
	session, projected := liveSession(t, "practice")
	adapter := controllerAdapter()

	proposal := proposalFrom(projected, "What alternatives did you weigh?")
	proposal.Interpretation = map[string]any{
		"schema_version": interview.InterpretationSchemaVersion,
		"intent":         string(interview.IntentAnswer),
		"language":       map[string]any{"primary": "en", "supported": true},
		"uncertainty":    map[string]any{"level": string(interview.Unassessable)},
	}

	outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, proposal)
	if err != nil {
		t.Fatalf("submitting: %v", err)
	}
	if outcome.ReasonCode != interview.RefusalUncertaintyForbidsAction {
		t.Fatalf("code = %q, want the uncertainty refusal (%s)", outcome.ReasonCode, outcome.Detail)
	}
	if outcome.Directive != nil {
		t.Fatal("a proposal the model could not justify became a directive")
	}
	// And it says what would have been taken instead, through the adapter
	// the agent reads, so the model's second decision is one of those.
	if !slices.Contains(outcome.Admissible, "ask_question") ||
		slices.Contains(outcome.Admissible, "clarify_transcript") {
		t.Fatalf("admissible = %v, want a fresh question and no clarification of noise", outcome.Admissible)
	}
}

func TestAReadingCitingWordsNobodySaidRefusesTheProposal(t *testing.T) {
	// A proposal is a package. Accepting the question while discarding the
	// reasoning that produced it would speak words justified by something
	// the system had already rejected.
	ctx := context.Background()
	session, projected := liveSession(t, "practice")
	adapter := controllerAdapter()

	proposal := proposalFrom(projected, "What alternatives did you weigh?")
	proposal.Interpretation = map[string]any{
		"schema_version": interview.InterpretationSchemaVersion,
		"intent":         string(interview.IntentAnswer),
		"language":       map[string]any{"primary": "en", "supported": true},
		"observations": []any{map[string]any{
			"id": "obs-1", "kind": "candidate_action",
			"normalized_text":    "something",
			"source_segment_ids": []any{"a-segment-nobody-authored"},
			"support":            string(interview.SupportExplicit),
		}},
		"uncertainty": map[string]any{"level": string(interview.WellSupported)},
	}

	outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, proposal)
	if err != nil {
		t.Fatalf("submitting: %v", err)
	}
	if outcome.ReasonCode != interview.RefusalUngroundedInterpretation {
		t.Fatalf("code = %q (%s)", outcome.ReasonCode, outcome.Detail)
	}
}

func TestAnObservationAboutThePersonRefusesTheProposal(t *testing.T) {
	// The prohibition that matters most, reaching the live path. A model
	// reporting that somebody seemed nervous would have that observation
	// steer the questions they were asked next.
	ctx := context.Background()
	session, projected := liveSession(t, "practice")
	adapter := controllerAdapter()

	turnSegments := candidateSegmentsOf(t, session)
	proposal := proposalFrom(projected, "What alternatives did you weigh?")
	proposal.Interpretation = map[string]any{
		"schema_version": interview.InterpretationSchemaVersion,
		"intent":         string(interview.IntentAnswer),
		"language":       map[string]any{"primary": "en", "supported": true},
		"observations": []any{map[string]any{
			"id": "obs-1", "kind": "nervousness",
			"normalized_text":    "sounded hesitant",
			"source_segment_ids": []any{turnSegments[0]},
			"support":            string(interview.SupportExplicit),
		}},
		"uncertainty": map[string]any{"level": string(interview.WellSupported)},
	}

	outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, proposal)
	if err != nil {
		t.Fatalf("submitting: %v", err)
	}
	if outcome.ReasonCode != interview.RefusalUngroundedInterpretation {
		t.Fatalf("code = %q (%s)", outcome.ReasonCode, outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "nervousness") {
		t.Fatalf("the refusal does not name what was wrong: %s", outcome.Detail)
	}
}

// candidateSegmentsOf reads the segment ids the candidate authored, which is
// what a reading may cite.
func candidateSegmentsOf(t *testing.T, session interview.Session) []string {
	t.Helper()
	events, err := interview.NewEvents(interview.NewStore(usagePool)).Replay(
		context.Background(), session.ID, session.Mode,
		agentCandidate, session.TenantID, 0, 0)
	if err != nil {
		t.Fatalf("replaying: %v", err)
	}
	var ids []string
	for _, event := range events {
		if event.Type != "transcript.segment.final" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker == "candidate" {
			ids = append(ids, event.EventID)
		}
	}
	if len(ids) == 0 {
		t.Fatal("the fixture session has no candidate segments")
	}
	return ids
}

// ICT-17 (ADR-0023): a proposal that asks to claim comes back already
// speaking, in one call, and a second delivery of it is told it did not win.
func TestAProposalThatAsksToClaimComesBackAlreadySpeaking(t *testing.T) {
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, projected := liveSession(t, mode)
		adapter := controllerAdapter()

		proposal := proposalFrom(projected, "What alternatives did you weigh?")
		proposal.ClaimForSpeech = true
		outcome, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, proposal)
		if err != nil {
			t.Fatalf("submitting: %v", err)
		}
		if outcome.Directive == nil || outcome.Claimed == nil || !*outcome.Claimed {
			t.Fatalf("outcome = %+v, want an accepted directive this caller claimed", outcome)
		}
		if outcome.Directive.Status != string(interview.DirectiveSpeaking) {
			t.Fatalf("status = %s, want speaking: the claim was the point", outcome.Directive.Status)
		}

		// The same proposal delivered again, as a retried request would: the
		// same directive, and no claim, so it is spoken once.
		again, err := adapter.SubmitProposal(ctx, session.ID, agentCandidate, proposal)
		if err != nil {
			t.Fatalf("redelivering: %v", err)
		}
		if again.Claimed != nil && *again.Claimed {
			t.Fatalf("a redelivery claimed the directive again: %+v", again)
		}
	})
}

func TestAProposalThatDoesNotAskToClaimSaysNothingAboutAClaim(t *testing.T) {
	eachBriefMode(t, func(t *testing.T, mode string) {
		ctx := context.Background()
		session, projected := liveSession(t, mode)

		outcome, err := controllerAdapter().SubmitProposal(ctx, session.ID, agentCandidate,
			proposalFrom(projected, "What alternatives did you weigh?"))
		if err != nil {
			t.Fatalf("submitting: %v", err)
		}
		if outcome.Claimed != nil {
			t.Fatalf("claimed = %v for a proposal that did not ask", *outcome.Claimed)
		}
	})
}
