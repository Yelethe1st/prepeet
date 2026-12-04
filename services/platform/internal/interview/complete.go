package interview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/Yelethe1st/prepeet/services/platform/internal/interview/db"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// Idempotent completion and transcript sealing: SES-04, to the completion
// contract in session-lifecycle.md.
//
// Completing freezes the conversational record. The final cursor is
// accepted, the gaps standing under it are RECORDED - never silently
// closed, because a gap is coverage information evaluation must see, not
// noise to tidy - the effective transcript is digested, the media status is
// decided from the session's own recording preference, and the whole seal
// persists as one immutable row. A duplicate completion converges on that
// row and answers the same receipt; the second caller causes no second
// transition, no second event and no second evaluation.
//
// The bounded media wait is the recording preference's honest floor today:
// a transcript-only session has no media by choice, and an audio session
// has none yet because nothing produces it until RTC-05; it completes with
// the explicit MEDIA_MISSING warning the spec requires rather than
// waiting for a pipeline that does not exist. When egress lands, the wait
// becomes a real bounded timer in the finalization flow.

// Completion refusals.
var (
	ErrCompleteNotRunning = errors.New("interview: SESSION_NOT_RUNNING: only a running session can complete")
	ErrSealConflict       = errors.New("interview: SEAL_CONFLICT: this session sealed at a different cursor")
	ErrSealed             = errors.New("interview: EVENT_AFTER_SEAL: the transcript is sealed; conversational events are over")
)

// Warning codes attached to a seal.
const (
	WarningMediaMissing = "MEDIA_MISSING"
	WarningGapsRecorded = "SEQUENCE_GAPS_RECORDED"
)

// Receipt is completion's answer, identical however many times it is asked.
type Receipt struct {
	SessionID             string
	State                 State
	SealedEpoch           int
	SealedSequence        int
	Gaps                  []SequenceRange
	TranscriptDigest      string
	BundleDigest          string
	MediaStatus           string
	Warnings              []string
	EvaluationInputDigest string
	SealedAt              time.Time
	// SealedBy is which of the five endings sealed this session. Two
	// interviews that ended differently look identical in the transcript,
	// so the receipt carries the difference rather than leaving a reader to
	// infer it from what is missing.
	SealedBy SealOrigin
}

// Competency names one thing evaluation may look for.
type Competency struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// EvaluationInputWriter is where the sealed input document is stored:
// consumer-declared, wired to the object store in cmd.
type EvaluationInputWriter interface {
	PutSealedInput(ctx context.Context, session Session, body []byte) (storageKey string, err error)
}

// CompetencySource answers a session's competencies, resolved in cmd from
// the catalogue so this context never imports it.
type CompetencySource func(ctx context.Context, session Session) ([]Competency, error)

// EvaluationTurn is one turn of the sealed input document: exactly the
// shape Python receives, digest-verifiable forever.
type EvaluationTurn struct {
	Sequence int              `json:"sequence"`
	Speaker  string           `json:"speaker"`
	Text     string           `json:"text"`
	StartMs  int              `json:"start_ms"`
	EndMs    int              `json:"end_ms"`
	Words    []TranscriptWord `json:"words,omitempty"`
}

// EvaluationInput is the sealed document evaluation reads.
type EvaluationInput struct {
	SessionID    string           `json:"session_id"`
	Competencies []Competency     `json:"competencies"`
	Turns        []EvaluationTurn `json:"turns"`
}

// Completer runs the completion command.
type Completer struct {
	store  *Store
	events *Events

	// Both optional: when absent the seal records no input object, which
	// is the state of a test harness with no object store. cmd always
	// wires both.
	writer       EvaluationInputWriter
	competencies CompetencySource
	recorder     Recorder
	prober       Prober
	// planBudget answers the session's target and asking seconds from its
	// pinned plan. Optional, and supplied by cmd, because resolving a plan
	// means reading the registry and this context must not.
	planBudget func(context.Context, Session) (target, asking int)
	// planSource answers the pinned plan itself, for the measures that are
	// about what the plan owed. Optional and supplied by cmd for the reason
	// planBudget is; where both are set the plan wins and the budget is
	// derived from it, so the two cannot disagree.
	planSource func(context.Context, Session) (Plan, error)
}

// WithPlanSource adds the pinned-plan reader the coverage and disclosure
// measures need.
func (c *Completer) WithPlanSource(source func(context.Context, Session) (Plan, error)) *Completer {
	c.planSource = source
	return c
}

// NewCompleter wires the command.
func NewCompleter(store *Store) *Completer {
	return &Completer{store: store, events: NewEvents(store)}
}

// WithEvaluationInput adds the sealed-input pipeline.
func (c *Completer) WithEvaluationInput(writer EvaluationInputWriter, competencies CompetencySource) *Completer {
	c.writer = writer
	c.competencies = competencies
	return c
}

// WithPlanBudget supplies the session's own time budget for measurement.
//
// Injected rather than resolved here: the budget lives in a pinned artifact,
// reading one means reading the registry, and this context does not import it.
func (c *Completer) WithPlanBudget(budget func(context.Context, Session) (target, asking int)) *Completer {
	c.planBudget = budget
	return c
}

// WithMedia adds the recording pipeline: egress stopped and every track
// reconciled against the object store BEFORE the seal records a media
// status (RTC-05's second box).
func (c *Completer) WithMedia(recorder Recorder, prober Prober) *Completer {
	c.recorder = recorder
	c.prober = prober
	return c
}

// SealOrigin is which ending asked for the seal (ICT-10).
//
// The record has to say which, because converging every ending on one seal
// makes them indistinguishable otherwise, and the difference matters to a
// person reading the interview afterwards. An interview the candidate ended
// and one the clock ended are identical in the transcript, and only one of
// them is somebody who chose to stop.
type SealOrigin string

const (
	// SealByCandidate is the browser: the candidate closed the interview.
	SealByCandidate SealOrigin = "candidate"
	// SealByInterviewer is the model deciding the plan is finished. It
	// completes without the browser participating, which is the point: a
	// model that could only end the interview by asking the browser to do
	// it could not end one whose browser had gone.
	SealByInterviewer SealOrigin = "interviewer"
	// SealByDeadline is the hard deadline, where ending stops being anyone's
	// choice.
	SealByDeadline SealOrigin = "deadline"
	// SealByRetake is a retake's single answer landing.
	SealByRetake SealOrigin = "retake"
	// SealByGraceExpiry is a reconnection window lapsing (SES-06).
	SealByGraceExpiry SealOrigin = "grace_expiry"
	// SealByProviderFailure is the interviewer unable to carry on: a model,
	// recognition or speech provider that failed past what the interview can
	// absorb. Not the candidate finishing and not the candidate leaving, and
	// the record has to say which, because whatever was not asked was not
	// asked for a reason that has nothing to do with them.
	SealByProviderFailure SealOrigin = "provider_failure"
)

// completionKind maps an origin onto the outbox event's published vocabulary.
//
// Coarser than the origin on purpose. Evaluation needs to know a finished
// interview from an abandoned one, because conflating them attributes silence
// to the candidate; who asked for the ending is a different question and does
// not belong in an enum evaluation reads.
func (o SealOrigin) completionKind() string {
	switch o {
	case SealByGraceExpiry:
		return "expired"
	case SealByProviderFailure:
		// The contract's word for an ending the system imposed. Completed
		// would read the unasked plan as the plan's choice, and expired as
		// a candidate who walked away.
		return "terminated"
	}
	return "completed"
}

// actorFor is who the seal is performed as.
//
// Only the candidate's own ending is their act. Every other origin is the
// service acting for them, and recording it as the candidate's would put a
// decision in the audit trail that they did not make.
func (o SealOrigin) actorFor(candidateID string) Actor {
	if o == SealByCandidate {
		return Actor{ID: candidateID, Type: "user"}
	}
	return Actor{ID: candidateID, Type: "service"}
}

// SealRequest is one ending asking the server to seal.
//
// Every ending is a request and the server performs the one seal, which is
// what stops two of them racing into two records of one interview.
type SealRequest struct {
	SessionID   string
	Mode        string
	CandidateID string
	TenantID    string
	Origin      SealOrigin

	// AtCursor is the final cursor the browser observed, and is set only by
	// the browser, because only the browser knows what it sent. Every
	// server-side ending leaves it nil and seals at whatever is accepted
	// now, which is also what flushes pending recognition into the record:
	// a final segment that lands while the ending is in flight is under the
	// cursor rather than after it.
	AtCursor *Cursor
}

// Cursor is one point in a session's accepted timeline.
type Cursor struct {
	Epoch    int
	Sequence int
}

// Complete seals a running session at the cursor the browser observed, as the
// candidate's own act.
func (c *Completer) Complete(ctx context.Context, sessionID, mode, candidateID, tenantID string, finalEpoch, finalSequence int) (Receipt, error) {
	return c.Seal(ctx, SealRequest{
		SessionID: sessionID, Mode: mode, CandidateID: candidateID, TenantID: tenantID,
		Origin:   SealByCandidate,
		AtCursor: &Cursor{Epoch: finalEpoch, Sequence: finalSequence},
	})
}

// Seal is the one sealing path every ending converges on (ICT-10).
//
// Idempotent to the receipt: a session already sealed answers the same
// receipt, and two endings racing produce one seal because the second finds
// the first's row. A browser-supplied cursor that disagrees with an existing
// seal is SEAL_CONFLICT; a server-side ending never conflicts, because it
// asks for the cursor as it stands rather than asserting one.
func (c *Completer) Seal(ctx context.Context, request SealRequest) (Receipt, error) {
	session, err := c.store.Get(ctx, request.SessionID, request.Mode, request.CandidateID, request.TenantID)
	if err != nil {
		return Receipt{}, err
	}

	cursor := request.AtCursor
	if cursor == nil {
		// The server's own endings seal at what is accepted now. Reading it
		// here rather than taking it from the caller is what puts a final
		// segment that landed while the ending was in flight under the
		// cursor instead of after it, so the last thing the candidate said
		// is in the record.
		accepted, _, err := c.events.CursorOf(ctx, session, session.ConnectionEpoch)
		if err != nil {
			return Receipt{}, err
		}
		cursor = &Cursor{Epoch: session.ConnectionEpoch, Sequence: accepted}
	}

	origin, actor := request.Origin, request.Origin.actorFor(session.CandidateID)
	if origin == SealByCandidate && session.Mode == "practice" {
		// RTC-07: a candidate who ends the interview while their own room
		// says the interviewer is gone did not choose to stop; the system
		// failed them. The act is still theirs, so the actor stays the
		// candidate, and the origin says why the interview ended.
		//
		// Practice only, provisionally (DEC-40). Here the reading only
		// changes the candidate's own record. In screening the same
		// reading would be the candidate's word deciding how a recruiter
		// sees the ending, which wants corroboration from the server's
		// side of the room before it counts.
		absent, err := c.events.InterviewerAbsentAt(ctx, session, cursor.Epoch, cursor.Sequence)
		if err != nil {
			return Receipt{}, err
		}
		if absent {
			origin = SealByProviderFailure
		}
	}

	return c.complete(ctx, session, cursor.Epoch, cursor.Sequence, actor, origin)
}

// complete is the sealing path every ending shares, once the session has been
// read and the final cursor decided.
func (c *Completer) complete(ctx context.Context, session Session, finalEpoch, finalSequence int, actor Actor, origin SealOrigin) (Receipt, error) {
	sessionID, mode := session.ID, session.Mode
	candidateID, tenantID := session.CandidateID, session.TenantID
	completion := origin.completionKind()

	// Idempotency first: a session already sealed answers its receipt,
	// whatever state the pipeline has moved it to since.
	if existing, err := c.receipt(ctx, session); err == nil {
		if existing.SealedEpoch != finalEpoch || existing.SealedSequence != finalSequence {
			return Receipt{}, ErrSealConflict
		}
		return existing, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, err
	}

	switch session.State {
	case StateInProgress, StateReconnecting:
		// The states completion applies to: running, or dropped and being
		// completed by policy.
	default:
		return Receipt{}, ErrCompleteNotRunning
	}
	if finalEpoch != session.ConnectionEpoch {
		return Receipt{}, ErrEpochStale
	}

	// The record as it stands: the transcript, the turn count, and the
	// gaps under the final cursor - recorded exactly, closed never.
	transcript, err := c.events.AssembleTranscript(ctx, sessionID, mode, candidateID, tenantID)
	if err != nil {
		return Receipt{}, err
	}
	gaps, err := c.gapsUnder(ctx, session, finalEpoch, finalSequence)
	if err != nil {
		return Receipt{}, err
	}

	digest, err := transcriptDigest(transcript)
	if err != nil {
		return Receipt{}, err
	}

	mediaStatus := "missing"
	warnings := []string{}
	if session.RecordingPreference == RecordingTranscriptOnly {
		// No media, by the candidate's own recorded choice: a fact, not a
		// warning.
		mediaStatus = "none_by_choice"
	} else if c.recorder != nil && c.prober != nil {
		// Stop egress and reconcile every track against what the object
		// store actually holds, before the seal says anything: finalized
		// only when each artifact was read back and its digest recorded.
		mediaStatus, err = c.store.FinalizeRecording(ctx, c.recorder, c.prober, session)
		if err != nil {
			return Receipt{}, err
		}
		if mediaStatus != "finalized" {
			warnings = append(warnings, WarningMediaMissing)
		}
	} else {
		warnings = append(warnings, WarningMediaMissing)
	}
	if len(gaps) > 0 {
		warnings = append(warnings, WarningGapsRecorded)
	}

	// The evaluation-input object is written before the seal that records
	// its digest, so a seal never points at bytes that were not stored. The
	// write is idempotent (same key, same bytes), which is what makes a
	// crash between the two retryable into the same state.
	inputDigest := ""
	if c.writer != nil {
		input, err := c.evaluationInput(ctx, session, transcript)
		if err != nil {
			return Receipt{}, err
		}
		if _, err := c.writer.PutSealedInput(ctx, session, input); err != nil {
			return Receipt{}, fmt.Errorf("interview: storing the evaluation input: %w", err)
		}
		sum := sha256.Sum256(input)
		inputDigest = "sha256:" + hex.EncodeToString(sum[:])
	}

	if err := c.seal(ctx, session, finalEpoch, finalSequence, gaps, digest, mediaStatus, warnings, inputDigest, origin); err != nil {
		return Receipt{}, err
	}

	// ICT-03, measured from the events the session already holds. Deliberately
	// after the seal and deliberately not fatal: an interview that sealed
	// correctly and could not be measured is a lost number, and one refused
	// because its measurement failed is a lost interview. The rollout would
	// rather have the first.
	c.measure(ctx, session, origin)

	// The transitions carry the machine's own idempotency: a crash between
	// seal and transition retries into the receipt path above, and a stale
	// version means a concurrent completion won.
	event, eventErr := completedEvent(session, transcript, completion)
	if eventErr != nil {
		return Receipt{}, eventErr
	}
	finalizing, err := c.store.Transition(ctx, session, StateFinalizing, Effects{Event: event}, actor)
	if err != nil && !errors.Is(err, ErrStaleVersion) {
		return Receipt{}, err
	}
	if err == nil {
		// Media status is known the moment the seal is written (see the
		// bounded-wait note above), so evaluating's entry condition holds.
		if _, err := c.store.Transition(ctx, finalizing, StateEvaluating, Effects{}, actor); err != nil &&
			!errors.Is(err, ErrStaleVersion) {
			return Receipt{}, err
		}
	}

	final, err := c.store.Get(ctx, sessionID, mode, candidateID, tenantID)
	if err != nil {
		return Receipt{}, err
	}
	receipt, err := c.receipt(ctx, final)
	if err != nil {
		return Receipt{}, err
	}
	// The seal that exists may not be the one this call asked for.
	//
	// The idempotency check at the top catches a conflicting cursor only when
	// the seal was already there to be read. A concurrent completion that won
	// the insert while this one was assembling its transcript is invisible up
	// there: both calls passed that check, one wrote, and seal() answered the
	// loser nil on the unique violation, which is correct - the interview is
	// sealed - and says nothing about whose cursor sealed it.
	//
	// Without this the loser is handed the winner's receipt, and a browser
	// completing at a different cursor is told its own cursor sealed. It would
	// then have a transcript digest for a record that ends somewhere else.
	if receipt.SealedEpoch != finalEpoch || receipt.SealedSequence != finalSequence {
		return Receipt{}, ErrSealConflict
	}
	return receipt, nil
}

// gapsUnder answers the missing ranges below the final cursor.
func (c *Completer) gapsUnder(ctx context.Context, session Session, epoch, finalSequence int) ([]SequenceRange, error) {
	tx, err := c.store.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("interview: beginning gap read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return nil, err
	}

	stored, err := db.New(tx).StoredSequences(ctx, db.StoredSequencesParams{
		SessionID: session.ID, Epoch: int32(epoch),
	})
	if err != nil {
		return nil, fmt.Errorf("interview: reading sequences: %w", err)
	}

	present := map[int]bool{}
	for _, sequence := range stored {
		present[int(sequence)] = true
	}
	var gaps []SequenceRange
	start := 0
	for sequence := 1; sequence <= finalSequence; sequence++ {
		if !present[sequence] {
			if start == 0 {
				start = sequence
			}
			continue
		}
		if start != 0 {
			gaps = append(gaps, SequenceRange{From: start, To: sequence - 1})
			start = 0
		}
	}
	if start != 0 {
		gaps = append(gaps, SequenceRange{From: start, To: finalSequence})
	}
	return gaps, nil
}

// seal writes the immutable row, converging on an identical existing one.
func (c *Completer) seal(ctx context.Context, session Session, epoch, sequence int, gaps []SequenceRange, digest, mediaStatus string, warnings []string, inputDigest string, origin SealOrigin) error {
	tx, err := c.store.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("interview: beginning seal: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return err
	}

	encodedGaps, err := json.Marshal(gapPairs(gaps))
	if err != nil {
		return fmt.Errorf("interview: encoding gaps: %w", err)
	}
	encodedWarnings, err := json.Marshal(warnings)
	if err != nil {
		return fmt.Errorf("interview: encoding warnings: %w", err)
	}

	err = db.New(tx).InsertSeal(ctx, db.InsertSealParams{
		SessionID: session.ID, Mode: session.Mode, CandidateID: session.CandidateID,
		TenantID: session.TenantID, SealedEpoch: int32(epoch), SealedSequence: int32(sequence),
		Gaps: encodedGaps, TranscriptDigest: digest, BundleDigest: session.BundleDigest,
		MediaStatus: mediaStatus, Warnings: encodedWarnings,
		EvaluationInputDigest: inputDigest, SealedBy: string(origin),
	})
	if err != nil {
		if isUniqueViolation(err) {
			// A concurrent completion sealed first; the caller's receipt
			// path will answer it, or refuse a different cursor.
			return nil
		}
		return fmt.Errorf("interview: sealing: %w", err)
	}
	return tx.Commit(ctx)
}

// receipt reads the seal back as the answer.
func (c *Completer) receipt(ctx context.Context, session Session) (Receipt, error) {
	tx, err := c.store.pool.Begin(ctx)
	if err != nil {
		return Receipt{}, fmt.Errorf("interview: beginning receipt: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return Receipt{}, err
	}

	row, err := db.New(tx).GetSeal(ctx, session.ID)
	if err != nil {
		return Receipt{}, err
	}
	var pairs [][2]int
	if err := json.Unmarshal(row.Gaps, &pairs); err != nil {
		return Receipt{}, fmt.Errorf("interview: decoding gaps: %w", err)
	}
	var warnings []string
	if err := json.Unmarshal(row.Warnings, &warnings); err != nil {
		return Receipt{}, fmt.Errorf("interview: decoding warnings: %w", err)
	}
	gaps := make([]SequenceRange, 0, len(pairs))
	for _, pair := range pairs {
		gaps = append(gaps, SequenceRange{From: pair[0], To: pair[1]})
	}
	return Receipt{
		SessionID: row.SessionID, State: session.State,
		SealedEpoch: int(row.SealedEpoch), SealedSequence: int(row.SealedSequence),
		Gaps: gaps, TranscriptDigest: row.TranscriptDigest, BundleDigest: row.BundleDigest,
		MediaStatus: row.MediaStatus, Warnings: warnings,
		EvaluationInputDigest: row.EvaluationInputDigest, SealedAt: row.CreatedAt,
		SealedBy: SealOrigin(row.SealedBy),
	}, nil
}

// SealOf answers a sealed session's receipt, for the pipeline that
// consumes it. ErrNotFound when the session is invisible in this scope;
// pgx.ErrNoRows wrapped when it exists and is not sealed.
func (c *Completer) SealOf(ctx context.Context, sessionID, mode, candidateID, tenantID string) (Receipt, error) {
	session, err := c.store.Get(ctx, sessionID, mode, candidateID, tenantID)
	if err != nil {
		return Receipt{}, err
	}
	return c.receipt(ctx, session)
}

// Sealed answers whether a session's transcript is sealed; ingest consults
// it to reject later conversational events.
func (c *Completer) Sealed(ctx context.Context, session Session) (bool, error) {
	_, err := c.receipt(ctx, session)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// evaluationInput builds the sealed document: the effective turns and the
// competencies evaluation may look for, serialized deterministically.
func (c *Completer) evaluationInput(ctx context.Context, session Session, transcript Transcript) ([]byte, error) {
	var competencies []Competency
	if c.competencies != nil {
		resolved, err := c.competencies(ctx, session)
		if err != nil {
			return nil, fmt.Errorf("interview: resolving competencies: %w", err)
		}
		competencies = resolved
	}
	if competencies == nil {
		competencies = []Competency{}
	}

	turns := make([]EvaluationTurn, 0)
	for _, segment := range transcript.EffectiveText() {
		if segment.Type != "transcript.segment.final" && segment.Type != "transcript.segment.corrected" {
			continue
		}
		turns = append(turns, EvaluationTurn{
			Sequence: segment.Sequence, Speaker: segment.Speaker, Text: segment.Text,
			StartMs: segment.StartMs, EndMs: segment.EndMs, Words: segment.Words,
		})
	}
	return json.Marshal(EvaluationInput{
		SessionID: session.ID, Competencies: competencies, Turns: turns,
	})
}

// transcriptDigest hashes the effective transcript deterministically:
// struct serialization is stable, and the segments arrive in timeline
// order, so the digest is reproducible from the log alone.
func transcriptDigest(transcript Transcript) (string, error) {
	effective := transcript.EffectiveText()
	encoded, err := json.Marshal(effective)
	if err != nil {
		return "", fmt.Errorf("interview: encoding transcript: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// completedEvent builds the catalogue's session_completed event. The
// completion names how it ended - completed by the candidate, or expired by
// the grace window - from the schema's own closed set.
func completedEvent(session Session, transcript Transcript, completion string) (*outbox.Event, error) {
	turns := 0
	for _, segment := range transcript.EffectiveText() {
		if segment.Speaker == "candidate" {
			turns++
		}
	}
	// SES-05: duration is ACTIVE time, summed per connection epoch, so
	// the room-clock gap a reconnection leaves never counts against the
	// candidate.
	duration := ActiveSeconds(transcript.EffectiveText())
	payload, err := json.Marshal(map[string]any{
		"session_id":       session.ID,
		"completion":       completion,
		"turn_count":       turns,
		"duration_seconds": duration,
	})
	if err != nil {
		return nil, fmt.Errorf("interview: encoding the completed event: %w", err)
	}
	return &outbox.Event{
		Type:          "interview.session_completed.v1",
		SchemaVersion: "1.0",
		TenantID:      session.TenantID,
		Producer:      "interview",
		Actor:         outbox.Actor{Type: "user", ID: session.CandidateID},
		Purpose:       session.Mode,
		Payload:       payload,
	}, nil
}

func gapPairs(gaps []SequenceRange) [][2]int {
	pairs := make([][2]int, 0, len(gaps))
	for _, gap := range gaps {
		pairs = append(pairs, [2]int{gap.From, gap.To})
	}
	return pairs
}

// measure derives and stores this session's loop metrics (ICT-03).
//
// Replays the accepted events, which costs one read per completed interview
// rather than anything on the live path, so the measurement can never be the
// thing that slows a turn or fails a session. Errors are swallowed for the
// same reason: a number is worth less than the interview it describes, and a
// completion refused because its measurement failed would trade one for the
// other.
func (c *Completer) measure(ctx context.Context, session Session, origin SealOrigin) {
	events, err := c.events.Replay(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		return
	}

	var config struct {
		Shape string `json:"shape"`
	}
	_ = json.Unmarshal(session.Config, &config)

	inputs := LoopInputs{
		SessionID: session.ID, Mode: session.Mode, Shape: config.Shape,
		PlanReference: session.BlueprintID, PlanDigest: session.BundleDigest,
		SealedBy: origin,
	}
	// The plan's own budget, when the caller supplied one. Without it the
	// overrun measures stay unset rather than being compared against a
	// number nobody chose for this interview.
	if c.planBudget != nil {
		inputs.TargetSeconds, inputs.AskingSeconds = c.planBudget(ctx, session)
	}
	if c.planSource != nil {
		if plan, err := c.planSource(ctx, session); err == nil {
			inputs.Plan = &plan
			target := plan.Time.TargetMinutes * 60
			inputs.TargetSeconds, inputs.AskingSeconds = target, target-plan.Time.CloseReserveSeconds
		}
	}
	// Read rather than folded, because outcomes and directives live in their
	// own tables.
	if judgements, err := c.store.JudgementsFor(ctx, session); err == nil {
		inputs.Judgements = judgements
	}
	if directives, err := c.store.DirectivesFor(ctx, session); err == nil {
		inputs.Directives = directives
	}
	metrics := MeasureLoop(inputs, events)

	tx, err := c.store.pool.Begin(ctx)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return
	}
	if err := db.New(tx).InsertLoopMetrics(ctx, db.InsertLoopMetricsParams{
		SessionID: session.ID, CandidateID: session.CandidateID, TenantID: session.TenantID,
		Mode: metrics.Mode, Shape: metrics.Shape,
		PlanReference: metrics.PlanReference, PlanDigest: metrics.PlanDigest,
		ModelVersion: metrics.ModelVersion, SealedBy: string(metrics.SealedBy),
		QuestionsAsked:         int32(metrics.QuestionsAsked),
		CandidateTurns:         int32(metrics.CandidateTurns),
		CandidateFinalSegments: int32(metrics.CandidateFinalSegments),
		FallbackQuestions:      int32(metrics.FallbackQuestions),
		Interruptions:          int32(metrics.Interruptions),
		ActiveSeconds:          int32(metrics.ActiveSeconds),
		DecisionsMeasured:      int32(metrics.DecisionsMeasured),
		MedianDecisionMs:       metrics.MedianDecisionMS,
		SlowestDecisionMs:      metrics.SlowestDecisionMS,
		ModelEndDidNotSeal:     metrics.ModelEndDidNotSeal,
	}); err != nil {
		return
	}
	// The quality line, written separately so a session measured before it
	// existed keeps its counts and simply has no quality: back-filling
	// zeroes would read as a perfect run.
	if err := db.New(tx).RecordLoopQuality(ctx, db.RecordLoopQualityParams{
		SessionID:                session.ID,
		ProposalsJudged:          int32(metrics.ProposalsJudged),
		ProposalsAccepted:        int32(metrics.ProposalsAccepted),
		ProposalsStale:           int32(metrics.ProposalsStale),
		ProposalsRefused:         int32(metrics.ProposalsRefused),
		TurnsClosedBySilence:     int32(metrics.TurnsClosedBySilence),
		TurnsClosedByExplicitEnd: int32(metrics.TurnsClosedByExplicitEnd),
		BargeIns:                 int32(metrics.BargeIns),
		Reconnections:            int32(metrics.Reconnections),
		OverranTargetSeconds:     int32(metrics.OverranTargetSeconds),
		ClosingReserveBreach:     metrics.ClosingReserveBreach,
		CorrectionsAfterAction:   int32(metrics.CorrectionsAfterAction),
		InputTokens:              nullableTokens(metrics.InputTokens),
		OutputTokens:             nullableTokens(metrics.OutputTokens),
		// The count travels with the totals, because a total without it
		// cannot be told from a floor under one.
		ProposalsWithUnknownUsage: int32(metrics.ProposalsWithUnknownUsage),
	}); err != nil {
		return
	}
	breaches, err := json.Marshal(metrics.ObjectiveBreaches)
	if err != nil {
		return
	}
	if err := db.New(tx).RecordLoopOutcomes(ctx, db.RecordLoopOutcomesParams{
		SessionID:                 session.ID,
		RequiredItems:             int32(metrics.RequiredItems),
		RequiredReached:           int32(metrics.RequiredReached),
		ClosedByTime:              int32(metrics.ClosedByTime),
		Reconstructions:           int32(metrics.Reconstructions),
		RouteFallbacks:            int32(metrics.RouteFallbacks),
		SkippedDisclosures:        int32(metrics.SkippedDisclosures),
		DuplicateSpokenQuestions:  int32(metrics.DuplicateSpokenQuestions),
		UnapprovedSpokenQuestions: int32(metrics.UnapprovedSpokenQuestions),
		ObjectiveBreaches:         breaches,
	}); err != nil {
		return
	}
	_ = tx.Commit(ctx)
}

// LoopMetricsOf reads a session's stored measurement.
func (c *Completer) LoopMetricsOf(ctx context.Context, session Session) (LoopMetrics, bool, error) {
	tx, err := c.store.pool.Begin(ctx)
	if err != nil {
		return LoopMetrics{}, false, fmt.Errorf("interview: beginning the metrics read: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := scope(ctx, tx, session.Mode, session.CandidateID, session.TenantID); err != nil {
		return LoopMetrics{}, false, err
	}
	row, err := db.New(tx).GetLoopMetrics(ctx, session.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return LoopMetrics{}, false, nil
	}
	if err != nil {
		return LoopMetrics{}, false, fmt.Errorf("interview: reading the metrics: %w", err)
	}
	return LoopMetrics{
		SessionID: row.SessionID, Mode: row.Mode, Shape: row.Shape,
		PlanReference: row.PlanReference, PlanDigest: row.PlanDigest,
		ModelVersion: row.ModelVersion, SealedBy: SealOrigin(row.SealedBy),
		QuestionsAsked: int(row.QuestionsAsked), CandidateTurns: int(row.CandidateTurns),
		CandidateFinalSegments: int(row.CandidateFinalSegments),
		FallbackQuestions:      int(row.FallbackQuestions),
		Interruptions:          int(row.Interruptions),
		ActiveSeconds:          int(row.ActiveSeconds),
		DecisionsMeasured:      int(row.DecisionsMeasured),
		MedianDecisionMS:       row.MedianDecisionMs,
		SlowestDecisionMS:      row.SlowestDecisionMs,
		ModelEndDidNotSeal:     row.ModelEndDidNotSeal,

		ProposalsJudged:           int(row.ProposalsJudged),
		ProposalsAccepted:         int(row.ProposalsAccepted),
		ProposalsStale:            int(row.ProposalsStale),
		ProposalsRefused:          int(row.ProposalsRefused),
		TurnsClosedBySilence:      int(row.TurnsClosedBySilence),
		TurnsClosedByExplicitEnd:  int(row.TurnsClosedByExplicitEnd),
		BargeIns:                  int(row.BargeIns),
		Reconnections:             int(row.Reconnections),
		OverranTargetSeconds:      int(row.OverranTargetSeconds),
		ClosingReserveBreach:      row.ClosingReserveBreach,
		CorrectionsAfterAction:    int(row.CorrectionsAfterAction),
		InputTokens:               tokensFrom(row.InputTokens),
		OutputTokens:              tokensFrom(row.OutputTokens),
		ProposalsWithUnknownUsage: int(row.ProposalsWithUnknownUsage),
	}, true, nil
}

// nullableTokens renders a total for storage, keeping absence absent.
//
// A nil total writes NULL rather than zero, so an interview no provider
// reported on is stored as unmeasured rather than as free. Free is a number
// somebody acts on; unmeasured is a number somebody investigates.
func nullableTokens(total *int) pgtype.Int4 {
	if total == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: int32(*total), Valid: true}
}

// tokensFrom reads a stored total back, keeping absence absent.
func tokensFrom(stored pgtype.Int4) *int {
	if !stored.Valid {
		return nil
	}
	total := int(stored.Int32)
	return &total
}
