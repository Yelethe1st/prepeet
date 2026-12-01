package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
)

// fakeComposingHistory answers the switch and the history, and counts the
// history reads so a test can prove the switch stopped one happening.
type fakeComposingHistory struct {
	enabled      bool
	switchErr    error
	observations []progression.Observation
	historyErr   error
	historyReads int
}

func (f *fakeComposingHistory) PersonalisationEnabled(context.Context, progression.Owner) (bool, error) {
	return f.enabled, f.switchErr
}

func (f *fakeComposingHistory) History(context.Context, progression.Owner) ([]progression.Observation, error) {
	f.historyReads++
	return f.observations, f.historyErr
}

// A history in which the last competency is the weakest, so a targeted order
// moves it and an untargeted one leaves it last.
func weakAtTheEnd() []progression.Observation {
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	var observations []progression.Observation
	for index, reading := range []struct{ competency, band string }{
		{"a", "strong"}, {"b", "strong"}, {"c", "developing"},
	} {
		observations = append(observations, progression.Observation{
			ID: reading.competency, CompetencyID: reading.competency,
			Status: "assessed", Band: reading.band, ObservedAt: at.Add(time.Duration(index) * time.Hour),
		})
	}
	return observations
}

var historyBands = []string{"developing", "solid", "strong"}

func practiceSession() interview.Session {
	return interview.Session{Mode: "practice", CandidateID: "00000000-0000-7000-8000-0000000000c1"}
}

func TestCompositionOrdersByHistoryWhenTheCandidateAllowsIt(t *testing.T) {
	history := &fakeComposingHistory{enabled: true, observations: weakAtTheEnd()}
	order := orderFromHistory(context.Background(), history, practiceSession(),
		[]string{"a", "b", "c"}, historyBands).Order
	if order[0] != "c" {
		t.Fatalf("the weakest competency should come first when history may be used, got %v", order)
	}
}

// The switch was stored and honoured by nothing. This is the test that it is
// honoured by the one reader that shapes an interview.
func TestCompositionIgnoresHistoryWhenTheCandidateTurnedItOff(t *testing.T) {
	history := &fakeComposingHistory{enabled: false, observations: weakAtTheEnd()}
	order := orderFromHistory(context.Background(), history, practiceSession(),
		[]string{"a", "b", "c"}, historyBands).Order
	if !reflect.DeepEqual(order, []string{"a", "b", "c"}) {
		t.Fatalf("with personalisation off the plan's own order should stand, got %v", order)
	}
	if history.historyReads != 0 {
		t.Fatal("the history was read after the candidate said not to use it")
	}
}

func TestAnUnreadableSwitchIsTreatedAsOff(t *testing.T) {
	history := &fakeComposingHistory{switchErr: errors.New("down"), observations: weakAtTheEnd()}
	order := orderFromHistory(context.Background(), history, practiceSession(),
		[]string{"a", "b", "c"}, historyBands).Order
	if !reflect.DeepEqual(order, []string{"a", "b", "c"}) || history.historyReads != 0 {
		t.Fatalf("an unknown answer about consent must not be read as yes, got %v", order)
	}
}

func TestAnUnreadableHistoryLeavesThePlansOrder(t *testing.T) {
	history := &fakeComposingHistory{enabled: true, historyErr: errors.New("down")}
	order := orderFromHistory(context.Background(), history, practiceSession(),
		[]string{"a", "b", "c"}, historyBands).Order
	if !reflect.DeepEqual(order, []string{"a", "b", "c"}) {
		t.Fatalf("a failed read should cost the order, not the session, got %v", order)
	}
}
