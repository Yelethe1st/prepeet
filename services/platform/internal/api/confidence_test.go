package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
)

// The candidate's own confidence, before and after a practice session
// (PRG-06's eighth box).
//
// Optional and self-reported only: the response carries the rating the
// candidate gave and when, and nothing else. A phase they did not answer
// is absent rather than a zero, and a rating off the one-to-five scale is
// refused before it reaches the store.

func (f *fakeInterviews) Confidence(_ context.Context, userID, _ string) (api.ConfidenceView, error) {
	f.users = append(f.users, userID)
	return f.confidence, f.err
}

func (f *fakeInterviews) RecordConfidence(_ context.Context, userID, _, phase string, rating int) (api.ConfidenceView, error) {
	f.users = append(f.users, userID)
	f.rated = append(f.rated, fmt.Sprintf("%s:%d", phase, rating))
	return f.confidence, f.err
}

const confidenceSession = "00000000-0000-7000-8000-0000000000e1"

var ratedAt = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

func TestTheConfidenceReadCarriesOnlyWhatTheCandidateSaid(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{confidence: api.ConfidenceView{
		Before: &api.SelfRatingView{Rating: 2, ReportedAt: ratedAt},
	}})

	response := get(t, handler, "/api/v1/interviews/"+confidenceSession+"/confidence", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Before *struct {
			Rating     int       `json:"rating"`
			ReportedAt time.Time `json:"reported_at"`
		} `json:"before"`
		After *struct{} `json:"after"`
	}
	decodeInto(t, response, &body)
	if body.Before == nil || body.Before.Rating != 2 || !body.Before.ReportedAt.Equal(ratedAt) {
		t.Fatalf("before = %+v", body.Before)
	}
	if body.After != nil {
		t.Fatal("an unanswered phase arrived as a value")
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestARatingReachesThePortWithItsPhase(t *testing.T) {
	fake := &fakeInterviews{confidence: api.ConfidenceView{
		After: &api.SelfRatingView{Rating: 4, ReportedAt: ratedAt},
	}}
	handler := serveInterviews(t, fake)

	response := put(t, handler, "/api/v1/interviews/"+confidenceSession+"/confidence/after",
		`{"rating": 4}`, sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if strings.Join(fake.rated, ",") != "after:4" {
		t.Fatalf("rated = %v", fake.rated)
	}
	if !strings.Contains(response.Body.String(), `"after":{"rating":4`) {
		t.Fatalf("the answer is not the ratings: %s", response.Body)
	}
}

func TestARatingOffTheScaleIsRefusedBeforeTheStore(t *testing.T) {
	for _, rating := range []string{"0", "6", "-1"} {
		fake := &fakeInterviews{}
		handler := serveInterviews(t, fake)
		response := put(t, handler, "/api/v1/interviews/"+confidenceSession+"/confidence/before",
			`{"rating": `+rating+`}`, sessionCookie())
		if response.Code != http.StatusBadRequest {
			t.Errorf("rating %s: status %d", rating, response.Code)
		}
		if len(fake.rated) != 0 {
			t.Errorf("rating %s reached the store", rating)
		}
	}
}

func TestAnUnknownPhaseIsRefused(t *testing.T) {
	fake := &fakeInterviews{}
	handler := serveInterviews(t, fake)
	response := put(t, handler, "/api/v1/interviews/"+confidenceSession+"/confidence/during",
		`{"rating": 3}`, sessionCookie())
	if response.Code != http.StatusBadRequest || len(fake.rated) != 0 {
		t.Fatalf("status %d, rated %v", response.Code, fake.rated)
	}
}

func TestSomebodyElsesSessionHasNoConfidence(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{err: api.ErrSessionMissing})
	if response := get(t, handler, "/api/v1/interviews/"+confidenceSession+"/confidence", sessionCookie()); response.Code != http.StatusNotFound {
		t.Fatalf("read: status %d", response.Code)
	}
	if response := put(t, handler, "/api/v1/interviews/"+confidenceSession+"/confidence/before",
		`{"rating": 3}`, sessionCookie()); response.Code != http.StatusNotFound {
		t.Fatalf("write: status %d", response.Code)
	}
}

func TestConfidenceNeedsASession(t *testing.T) {
	handler := serveInterviews(t, &fakeInterviews{})
	if response := get(t, handler, "/api/v1/interviews/"+confidenceSession+"/confidence"); response.Code != http.StatusUnauthorized {
		t.Fatalf("read: status %d", response.Code)
	}
	if response := put(t, handler, "/api/v1/interviews/"+confidenceSession+"/confidence/before", `{"rating": 3}`); response.Code != http.StatusUnauthorized {
		t.Fatalf("write: status %d", response.Code)
	}
}
