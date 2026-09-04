//go:build integration

package interview_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-01: the agent names what it observes; the server resolves the rest.
//
// The voice agent knows two things for certain: the room is the session,
// and the participant is the candidate. It does not know the session's
// mode, and it has never known the tenant. Before this, it asserted a mode
// that defaulted to practice and the ingest adapter supplied an empty
// tenant, so a tenant's screening events were written under the
// candidate's own authority - correct data, wrong authority - and
// correcting only the mode refused every screening write.
//
// These tests hold the resolution to both modes, and eachMode exists so
// the practice-only coverage that hid the defect cannot re-form.

// eachMode runs one body against a started practice session and a started
// screening session.
//
// Any test that exercises a session path should use it. The mode and
// tenant defect survived because every test of the agent's write path
// passed "practice" and an empty tenant, so the suite agreed with the code
// without ever exercising the case that mattered. Covering one mode is now
// a visible choice rather than the default.
func eachMode(t *testing.T, body func(t *testing.T, session interview.Session)) {
	t.Helper()
	for _, mode := range []string{"practice", "screening"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			starter := interview.NewStarter(interview.NewStore(pool), newScriptedLedger(10), &grantRecorder{})

			var ready interview.Session
			var tenant string
			if mode == "practice" {
				ready, tenant = readySession(t), ""
			} else {
				ready, tenant = readyScreening(t), tenantID
			}
			started, err := starter.Start(ctx, ready.ID, mode, candidateID, tenant)
			if err != nil {
				t.Fatalf("starting the %s session: %v", mode, err)
			}
			body(t, started.Session)
		})
	}
}

func TestTheServerResolvesModeAndTenantFromTheSessionAlone(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		// The agent knows the session and the candidate, and nothing else.
		resolved, err := store.SessionForAgent(ctx, session.ID, candidateID)
		if err != nil {
			t.Fatalf("resolving: %v", err)
		}
		if resolved.Mode != session.Mode {
			t.Fatalf("mode = %q, want %q: the session's own mode, never a default",
				resolved.Mode, session.Mode)
		}
		if resolved.TenantID != session.TenantID {
			t.Fatalf("tenant = %q, want %q", resolved.TenantID, session.TenantID)
		}
	})
}

func TestAnotherCandidateCannotResolveSomebodyElsesSession(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		// The agent token authenticates the service, not a person. Naming
		// somebody else's candidate must not open their session, or the
		// resolution would be a way to read across candidates.
		if _, err := store.SessionForAgent(ctx, session.ID, id.New().String()); !errors.Is(err, interview.ErrNotFound) {
			t.Fatalf("a stranger resolved the session: %v", err)
		}
	})
}

func TestTheAgentPathWritesUnderTheSessionsOwnAuthority(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		events := interview.NewEvents(store)

		resolved, err := store.SessionForAgent(ctx, session.ID, candidateID)
		if err != nil {
			t.Fatalf("resolving: %v", err)
		}

		segment := []interview.ControlEvent{{
			EventID: id.New().String(), Type: "transcript.segment.final",
			Payload: json.RawMessage(`{"speaker":"interviewer","text":"Tell me about a system.",
				"start_ms":0,"end_ms":2000,"confidence":0.9,
				"words":[{"w":"Tell","start_ms":0,"end_ms":500,"confidence":0.9}]}`),
			OccurredAt: time.Now(),
		}}

		ack, err := events.IngestAsService(ctx, session.ID, resolved.Mode, candidateID, resolved.TenantID, segment)
		if err != nil {
			t.Fatalf("agent ingest: %v", err)
		}
		if ack.Accepted != 1 || len(ack.Outcomes) != 1 || ack.Outcomes[0].Status != "accepted" {
			t.Fatalf("ack = %+v", ack)
		}

		// The stored row belongs to the session's own owner, whichever
		// scope wrote it: a screening segment is the tenant's to read.
		transcript, err := events.AssembleTranscript(ctx, session.ID, resolved.Mode, candidateID, resolved.TenantID)
		if err != nil {
			t.Fatalf("reading back as the session's owner: %v", err)
		}
		if len(transcript.Segments) != 1 {
			t.Fatalf("segments = %d, want the one the agent wrote", len(transcript.Segments))
		}
	})
}

// The trap this ticket exists for, kept as a test so nobody re-discovers
// it: a screening ingest with no tenant is refused, so "just pass the
// mode" is not a fix.
func TestAScreeningIngestWithoutATenantIsRefused(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	events := interview.NewEvents(store)
	starter := interview.NewStarter(store, newScriptedLedger(10), &grantRecorder{})

	ready := readyScreening(t)
	started, err := starter.Start(ctx, ready.ID, "screening", candidateID, tenantID)
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	_, err = events.IngestAsService(ctx, started.Session.ID, "screening", candidateID, "",
		[]interview.ControlEvent{{
			EventID: id.New().String(), Type: "turn.boundary",
			Payload: json.RawMessage(`{"speaker":"interviewer"}`), OccurredAt: time.Now(),
		}})
	if err == nil {
		t.Fatalf("a screening ingest with an empty tenant was accepted")
	}
}
