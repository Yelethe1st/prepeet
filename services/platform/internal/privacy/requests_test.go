package privacy_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
)

// The rules a request and its progress keep before anything reaches the
// database, which refuses the same shapes again (migration 0085).

func TestARequestIsDueAFixedTimeAfterItIsReceived(t *testing.T) {
	received := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	request, err := privacy.NewRequest("user-1", privacy.KindExport, "", received)
	if err != nil {
		t.Fatal(err)
	}
	// DEC-35: fixed at receipt, so a later policy change never moves a
	// deadline somebody was already given.
	if !request.DueAt.Equal(received.Add(privacy.ResponseWindow)) || !request.ReceivedAt.Equal(received) {
		t.Fatalf("received %v, due %v", request.ReceivedAt, request.DueAt)
	}
	if request.State != privacy.StateReceived || request.ID == "" {
		t.Fatalf("request = %+v", request)
	}
}

func TestARequestMustSayWhatItIs(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name   string
		kind   privacy.Kind
		detail string
		want   error
	}{
		{"an unknown kind", privacy.Kind("everything"), "", privacy.ErrUnknownKind},
		// "Something is wrong" cannot be acted on.
		{"a correction saying nothing", privacy.KindCorrection, "   ", privacy.ErrDetailRequired},
		// A free-text box on an export is a place for data nobody asked to hold.
		{"an export carrying words", privacy.KindExport, "please hurry", privacy.ErrDetailNotAsked},
		{"a deletion carrying words", privacy.KindDeletion, "all of it", privacy.ErrDetailNotAsked},
		{"nobody asking", privacy.KindExport, "", privacy.ErrNoRequester},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			user := "user-1"
			if c.want == privacy.ErrNoRequester {
				user = ""
			}
			if _, err := privacy.NewRequest(user, c.kind, c.detail, now); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
	if request, err := privacy.NewRequest("user-1", privacy.KindCorrection, " My surname is Okafor. ", now); err != nil ||
		request.Detail != "My surname is Okafor." {
		t.Fatalf("a correction with words: %+v, %v", request, err)
	}
}

func TestProgressKeepsItsRules(t *testing.T) {
	cases := []struct {
		name    string
		current privacy.State
		next    privacy.Progress
		want    error
	}{
		{"in progress, explained", privacy.StateReceived,
			privacy.Progress{State: privacy.StateInProgress, Note: "We have started collecting your data."}, nil},
		{"completed with evidence", privacy.StateInProgress,
			privacy.Progress{State: privacy.StateCompleted, Note: "Sent.", Evidence: "export ref 42"}, nil},
		{"refused, explained", privacy.StateReceived,
			privacy.Progress{State: privacy.StateRefused, Note: "We could not verify the request."}, nil},
		// SEC-07: a state with no words is not an explanation.
		{"no note", privacy.StateReceived,
			privacy.Progress{State: privacy.StateInProgress, Note: " "}, privacy.ErrNoteRequired},
		// SEC-07: completion produces evidence the person can keep.
		{"completed without evidence", privacy.StateInProgress,
			privacy.Progress{State: privacy.StateCompleted, Note: "Done."}, privacy.ErrEvidenceRequired},
		{"partly completed without evidence", privacy.StateInProgress,
			privacy.Progress{State: privacy.StatePartlyCompleted, Note: "Most of it."}, privacy.ErrEvidenceRequired},
		{"evidence before the end", privacy.StateReceived,
			privacy.Progress{State: privacy.StateInProgress, Note: "Started.", Evidence: "x"}, privacy.ErrEvidenceTooEarly},
		{"back to received", privacy.StateInProgress,
			privacy.Progress{State: privacy.StateReceived, Note: "Oops."}, privacy.ErrUnknownState},
		// An answered request stays answered: a new need is a new request.
		{"after completion", privacy.StateCompleted,
			privacy.Progress{State: privacy.StateInProgress, Note: "Again."}, privacy.ErrAlreadyAnswered},
		{"after refusal", privacy.StateRefused,
			privacy.Progress{State: privacy.StateCompleted, Note: "Changed our mind.", Evidence: "x"}, privacy.ErrAlreadyAnswered},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := privacy.CheckProgress(c.current, c.next); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}
