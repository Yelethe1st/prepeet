package interview_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// ICT-19, ADR-0023 decision 4: a question generated during the pause in an
// answer is admitted after the answer closes, when nothing but that answer
// closing happened in between.
//
// The rule, as the controller spec states it: a proposal computed at cursor N
// is admitted at the session's current cursor M > N only when every event in
// (N, M] belongs to the candidate turn the proposal answers, the epoch is
// unchanged, and the finalized turn's text digest equals the proposal's
// answers_turn_digest. Everything else is still judged at M, and anything
// else is refused_stale_recompute, exactly as before.

const answered = "I led the booking platform rebuild."

// pausedAndClosed is the fixture: at cursor 3 the candidate's answer is open
// (the question was generated then); at cursor 4 the boundary closed it.
func pausedAndClosed(t *testing.T) (atPause, atClose interview.RuntimeState) {
	t.Helper()
	inputs := interview.RuntimeInputs{SessionID: "ses-1", BundleDigest: "sha256:bundle", Plan: unobligatedPlan(t)}
	var err error
	if atPause, err = interview.Fold(inputs, aFullInterview()[:3]); err != nil {
		t.Fatalf("folding to the pause: %v", err)
	}
	if atClose, err = interview.Fold(inputs, aFullInterview()[:4]); err != nil {
		t.Fatalf("folding to the close: %v", err)
	}
	return atPause, atClose
}

// speculated is a proposal generated at the pause and submitted after the close.
func speculated(t *testing.T, atPause, atClose interview.RuntimeState) interview.ActionProposal {
	t.Helper()
	proposal := aProposal(t, atClose)
	proposal.BasedOnCursor = atPause.FoldedCursor
	proposal.ExpectedStateDigest = atPause.StateDigest
	proposal.AnswersTurnDigest = interview.TurnDigest(answered)
	return proposal
}

func validationAfterClose(t *testing.T, atClose interview.RuntimeState) interview.Validation {
	t.Helper()
	v := validation(t, atClose)
	v.Since = aFullInterview()[3:4]
	v.ClosedTurnText = answered
	return v
}

func TestTheTurnDigestMatchesTheSharedVector(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "packages", "test-fixtures", "interaction", "turn-digest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		Cases []struct{ Name, Text, Sha256 string }
	}
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	if len(vector.Cases) == 0 {
		t.Fatal("the shared vector has no cases")
	}
	for _, c := range vector.Cases {
		if got := interview.TurnDigest(c.Text); got != c.Sha256 {
			t.Errorf("%s: TurnDigest = %s, want %s", c.Name, got, c.Sha256)
		}
	}
}

func TestAProposalAtTheCurrentCursorIsAdmittedByExactCursor(t *testing.T) {
	t.Parallel()

	state := decidingState(t)
	outcome := validation(t, state).Validate(aProposal(t, state))

	if outcome.Result != interview.ProposalAccepted || outcome.AdmittedBy != interview.AdmittedByExactCursor {
		t.Fatalf("result %s admitted by %q (%s)", outcome.Result, outcome.AdmittedBy, outcome.Detail)
	}
}

func TestAQuestionFromThePauseIsAdmittedWhenOnlyTheAnswerClosed(t *testing.T) {
	t.Parallel()

	atPause, atClose := pausedAndClosed(t)
	outcome := validationAfterClose(t, atClose).Validate(speculated(t, atPause, atClose))

	if outcome.Result != interview.ProposalAccepted {
		t.Fatalf("result = %s (%s: %s)", outcome.Result, outcome.ReasonCode, outcome.Detail)
	}
	if outcome.AdmittedBy != interview.AdmittedByCompatibleAdvance {
		t.Fatalf("admitted by %q, want compatible_advance", outcome.AdmittedBy)
	}
}

func TestWithoutADigestABehindProposalIsStaleAsBefore(t *testing.T) {
	t.Parallel()

	atPause, atClose := pausedAndClosed(t)
	proposal := speculated(t, atPause, atClose)
	proposal.AnswersTurnDigest = ""
	outcome := validationAfterClose(t, atClose).Validate(proposal)

	if outcome.Result != interview.ProposalStaleRecompute || outcome.ReasonCode != interview.RefusalStaleCursor {
		t.Fatalf("result %s %s, want refused_stale_recompute STALE_CURSOR", outcome.Result, outcome.ReasonCode)
	}
}

// The candidate said more after the pause, so the question answers words
// they did not finish with.
func TestADifferentFinalAnswerIsStale(t *testing.T) {
	t.Parallel()

	atPause, atClose := pausedAndClosed(t)
	v := validationAfterClose(t, atClose)
	v.ClosedTurnText = answered + " And then we sharded it."
	outcome := v.Validate(speculated(t, atPause, atClose))

	if outcome.Result != interview.ProposalStaleRecompute {
		t.Fatalf("result = %s, want refused_stale_recompute", outcome.Result)
	}
}

// Every other check still runs at M: a speculative proposal that would be
// refused if computed now is refused, not admitted on the strength of its
// digest.
func TestEverythingElseIsStillJudgedAtTheCurrentState(t *testing.T) {
	t.Parallel()

	atPause, atClose := pausedAndClosed(t)
	proposal := speculated(t, atPause, atClose)
	proposal.Content = ""
	outcome := validationAfterClose(t, atClose).Validate(proposal)

	if outcome.Result != interview.ProposalTerminal || outcome.ReasonCode != interview.RefusalEmptyContent {
		t.Fatalf("result %s %s, want the content refusal", outcome.Result, outcome.ReasonCode)
	}
	if outcome.AdmittedBy != "" {
		t.Fatalf("a refused proposal says it was admitted by %q", outcome.AdmittedBy)
	}
}

// A caller that did not hand over the events in between cannot have the rule
// applied: the events are the evidence, and their absence is not a pass.
func TestMissingEventsInBetweenAreStale(t *testing.T) {
	t.Parallel()

	atPause, atClose := pausedAndClosed(t)
	v := validationAfterClose(t, atClose)
	v.Since = nil
	if outcome := v.Validate(speculated(t, atPause, atClose)); outcome.Result != interview.ProposalStaleRecompute {
		t.Fatalf("result = %s with no events in between, want stale", outcome.Result)
	}
}

// --- the property: generated event sequences between N and M ---

// inAdvance builds an event in the advance window with the given speaker.
func inAdvance(sequence, epoch int, kind, speaker string) interview.ControlEvent {
	return interview.ControlEvent{
		EventID: fmt.Sprintf("e-%d-%d", epoch, sequence), Epoch: epoch, Sequence: sequence, Type: kind,
		Payload:    json.RawMessage(fmt.Sprintf(`{"speaker":%q,"text":"more"}`, speaker)),
		OccurredAt: time.Unix(int64(sequence), 0),
	}
}

// admissible is the oracle, written from the rule's words rather than from
// the implementation: every event the candidate's own, of an allowlisted
// type, in the proposal's epoch, contiguous after N, ending with the one
// boundary that closed the turn, and the digest equal.
func admissible(events []interview.ControlEvent, based, epoch int, digestMatches bool) bool {
	if !digestMatches || len(events) == 0 {
		return false
	}
	for i, event := range events {
		var payload struct{ Speaker string }
		_ = json.Unmarshal(event.Payload, &payload)
		last := i == len(events)-1
		switch {
		case event.Epoch != epoch, event.Sequence != based+1+i, payload.Speaker != "candidate":
			return false
		case event.Type == "turn.boundary" && !last:
			return false
		case event.Type != "turn.boundary" && last:
			return false
		case event.Type != "turn.boundary" && event.Type != "transcript.segment.final":
			return false
		}
	}
	return true
}

func TestCompatibleAdvanceAdmitsExactlyWhatTheRuleAllows(t *testing.T) {
	t.Parallel()

	atPause, atClose := pausedAndClosed(t)
	kinds := append(interview.CandidateTurnEventTypes(), interview.EventTypesOutsideACandidateTurn()...)
	speakers := []string{"candidate", "candidate", "candidate", "interviewer"}
	random := rand.New(rand.NewSource(19))
	admitted, refused := 0, 0

	for run := 0; run < 3000; run++ {
		length := 1 + random.Intn(5)
		based := atClose.FoldedCursor - length
		epoch := atClose.ConnectionEpoch
		events := make([]interview.ControlEvent, length)
		for i := range events {
			kind := "transcript.segment.final"
			if i == length-1 {
				kind = "turn.boundary"
			}
			// Mostly well-formed, so admissions are common enough to be
			// tested; each kind of corruption is injected on its own.
			if random.Intn(4) == 0 {
				kind = kinds[random.Intn(len(kinds))]
			}
			sequence, eventEpoch := based+1+i, epoch
			if random.Intn(25) == 0 {
				sequence++
			}
			if random.Intn(25) == 0 {
				eventEpoch--
			}
			events[i] = inAdvance(sequence, eventEpoch, kind, speakers[random.Intn(len(speakers))])
		}
		digestMatches := random.Intn(6) != 0

		proposal := speculated(t, atPause, atClose)
		proposal.BasedOnCursor = based
		if !digestMatches {
			proposal.AnswersTurnDigest = interview.TurnDigest("something else")
		}
		v := validation(t, atClose)
		v.Since, v.ClosedTurnText = events, answered

		outcome := v.Validate(proposal)
		want := admissible(events, based, epoch, digestMatches)
		switch {
		case want && outcome.AdmittedBy != interview.AdmittedByCompatibleAdvance:
			t.Fatalf("run %d: the rule admits %+v and validation said %s %s (%s)",
				run, events, outcome.Result, outcome.ReasonCode, outcome.Detail)
		case !want && outcome.Result != interview.ProposalStaleRecompute:
			t.Fatalf("run %d: the rule refuses %+v (digest matches %v) and validation said %s admitted by %q",
				run, events, digestMatches, outcome.Result, outcome.AdmittedBy)
		}
		if want {
			admitted++
		} else {
			refused++
		}
	}
	if admitted < 300 || refused < 300 {
		t.Fatalf("the generator is lopsided: %d admitted, %d refused", admitted, refused)
	}
}

// An epoch change in between refuses even when every event is otherwise
// the candidate's: a superseded connection may not speak into a resumed one.
func TestAnEpochChangeRefusesWhateverTheDigestSays(t *testing.T) {
	t.Parallel()

	atPause, atClose := pausedAndClosed(t)
	proposal := speculated(t, atPause, atClose)
	proposal.ConnectionEpoch = atClose.ConnectionEpoch + 1
	outcome := validationAfterClose(t, atClose).Validate(proposal)

	if outcome.Result != interview.ProposalStaleRecompute || outcome.ReasonCode != interview.RefusalEpochStale {
		t.Fatalf("result %s %s, want EPOCH_STALE", outcome.Result, outcome.ReasonCode)
	}
}
