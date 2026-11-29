//go:build integration

package interview_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-10: five endings, one seal.
//
// The browser owned ordinary completion and a model's [END] sealed nothing at
// all, which meant an interview whose browser had gone could not be ended by
// the component that knew it was finished. Converging every ending on one
// server-owned seal fixes that, and creates the failure this file is mostly
// about: five things that can all end one interview will eventually try to at
// once, and two seals for one interview is two records of it.
//
// Everything here runs in both modes, because a screening seal is a hiring
// record and a practice one is not, and the difference is in the scope.

// spokenAndRunning takes a session eachMode seeded, puts something in its
// transcript and moves it to in_progress, which is what an ending needs to
// have anything to seal.
func spokenAndRunning(t *testing.T, session interview.Session) (interview.Session, int) {
	t.Helper()
	ctx := context.Background()
	store := interview.NewStore(pool)
	events := interview.NewEvents(store)

	ack, err := events.IngestAsService(ctx, session.ID, session.Mode, candidateID, session.TenantID,
		[]interview.ControlEvent{{
			EventID: id.New().String(), Type: "transcript.segment.final",
			Payload: json.RawMessage(`{"speaker":"candidate","text":"I led the migration off the monolith.",
				"start_ms":0,"end_ms":2400,"confidence":0.94,
				"words":[{"w":"I","start_ms":0,"end_ms":120,"confidence":0.94}]}`),
			OccurredAt: time.Now(),
		}})
	if err != nil {
		t.Fatalf("seeding: %v", err)
	}
	current, err := store.Get(ctx, session.ID, session.Mode, candidateID, session.TenantID)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	running, err := store.Transition(ctx, current, interview.StateInProgress, interview.Effects{}, candidate)
	if err != nil {
		t.Fatalf("to in_progress: %v", err)
	}
	return running, ack.Accepted
}

func TestEachEndingSealsExactlyOnce(t *testing.T) {
	// Every origin, each on its own session, each producing one seal that
	// records which ending it was. Recording the origin is not bookkeeping:
	// an interview the candidate ended and one the clock ended are identical
	// in the transcript, and only one of them is somebody who chose to stop.
	for _, origin := range []interview.SealOrigin{
		interview.SealByCandidate, interview.SealByInterviewer,
		interview.SealByDeadline, interview.SealByRetake, interview.SealByGraceExpiry,
		interview.SealByProviderFailure,
	} {
		t.Run(string(origin), func(t *testing.T) {
			eachMode(t, func(t *testing.T, seeded interview.Session) {
				ctx := context.Background()
				store := interview.NewStore(pool)
				completer := interview.NewCompleter(store)
				session, cursor := spokenAndRunning(t, seeded)

				request := interview.SealRequest{
					SessionID: session.ID, Mode: session.Mode,
					CandidateID: candidateID, TenantID: session.TenantID,
					Origin: origin,
				}
				// Only the browser supplies a cursor, because only the
				// browser knows what it sent.
				if origin == interview.SealByCandidate {
					request.AtCursor = &interview.Cursor{
						Epoch: session.ConnectionEpoch, Sequence: cursor,
					}
				}

				receipt, err := completer.Seal(ctx, request)
				if err != nil {
					t.Fatalf("sealing as %s: %v", origin, err)
				}
				if receipt.SealedBy != origin {
					t.Fatalf("sealed_by = %q, want %q", receipt.SealedBy, origin)
				}
				if receipt.SealedSequence != cursor {
					t.Fatalf("sealed at %d, want the accepted cursor %d",
						receipt.SealedSequence, cursor)
				}
				if sealRows(t, session) != 1 {
					t.Fatalf("%d seals for one interview", sealRows(t, session))
				}
			})
		})
	}
}

func TestRacingAnyTwoEndingsStillSealsOnce(t *testing.T) {
	// The failure converging the endings creates. Five things that can end
	// one interview will eventually try to at once, and two seals for one
	// interview is two records of it, which is worse than either ending
	// having been refused.
	pairs := [][2]interview.SealOrigin{
		{interview.SealByCandidate, interview.SealByInterviewer},
		{interview.SealByInterviewer, interview.SealByDeadline},
		{interview.SealByDeadline, interview.SealByGraceExpiry},
		{interview.SealByRetake, interview.SealByCandidate},
		{interview.SealByProviderFailure, interview.SealByCandidate},
	}

	for _, pair := range pairs {
		t.Run(string(pair[0])+" against "+string(pair[1]), func(t *testing.T) {
			eachMode(t, func(t *testing.T, seeded interview.Session) {
				ctx := context.Background()
				store := interview.NewStore(pool)
				completer := interview.NewCompleter(store)
				session, cursor := spokenAndRunning(t, seeded)

				var waiting sync.WaitGroup
				receipts := make([]interview.Receipt, 2)
				failures := make([]error, 2)
				for index, origin := range pair {
					waiting.Add(1)
					go func() {
						defer waiting.Done()
						request := interview.SealRequest{
							SessionID: session.ID, Mode: session.Mode,
							CandidateID: candidateID, TenantID: session.TenantID,
							Origin: origin,
						}
						if origin == interview.SealByCandidate {
							request.AtCursor = &interview.Cursor{
								Epoch: session.ConnectionEpoch, Sequence: cursor,
							}
						}
						receipts[index], failures[index] = completer.Seal(ctx, request)
					}()
				}
				waiting.Wait()

				if rows := sealRows(t, session); rows != 1 {
					t.Fatalf("%d seals from two endings racing", rows)
				}
				// Whichever won, both callers get an answer about the same
				// interview rather than one of them getting a refusal it
				// cannot act on: an ending that lost the race was still a
				// legitimate request to end an interview that has now ended.
				for index := range pair {
					if failures[index] != nil {
						t.Fatalf("%s got %v", pair[index], failures[index])
					}
					if receipts[index].SealedSequence != cursor {
						t.Fatalf("%s sealed at %d", pair[index], receipts[index].SealedSequence)
					}
				}
				if receipts[0].TranscriptDigest != receipts[1].TranscriptDigest {
					t.Fatalf("two endings answered two different transcripts:\n%+v\n%+v",
						receipts[0], receipts[1])
				}
			})
		})
	}
}

func TestAServerSideEndingSealsAtWhatIsAcceptedNow(t *testing.T) {
	// The flush property. A final segment that lands while the ending is in
	// flight belongs under the seal, and the only way to guarantee that is
	// for the server to read the cursor rather than take one from a caller
	// who decided some time ago.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		events := interview.NewEvents(store)
		completer := interview.NewCompleter(store)
		session, cursor := spokenAndRunning(t, seeded)

		// The last thing the candidate said, arriving after the interviewer
		// had already decided to end.
		late, err := events.IngestAsService(ctx, session.ID, session.Mode, candidateID, session.TenantID,
			[]interview.ControlEvent{{
				EventID: id.New().String(), Type: "transcript.segment.final",
				Payload: json.RawMessage(`{"speaker":"candidate","text":"One more thing, we cut p95 to 120ms.",
					"start_ms":2500,"end_ms":4900,"confidence":0.9,
					"words":[{"w":"One","start_ms":2500,"end_ms":2600,"confidence":0.9}]}`),
				OccurredAt: time.Now(),
			}})
		if err != nil {
			t.Fatalf("the late segment: %v", err)
		}
		if late.Accepted <= cursor {
			t.Fatalf("the fixture did not advance the cursor past %d", cursor)
		}

		receipt, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByInterviewer,
		})
		if err != nil {
			t.Fatalf("sealing: %v", err)
		}
		if receipt.SealedSequence != late.Accepted {
			t.Fatalf("sealed at %d and the last thing said was at %d, so it is outside the record",
				receipt.SealedSequence, late.Accepted)
		}
	})
}

func TestABrowserCursorThatDisagreesWithAnExistingSealIsARefusal(t *testing.T) {
	// The one case that is not convergence. A browser asserting a different
	// final cursor than the seal holds is claiming a different interview,
	// and answering the existing receipt would tell it something untrue
	// about what was recorded.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		completer := interview.NewCompleter(interview.NewStore(pool))
		session, cursor := spokenAndRunning(t, seeded)

		if _, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByInterviewer,
		}); err != nil {
			t.Fatalf("first seal: %v", err)
		}

		_, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin:   interview.SealByCandidate,
			AtCursor: &interview.Cursor{Epoch: session.ConnectionEpoch, Sequence: cursor + 5},
		})
		if !errors.Is(err, interview.ErrSealConflict) {
			t.Fatalf("err = %v, want SEAL_CONFLICT", err)
		}
	})
}

func TestOnlyTheCandidatesOwnEndingIsRecordedAsTheirAct(t *testing.T) {
	// Every other ending is the service acting for them. Recording a
	// deadline or a grace expiry as the candidate's act would put a decision
	// in the audit trail that they did not make, and an audit trail that
	// attributes decisions to the wrong person is worse than none.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		completer := interview.NewCompleter(interview.NewStore(pool))
		session, _ := spokenAndRunning(t, seeded)

		if _, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByDeadline,
		}); err != nil {
			t.Fatalf("sealing: %v", err)
		}
		if actor := lastCompletionActor(t, session); actor != "service" {
			t.Fatalf("the deadline sealed as %q, want the service acting for the candidate", actor)
		}
	})
}

// sealRows counts a session's seals under its own scope.
func sealRows(t *testing.T, session interview.Session) int {
	t.Helper()
	var count int
	asOwner(t, session, func(tx pgx.Tx) {
		if err := tx.QueryRow(context.Background(),
			`SELECT count(*) FROM interview.seals WHERE session_id = $1`,
			session.ID).Scan(&count); err != nil {
			t.Fatalf("counting seals: %v", err)
		}
	})
	return count
}

// lastCompletionActor reads who the completion audit row names.
func lastCompletionActor(t *testing.T, session interview.Session) string {
	t.Helper()
	var actor string
	asOwner(t, session, func(tx pgx.Tx) {
		if err := tx.QueryRow(context.Background(),
			`SELECT actor_type FROM audit.events
			 WHERE subject_id = $1 AND action LIKE 'interview.session_%'
			 ORDER BY occurred_at DESC LIMIT 1`, session.ID).Scan(&actor); err != nil {
			t.Fatalf("reading the audit row: %v", err)
		}
	})
	return actor
}

func TestAProviderFailureIsAnnouncedAsTerminatedRatherThanCompleted(t *testing.T) {
	// The interview ended because the system could not carry it, which is
	// neither the candidate finishing nor the candidate leaving. Announced as
	// completed, a reader of the record would take whatever was not asked as
	// something the plan chose not to ask; as expired, as a candidate who
	// walked away. Terminated is the contract's word for neither.
	eachMode(t, func(t *testing.T, seeded interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		completer := interview.NewCompleter(store)
		session, _ := spokenAndRunning(t, seeded)

		receipt, err := completer.Seal(ctx, interview.SealRequest{
			SessionID: session.ID, Mode: session.Mode,
			CandidateID: candidateID, TenantID: session.TenantID,
			Origin: interview.SealByProviderFailure,
		})
		if err != nil {
			t.Fatalf("sealing: %v", err)
		}
		if receipt.SealedBy != interview.SealByProviderFailure {
			t.Fatalf("sealed_by = %q", receipt.SealedBy)
		}

		conn, err := pgx.Connect(ctx, adminURL)
		if err != nil {
			t.Fatalf("admin connect: %v", err)
		}
		defer conn.Close(ctx)
		var completion string
		if err := conn.QueryRow(ctx, `
				SELECT payload->>'completion' FROM integration.outbox
				WHERE event_type = 'interview.session_completed.v1'
				  AND payload->>'session_id' = $1`, session.ID).Scan(&completion); err != nil {
			t.Fatalf("outbox read: %v", err)
		}
		if completion != "terminated" {
			t.Fatalf("completion = %q, want terminated", completion)
		}
	})
}
