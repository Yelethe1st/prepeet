//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
)

// A running interview's brief does not move when the profile does.
//
// Practice grounding read the candidate's facts from their live profile on
// every projection. An edit made mid-interview, or a document reviewed in
// another tab, changed what the interviewer was told about them between one
// question and the next, and the record of the interview could no longer say
// what the interviewer had been working from. The facts are now pinned the
// first time the interview reads them and read from the pin after that.

// changingFacts is a profile whose facts can be edited between reads.
type changingFacts struct {
	facts []candidate.EffectiveFact
	reads int
}

func (c *changingFacts) EffectiveFacts(context.Context, string) ([]candidate.EffectiveFact, error) {
	c.reads++
	return c.facts, nil
}

func fact(kind, value string) candidate.EffectiveFact {
	raw, _ := json.Marshal(value)
	return candidate.EffectiveFact{Kind: kind, Value: raw}
}

func groundedFacts(t *testing.T, adapter interviewAdapter, sessionID string) []any {
	t.Helper()
	document, err := adapter.ControllerContext(context.Background(), sessionID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	grounding, ok := document["grounding"].(map[string]any)
	if !ok {
		t.Fatalf("no grounding in the projection: %v", document["grounding"])
	}
	facts, _ := grounding["may_ask_about"].([]any)
	return facts
}

func TestAProfileEditDoesNotChangeARunningInterviewsBrief(t *testing.T) {
	session, _ := liveSession(t, "practice")
	profile := &changingFacts{facts: []candidate.EffectiveFact{
		fact("role", "Led the payments migration at Acme"),
	}}
	adapter := controllerAdapter()
	adapter.candidates = profile

	first := groundedFacts(t, adapter, session.ID)
	if len(first) != 1 {
		t.Fatalf("the first read should ground the interview in the profile, got %v", first)
	}

	profile.facts = []candidate.EffectiveFact{
		fact("role", "Something the candidate wrote after the interview began"),
		fact("skill", "A skill added mid-interview"),
	}
	second := groundedFacts(t, adapter, session.ID)

	firstJSON, _ := json.Marshal(first)
	secondJSON, _ := json.Marshal(second)
	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("the brief moved with the profile:\nbefore %s\nafter  %s", firstJSON, secondJSON)
	}
	if profile.reads != 1 {
		t.Fatalf("the live profile was read %d times; once pinned it is not read again", profile.reads)
	}
}

func TestTwoWorkersPinningAtOnceAgreeOnOneBrief(t *testing.T) {
	// A restarted worker and the one it replaced can both be the first to
	// read. Whichever pins first is the brief, and the other reads it back
	// rather than writing its own.
	session, _ := liveSession(t, "practice")

	early := controllerAdapter()
	early.candidates = &changingFacts{facts: []candidate.EffectiveFact{fact("role", "First reading")}}
	late := controllerAdapter()
	late.candidates = &changingFacts{facts: []candidate.EffectiveFact{fact("role", "Second reading")}}

	a := groundedFacts(t, early, session.ID)
	b := groundedFacts(t, late, session.ID)

	aJSON, _ := json.Marshal(a)
	bJSON, _ := json.Marshal(b)
	if string(aJSON) != string(bJSON) {
		t.Fatalf("two workers disagree about the brief:\n%s\n%s", aJSON, bJSON)
	}
}

func TestASessionWithNoFactsIsPinnedAsHavingNone(t *testing.T) {
	// An empty profile at the start is the brief too. Facts uploaded during
	// the interview must not appear in it either.
	session, _ := liveSession(t, "practice")
	profile := &changingFacts{}
	adapter := controllerAdapter()
	adapter.candidates = profile

	if facts := groundedFacts(t, adapter, session.ID); len(facts) != 0 {
		t.Fatalf("facts from nowhere: %v", facts)
	}
	profile.facts = []candidate.EffectiveFact{fact("role", "Uploaded mid-interview")}
	if facts := groundedFacts(t, adapter, session.ID); len(facts) != 0 {
		t.Fatalf("facts uploaded mid-interview reached the brief: %v", facts)
	}
}
