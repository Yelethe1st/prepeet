package main

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
)

// DEC-41: a session in the engine comparison never reaches skills,
// progression, goals or readiness, on either arm. One arm is an interview
// nothing governed, and the other is the measure it is compared against;
// neither is ordinary practice, and a person's record is not where the
// comparison is kept.

type fakeStudy struct {
	in    map[string]bool
	err   error
	asked []string
}

func (f *fakeStudy) InEngineStudy(_ context.Context, userID, sessionID string) (bool, error) {
	f.asked = append(f.asked, userID+":"+sessionID)
	return f.in[sessionID], f.err
}

// counting is a handler that records that it ran.
func counting(ran *int) outbox.HandlerFunc {
	return func(context.Context, outbox.Pending) error {
		*ran++
		return nil
	}
}

func studyEvent(purpose, sessionID string) outbox.Pending {
	return outbox.Pending{
		Type: "evaluation.completed.v1", Purpose: purpose,
		Actor:   outbox.Actor{Type: "user", ID: "cand-1"},
		Payload: []byte(`{"session_id": "` + sessionID + `"}`),
	}
}

func TestAStudySessionNeverReachesProgression(t *testing.T) {
	study := &fakeStudy{in: map[string]bool{"ses-study": true}}
	var ran int

	if err := outsideStudy(study, counting(&ran))(context.Background(), studyEvent("practice", "ses-study")); err != nil {
		t.Fatalf("err = %v", err)
	}
	if ran != 0 {
		t.Fatal("a study session was projected into progression")
	}
	if len(study.asked) != 1 || study.asked[0] != "cand-1:ses-study" {
		t.Fatalf("asked %v, want the session's own candidate and id", study.asked)
	}
}

func TestOrdinaryPracticeStillReachesProgression(t *testing.T) {
	var ran int
	if err := outsideStudy(&fakeStudy{}, counting(&ran))(context.Background(), studyEvent("practice", "ses-1")); err != nil {
		t.Fatalf("err = %v", err)
	}
	if ran != 1 {
		t.Fatalf("ordinary practice ran %d times, want once", ran)
	}
}

func TestScreeningIsNotAskedAboutTheStudy(t *testing.T) {
	// Screening is never in the comparison, and the study record is the
	// candidate's own: asking under a screening event would read practice
	// data on an employer's path.
	study := &fakeStudy{in: map[string]bool{"ses-1": true}}
	var ran int
	if err := outsideStudy(study, counting(&ran))(context.Background(), studyEvent("screening", "ses-1")); err != nil {
		t.Fatalf("err = %v", err)
	}
	if ran != 1 || len(study.asked) != 0 {
		t.Fatalf("ran %d, asked %v", ran, study.asked)
	}
}

func TestAStudyThatCannotBeReadRetriesRatherThanCounting(t *testing.T) {
	// Running the handler on a failed read would put a study session into
	// progression for good; failing hands the event back to be retried.
	read := errors.New("connection reset")
	var ran int
	err := outsideStudy(&fakeStudy{err: read}, counting(&ran))(context.Background(), studyEvent("practice", "ses-1"))
	if !errors.Is(err, read) || ran != 0 {
		t.Fatalf("err = %v, ran %d", err, ran)
	}
}

func TestAnUndecodablePayloadIsRefused(t *testing.T) {
	var ran int
	event := studyEvent("practice", "ses-1")
	event.Payload = []byte(`not json`)
	if err := outsideStudy(&fakeStudy{}, counting(&ran))(context.Background(), event); err == nil || ran != 0 {
		t.Fatalf("err = %v, ran %d", err, ran)
	}
}
