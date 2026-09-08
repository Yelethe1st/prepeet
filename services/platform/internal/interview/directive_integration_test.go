//go:build integration

package interview_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// ICT-08: the record of what the interviewer was authorized to say, written
// before the words exist.
//
// The failure this closes is invisible from the transcript. A worker that
// dies mid-question leaves nothing behind, so the next worker cannot tell a
// death before synthesis from a death after it, and either asks the candidate
// the same question twice or never asks it at all. The second is worse and
// leaves no trace: an unasked question is simply absent.
//
// Everything here runs against a real database in both modes, because the row
// surviving a process is the entire claim.

// directiveFor builds one accepted proposal's worth of directive.
func directiveFor(session interview.Session, content string) interview.ActionProposal {
	return interview.ActionProposal{
		SchemaVersion: interview.ProposalSchemaVersion,
		ProposalID:    id.New().String(),
		SessionID:     session.ID, ConnectionEpoch: 1, BasedOnCursor: 4,
		Action: interview.ActionFollowUp, StageID: "competencies",
		TopicID: "systems-design", Content: content, ReasonCode: "EXPLORE_TRADEOFF",
		Provenance: interview.ModelProvenance{Route: "interviewer-primary", Model: "claude"},
	}
}

func TestADirectiveIsDurableBeforeAnythingIsSpoken(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		accepted, err := store.AcceptDirective(ctx, session, directiveFor(session, "What did you weigh?"), "sha256:heard")
		if err != nil {
			t.Fatalf("accepting: %v", err)
		}
		if accepted.Status != interview.DirectiveAccepted {
			t.Fatalf("status = %s, want accepted before any synthesis", accepted.Status)
		}
		if accepted.SpeechStartedAt != nil {
			t.Fatal("a directive that has not been claimed claims to have started speaking")
		}

		// What a worker that took over would find: the question it owes, in
		// the words that were authorized.
		owed, found, err := store.DirectiveInFlight(ctx, session)
		if err != nil || !found {
			t.Fatalf("in flight: %v found=%v", err, found)
		}
		if owed.Content != "What did you weigh?" || owed.ID != accepted.ID {
			t.Fatalf("owed = %+v", owed)
		}
	})
}

func TestARedeliveredDirectiveIsSpokenOnce(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)
		proposal := directiveFor(session, "What did you weigh?")

		// Delivered twice: a retried activity, a duplicated message. The
		// second must land on the row the first wrote rather than authorize
		// the same question again.
		first, err := store.AcceptDirective(ctx, session, proposal, "sha256:heard")
		if err != nil {
			t.Fatalf("first: %v", err)
		}
		second, err := store.AcceptDirective(ctx, session, proposal, "sha256:heard")
		if err != nil {
			t.Fatalf("second delivery: %v", err)
		}
		if second.ID != first.ID {
			t.Fatal("a redelivered proposal authorized a second directive")
		}

		// And two workers race to speak it. Exactly one claim succeeds,
		// because the other is what would put the same question into the
		// candidate's ears twice.
		var claims int
		var mutex sync.Mutex
		var waiting sync.WaitGroup
		for range 4 {
			waiting.Add(1)
			go func() {
				defer waiting.Done()
				_, claimed, err := store.ClaimForSpeech(ctx, session, first.ID)
				if err != nil {
					t.Errorf("claiming: %v", err)
					return
				}
				if claimed {
					mutex.Lock()
					claims++
					mutex.Unlock()
				}
			}()
		}
		waiting.Wait()
		if claims != 1 {
			t.Fatalf("%d workers claimed one directive; every extra one is the candidate hearing it again", claims)
		}
	})
}

func TestAWorkerDeathBetweenAcceptanceAndSpeechLosesNothing(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		// A worker accepts, claims, and dies mid-sentence.
		accepted, err := store.AcceptDirective(ctx, session, directiveFor(session, "What did you weigh?"), "sha256:heard")
		if err != nil {
			t.Fatalf("accepting: %v", err)
		}
		if _, claimed, err := store.ClaimForSpeech(ctx, session, accepted.ID); err != nil || !claimed {
			t.Fatalf("claiming: %v claimed=%v", err, claimed)
		}

		// The next worker finds the directive still in flight and knows it
		// was already being spoken, which is a different thing from owed and
		// calls for a different decision: resume or supersede, never a
		// second unconditional utterance.
		owed, found, err := store.DirectiveInFlight(ctx, session)
		if err != nil || !found {
			t.Fatalf("in flight after the death: %v found=%v", err, found)
		}
		if owed.Status != interview.DirectiveSpeaking {
			t.Fatalf("status = %s, want speaking so the next worker knows the difference", owed.Status)
		}
		if owed.SpeechStartedAt == nil {
			t.Fatal("a directive being spoken has no start time")
		}
		if _, claimed, err := store.ClaimForSpeech(ctx, session, accepted.ID); err != nil || claimed {
			t.Fatalf("the second worker claimed a directive already being spoken: %v", err)
		}
	})
}

func TestWhatWasHeardIsRecordedRatherThanInferred(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		accepted, err := store.AcceptDirective(ctx, session, directiveFor(session, "What alternatives did you weigh, and what did you give up?"), "sha256:heard")
		if err != nil {
			t.Fatalf("accepting: %v", err)
		}
		if _, _, err := store.ClaimForSpeech(ctx, session, accepted.ID); err != nil {
			t.Fatalf("claiming: %v", err)
		}

		// The candidate interrupts partway. The transcript has to carry what
		// they actually heard, not what the interviewer was authorized to
		// say, and the difference has to be visible rather than guessed at
		// from how long the audio ran.
		if err := store.FinishSpeech(ctx, session, accepted.ID,
			interview.DirectiveInterrupted, "What alternatives did you weigh,"); err != nil {
			t.Fatalf("finishing: %v", err)
		}

		if _, found, err := store.DirectiveInFlight(ctx, session); err != nil || found {
			t.Fatalf("a finished directive is still in flight: %v found=%v", err, found)
		}
		record := directiveRow(t, session, accepted.ID)
		if record.Status != interview.DirectiveInterrupted {
			t.Fatalf("status = %s", record.Status)
		}
		if record.SpokenText == record.Content {
			t.Fatal("the interrupted directive claims the candidate heard the whole question")
		}
		if record.SpeechEndedAt == nil {
			t.Fatal("a finished directive has no ending")
		}
	})
}

func TestAFinishedDirectiveDoesNotChangeAgain(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		accepted, err := store.AcceptDirective(ctx, session, directiveFor(session, "What did you weigh?"), "sha256:heard")
		if err != nil {
			t.Fatalf("accepting: %v", err)
		}
		if _, _, err := store.ClaimForSpeech(ctx, session, accepted.ID); err != nil {
			t.Fatalf("claiming: %v", err)
		}
		if err := store.FinishSpeech(ctx, session, accepted.ID,
			interview.DirectiveSpoken, "What did you weigh?"); err != nil {
			t.Fatalf("finishing: %v", err)
		}

		// A stray completion arriving late must not rewrite what was heard.
		// Words in a candidate's ears cannot be taken back, so a record that
		// changed afterwards would be a record of an interview that did not
		// happen.
		if err := store.FinishSpeech(ctx, session, accepted.ID,
			interview.DirectiveInterrupted, "What"); err != nil {
			t.Fatalf("a late completion errored rather than being ignored: %v", err)
		}
		record := directiveRow(t, session, accepted.ID)
		if record.Status != interview.DirectiveSpoken || record.SpokenText != "What did you weigh?" {
			t.Fatalf("a finished directive was rewritten: %+v", record)
		}
	})
}

func TestASecondDirectiveCannotRaceTheFirstIntoTheCandidatesEars(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		if _, err := store.AcceptDirective(ctx, session, directiveFor(session, "First question?"), "sha256:heard"); err != nil {
			t.Fatalf("first: %v", err)
		}
		_, err := store.AcceptDirective(ctx, session, directiveFor(session, "Second question?"), "sha256:heard")
		if !errors.Is(err, interview.ErrDirectiveInFlight) {
			t.Fatalf("err = %v, want two questions racing to be refused", err)
		}
	})
}

func TestASupersededDirectiveIsNeverSpokenAndSaysSo(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		accepted, err := store.AcceptDirective(ctx, session, directiveFor(session, "What did you weigh?"), "sha256:heard")
		if err != nil {
			t.Fatalf("accepting: %v", err)
		}
		// The candidate carried on talking, so the question is no longer the
		// right one. Abandoning it clears the way for the next.
		if err := store.SupersedeDirective(ctx, session, accepted.ID); err != nil {
			t.Fatalf("superseding: %v", err)
		}
		if _, found, err := store.DirectiveInFlight(ctx, session); err != nil || found {
			t.Fatalf("a superseded directive is still in flight: %v found=%v", err, found)
		}
		if record := directiveRow(t, session, accepted.ID); record.SpokenText != "" {
			t.Fatalf("a directive that was never spoken has spoken text: %q", record.SpokenText)
		}

		// And the next directive is now free to be accepted.
		if _, err := store.AcceptDirective(ctx, session, directiveFor(session, "What happened next?"), "sha256:heard"); err != nil {
			t.Fatalf("the next directive was blocked by a superseded one: %v", err)
		}
	})
}

func TestADirectiveBeingSpokenCannotBeSuperseded(t *testing.T) {
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		accepted, err := store.AcceptDirective(ctx, session, directiveFor(session, "What did you weigh?"), "sha256:heard")
		if err != nil {
			t.Fatalf("accepting: %v", err)
		}
		if _, _, err := store.ClaimForSpeech(ctx, session, accepted.ID); err != nil {
			t.Fatalf("claiming: %v", err)
		}
		if err := store.SupersedeDirective(ctx, session, accepted.ID); err != nil {
			t.Fatalf("superseding: %v", err)
		}

		// Words already in the candidate's ears cannot be taken back. The
		// record has to say the question was asked, whatever the controller
		// would now prefer.
		if record := directiveRow(t, session, accepted.ID); record.Status != interview.DirectiveSpeaking {
			t.Fatalf("status = %s; a question already being spoken was recorded as never asked",
				record.Status)
		}
	})
}

func TestADirectiveIsOnlyVisibleToWhoeverMaySeeTheSession(t *testing.T) {
	ctx := context.Background()
	store := interview.NewStore(pool)
	starter := interview.NewStarter(store, newScriptedLedger(10), &grantRecorder{})

	ready := readyScreening(t)
	started, err := starter.Start(ctx, ready.ID, "screening", candidateID, tenantID)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := store.AcceptDirective(ctx, started.Session,
		directiveFor(started.Session, "What did you weigh?"), "sha256:heard"); err != nil {
		t.Fatalf("accepting: %v", err)
	}

	// A directive carries the interviewer's words for one candidate's
	// interview. Read under another tenant's scope it is a transcript-shaped
	// leak, so the session's own policies apply.
	stranger := started.Session
	stranger.TenantID = id.New().String()
	if _, found, err := store.DirectiveInFlight(ctx, stranger); err != nil || found {
		t.Fatalf("another tenant read the session's directive: %v found=%v", err, found)
	}
}

// directiveRow reads one directive whatever its status, which the in-flight
// read deliberately will not do.
func directiveRow(t *testing.T, session interview.Session, directiveID string) interview.Directive {
	t.Helper()
	var found interview.Directive
	asOwner(t, session, func(tx pgx.Tx) {
		var status, content, spoken string
		var endedAt *time.Time
		if err := tx.QueryRow(context.Background(),
			`SELECT status, content, spoken_text, speech_ended_at
			 FROM interview.directive WHERE id = $1`, directiveID).
			Scan(&status, &content, &spoken, &endedAt); err != nil {
			t.Fatalf("reading the directive: %v", err)
		}
		found = interview.Directive{
			ID: directiveID, Status: interview.DirectiveStatus(status),
			Content: content, SpokenText: spoken, SpeechEndedAt: endedAt,
		}
	})
	return found
}

func TestADirectiveRecordsWhatTheInterviewerHadActuallyHeard(t *testing.T) {
	// The spec's transcript-correction rule made checkable. A correction
	// arriving after a question was spoken must not rewrite history as
	// though the interviewer had heard the corrected text: it did not, and
	// the candidate answered the question that was actually asked.
	//
	// Without the digest, a corrected transcript and the questions asked of
	// it look consistent, and the discrepancy that would explain an
	// odd-looking exchange is invisible.
	eachMode(t, func(t *testing.T, session interview.Session) {
		ctx := context.Background()
		store := interview.NewStore(pool)

		// The transcript's own identity at the cursor, as the adapter
		// computes it with HeardDigest. It used to be the state hash, which
		// moves with every folded event and so could never be compared with
		// the seal's transcript digest; this can, and the two differ exactly
		// when a correction arrived after the interviewer had acted.
		proposal := directiveFor(session, "What did you weigh?")

		accepted, err := store.AcceptDirective(ctx, session, proposal, "sha256:whattheinterviewerheard")
		if err != nil {
			t.Fatalf("accepting: %v", err)
		}
		if accepted.ActedOnDigest != "sha256:whattheinterviewerheard" {
			t.Fatalf("acted on %q; a correction could now rewrite this exchange silently",
				accepted.ActedOnDigest)
		}

		// It survives the read a reviewer would do, which is the only place
		// it is any use.
		owed, found, err := store.DirectiveInFlight(ctx, session)
		if err != nil || !found {
			t.Fatalf("in flight: %v found=%v", err, found)
		}
		if owed.ActedOnDigest != accepted.ActedOnDigest {
			t.Fatalf("the stored digest is %q", owed.ActedOnDigest)
		}

		// And it does not change, because what the interviewer heard is a
		// fact about a moment that has passed.
		if _, _, err := store.ClaimForSpeech(ctx, session, accepted.ID); err != nil {
			t.Fatalf("claiming: %v", err)
		}
		if err := store.FinishSpeech(ctx, session, accepted.ID,
			interview.DirectiveSpoken, "What did you weigh?"); err != nil {
			t.Fatalf("finishing: %v", err)
		}
		var stored string
		asOwner(t, session, func(tx pgx.Tx) {
			if err := tx.QueryRow(ctx,
				`SELECT acted_on_digest FROM interview.directive WHERE id = $1`,
				accepted.ID).Scan(&stored); err != nil {
				t.Fatalf("reading: %v", err)
			}
		})
		if stored != "sha256:whattheinterviewerheard" {
			t.Fatalf("the digest moved to %q", stored)
		}
	})
}
