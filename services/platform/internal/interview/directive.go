package interview

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/interview/db"
)

// The record of what the interviewer was authorized to say, written before
// the words exist (ICT-08).
//
// This is one rule and it removes most of the restart ambiguity in the live
// loop: the directive commits, and only then does synthesis begin. A worker
// that dies between the two leaves a row saying exactly what was owed, so the
// next worker says it once.
//
// Without the row there is no way to tell a death before synthesis started
// from a death after it finished, and the only available choices are to risk
// asking the candidate the same question twice or to risk never asking it.
// Both are bad, and neither can be detected afterwards from the transcript
// alone: an unasked question leaves no trace at all.

// DirectiveStatus is where one authorized utterance has reached.
type DirectiveStatus string

const (
	// DirectiveAccepted is committed and not yet spoken. What a resuming
	// worker owes the candidate.
	DirectiveAccepted DirectiveStatus = "accepted"
	// DirectiveSpeaking has begun synthesis. A second worker leaves it alone.
	DirectiveSpeaking DirectiveStatus = "speaking"
	// DirectiveSpoken was said in full.
	DirectiveSpoken DirectiveStatus = "spoken"
	// DirectiveInterrupted was cut short, and SpokenText is what was heard.
	DirectiveInterrupted DirectiveStatus = "interrupted"
	// DirectiveSuperseded was never spoken, because the world moved first.
	DirectiveSuperseded DirectiveStatus = "superseded"
)

// Directive is one authorized utterance and its speech record.
type Directive struct {
	ID              string
	SessionID       string
	ConnectionEpoch int
	BasedOnCursor   int
	// ActedOnDigest is the folded state this directive was validated
	// against: what the interviewer had actually heard when it decided.
	//
	// A transcript correction arriving later changes the record and never
	// this. The interviewer did not hear the corrected text, and the
	// candidate answered the question that was actually asked, so rewriting
	// history to match would make a defensible exchange look like a mistake
	// and an actual mistake invisible.
	ActedOnDigest string

	Action  ActionKind
	StageID string
	TopicID string
	// Content is what was authorized. It never changes: a different question
	// is a different directive, because the authorization is the thing being
	// recorded.
	Content    string
	ReasonCode string

	Status DirectiveStatus
	// SpokenText is what the candidate actually heard, which is not always
	// what was authorized. ICT-11 lets a candidate interrupt, and the
	// transcript has to carry the words that reached them rather than the
	// words that were approved.
	SpokenText string

	AcceptedAt      time.Time
	SpeechStartedAt *time.Time
	SpeechEndedAt   *time.Time
}

// ErrDirectiveInFlight means a session already owes an utterance, and a
// second would be two questions racing into one candidate's ears.
var ErrDirectiveInFlight = errors.New("interview: DIRECTIVE_IN_FLIGHT: this session already has a directive owed or being spoken")

// AcceptDirective commits an accepted proposal, before anything is spoken.
//
// Idempotent on the proposal's own id, so a redelivered proposal (a retried
// activity, a duplicated message) lands on the row it already wrote and gets
// that row back rather than authorizing the same question twice. The caller
// reads the returned status to find out whether it is the one that has to
// speak.
func (s *Store) AcceptDirective(ctx context.Context, session Session, proposal ActionProposal, actedOn string) (Directive, error) {
	directive, _, err := s.accept(ctx, session, proposal, actedOn, false)
	return directive, err
}

// AcceptAndClaim commits an accepted proposal and claims it for speech in one
// transaction (ICT-17, ADR-0023), so the agent's turn costs one call to the
// platform rather than two.
//
// The guarantee is ClaimForSpeech's, unchanged: only a directive still
// accepted moves to speaking, so of any number of deliveries of one proposal
// exactly one is told it claimed. A redelivery that finds the directive
// already speaking or spoken answers it as it stands, unclaimed. A worker that
// dies after claiming and before any audio leaves a speaking directive with no
// speech, which AbandonStaleSpeech already recovers.
func (s *Store) AcceptAndClaim(ctx context.Context, session Session, proposal ActionProposal, actedOn string) (Directive, bool, error) {
	return s.accept(ctx, session, proposal, actedOn, true)
}

// accept writes the directive and, when asked, claims it in the same
// transaction.
func (s *Store) accept(ctx context.Context, session Session, proposal ActionProposal, actedOn string, claim bool) (Directive, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Directive{}, false, fmt.Errorf("interview: beginning the directive write: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return Directive{}, false, err
	}
	// Deliveries racing on one session wait their turn here instead of
	// deadlocking across the table's two unique indexes (LockDirectiveWrites).
	if err := db.New(tx).LockDirectiveWrites(ctx, session.ID); err != nil {
		return Directive{}, false, fmt.Errorf("interview: waiting to write the directive: %w", err)
	}
	row, err := db.New(tx).InsertDirective(ctx, db.InsertDirectiveParams{
		ID: proposal.ProposalID, SessionID: session.ID,
		CandidateID: session.CandidateID, TenantID: session.TenantID,
		ConnectionEpoch: int32(proposal.ConnectionEpoch),
		BasedOnCursor:   int32(proposal.BasedOnCursor),
		// What the interviewer had heard, as a transcript digest rather
		// than the state hash it used to be. The state hash changed with
		// every folded event including the interviewer's own, so it could
		// never be compared with the seal's transcript digest; this can.
		ActedOnDigest: actedOn,
		Action:        string(proposal.Action), StageID: proposal.StageID,
		TopicID: proposal.TopicID, Content: proposal.Content,
		ReasonCode: proposal.ReasonCode,
		Route:      proposal.Provenance.Route, Model: proposal.Provenance.Model,
		ModelRevision: proposal.Provenance.ModelRevision,
		PromptVersion: proposal.Provenance.PromptVersion,
		PolicyVersion: proposal.Provenance.PolicyVersion,
	})
	if err != nil {
		// The partial unique index refuses a second in-flight directive.
		// Two would be two questions racing into one candidate's ears, and
		// whichever arrived second would be spoken over the first.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Directive{}, false, ErrDirectiveInFlight
		}
		return Directive{}, false, fmt.Errorf("interview: writing the directive: %w", err)
	}
	// The idempotent insert answers the row the id already names, whichever
	// session wrote it. A proposal id is the agent's own UUID and will not
	// collide across sessions in practice, and a guarantee that rests on
	// "in practice" is the kind that fails in a test fixture first and a
	// redelivered message second. Another session's row is not a directive
	// this session owes.
	if row.SessionID != session.ID {
		return Directive{}, false, fmt.Errorf(
			"interview: proposal %s already names a directive in session %s, not %s",
			proposal.ProposalID, row.SessionID, session.ID)
	}
	directive := directiveFrom(directiveRow(row))
	claimed := false
	if claim {
		claimedRow, err := db.New(tx).ClaimDirectiveForSpeech(ctx, directive.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// Already speaking or spoken: a redelivery, and somebody else's
			// to say. Answered as the row stands, unclaimed.
		case err != nil:
			return Directive{}, false, fmt.Errorf("interview: claiming the directive: %w", err)
		default:
			directive, claimed = directiveFrom(directiveRow(claimedRow)), true
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Directive{}, false, err
	}
	return directive, claimed, nil
}

// DirectiveInFlight answers what a resuming worker owes: the one directive
// accepted or being spoken, if there is one.
//
// Absence is ordinary. Most of an interview is spent listening, and a worker
// that read absence as a failure would refuse to resume a healthy session.
func (s *Store) DirectiveInFlight(ctx context.Context, session Session) (Directive, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Directive{}, false, fmt.Errorf("interview: beginning the directive read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return Directive{}, false, err
	}
	row, err := db.New(tx).GetDirectiveInFlight(ctx, session.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Directive{}, false, nil
	}
	if err != nil {
		return Directive{}, false, fmt.Errorf("interview: reading the directive: %w", err)
	}
	return directiveFrom(directiveRow(row)), true, nil
}

// ClaimForSpeech takes exclusive responsibility for speaking a directive.
//
// This is what makes a redelivered directive spoken once. Only a directive
// still accepted moves to speaking, so a second worker arriving while the
// first is mid-sentence claims nothing and is told so, rather than starting a
// second copy of the same question over the first.
func (s *Store) ClaimForSpeech(ctx context.Context, session Session, directiveID string) (Directive, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Directive{}, false, fmt.Errorf("interview: beginning the claim: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return Directive{}, false, err
	}
	row, err := db.New(tx).ClaimDirectiveForSpeech(ctx, directiveID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Directive{}, false, nil
	}
	if err != nil {
		return Directive{}, false, fmt.Errorf("interview: claiming the directive: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Directive{}, false, err
	}
	return directiveFrom(directiveRow(row)), true, nil
}

// FinishSpeech records how an utterance ended and what was actually heard.
//
// spokenText is the words that reached the candidate, which after an
// interruption is shorter than what was authorized. Recording it is what lets
// the transcript carry what was said rather than what was approved, and lets
// a reviewer see the difference rather than infer it.
func (s *Store) FinishSpeech(ctx context.Context, session Session, directiveID string, status DirectiveStatus, spokenText string) error {
	if status != DirectiveSpoken && status != DirectiveInterrupted {
		return fmt.Errorf("interview: %q is not a way for speech to end", status)
	}
	return s.updateDirective(ctx, session, func(queries *db.Queries) (int64, error) {
		return queries.FinishDirective(ctx, db.FinishDirectiveParams{
			ID: directiveID, Status: string(status), SpokenText: spokenText,
		})
	})
}

// SupersedeDirective abandons an utterance the world moved past before it was
// spoken.
//
// Only one not yet being spoken can be superseded. Words already in the
// candidate's ears cannot be taken back, and a record that claimed otherwise
// would be a record of an interview that did not happen.
func (s *Store) SupersedeDirective(ctx context.Context, session Session, directiveID string) error {
	return s.updateDirective(ctx, session, func(queries *db.Queries) (int64, error) {
		return queries.SupersedeDirective(ctx, directiveID)
	})
}

// updateDirective runs one scoped lifecycle update.
//
// A zero-row result is deliberately not an error. Every one of these
// statements is guarded on the status it may move from, so zero rows means the
// directive had already moved, which for a retried worker is exactly the
// outcome it wanted.
func (s *Store) updateDirective(ctx context.Context, session Session, run func(*db.Queries) (int64, error)) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("interview: beginning the directive update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return err
	}
	if _, err := run(db.New(tx)); err != nil {
		return fmt.Errorf("interview: updating the directive: %w", err)
	}
	return tx.Commit(ctx)
}

// directiveRow is a directive as the queries return it. sqlc generates one row
// type per query, and every directive query selects the same columns, so each
// of those types converts to this one rather than being unpacked into fifteen
// positional arguments (T-11).
type directiveRow db.InsertDirectiveRow

// directiveFrom assembles the domain value from a row's columns, which the
// directive queries return in the same order and shape.
func directiveFrom(row directiveRow) Directive {
	return Directive{
		ID: row.ID, SessionID: row.SessionID,
		ConnectionEpoch: int(row.ConnectionEpoch), BasedOnCursor: int(row.BasedOnCursor),
		ActedOnDigest: row.ActedOnDigest,
		Action:        ActionKind(row.Action), StageID: row.StageID, TopicID: row.TopicID,
		Content: row.Content, ReasonCode: row.ReasonCode,
		Status: DirectiveStatus(row.Status), SpokenText: row.SpokenText,
		AcceptedAt: row.AcceptedAt, SpeechStartedAt: row.SpeechStartedAt, SpeechEndedAt: row.SpeechEndedAt,
	}
}

// SpeechAbandonedAfter bounds how long a directive may sit in 'speaking'
// before it is taken to have been abandoned.
//
// Two minutes is far longer than any authorized utterance takes to play and
// far shorter than an interview: a question is a few sentences, and a worker
// that has been "speaking" one for two minutes is a worker that is gone.
const SpeechAbandonedAfter = 2 * time.Minute

// AbandonStaleSpeech records speech a dead worker left in flight as
// interrupted, and answers whether it did.
//
// The deadlock this breaks: a directive stays 'speaking' if the process
// speaking it dies, the partial unique index then refuses every new directive,
// and a resuming worker cannot claim the old one because only 'accepted'
// claims. Nothing can move, and the candidate sits in silence until a grace
// window ends an interview that was never dropped.
//
// It is recorded as interrupted with nothing known about what was heard.
// The empty spoken text is the honest record. What reached the candidate is
// unknowable from here, and an invented value would say something false with
// the confidence of a measurement.
func (s *Store) AbandonStaleSpeech(ctx context.Context, session Session, olderThan time.Duration) (bool, error) {
	var abandoned int64
	err := s.updateDirective(ctx, session, func(queries *db.Queries) (int64, error) {
		rows, err := queries.AbandonStaleSpeech(ctx, db.AbandonStaleSpeechParams{
			SessionID: session.ID, OlderThanSeconds: int32(olderThan / time.Second),
		})
		abandoned = rows
		return rows, err
	})
	return abandoned > 0, err
}

// DirectivesFor answers everything a session's interviewer was authorized to
// say, in acceptance order, for the measures that compare it with what was
// said.
func (s *Store) DirectivesFor(ctx context.Context, session Session) ([]Directive, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: beginning the directives read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).SessionDirectives(ctx, session.ID)
	if err != nil {
		return nil, fmt.Errorf("interview: reading the directives: %w", err)
	}
	directives := make([]Directive, 0, len(rows))
	for _, row := range rows {
		directives = append(directives, directiveFrom(directiveRow(row)))
	}
	return directives, nil
}
