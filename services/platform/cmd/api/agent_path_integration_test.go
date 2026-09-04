//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-01, proven where the defect actually lived.
//
// The interview package's own tests cover the store and the events. What
// they could not cover is this composition: the adapter passed an empty
// tenant to the ingest, and the mode the agent asserted. Both were
// arguments no unit test could see were wrong, because a practice session
// wants exactly those values. The bug was only ever visible one layer up,
// in cmd, running against a screening session in a real database.
//
// So this file exercises interviewAdapter itself, and it runs everything
// for both modes.

const agentCandidate = "00000000-0000-7000-8000-00000000a001"

// seedAgentCandidate makes the candidate a real person, once.
//
// Sessions reference identity by foreign key, and the tenant this suite
// already seeds is not enough on its own. Idempotent so each test can call
// it without knowing whether another already did.
func seedAgentCandidate(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatalf("connecting: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx,
		`INSERT INTO identity.users (id, email) VALUES ($1, 'agent.path@example.com')
		 ON CONFLICT (id) DO NOTHING`, agentCandidate); err != nil {
		t.Fatalf("seeding the candidate: %v", err)
	}
	if _, err := conn.Exec(ctx,
		`INSERT INTO tenancy.tenants (id, name, slug, region)
		 VALUES ($1, 'Northwind', 'northwind-agent', 'eu-west-2')
		 ON CONFLICT (id) DO NOTHING`, usageTenant); err != nil {
		t.Fatalf("seeding the tenant: %v", err)
	}
}

// agentSession seeds a session of the given mode, started, and returns it.
//
// Started matters: IngestAsService stamps the current connection epoch, and
// a session with no open epoch refuses the write as NO_ATTEMPT before it
// ever reaches the scope this test is about.
func agentSession(t *testing.T, mode string) interview.Session {
	t.Helper()
	seedAgentCandidate(t)
	ctx := context.Background()
	store := interview.NewStore(usagePool)
	actor := interview.Actor{ID: agentCandidate, Type: "user"}

	session := interview.Session{
		ID: id.New().String(), Mode: mode, CandidateID: agentCandidate,
		BlueprintID: "bp_agent",
	}
	var tenant string
	if mode == "screening" {
		session.TenantID, session.CampaignID = usageTenant, agentCampaign(t)
		tenant = usageTenant
	}
	if err := store.Create(ctx, session, actor); err != nil {
		t.Fatalf("creating the %s session: %v", mode, err)
	}
	created, err := store.Get(ctx, session.ID, mode, agentCandidate, tenant)
	if err != nil {
		t.Fatalf("reading back: %v", err)
	}
	composing, err := store.Transition(ctx, created, interview.StateComposing, interview.Effects{}, actor)
	if err != nil {
		t.Fatalf("to composing: %v", err)
	}
	ready, err := store.Transition(ctx, composing, interview.StateReady, interview.Effects{}, actor)
	if err != nil {
		t.Fatalf("to ready: %v", err)
	}
	connecting, err := store.Transition(ctx, ready, interview.StateConnecting, interview.Effects{}, actor)
	if err != nil {
		t.Fatalf("to connecting: %v", err)
	}
	if _, err := interview.NewEvents(store).BeginAttempt(ctx, connecting); err != nil {
		t.Fatalf("opening an epoch: %v", err)
	}
	live, err := store.Get(ctx, session.ID, mode, agentCandidate, tenant)
	if err != nil {
		t.Fatalf("reading the live session: %v", err)
	}
	return live
}

// agentCampaign seeds the campaign a screening session must name.
func agentCampaign(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	campaignID := id.New().String()
	tx, err := usagePool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetTenant(ctx, tx, usageTenant); err != nil {
		t.Fatalf("scope: %v", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO recruiting.campaign (id, tenant_id, name, role_reference, jurisdiction, created_by)
		 VALUES ($1, $2, 'Agent path', 'role/backend', 'GB', $3)`,
		campaignID, usageTenant, id.New().String()); err != nil {
		t.Fatalf("seeding the campaign: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return campaignID
}

// eachAgentMode runs body against a live practice session and a live
// screening session.
//
// Every test of an agent write goes through here. The mode and tenant
// defect survived a full suite because each of those tests passed
// "practice" and an empty tenant, which is exactly what a correct practice
// call looks like, so the suite agreed with the code without ever asking
// the question that mattered. Covering one mode is now something a test has
// to opt out of in writing.
func eachAgentMode(t *testing.T, body func(t *testing.T, session interview.Session)) {
	t.Helper()
	for _, mode := range []string{"practice", "screening"} {
		t.Run(mode, func(t *testing.T) { body(t, agentSession(t, mode)) })
	}
}

func TestTheAgentAdapterIngestsUnderTheSessionsOwnTenant(t *testing.T) {
	eachAgentMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(usagePool)
		adapter := interviewAdapter{sessions: store, events: interview.NewEvents(store)}

		ack, err := adapter.IngestServiceEvents(ctx, session.ID, agentCandidate, []api.ControlEventIn{{
			EventID: id.New().String(), Type: "transcript.segment.final",
			Payload: json.RawMessage(`{"speaker":"candidate","text":"I led the migration off the monolith.",
				"start_ms":0,"end_ms":2400,"confidence":0.94,
				"words":[{"w":"I","start_ms":0,"end_ms":120,"confidence":0.94}]}`),
			OccurredAt: time.Now(),
		}})
		if err != nil {
			t.Fatalf("the agent's write was refused: %v", err)
		}
		if ack.Accepted != 1 || len(ack.Outcomes) != 1 || ack.Outcomes[0].Status != "accepted" {
			t.Fatalf("ack = %+v, want one accepted event", ack)
		}

		// A screening row written under the candidate's own authority would
		// still be here, so reading it back proves nothing on its own. What
		// proves the authority is that the tenant can see it: the tenant
		// policy is the one the candidate scope does not satisfy.
		if session.Mode == "screening" {
			if count := eventsVisibleToTenant(t, session.ID); count != 1 {
				t.Fatalf("the tenant sees %d events, want the one the agent wrote", count)
			}
		}
	})
}

// eventsVisibleToTenant counts a session's stored control events under the
// tenant's own scope, which is the authority a screening write must have
// landed with.
func eventsVisibleToTenant(t *testing.T, sessionID string) int {
	t.Helper()
	ctx := context.Background()
	tx, err := usagePool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetTenant(ctx, tx, usageTenant); err != nil {
		t.Fatalf("scope: %v", err)
	}
	var count int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM interview.control_events WHERE session_id = $1`,
		sessionID).Scan(&count); err != nil && err != pgx.ErrNoRows {
		t.Fatalf("counting: %v", err)
	}
	return count
}

func TestTheAgentAdapterRefusesACandidateWhoDoesNotOwnTheSession(t *testing.T) {
	eachAgentMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(usagePool)
		adapter := interviewAdapter{sessions: store, events: interview.NewEvents(store)}

		// The service token authenticates the deployment, not a person. A
		// stranger's id must not be a way to write into somebody's
		// interview, and must not answer whether it exists.
		_, err := adapter.IngestServiceEvents(ctx, session.ID, id.New().String(), []api.ControlEventIn{{
			EventID: id.New().String(), Type: "turn.boundary",
			Payload: json.RawMessage(`{"speaker":"interviewer"}`), OccurredAt: time.Now(),
		}})
		if err == nil {
			t.Fatalf("a stranger wrote into the session")
		}
		if err != api.ErrSessionMissing {
			t.Fatalf("err = %v, want the session to be missing rather than refused by name", err)
		}
	})
}
