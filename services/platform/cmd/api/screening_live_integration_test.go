//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The screening live room against real PostgreSQL. A candidate starts,
// speaks into, replays, resumes and completes their own screening interview
// on the screening routes, with the employer's quota reserved and the rows
// written under the employer's tenant; nobody else can act on it, and the
// practice routes cannot act on it either (IAM-06).

// liveGrants mints a recognisable grant without a realtime server.
type liveGrants struct{}

func (liveGrants) MintJoin(room, identity string, ttl time.Duration) (interview.RoomGrant, error) {
	return interview.RoomGrant{URL: "wss://rtc.test", Room: room, Token: "grant-for-" + identity,
		ExpiresAt: time.Now().Add(ttl)}, nil
}

func liveAdapter() interviewAdapter {
	store := interview.NewStore(usagePool)
	return interviewAdapter{
		rollout:   drivingRollout(),
		sessions:  store,
		events:    interview.NewEvents(store),
		starter:   interview.NewStarter(store, ledgerPort{ledger: billing.NewLedger(usagePool)}, liveGrants{}),
		resumer:   interview.NewResumer(store, liveGrants{}),
		completer: interview.NewCompleter(store),
	}
}

// readyScreening is a consented screening session the worker has composed.
func readyScreening(t *testing.T) (consentCampaign, string) {
	t.Helper()
	ctx := context.Background()
	setup, sessionID := startedScreening(t)
	store := interview.NewStore(usagePool)
	composing, err := store.Get(ctx, sessionID, "screening", setup.candidate, usageTenant)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if _, err := store.Transition(ctx, composing, interview.StateReady, interview.Effects{},
		interview.Actor{ID: setup.candidate, Type: "user"}); err != nil {
		t.Fatalf("to ready: %v", err)
	}
	return setup, sessionID
}

func started(t *testing.T) int {
	t.Helper()
	usage, err := billing.NewLedger(usagePool).Usage(context.Background(), usageTenant)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	return usage.Started
}

func TestTheCandidateTakesTheirScreeningInterviewEndToEnd(t *testing.T) {
	ctx := context.Background()
	setup, sessionID := readyScreening(t)
	adapter := liveAdapter()
	before := started(t)

	start, err := adapter.StartScreening(ctx, setup.candidate, sessionID)
	if err != nil {
		t.Fatalf("starting: %v", err)
	}
	if start.Realtime.Token != "grant-for-"+setup.candidate || start.Realtime.Room != sessionID {
		t.Fatalf("grant = %+v", start.Realtime)
	}
	// ADR-0014: a screening start is reserved against the employer's quota.
	if after := started(t); after != before+1 {
		t.Fatalf("started went %d -> %d; want one reservation", before, after)
	}

	ack, err := adapter.IngestScreeningEvents(ctx, setup.candidate, sessionID, 1, []api.ControlEventIn{{
		EventID: id.New().String(), Sequence: 1, Type: "transcript.segment.final",
		Payload: json.RawMessage(`{"speaker":"candidate","text":"I led the migration.",
			"start_ms":0,"end_ms":2400,"confidence":0.94,
			"words":[{"w":"I","start_ms":0,"end_ms":120,"confidence":0.94}]}`),
		OccurredAt: time.Now(),
	}})
	if err != nil {
		t.Fatalf("ingesting: %v", err)
	}
	if ack.Accepted != 1 {
		t.Fatalf("ack = %+v", ack)
	}
	replayed, err := adapter.ReplayScreeningEvents(ctx, setup.candidate, sessionID, 0, 0)
	if err != nil {
		t.Fatalf("replaying: %v", err)
	}
	found := false
	for _, event := range replayed {
		found = found || (event.Type == "transcript.segment.final" && event.Sequence == 1)
	}
	if !found {
		t.Fatalf("replayed %+v, missing what was said", replayed)
	}

	resumed, err := adapter.ResumeScreening(ctx, setup.candidate, sessionID)
	if err != nil {
		t.Fatalf("resuming: %v", err)
	}
	if resumed.Session.ConnectionEpoch != 2 {
		t.Fatalf("resumed onto epoch %d, want 2", resumed.Session.ConnectionEpoch)
	}
	if resumed.Recovery.PreviousEpoch != 1 || resumed.Recovery.AcceptedSequence != 1 {
		t.Fatalf("recovery = %+v", resumed.Recovery)
	}

	// The session as the candidate's own read now reports the new epoch.
	view, err := consentAdapter().ScreeningSession(ctx, setup.candidate, sessionID)
	if err != nil || view.ConnectionEpoch != 2 {
		t.Fatalf("view = %+v, err %v", view, err)
	}

	store := interview.NewStore(usagePool)
	live, err := store.Get(ctx, sessionID, "screening", setup.candidate, usageTenant)
	if err != nil {
		t.Fatal(err)
	}
	if live.State != interview.StateInProgress {
		if _, err := store.Transition(ctx, live, interview.StateInProgress, interview.Effects{},
			interview.Actor{ID: setup.candidate, Type: "user"}); err != nil {
			t.Fatalf("to in_progress: %v", err)
		}
	}
	receipt, err := adapter.CompleteScreening(ctx, setup.candidate, sessionID, 2, 0)
	if err != nil {
		t.Fatalf("completing: %v", err)
	}
	if receipt.SessionID != sessionID {
		t.Fatalf("receipt = %+v", receipt)
	}
	if count := sealsVisibleToTenant(t, sessionID); count != 1 {
		t.Fatalf("the tenant sees %d seals for its own campaign's interview", count)
	}
}

func TestNobodyElseActsOnTheScreeningInterview(t *testing.T) {
	ctx := context.Background()
	_, sessionID := readyScreening(t)
	adapter := liveAdapter()
	stranger := id.New().String()
	before := started(t)

	if _, err := adapter.StartScreening(ctx, stranger, sessionID); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("start: err = %v, want missing", err)
	}
	if _, err := adapter.ResumeScreening(ctx, stranger, sessionID); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("resume: err = %v, want missing", err)
	}
	if _, err := adapter.IngestScreeningEvents(ctx, stranger, sessionID, 1, nil); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("ingest: err = %v, want missing", err)
	}
	if _, err := adapter.ReplayScreeningEvents(ctx, stranger, sessionID, 0, 0); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("replay: err = %v, want missing", err)
	}
	if _, err := adapter.CompleteScreening(ctx, stranger, sessionID, 1, 0); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("complete: err = %v, want missing", err)
	}
	// Refused before anything spends.
	if after := started(t); after != before {
		t.Fatalf("a stranger's refused start reserved quota: %d -> %d", before, after)
	}
}

func TestThePracticeRoutesDoNotActOnAScreeningInterview(t *testing.T) {
	// IAM-06: each practice route refuses the screening mode. The owner
	// scope the practice routes read under admits a candidate's screening
	// sessions too, so without the check a practice start would reserve the
	// employer's quota through the practice door.
	ctx := context.Background()
	setup, sessionID := readyScreening(t)
	adapter := liveAdapter()
	before := started(t)

	if _, err := adapter.StartPractice(ctx, setup.candidate, sessionID, nil, false); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("practice start: err = %v, want missing", err)
	}
	if after := started(t); after != before {
		t.Fatalf("the practice start reserved the employer's quota: %d -> %d", before, after)
	}
	if _, err := adapter.ResumePractice(ctx, setup.candidate, sessionID); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("practice resume: err = %v, want missing", err)
	}
	if _, err := adapter.IngestEvents(ctx, setup.candidate, sessionID, 1, nil); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("practice ingest: err = %v, want missing", err)
	}
	if _, err := adapter.ReplayEvents(ctx, setup.candidate, sessionID, 0, 0); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("practice replay: err = %v, want missing", err)
	}
	if _, err := adapter.CompleteInterview(ctx, setup.candidate, sessionID, 1, 0); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("practice complete: err = %v, want missing", err)
	}
}

func TestTheScreeningRoutesDoNotActOnAPracticeInterview(t *testing.T) {
	ctx := context.Background()
	practice := agentSession(t, "practice")
	if _, err := liveAdapter().ReplayScreeningEvents(ctx, agentCandidate, practice.ID, 0, 0); !errors.Is(err, api.ErrSessionMissing) {
		t.Fatalf("err = %v, want a practice session not found on the screening route", err)
	}
}
