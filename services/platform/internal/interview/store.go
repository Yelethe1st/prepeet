package interview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/interview/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/database"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// The store: SES-01's durable half.
//
// Every transition is one transaction holding four things that must not
// separate: the version-guarded state change, the effects the transition
// carries (a bundle at readiness, a failure code at failure), the outbox
// event where the catalogue defines one, and the audit row naming who did it.
// A transition that commits without its audit row is an authorisation
// decision nobody can review; an event without its state change announces
// something that did not happen.
//
// The SQL lives in db/queries.sql per ADR-0010. What stays here is the
// transaction shape and how a zero-row update becomes the right refusal.

// Stable refusals beyond the machine's own. Callers branch on these; the API
// layer maps them to their own error codes rather than to a 500.
var (
	// ErrStaleVersion means somebody else transitioned the session after the
	// caller read it. The caller re-reads and decides again; overwriting
	// silently is SES-01's named failure.
	ErrStaleVersion = errors.New("interview: SESSION_VERSION_STALE: the session changed after it was read")
	// ErrNotFound means no such session is visible in this scope, which
	// deliberately covers both absence and somebody else's session.
	ErrNotFound = errors.New("interview: SESSION_NOT_FOUND: no such session")
)

// Session is the aggregate as read.
type Session struct {
	ID          string
	Mode        string
	CandidateID string
	// TenantID is empty for practice, by the schema's CHECK rather than by
	// convention.
	TenantID string
	// CampaignID is set for screening and empty for practice, by the schema's
	// CHECK: a screening session runs for exactly one campaign.
	CampaignID  string
	BlueprintID string
	// Config is the validated catalogue selection the session was created
	// from, immutable by trigger from the moment it is written. The bundle,
	// not this, records what actually ran.
	Config json.RawMessage
	// RecordingPreference is what this session keeps - audio_and_transcript
	// or transcript_only - chosen at composition, honoured at capture,
	// immutable by the same trigger as config.
	RecordingPreference string
	// ConsentVersion is the published version of the consent text the
	// preference was chosen against, so "what did this person agree to"
	// resolves to exact words forever.
	ConsentVersion string
	// ConnectionEpoch is the current attempt's epoch; zero before any
	// attempt. AcceptedSequence is the highest contiguous accepted control
	// event in that epoch: the cursor recovery proves itself against.
	ConnectionEpoch  int
	AcceptedSequence int
	State            State
	Version          int
	BundleRef        string
	BundleDigest     string
	BundleRevision   int
	FailureCode      string
	// TimingPolicyVersion is the timing policy stamped at start; zero
	// before the session has started.
	TimingPolicyVersion int
	// Adjustments are the accessibility choices made on the prepare screen
	// for a practice session, fixed once it starts. Always zero for
	// screening, whose adjustments are recruiter-decided accommodations.
	Adjustments    Adjustments
	CreatedAt      time.Time
	StateChangedAt time.Time
}

// Adjustments are a practice session's accessibility choices (PRO-01).
//
// The profile supplies the defaults and the prepare screen is where the
// candidate confirms or changes them for this one session. They change how
// the interview is paced and shown, never how it is scored: response latency
// is excluded from evaluation for everybody, so there is nothing for extra
// time to distort.
type Adjustments struct {
	Captions   bool `json:"captions"`
	PushToTalk bool `json:"push_to_talk"`
	ExtraTime  bool `json:"extra_time"`
}

// ErrAdjustmentsClosed is a session whose choices can no longer be recorded:
// it has started, or it is a screening session, whose adjustments come from
// the accommodation record instead.
var ErrAdjustmentsClosed = errors.New("interview: adjustments can only be recorded on a practice session that is ready")

// Actor is who a command runs as, recorded on every transition's audit row.
type Actor struct {
	// ID is the person whose authority the command carries. For an automated
	// transition this is still the person the workflow acts for, because the
	// audit policy binds untenanted rows to the acting user and because "the
	// system did it" answers no question about whose session it was.
	ID string
	// Type distinguishes the person acting from automation acting for them:
	// "user" or "service".
	Type string
}

// Effects are what a transition writes beyond the state itself.
type Effects struct {
	// The bundle, on the transition to ready. Set exactly once; the store
	// never overwrites a bundle field that is already set, which is the
	// immutability half of ADR's session bundle rule at the row level.
	BundleRef      string
	BundleDigest   string
	BundleRevision int
	// BundleBody is the composed bundle document, persisted in the ready
	// transition's transaction. Empty for transitions that carry no bundle.
	BundleBody []byte
	// FailureCode, on a transition into a *_failed state: the stable code an
	// operator reads before deciding whether retry is worth it.
	FailureCode string
	// Event, when the catalogue defines one for this transition. Published
	// through the outbox inside the same transaction.
	Event *outbox.Event
}

// Store persists sessions.
type Store struct {
	pool   *pgxpool.Pool
	events *outbox.Store
	// claimStale overrides how long a media claim with no egress id may stand
	// before another delivery may adopt it. Empty means the production window;
	// only a test that must prove the takeover path sets it, because waiting
	// out the real one would make that test useless to run.
	claimStale string
}

// NewStore builds the store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, events: outbox.New(pool)}
}

// scope sets the transaction's row-level security context for one session.
//
// Practice acts as the candidate in an untenanted transaction; screening acts
// under the tenant. This is where the activity that transitions a session
// inherits exactly the authority of the session's owner and no more - there
// is no service scope that sees everything, on purpose.
func scope(ctx context.Context, tx pgx.Tx, mode, candidateID, tenantID string) error {
	if mode == "practice" {
		return database.SetUser(ctx, tx, candidateID)
	}
	return database.SetTenant(ctx, tx, tenantID)
}

// Create writes a draft session, its catalogue event and its audit row.
func (s *Store) Create(ctx context.Context, session Session, actor Actor) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("interview: beginning create: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return err
	}

	config := session.Config
	if len(config) == 0 {
		config = json.RawMessage(`{}`)
	}
	preference := session.RecordingPreference
	if preference == "" {
		// The data-minimising reading is the only defensible default: a
		// session that never stated a preference keeps the least.
		preference = RecordingTranscriptOnly
	}
	if err := db.New(tx).InsertSession(ctx, db.InsertSessionParams{
		ID:                  session.ID,
		Mode:                session.Mode,
		CandidateID:         session.CandidateID,
		TenantID:            session.TenantID,
		CampaignID:          session.CampaignID,
		BlueprintID:         session.BlueprintID,
		Config:              config,
		RecordingPreference: preference,
		ConsentVersion:      session.ConsentVersion,
	}); err != nil {
		return fmt.Errorf("interview: inserting session: %w", err)
	}

	payload, err := json.Marshal(map[string]string{
		"session_id":   session.ID,
		"candidate_id": session.CandidateID,
		"mode":         session.Mode,
		"blueprint_id": session.BlueprintID,
	})
	if err != nil {
		return fmt.Errorf("interview: encoding the created event: %w", err)
	}
	if _, err := s.events.Publish(ctx, tx, outbox.Event{
		Type:          "interview.session_created.v1",
		SchemaVersion: "1.0",
		TenantID:      session.TenantID,
		Producer:      "interview",
		Actor:         outbox.Actor{Type: actor.Type, ID: actor.ID},
		Purpose:       session.Mode,
		Payload:       payload,
	}); err != nil {
		return err
	}

	if err := s.audit(ctx, tx, session, actor, "interview.session_created", "allowed"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Get reads one session under its own scope.
//
// Mode and identity come from the caller because they are what decide the
// scope, and the scope is what decides whether the row is visible at all: a
// caller that lies about the mode sees nothing rather than someone else's row.
func (s *Store) Get(ctx context.Context, sessionID, mode, candidateID, tenantID string) (Session, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, fmt.Errorf("interview: beginning read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, mode, candidateID, tenantID); err != nil {
		return Session{}, err
	}
	return s.get(ctx, tx, sessionID)
}

// GetScreeningForCandidate reads a screening session as the candidate who sits
// it: an untenanted transaction acting as themselves, which is the only scope
// the candidate can offer, since they belong to no tenant. The tenant policy
// scopes screening sessions to the recruiters who run them; this is the owner
// side, the screening analogue of how Get reads a practice session, and it is
// what lets a candidate see their own interview at all.
//
// A session that is not this candidate's, or is practice rather than screening,
// is ErrNotFound: the owner policy yields nothing rather than someone else's
// row, so existence is not answered across candidates.
func (s *Store) GetScreeningForCandidate(ctx context.Context, sessionID, candidateID string) (Session, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, fmt.Errorf("interview: beginning candidate read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := database.SetUser(ctx, tx, candidateID); err != nil {
		return Session{}, err
	}
	session, err := s.get(ctx, tx, sessionID)
	if err != nil {
		return Session{}, err
	}
	// The owner scope also admits this candidate's practice sessions, through
	// the practice-owner policy beside the screening one. This method answers
	// only for screening, so a practice session read by its id here is not
	// found rather than returned: the candidate has other routes to their
	// practice sessions, and mixing the two here would let a screening-only
	// caller act on a practice session by holding its id.
	if session.Mode != "screening" {
		return Session{}, ErrNotFound
	}
	return session, nil
}

// SessionForAgent reads a session on behalf of the voice agent, which knows
// the room and the participant and nothing else.
//
// Mode and tenant are not arguments here on purpose. The agent used to
// assert a mode, and the ingest path used to supply an empty tenant, so a
// tenant's screening conversation was written under the candidate's own
// authority: right rows, wrong authority, and correcting only the mode
// refused the write outright. Both are facts of the session, so the server
// reads them rather than believing a caller who cannot know them.
//
// The scope is the candidate's own, which the owner policies admit for
// practice and for screening alike (migration 0059). That is also the
// authorization: a service token authenticates the deployment, not a
// person, so naming a candidate who does not own this session yields
// ErrNotFound rather than somebody else's row.
func (s *Store) SessionForAgent(ctx context.Context, sessionID, candidateID string) (Session, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, fmt.Errorf("interview: beginning agent read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := database.SetUser(ctx, tx, candidateID); err != nil {
		return Session{}, err
	}
	session, err := s.get(ctx, tx, sessionID)
	if err != nil {
		return Session{}, err
	}
	// Belt to the policy's braces. The row reached us through an owner
	// policy that already restricts by candidate, and this says so in code
	// that survives a future policy edit.
	if session.CandidateID != candidateID {
		return Session{}, ErrNotFound
	}
	return session, nil
}

func (s *Store) get(ctx context.Context, tx pgx.Tx, sessionID string) (Session, error) {
	row, err := db.New(tx).GetSession(ctx, sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("interview: reading session: %w", err)
	}
	return Session{
		ID: row.ID, Mode: row.Mode, CandidateID: row.CandidateID, TenantID: row.TenantID,
		CampaignID:  row.CampaignID,
		BlueprintID: row.BlueprintID, Config: json.RawMessage(row.Config),
		RecordingPreference: row.RecordingPreference, ConsentVersion: row.ConsentVersion,
		ConnectionEpoch: int(row.ConnectionEpoch), AcceptedSequence: int(row.AcceptedSequence),
		State: State(row.State), Version: int(row.Version),
		BundleRef: row.BundleRef, BundleDigest: row.BundleDigest,
		BundleRevision: int(row.BundleRevision), FailureCode: row.FailureCode,
		TimingPolicyVersion: int(row.TimingPolicyVersion),
		Adjustments: Adjustments{
			Captions: row.PracticeCaptions, PushToTalk: row.PracticePushToTalk,
			ExtraTime: row.PracticeExtraTime,
		},
		CreatedAt: row.CreatedAt, StateChangedAt: row.StateChangedAt,
	}, nil
}

// RecordAdjustments writes the prepare screen's choices onto a practice
// session that is still ready, replacing any earlier answer: the candidate
// may change their mind until they press start, and not after.
//
// Scoped as the session's owner, so somebody else's session is ErrNotFound
// rather than a refusal that would confirm it exists.
func (s *Store) RecordAdjustments(ctx context.Context, session Session, adjustments Adjustments) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("interview: beginning adjustments: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return err
	}
	rows, err := db.New(tx).RecordAdjustments(ctx, db.RecordAdjustmentsParams{
		ID: session.ID, Captions: adjustments.Captions,
		PushToTalk: adjustments.PushToTalk, ExtraTime: adjustments.ExtraTime,
	})
	if err != nil {
		return fmt.Errorf("interview: recording adjustments: %w", err)
	}
	if rows == 0 {
		// Not visible to this scope is not found; visible but screening or
		// past ready is closed.
		if _, err := s.get(ctx, tx, session.ID); err != nil {
			return err
		}
		return ErrAdjustmentsClosed
	}
	return tx.Commit(ctx)
}

// Transition moves a session from one state to another, or says exactly why
// not: the machine refuses an illegal edge, a zero-row update becomes stale
// or not-found by re-reading, and everything the transition carries commits
// with it or not at all.
func (s *Store) Transition(ctx context.Context, session Session, to State, effects Effects, actor Actor) (Session, error) {
	if err := CanTransition(session.State, to); err != nil {
		return Session{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Session{}, fmt.Errorf("interview: beginning transition: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return Session{}, err
	}

	moved, err := db.New(tx).TransitionSession(ctx, db.TransitionSessionParams{
		ID:              session.ID,
		FromState:       string(session.State),
		ToState:         string(to),
		ExpectedVersion: int32(session.Version),
		BundleRef:       effects.BundleRef,
		BundleDigest:    effects.BundleDigest,
		BundleRevision:  int32(effects.BundleRevision),
		FailureCode:     effects.FailureCode,
	})
	if err != nil {
		return Session{}, fmt.Errorf("interview: transitioning: %w", err)
	}
	if moved == 0 {
		// The guard refused. Re-read inside the same scope to say which
		// refusal it was: gone, or moved on since the caller looked.
		if _, err := s.get(ctx, tx, session.ID); errors.Is(err, ErrNotFound) {
			return Session{}, ErrNotFound
		}
		return Session{}, ErrStaleVersion
	}

	if len(effects.BundleBody) > 0 {
		// The bundle and the ready state commit together: a session marked
		// ready whose bundle vanished would pin a digest nothing can resolve.
		if err := db.New(tx).InsertSessionBundle(ctx, db.InsertSessionBundleParams{
			SessionID: session.ID,
			Digest:    effects.BundleDigest,
			Body:      effects.BundleBody,
		}); err != nil {
			return Session{}, fmt.Errorf("interview: persisting the bundle: %w", err)
		}
	}

	if effects.Event != nil {
		if _, err := s.events.Publish(ctx, tx, *effects.Event); err != nil {
			return Session{}, err
		}
	}

	if err := s.audit(ctx, tx, session, actor,
		fmt.Sprintf("interview.session_%s", to), "allowed"); err != nil {
		return Session{}, err
	}

	updated, err := s.get(ctx, tx, session.ID)
	if err != nil {
		return Session{}, err
	}
	return updated, tx.Commit(ctx)
}

// audit appends the transition to the audit trail inside the transaction.
func (s *Store) audit(ctx context.Context, tx pgx.Tx, session Session, actor Actor, action, outcome string) error {
	if err := db.New(tx).InsertAuditEvent(ctx, db.InsertAuditEventParams{
		ID:        id.New().String(),
		TenantID:  session.TenantID,
		ActorID:   actor.ID,
		ActorType: actor.Type,
		Action:    action,
		SessionID: session.ID,
		Outcome:   outcome,
	}); err != nil {
		return fmt.Errorf("interview: writing audit row: %w", err)
	}
	return nil
}

// ReadyEvent builds the catalogue's session_ready event for a transition to
// ready. In this package rather than at call sites, because the workflow and
// any future retry path must publish exactly the same shape, and the payload's
// required fields are the catalogue's to define, not each caller's to recall.
func ReadyEvent(session Session, effects Effects, actor Actor) (*outbox.Event, error) {
	payload, err := json.Marshal(map[string]any{
		"session_id":      session.ID,
		"bundle_id":       session.ID,
		"bundle_digest":   effects.BundleDigest,
		"bundle_revision": effects.BundleRevision,
	})
	if err != nil {
		return nil, fmt.Errorf("interview: encoding the ready event: %w", err)
	}
	return &outbox.Event{
		Type:          "interview.session_ready.v1",
		SchemaVersion: "1.0",
		TenantID:      session.TenantID,
		Producer:      "interview",
		Actor:         outbox.Actor{Type: actor.Type, ID: actor.ID},
		Purpose:       session.Mode,
		Payload:       payload,
	}, nil
}

// SaveRuntimeSnapshot writes the controller's folded state for a session,
// replacing whatever was there.
//
// The digest the fold produced is stored beside the state rather than
// recomputed on read, which is what makes the check on the way back mean
// anything: a row edited by a migration, a manual fix, or a version that
// folded differently disagrees with it and is discarded.
//
// One row per session. Snapshot history would be a second record of the
// interview, and a second record is a second thing to disagree with the
// events; if a snapshot is ever wrong the answer is the event stream.
// GroundingPin answers the facts a session is pinned to, and whether it has
// been pinned at all.
func (s *Store) GroundingPin(ctx context.Context, session Session) ([]GroundingFact, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("interview: beginning the grounding read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return nil, false, err
	}
	stored, err := db.New(tx).GetGroundingPin(ctx, session.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("interview: reading the grounding pin: %w", err)
	}
	var pinned []GroundingFact
	if err := json.Unmarshal(stored, &pinned); err != nil {
		return nil, false, fmt.Errorf("interview: decoding the grounding pin: %w", err)
	}
	return pinned, true, nil
}

// PinGrounding freezes the candidate facts a session is grounded in, and
// answers the facts it is pinned to.
//
// Called with what the profile says now. The first call for a session writes
// it; every later one, including a racing worker's, gets the first back. The
// answer is therefore the brief the interview has had all along, which is the
// point: a profile edited mid-interview must not change what the interviewer
// was told between one question and the next.
func (s *Store) PinGrounding(ctx context.Context, session Session, facts []GroundingFact) ([]GroundingFact, error) {
	if facts == nil {
		facts = []GroundingFact{}
	}
	body, err := json.Marshal(facts)
	if err != nil {
		return nil, fmt.Errorf("interview: encoding the grounding pin: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: beginning the grounding pin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return nil, err
	}
	queries := db.New(tx)
	if err := queries.PinGrounding(ctx, db.PinGroundingParams{
		SessionID: session.ID, CandidateID: session.CandidateID,
		TenantID: session.TenantID, Facts: body,
	}); err != nil {
		return nil, fmt.Errorf("interview: writing the grounding pin: %w", err)
	}
	stored, err := queries.GetGroundingPin(ctx, session.ID)
	if err != nil {
		return nil, fmt.Errorf("interview: reading the grounding pin: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("interview: committing the grounding pin: %w", err)
	}
	var pinned []GroundingFact
	if err := json.Unmarshal(stored, &pinned); err != nil {
		return nil, fmt.Errorf("interview: decoding the grounding pin: %w", err)
	}
	return pinned, nil
}

func (s *Store) SaveRuntimeSnapshot(ctx context.Context, session Session, state RuntimeState) error {
	body, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("interview: encoding the runtime snapshot: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("interview: beginning the snapshot write: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return err
	}
	if err := db.New(tx).UpsertRuntimeSnapshot(ctx, db.UpsertRuntimeSnapshotParams{
		SessionID:     session.ID,
		CandidateID:   session.CandidateID,
		TenantID:      session.TenantID,
		SchemaVersion: state.SchemaVersion,
		BundleDigest:  state.BundleDigest,
		FoldedCursor:  int32(state.FoldedCursor),
		State:         body,
		StateDigest:   state.StateDigest,
	}); err != nil {
		return fmt.Errorf("interview: writing the runtime snapshot: %w", err)
	}
	return tx.Commit(ctx)
}

// RuntimeSnapshot reads a session's stored state, and says plainly when
// there is none.
//
// Absence is the ordinary case, not a failure: every session begins without
// one, and a caller that read absence as an error would retry forever at the
// start of every interview. The caller decides what to do with what comes
// back; this method does not verify it, because Resume is where verification
// belongs and doing it twice would let the two disagree.
func (s *Store) RuntimeSnapshot(ctx context.Context, session Session) (RuntimeState, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return RuntimeState{}, false, fmt.Errorf("interview: beginning the snapshot read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return RuntimeState{}, false, err
	}
	row, err := db.New(tx).GetRuntimeSnapshot(ctx, session.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeState{}, false, nil
	}
	if err != nil {
		return RuntimeState{}, false, fmt.Errorf("interview: reading the runtime snapshot: %w", err)
	}

	var state RuntimeState
	if err := json.Unmarshal(row.State, &state); err != nil {
		return RuntimeState{}, false, fmt.Errorf("interview: the stored runtime snapshot does not decode: %w", err)
	}
	// The digest and the schema version come from their own columns rather
	// than from the document, so an edit to the document is measured against
	// something the edit did not touch.
	state.StateDigest = row.StateDigest
	state.SchemaVersion = row.SchemaVersion
	return state, true, nil
}

// Bundle answers a session's frozen bundle document under its own scope.
func (s *Store) Bundle(ctx context.Context, sessionID, mode, candidateID, tenantID string) ([]byte, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: beginning bundle read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, mode, candidateID, tenantID); err != nil {
		return nil, err
	}
	row, err := db.New(tx).GetSessionBundle(ctx, sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("interview: reading bundle: %w", err)
	}
	return row.Body, nil
}

// CurrentTimingPolicy answers the timing rules in force now.
func (s *Store) CurrentTimingPolicy(ctx context.Context) (TimingPolicy, error) {
	row, err := db.New(s.pool).CurrentTimingPolicy(ctx)
	if err != nil {
		return TimingPolicy{}, fmt.Errorf("interview: reading the timing policy: %w", err)
	}
	return TimingPolicy{
		Version:               int(row.Version),
		ReconnectGraceSeconds: int(row.ReconnectGraceSeconds),
		MaxOverrunSeconds:     int(row.MaxOverrunSeconds),
	}, nil
}

// TimingPolicyByVersion answers the exact policy a session was stamped
// with. Resume and grace expiry read this rather than the current policy,
// because a policy published mid-session must not move a window the
// candidate is already inside.
func (s *Store) TimingPolicyByVersion(ctx context.Context, version int) (TimingPolicy, error) {
	row, err := db.New(s.pool).TimingPolicyByVersion(ctx, int32(version))
	if err != nil {
		return TimingPolicy{}, fmt.Errorf("interview: reading timing policy v%d: %w", version, err)
	}
	return TimingPolicy{
		Version:               int(row.Version),
		ReconnectGraceSeconds: int(row.ReconnectGraceSeconds),
		MaxOverrunSeconds:     int(row.MaxOverrunSeconds),
	}, nil
}

// StampTimingPolicy records which policy governs a session, once: the
// stamp is first-write-wins so a later policy publish never rewrites a
// session already running.
func (s *Store) StampTimingPolicy(ctx context.Context, session Session, policy TimingPolicy) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("interview: beginning stamp: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return err
	}
	if err := db.New(tx).StampTimingPolicy(ctx, db.StampTimingPolicyParams{
		ID: session.ID, Version: int32(policy.Version),
	}); err != nil {
		return fmt.Errorf("interview: stamping the timing policy: %w", err)
	}
	return tx.Commit(ctx)
}

// ListMine answers every session the scope can see, newest first: the
// owner's whole history, every lifecycle state included - a failed or
// expired session is history too, never a row to hide.
func (s *Store) ListMine(ctx context.Context, mode, candidateID, tenantID string) ([]Session, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: beginning list: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, mode, candidateID, tenantID); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).ListSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: listing sessions: %w", err)
	}
	sessions := make([]Session, 0, len(rows))
	for _, row := range rows {
		sessions = append(sessions, Session{
			ID: row.ID, Mode: row.Mode, CandidateID: row.CandidateID, TenantID: row.TenantID,
			CampaignID:  row.CampaignID,
			BlueprintID: row.BlueprintID, Config: json.RawMessage(row.Config),
			RecordingPreference: row.RecordingPreference, ConsentVersion: row.ConsentVersion,
			ConnectionEpoch: int(row.ConnectionEpoch), AcceptedSequence: int(row.AcceptedSequence),
			State: State(row.State), Version: int(row.Version),
			BundleRef: row.BundleRef, BundleDigest: row.BundleDigest,
			BundleRevision: int(row.BundleRevision), FailureCode: row.FailureCode,
			TimingPolicyVersion: int(row.TimingPolicyVersion),
			Adjustments: Adjustments{
				Captions: row.PracticeCaptions, PushToTalk: row.PracticePushToTalk,
				ExtraTime: row.PracticeExtraTime,
			},
			CreatedAt: row.CreatedAt, StateChangedAt: row.StateChangedAt,
		})
	}
	return sessions, nil
}

// CampaignSession is one campaign interview as the roster reads it: the
// candidate it belongs to, where it stands, and when it last moved. A
// deliberately narrow row, because the roster needs standing and nothing
// about the interview's content.
type CampaignSession struct {
	ID             string
	CandidateID    string
	State          State
	StateChangedAt time.Time
	// BundleDigest names what the session actually ran, empty before
	// composition pinned it: the review's pinned block starts here.
	BundleDigest string
}

// CampaignSessions answers every interview a campaign has run, under the
// tenant's own scope, ordered by creation and never by quality: what cmd
// joins onto the invitations for REV-01's roster.
func (s *Store) CampaignSessions(ctx context.Context, tenantID, campaignID string) ([]CampaignSession, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: beginning campaign session list: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetTenant(ctx, tx, tenantID); err != nil {
		return nil, err
	}
	rows, err := db.New(tx).ScreeningSessionsForCampaign(ctx, campaignID)
	if err != nil {
		return nil, fmt.Errorf("interview: listing campaign sessions: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("interview: committing the campaign session list: %w", err)
	}
	out := make([]CampaignSession, 0, len(rows))
	for _, row := range rows {
		out = append(out, CampaignSession{
			ID: row.ID, CandidateID: row.CandidateID,
			State: State(row.State), StateChangedAt: row.StateChangedAt,
			BundleDigest: row.BundleDigest.String,
		})
	}
	return out, nil
}

// ScreeningPhaseForCandidate says where a candidate's screening interview for a
// campaign is, for the accommodation path that must know whether a need can
// still be met before the interview or has become an incident during it.
//
// No session is the earliest phase, not an error: a candidate may ask for an
// accommodation before they have started anything. The read is the candidate's
// own, through the screening-owner policy, so it sees only their session.
func (s *Store) ScreeningPhaseForCandidate(ctx context.Context, campaignID, candidateID string) (State, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", false, fmt.Errorf("interview: beginning phase read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := database.SetUser(ctx, tx, candidateID); err != nil {
		return "", false, err
	}

	row, err := db.New(tx).ScreeningSessionForCandidate(ctx, db.ScreeningSessionForCandidateParams{
		CampaignID: campaignID, CandidateID: candidateID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("interview: reading the screening phase: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, fmt.Errorf("interview: committing the phase read: %w", err)
	}
	return State(row.State), true, nil
}
