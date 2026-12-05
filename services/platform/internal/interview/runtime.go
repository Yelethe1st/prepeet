package interview

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
)

// Runtime state as a deterministic fold over accepted events (ICT-06).
//
// The interviewer used to hold stage, topic and turn state in the model
// process's memory, so a worker restart lost the interview's position and the
// model was asked to remember what it had already done. A model asked to
// remember will confabulate rather than admit a gap, which is the worst
// possible failure mode for the one component that decides what to ask next.
//
// Go owns this fold because Go owns the events, the cursor, the epoch and the
// seal. Python builds the model's context as a projection of the state it is
// handed; it never computes the state, and it is never the place the state
// lives. Snapshots are an acceleration and nothing more, which is why Resume
// checks a digest before trusting one: a snapshot that disagrees with the
// events is not a faster route to the same answer, it is a different answer
// wearing the same name.

// RuntimeSchemaVersion names the fold's own shape, stamped into every state
// so a snapshot written by one version is not read by another.
const RuntimeSchemaVersion = "interview-runtime-3"

// Phase is where the loop is. Closed, because each phase decides which
// proposals are admissible and an unknown phase admits everything.
type Phase string

const (
	// PhaseAwaitingOpening is a session with no accepted events yet.
	PhaseAwaitingOpening Phase = "awaiting_opening"
	// PhaseDeciding is between turns: the controller owes the next action.
	PhaseDeciding Phase = "deciding"
	// PhaseListening has asked and is waiting for the candidate.
	PhaseListening Phase = "listening"
	// PhaseAssembling is receiving a candidate turn that is not finished.
	PhaseAssembling Phase = "assembling"
	// PhasePaused has lost the connection and is inside the grace window.
	PhasePaused Phase = "paused"
	// PhaseEnding has an ending in flight and is waiting on the seal.
	PhaseEnding Phase = "ending"
)

// StageState is where in the plan the interview has reached.
type StageState struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
	// EnteredAtCursor is the sequence that moved into this stage, so an
	// audit can point at the event rather than at a timestamp.
	EnteredAtCursor int `json:"entered_at_cursor"`
	QuestionsAsked  int `json:"questions_asked"`
}

// RuntimeState is everything the controller needs to resume an interview
// without asking the model what happened.
//
// Every field is derived, and none of it is authored: the fold is the only
// writer, which is what makes the digest meaningful.
type RuntimeState struct {
	SchemaVersion   string `json:"schema_version"`
	SessionID       string `json:"session_id"`
	BundleDigest    string `json:"bundle_digest"`
	ConnectionEpoch int    `json:"connection_epoch"`
	FoldedCursor    int    `json:"folded_cursor"`
	Phase           Phase  `json:"phase"`

	// ActiveTimeMS excludes time spent disconnected. A reconnection is
	// something that happened to the interview, and charging it to the
	// candidate's clock would take their interview away for a network fault.
	ActiveTimeMS int64 `json:"active_time_ms"`

	Stage StageState `json:"stage"`

	QuestionsAsked    int `json:"questions_asked"`
	CandidateTurns    int `json:"candidate_turns"`
	InterruptionCount int `json:"interruption_count"`

	// ObligationsGiven are the required disclosures the interviewer has
	// delivered, by id, sorted. Folded from the complete spoken transcript
	// (or legacy obligation events), so a resumed session
	// owes exactly what a replayed one owes and neither can be talked out of
	// a disclosure by a model that believes it already gave it.
	ObligationsGiven []string `json:"obligations_given,omitempty"`

	// FirstEventMS and LastEventMS bound the elapsed clock, and PausedAtMS
	// marks a connection loss that has not yet resumed.
	//
	// They are the fold's working memory, and they are on the state rather
	// than beside it because a resumed fold must arrive at the same active
	// time as a replay from zero. A snapshot that dropped them would have to
	// re-derive the clock from events it no longer has.
	FirstEventMS int64 `json:"first_event_ms"`
	LastEventMS  int64 `json:"last_event_ms"`
	PausedAtMS   int64 `json:"paused_at_ms"`
	// DisconnectedMS is time already excluded, kept so a resumed fold does
	// not have to see the events that produced it.
	DisconnectedMS int64 `json:"disconnected_ms"`

	// StateDigest is what this state hashed to when the fold produced it,
	// and it is excluded from the hash for the obvious reason.
	//
	// Carrying it rather than recomputing it is what makes verification
	// mean anything. A check that recomputes the digest from the contents
	// it is checking agrees with itself whatever the contents are; this
	// travels with the snapshot, through the database and back, so a state
	// edited anywhere between disagrees with the digest written when it was
	// last correct.
	StateDigest string `json:"-"`
}

// RuntimeInputs are the pinned facts the fold runs against.
//
// They are inputs rather than state because they never change during a
// session: the same events against a different plan are a different
// interview, so the digest covers them and Resume refuses a snapshot whose
// inputs have moved.
type RuntimeInputs struct {
	SessionID    string
	BundleDigest string
	// Plan is the bound plan: role coverage already resolved, because
	// binding happens once at composition and the fold runs the plan the
	// session actually runs.
	Plan Plan
}

var (
	// ErrSnapshotMismatch means a snapshot's digest does not describe its
	// contents, or its inputs are not the ones it was folded against.
	ErrSnapshotMismatch = errors.New("interview: SNAPSHOT_MISMATCH: the snapshot does not match its own digest or its inputs")
	// ErrEventsAlreadyFolded means a resume was handed events at or before
	// the snapshot's cursor, which would count them twice.
	ErrEventsAlreadyFolded = errors.New("interview: EVENTS_ALREADY_FOLDED: an event at or before the snapshot's cursor was offered again")
	// ErrStreamOutOfOrder means the events did not arrive in sequence.
	ErrStreamOutOfOrder = errors.New("interview: STREAM_OUT_OF_ORDER: accepted events are contiguous by construction")
)

// Fold replays a session's accepted events into runtime state.
func Fold(inputs RuntimeInputs, events []ControlEvent) (RuntimeState, error) {
	return Resume(inputs, initial(inputs), events)
}

// Resume folds events after a snapshot, refusing a snapshot it cannot trust.
//
// The refusals are the point. A snapshot whose digest does not match has been
// edited or was written by a version that folded differently; a snapshot from
// another bundle describes a different interview; and events at or before the
// cursor have already been counted. Rebuilding from the durable stream is
// always available and always correct, so there is never a reason to accept a
// doubtful snapshot to avoid the cost.
func Resume(inputs RuntimeInputs, snapshot RuntimeState, events []ControlEvent) (RuntimeState, error) {
	if snapshot.SessionID != inputs.SessionID || snapshot.BundleDigest != inputs.BundleDigest {
		return RuntimeState{}, fmt.Errorf("%w: the snapshot is session %q at bundle %q",
			ErrSnapshotMismatch, snapshot.SessionID, snapshot.BundleDigest)
	}
	if snapshot.SchemaVersion != RuntimeSchemaVersion {
		return RuntimeState{}, fmt.Errorf("%w: the snapshot is %q and this fold is %q",
			ErrSnapshotMismatch, snapshot.SchemaVersion, RuntimeSchemaVersion)
	}
	if err := verify(snapshot); err != nil {
		return RuntimeState{}, err
	}

	state := snapshot
	for _, event := range events {
		if event.Sequence <= state.FoldedCursor {
			return RuntimeState{}, fmt.Errorf("%w: sequence %d at cursor %d",
				ErrEventsAlreadyFolded, event.Sequence, state.FoldedCursor)
		}
		if state.FoldedCursor > 0 && event.Sequence != state.FoldedCursor+1 {
			return RuntimeState{}, fmt.Errorf("%w: sequence %d follows %d",
				ErrStreamOutOfOrder, event.Sequence, state.FoldedCursor)
		}
		var err error
		if state, err = apply(inputs, state, event); err != nil {
			return RuntimeState{}, err
		}
	}
	state.StateDigest = state.Digest()
	return state, nil
}

// initial is the state of a session that has accepted nothing.
//
// It is a real state rather than a zero value: a session can be snapshotted
// before it starts, and "awaiting the opening at stage zero" is a fact worth
// recording, not an absence.
func initial(inputs RuntimeInputs) RuntimeState {
	stage := StageState{}
	if len(inputs.Plan.Stages) > 0 {
		stage = StageState{ID: inputs.Plan.Stages[0].ID, Index: 0}
	}
	state := RuntimeState{
		SchemaVersion: RuntimeSchemaVersion,
		SessionID:     inputs.SessionID,
		BundleDigest:  inputs.BundleDigest,
		Phase:         PhaseAwaitingOpening,
		Stage:         stage,
	}
	state.StateDigest = state.Digest()
	return state
}

// apply folds one accepted event.
//
// Every branch here is a fact the event stream already established. The fold
// makes no judgements of its own: it counts what was accepted, and where the
// plan's own limits say that puts the interview.
func apply(inputs RuntimeInputs, state RuntimeState, event ControlEvent) (RuntimeState, error) {
	milliseconds := event.OccurredAt.UnixMilli()
	if state.FirstEventMS == 0 {
		state.FirstEventMS = milliseconds
	}
	state.LastEventMS = milliseconds
	state.FoldedCursor = event.Sequence
	if event.Epoch > state.ConnectionEpoch {
		state.ConnectionEpoch = event.Epoch
	}

	switch event.Type {
	case "connection.established", "connection.resumed":
		if state.PausedAtMS != 0 {
			state.DisconnectedMS += milliseconds - state.PausedAtMS
			state.PausedAtMS = 0
		}
		if state.Phase == PhaseAwaitingOpening || state.Phase == PhasePaused {
			state.Phase = PhaseDeciding
		}

	case "connection.lost":
		// The clock stops here and starts again on resume. Charging a
		// candidate for a network fault takes their interview away for
		// something that happened to them.
		if state.PausedAtMS == 0 {
			state.PausedAtMS = milliseconds
		}
		state.Phase = PhasePaused

	case "transcript.segment.final":
		var err error
		if state, err = applyFinalSegment(inputs, state, event); err != nil {
			return RuntimeState{}, err
		}

	case "turn.boundary":
		speaker, err := speakerOf(event.Payload)
		if err != nil {
			return RuntimeState{}, err
		}
		if speaker == "candidate" {
			state.CandidateTurns++
			state.Phase = PhaseDeciding
		}

	case "interruption":
		state.InterruptionCount++

	case "runtime.obligation.given":
		var given struct {
			ObligationID string `json:"obligation_id"`
		}
		if err := json.Unmarshal(event.Payload, &given); err != nil {
			return RuntimeState{}, fmt.Errorf("interview: decoding the obligation fact: %w", err)
		}
		if given.ObligationID != "" {
			state = withObligationGiven(state, given.ObligationID)
		}

	case "session.leave":
		state.Phase = PhaseEnding
	}

	// Active time is elapsed less what was spent disconnected, including an
	// interruption still open, so a paused session's clock is correct while
	// it is paused rather than only after it resumes.
	open := int64(0)
	if state.PausedAtMS != 0 {
		open = state.LastEventMS - state.PausedAtMS
	}
	state.ActiveTimeMS = state.LastEventMS - state.FirstEventMS - state.DisconnectedMS - open
	return state, nil
}

// applyFinalSegment folds a final transcript segment: the interviewer asking
// or stating something, or the candidate speaking. Extracted from apply
// (T-13) so the speaker and action branches read one level at a time.
func applyFinalSegment(inputs RuntimeInputs, state RuntimeState, event ControlEvent) (RuntimeState, error) {
	speaker, err := speakerOf(event.Payload)
	if err != nil {
		return RuntimeState{}, err
	}
	if speaker == "candidate" {
		state.Phase = PhaseAssembling
		return state, nil
	}
	if speaker != "interviewer" {
		return state, nil
	}
	var spoken struct {
		Action       ActionKind `json:"action"`
		ObligationID string     `json:"obligation_id"`
		Text         string     `json:"text"`
	}
	if err := json.Unmarshal(event.Payload, &spoken); err != nil {
		return RuntimeState{}, err
	}
	// Legacy segments have no action and remain questions. Disclosures
	// and acknowledgements must not consume a question or leave the
	// interviewer waiting for an answer to a statement.
	if spoken.Action != "" && !spoken.Action.asksAQuestion() {
		if spoken.Action == ActionGiveObligedDisclosure && spoken.ObligationID != "" {
			state = withDisclosureGiven(inputs, state, spoken.ObligationID, spoken.Text)
		}
		if spoken.Action == ActionInviteCandidateQuestion {
			state.Phase = PhaseListening
		}
		return state, nil
	}
	state.QuestionsAsked++
	state = enterStageFor(inputs, state, event.Sequence)
	state.Stage.QuestionsAsked++
	state.Phase = PhaseListening
	return state, nil
}

// withDisclosureGiven records an obliged disclosure the interviewer spoke, when
// it matches, word for word, an obligation still owed.
func withDisclosureGiven(inputs RuntimeInputs, state RuntimeState, obligationID, text string) RuntimeState {
	for _, obligation := range ObligationsOwed(inputs.Plan, state) {
		if obligation.ID == obligationID && obligation.Text == text {
			state = withObligationGiven(state, obligationID)
		}
	}
	return state
}

// withObligationGiven adds an obligation to those given, once, keeping the
// list sorted so two folds of the same events compare equal.
func withObligationGiven(state RuntimeState, obligationID string) RuntimeState {
	if !slices.Contains(state.ObligationsGiven, obligationID) {
		state.ObligationsGiven = append(state.ObligationsGiven, obligationID)
		sort.Strings(state.ObligationsGiven)
	}
	return state
}

// enterStageFor advances the stage when the current one has asked every
// question the plan allows it.
//
// The advance is on the plan's numbers and nothing else. A model that
// believes it has moved on has not moved the interview, which is the whole
// reason the plan carries limits rather than describing them in prose.
func enterStageFor(inputs RuntimeInputs, state RuntimeState, sequence int) RuntimeState {
	stages := inputs.Plan.Stages
	if len(stages) == 0 {
		return state
	}
	for state.Stage.Index < len(stages)-1 &&
		state.Stage.QuestionsAsked >= stages[state.Stage.Index].MaxQuestions {
		state.Stage = StageState{
			ID:              stages[state.Stage.Index+1].ID,
			Index:           state.Stage.Index + 1,
			EnteredAtCursor: sequence,
		}
	}
	return state
}

// speakerOf reads a segment or boundary's speaker.
func speakerOf(payload json.RawMessage) (string, error) {
	if len(payload) == 0 {
		return "", nil
	}
	var body struct {
		Speaker string `json:"speaker"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		return "", fmt.Errorf("interview: a folded event's payload does not decode: %w", err)
	}
	return body.Speaker, nil
}

// Digest is the state's identity: the canonical encoding of every derived
// field, hashed.
//
// It is what a snapshot is checked against, and what two folds of one stream
// are compared by. Encoding through the struct's own JSON tags means a field
// added to the state joins the digest automatically, so a new field cannot be
// silently left out of the thing that proves the state is intact.
func (s RuntimeState) Digest() string {
	body, err := json.Marshal(s)
	if err != nil {
		// Every field is a string, an int or an int64, so this cannot fail.
		// Returning an empty digest rather than panicking keeps a fold from
		// taking down a live interview if that ever stops being true, and
		// an empty digest matches nothing, so nothing is silently accepted.
		return ""
	}
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// verify refuses a snapshot whose contents do not produce the digest it
// carries, or which is incoherent on its own terms.
//
// The digest catches an edit; the coherence checks catch a writer that
// recomputed the digest over contents this fold could not have produced. A
// snapshot failing either is discarded and the state rebuilt from the durable
// event stream, which is always available and always correct.
func verify(snapshot RuntimeState) error {
	if snapshot.StateDigest == "" {
		return fmt.Errorf("%w: the snapshot carries no digest", ErrSnapshotMismatch)
	}
	if snapshot.StateDigest != snapshot.Digest() {
		return fmt.Errorf("%w: it hashes to %s and carries %s",
			ErrSnapshotMismatch, snapshot.Digest(), snapshot.StateDigest)
	}
	// Time is monotonic within a session, and every counter is a tally of
	// accepted events. A snapshot that breaks either was not produced by
	// this fold.
	switch {
	case snapshot.LastEventMS < snapshot.FirstEventMS:
		return fmt.Errorf("%w: it ends before it begins", ErrSnapshotMismatch)
	case snapshot.ActiveTimeMS < 0 || snapshot.DisconnectedMS < 0:
		return fmt.Errorf("%w: it holds negative time", ErrSnapshotMismatch)
	case snapshot.QuestionsAsked < snapshot.Stage.QuestionsAsked:
		return fmt.Errorf("%w: its stage has asked more questions than the interview has",
			ErrSnapshotMismatch)
	case snapshot.Stage.EnteredAtCursor > snapshot.FoldedCursor:
		return fmt.Errorf("%w: its stage was entered after the cursor it folded to",
			ErrSnapshotMismatch)
	case snapshot.ActiveTimeMS > snapshot.LastEventMS-snapshot.FirstEventMS:
		return fmt.Errorf("%w: it claims more active time than has elapsed", ErrSnapshotMismatch)
	}
	return nil
}
