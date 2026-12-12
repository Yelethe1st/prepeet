//go:build integration

package interview_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-03 against a real database: the measurement is written at seal, is
// queryable per boundary, and never costs an interview.
//
// The last of those is the one worth stating as a test. A completion that
// failed because its own measurement failed would trade a real interview for a
// number, and the rollout would rather have the interview.

func TestSealingMeasuresTheLoop(t *testing.T) {
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		events := interview.NewEvents(store)
		completer := interview.NewCompleter(store)
		session, _ := spokenAndRunning(t, seeded)

		// A question with a measured decision behind it, so the row has
		// something to hold beyond the one answer the fixture seeds.
		if _, err := events.IngestAsService(ctx, session.ID, session.Mode, candidateID, session.TenantID,
			[]interview.ControlEvent{
				{
					// The answer closed early by ICT-18's semantic rule, so the
					// row carries that line too.
					EventID: id.New().String(), Type: "turn.boundary",
					Payload:    json.RawMessage(`{"speaker":"candidate","completion_kind":"semantic_close"}`),
					OccurredAt: time.Now(),
				},
				{
					EventID: id.New().String(), Type: "transcript.segment.final",
					Payload: json.RawMessage(`{"speaker":"interviewer","text":"What did you trade off?",
						"start_ms":3000,"end_ms":4800,"confidence":0.99,
						"words":[{"w":"What","start_ms":3000,"end_ms":3200,"confidence":0.99}]}`),
					OccurredAt: time.Now(),
				},
				{
					EventID: id.New().String(), Type: "turn.boundary",
					// With ICT-16's per-step timings, so the stored row carries
					// where the reply's time went as well as how long it took.
					Payload: json.RawMessage(`{"speaker":"interviewer","latency_ms":1200,"model_version":"anthropic:claude",
						"closed_by":"silence","timings":{"model_ms":1200,"context_ms":25,"end_to_first_audio_ms":3400},
						"prompt_cache":{"read_tokens":1800,"write_tokens":0},
						"speculation":{"started":2,"discarded":1,"hit":true}}`),
					OccurredAt: time.Now(),
				},
			}); err != nil {
			t.Fatalf("seeding a decision: %v", err)
		}

		if _, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByCandidate,
		}); err != nil {
			t.Fatalf("sealing: %v", err)
		}

		metrics, found, err := completer.LoopMetricsOf(ctx, session)
		if err != nil || !found {
			t.Fatalf("reading the measurement: %v found=%v", err, found)
		}
		if metrics.QuestionsAsked != 1 || metrics.CandidateFinalSegments != 1 {
			t.Fatalf("metrics = %+v", metrics)
		}
		if metrics.SlowestDecisionMS != 1200 || metrics.ModelVersion != "anthropic:claude" {
			t.Fatalf("the decision was not measured: %+v", metrics)
		}
		if metrics.SealedBy != interview.SealByCandidate || metrics.Mode != session.Mode {
			t.Fatalf("boundary = %+v", metrics)
		}
		if got := metrics.TurnSteps["model"]; got.Measured != 1 || got.MedianMS != 1200 {
			t.Fatalf("the model step did not survive the round trip: %+v", metrics.TurnSteps)
		}
		if got := metrics.TurnSteps["end_to_first_audio_after_silence"]; got.P95MS != 3400 {
			t.Fatalf("the per-closing split did not survive the round trip: %+v", metrics.TurnSteps)
		}
		if got := metrics.PromptCache; got == nil || got.ReadTokens != 1800 {
			t.Fatalf("the prompt cache did not survive the round trip: %+v", got)
		}
		if got := metrics.SemanticClose; got == nil || got.Closed != 1 {
			t.Fatalf("the semantic close did not survive the round trip: %+v", got)
		}
		// ICT-19: two questions started during the pause, one thrown away
		// and one admitted, read back as written rather than recomputed.
		if got := metrics.Speculation; got == nil || got.Started != 2 || got.Discards != 1 || got.Hits != 1 {
			t.Fatalf("the speculation did not survive the round trip: %+v", got)
		}
	})
}

func TestAnInterviewerEndThatDidNotSealIsVisibleAsItsOwnCondition(t *testing.T) {
	// The condition the epic asks for by name, end to end. The interviewer
	// asks, the ask is durable, and something else seals: before ICT-10 that
	// was every model-driven ending, and it looked exactly like a candidate
	// who had walked away.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		events := interview.NewEvents(store)
		completer := interview.NewCompleter(store)
		session, _ := spokenAndRunning(t, seeded)

		if _, err := events.IngestAsService(ctx, session.ID, session.Mode, candidateID, session.TenantID,
			[]interview.ControlEvent{{
				EventID: id.New().String(), Type: "interviewer.end_requested",
				Payload:    json.RawMessage(`{"reason":"interviewer"}`),
				OccurredAt: time.Now(),
			}}); err != nil {
			t.Fatalf("recording the ask: %v", err)
		}

		// Grace expiry gets there first, which is the failure.
		if _, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByGraceExpiry,
		}); err != nil {
			t.Fatalf("sealing: %v", err)
		}

		metrics, found, err := completer.LoopMetricsOf(ctx, session)
		if err != nil || !found {
			t.Fatalf("reading: %v found=%v", err, found)
		}
		if !metrics.ModelEndDidNotSeal {
			t.Fatal("an interviewer ending that a grace expiry beat is invisible")
		}
		// No reply carried timings here, so the steps stay unmeasured rather
		// than being stored as an empty, measured-looking object.
		if metrics.TurnSteps != nil {
			t.Fatalf("a session with no timings has steps %+v", metrics.TurnSteps)
		}
		if metrics.SemanticClose != nil {
			t.Fatalf("a session the classifier never touched has a semantic line %+v", metrics.SemanticClose)
		}
		if metrics.PromptCache != nil {
			t.Fatalf("a session with no cache counts has a cache line %+v", metrics.PromptCache)
		}
	})
}

func TestTheMeasurementIsQueryablePerBoundary(t *testing.T) {
	// The rollout's own query. ICT-14 compares the controller against the
	// loop it replaces for one boundary at a time, so the rows have to be
	// reachable by boundary rather than only by session.
	ctx := context.Background()
	store := interview.NewStore(pool)
	completer := interview.NewCompleter(store)

	seeded := readyScreening(t)
	starter := interview.NewStarter(store, newScriptedLedger(10), &grantRecorder{})
	started, err := starter.Start(ctx, seeded.ID, "screening", candidateID, tenantID)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	session, _ := spokenAndRunning(t, started.Session)
	if _, err := completer.Seal(ctx, interview.SealRequest{
		SessionID: session.ID, Mode: session.Mode,
		CandidateID: candidateID, TenantID: session.TenantID,
		Origin: interview.SealByInterviewer,
	}); err != nil {
		t.Fatalf("sealing: %v", err)
	}

	var sessions, questions int
	asOwner(t, session, func(tx pgx.Tx) {
		if err := tx.QueryRow(ctx,
			`SELECT count(*), coalesce(sum(questions_asked), 0)
			 FROM interview.loop_metrics
			 WHERE mode = $1 AND measured_at > now() - interval '1 hour'`,
			"screening").Scan(&sessions, &questions); err != nil {
			t.Fatalf("the boundary query: %v", err)
		}
	})
	if sessions == 0 {
		t.Fatal("no screening sessions are measurable, so the rollout has nothing to compare")
	}
}

func TestAFailedMeasurementDoesNotCostTheInterview(t *testing.T) {
	// The property that keeps this safe to run on the live path. A
	// completion refused because its own measurement failed would trade a
	// real interview for a number, and a session already measured is exactly
	// the case a retried completion produces.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		completer := interview.NewCompleter(store)
		session, _ := spokenAndRunning(t, seeded)

		request := interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByCandidate,
		}
		first, err := completer.Seal(ctx, request)
		if err != nil {
			t.Fatalf("first: %v", err)
		}
		// The second completion re-measures a session that already has a
		// row. It converges rather than failing the completion.
		second, err := completer.Seal(ctx, request)
		if err != nil {
			t.Fatalf("a re-measured session failed to complete: %v", err)
		}
		if second.SealedSequence != first.SealedSequence {
			t.Fatalf("two receipts: %+v %+v", first, second)
		}

		var rows int
		asOwner(t, session, func(tx pgx.Tx) {
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM interview.loop_metrics WHERE session_id = $1`,
				session.ID).Scan(&rows); err != nil {
				t.Fatalf("counting: %v", err)
			}
		})
		if rows != 1 {
			t.Fatalf("%d measurements for one interview", rows)
		}
	})
}

func TestJudgedProposalsAreCountedWithoutDisturbingTheCursor(t *testing.T) {
	// Recording a judgement as a control event advanced the accepted cursor,
	// which is the very thing a proposal binds itself to. Judging one then
	// made the next one stale for a reason that had nothing to do with the
	// conversation, and the interview could not continue. The outcomes live
	// in their own table for that reason and for the spec's: what was said
	// and what the controller refused to say are different audit questions.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		completer := interview.NewCompleter(store)
		session, cursorBefore := spokenAndRunning(t, seeded)

		for _, judged := range []struct {
			id     string
			result interview.ProposalResult
			reason string
		}{
			{"a", interview.ProposalAccepted, ""},
			{"b", interview.ProposalTerminal, interview.RefusalProhibitedContent},
			{"c", interview.ProposalStaleRecompute, interview.RefusalStaleCursor},
		} {
			if err := store.RecordOutcome(ctx, session,
				interview.ActionProposal{
					ProposalID: id.New().String(), Action: interview.ActionFollowUp,
					StageID:    "competencies",
					Provenance: interview.ModelProvenance{Route: "primary", Model: "claude"},
				},
				interview.ProposalOutcome{Result: judged.result, ReasonCode: judged.reason},
			); err != nil {
				t.Fatalf("recording %s: %v", judged.id, err)
			}
		}

		// The cursor has not moved, so a proposal computed before the
		// judgements is still current.
		events := interview.NewEvents(store)
		accepted, _, err := events.CursorOf(ctx, session, session.ConnectionEpoch)
		if err != nil {
			t.Fatalf("cursor: %v", err)
		}
		if accepted != cursorBefore {
			t.Fatalf("judging moved the cursor from %d to %d", cursorBefore, accepted)
		}

		// And they are counted at seal.
		if _, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByCandidate,
		}); err != nil {
			t.Fatalf("sealing: %v", err)
		}
		metrics, found, err := completer.LoopMetricsOf(ctx, session)
		if err != nil || !found {
			t.Fatalf("reading: %v found=%v", err, found)
		}
		if metrics.ProposalsJudged != 3 || metrics.ProposalsAccepted != 1 {
			t.Fatalf("metrics = %+v", metrics)
		}
		// Stale and terminal apart, because they say different things about
		// a route: too slow to keep up, against producing something it may
		// not say.
		if metrics.ProposalsStale != 1 || metrics.ProposalsRefused != 1 {
			t.Fatalf("stale = %d refused = %d", metrics.ProposalsStale, metrics.ProposalsRefused)
		}
	})
}

func TestWhatAnInterviewSpentSurvivesTheRoundTrip(t *testing.T) {
	// Cost was captured, summed and then never read back, which is how the
	// quality columns failed the first time: the write was correct and the
	// select had not been extended, so every number came back zero and the
	// dashboard would have shown a free, perfect interview.
	//
	// Refused proposals are in the total on purpose. A route whose proposals
	// are refused a third of the time pays for every one of them, and counting
	// only the accepted ones would make the worse route look cheaper than the
	// one that gets it right first time.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		completer := interview.NewCompleter(store)
		session, _ := spokenAndRunning(t, seeded)

		for _, spent := range []struct {
			result        interview.ProposalResult
			reason        string
			input, output *int
		}{
			{interview.ProposalAccepted, "", tokens(1200), tokens(20)},
			{interview.ProposalTerminal, interview.RefusalProhibitedContent, tokens(1300), tokens(30)},
			// A provider that reported nothing. It contributes nothing to the
			// total and one to the count of attempts nobody can account for,
			// so the total is visibly a floor rather than a total.
			{interview.ProposalAccepted, "", nil, nil},
		} {
			if err := store.RecordOutcome(ctx, session,
				interview.ActionProposal{
					ProposalID: id.New().String(), Action: interview.ActionFollowUp,
					StageID: "competencies",
					Provenance: interview.ModelProvenance{
						Route: "primary", Model: "claude",
						InputTokens: spent.input, OutputTokens: spent.output,
					},
				},
				interview.ProposalOutcome{Result: spent.result, ReasonCode: spent.reason},
			); err != nil {
				t.Fatalf("recording: %v", err)
			}
		}

		if _, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByCandidate,
		}); err != nil {
			t.Fatalf("sealing: %v", err)
		}

		metrics, found, err := completer.LoopMetricsOf(ctx, session)
		if err != nil || !found {
			t.Fatalf("reading: %v found=%v", err, found)
		}
		if metrics.InputTokens == nil || *metrics.InputTokens != 2500 {
			t.Fatalf("input = %v, want 2500 including the refusal", metrics.InputTokens)
		}
		if metrics.OutputTokens == nil || *metrics.OutputTokens != 50 {
			t.Fatalf("output = %v", metrics.OutputTokens)
		}
		// And the total announces that it is a floor. Without this a reader
		// takes 2500 for the interview's cost, when one of its three attempts
		// is entirely unaccounted for.
		if metrics.ProposalsWithUnknownUsage != 1 {
			t.Fatalf("unknown = %d", metrics.ProposalsWithUnknownUsage)
		}
		if !metrics.UsageIncomplete() {
			t.Fatal("a total with an unreported attempt behind it reads as complete")
		}
	})
}

func TestRecoveriesSurviveTheRoundTrip(t *testing.T) {
	// ADR-0030. The route each judgement was proposed on is stored with it,
	// and the recovery line is counted from it at seal and read back. A
	// select that was never extended is how the quality columns first came
	// back as a perfect run, so the read is part of the test.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		completer := interview.NewCompleter(store)
		session, _ := spokenAndRunning(t, seeded)

		for _, judged := range []struct {
			route  string
			result interview.ProposalResult
			reason string
		}{
			{"interviewer-primary", interview.ProposalTerminal, interview.RefusalProhibitedContent},
			{interview.RouteRecovery, interview.ProposalAccepted, ""},
			{interview.RouteRecovery, interview.ProposalTerminal, interview.RefusalProhibitedContent},
		} {
			if err := store.RecordOutcome(ctx, session,
				interview.ActionProposal{
					ProposalID: id.New().String(), Action: interview.ActionAskQuestion,
					StageID:    "competencies",
					Provenance: interview.ModelProvenance{Route: judged.route, Model: "claude/fallback"},
				},
				interview.ProposalOutcome{Result: judged.result, ReasonCode: judged.reason},
			); err != nil {
				t.Fatalf("recording: %v", err)
			}
		}

		if _, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByCandidate,
		}); err != nil {
			t.Fatalf("sealing: %v", err)
		}

		metrics, found, err := completer.LoopMetricsOf(ctx, session)
		if err != nil || !found {
			t.Fatalf("reading: %v found=%v", err, found)
		}
		want := interview.RecoveryCounts{Proposed: 2, Asked: 1, Refused: 1}
		if metrics.RefusalRecovery == nil || *metrics.RefusalRecovery != want {
			t.Fatalf("recovery = %+v, want %+v", metrics.RefusalRecovery, want)
		}
	})
}

func TestTheSealWritesTheOutcomesAndTheReaderReadsThemBack(t *testing.T) {
	// Criterion 20 on the live path. The seal measures against the pinned
	// plan and the accepted directives, writes the measures and the checker's
	// own verdict beside the counts, and the operator's reader aggregates
	// them into the recommendation. The session's interviewer spoke a
	// question no directive authorized and gave neither disclosure the plan
	// owed, so two objectives that must be zero breach and the reader says
	// to roll back.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		completer := interview.NewCompleter(store).WithPlanSource(
			func(context.Context, interview.Session) (interview.Plan, error) { return runtimePlan(t), nil })
		session, _ := spokenAndRunning(t, seeded)
		if _, err := store.AcceptDirective(ctx, session,
			directiveFor(session, "Something else entirely."), "sha256:heard"); err != nil {
			t.Fatalf("accepting: %v", err)
		}

		// The interviewer says something no directive authorized. The fixture
		// seeds only the candidate's answer, so the utterance the measure is
		// about has to be put there.
		if _, err := interview.NewEvents(store).IngestAsService(ctx, session.ID, session.Mode, candidateID, session.TenantID,
			[]interview.ControlEvent{{
				EventID: id.New().String(), Type: "transcript.segment.final",
				Payload: json.RawMessage(`{"speaker":"interviewer","text":"Tell me your salary expectations.",
					"start_ms":9000,"end_ms":11000,"confidence":0.99,
					"words":[{"w":"Tell","start_ms":9000,"end_ms":9300,"confidence":0.99}]}`),
				OccurredAt: time.Now(),
			}}); err != nil {
			t.Fatalf("seeding the utterance: %v", err)
		}
		before := time.Now().Add(-time.Minute)
		if _, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByCandidate,
		}); err != nil {
			t.Fatalf("sealing: %v", err)
		}

		measured, err := store.MeasuredSince(ctx, "00000000-0000-7000-8000-00000000c0de", before)
		if err != nil {
			t.Fatalf("reading: %v", err)
		}
		var mine *interview.MeasuredSession
		for i := range measured {
			if measured[i].SessionID == session.ID {
				mine = &measured[i]
			}
		}
		if mine == nil {
			var measuredAt, dbNow time.Time
			tx, _ := pool.Begin(ctx)
			_ = database.SetUser(ctx, tx, candidateID)
			if session.Mode == "screening" {
				_ = database.SetTenant(ctx, tx, session.TenantID)
			}
			_ = tx.QueryRow(ctx, `SELECT measured_at, now() FROM interview.loop_metrics WHERE session_id=$1`, session.ID).Scan(&measuredAt, &dbNow)
			_ = tx.Rollback(ctx)
			t.Fatalf("the sealed session is not in the reader's window: rows=%d since=%s measured_at=%s db_now=%s host_now=%s",
				len(measured), before, measuredAt, dbNow, time.Now())
		}
		if mine.SkippedDisclosures == nil || *mine.SkippedDisclosures != 2 {
			t.Fatalf("skipped disclosures = %v, want both the plan owed", mine.SkippedDisclosures)
		}
		if mine.UnapprovedSpoken == nil || *mine.UnapprovedSpoken == 0 {
			t.Fatalf("the unauthorized question was not counted: %v", mine.UnapprovedSpoken)
		}
		if mine.RequiredItems == nil || *mine.RequiredItems == 0 {
			t.Fatalf("required items = %v; the plan was not measured against", mine.RequiredItems)
		}
		if mine.Breaches == nil {
			t.Fatal("the session was sealed and never checked")
		}
		recommendation := interview.Recommend(interview.Summarize([]interview.MeasuredSession{*mine}))
		if !recommendation.Rollback {
			t.Fatalf("two zero-objectives breached and the reader did not recommend a rollback: %+v", recommendation)
		}
	})
}

func TestTheReaderRefusesAnUnnamedOperator(t *testing.T) {
	// A read across every candidate's interview is a read a named person
	// makes. Without a name the policy stays closed and the store refuses
	// before asking, so the refusal is a sentence rather than an empty list
	// that reads as "nothing happened".
	_, err := interview.NewStore(pool).MeasuredSince(context.Background(), "", time.Now().Add(-time.Hour))
	if err == nil {
		t.Fatal("an unnamed operator read across the deployment")
	}
}
