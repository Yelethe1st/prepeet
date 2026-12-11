//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
)

// PRO-01's middle box, end to end on the server: the accessibility choices a
// practice candidate confirms on the prepare screen are recorded on their
// session and reach the interviewer's pacing, through the same mapping a
// granted screening accommodation takes. Before this, "extra thinking time"
// on a practice session was a switch that changed nothing the interviewer
// did.

func TestPracticeChoicesReachTheInterviewersPacing(t *testing.T) {
	planDigest := publishPlan(t, "2.91.0")
	catalogueDigest := publishCatalogue(t, "9.91.0", "Senior Backend Engineer")

	ctx := context.Background()
	session := briefSession(t, "practice", []map[string]string{
		{"artifact_type": "plan", "digest": planDigest},
		{"artifact_type": "catalogue", "digest": catalogueDigest},
	})

	registry := content.NewStore(usagePool)
	adapterOf := func() interviewAdapter {
		store := interview.NewStore(usagePool)
		return interviewAdapter{
			rollout:  drivingRollout(),
			sessions: store, events: interview.NewEvents(store), registry: registry,
			catalogue: catalog.NewService(wiring.NewRegistry(registry)),
		}
	}

	// Nothing chosen: the unadjusted interview.
	before, err := adapterOf().ControllerContext(ctx, session.ID, agentCandidate)
	if err != nil {
		t.Fatalf("projecting: %v", err)
	}
	if pacing, _ := before["pacing"].(map[string]any); pacing["accommodation_factor"] != float64(1) {
		t.Fatalf("pacing before any choice = %v, want factor 1", pacing)
	}

	if err := adapterOf().recordAdjustments(ctx, agentCandidate, session.ID,
		&api.SessionAdjustments{Captions: true, PushToTalk: true, ExtraTime: true}); err != nil {
		t.Fatalf("recording: %v", err)
	}

	// Two adapters, which is what a restart looks like from the database's
	// side: the policy is resolved from the session row each time.
	for range 2 {
		document, err := adapterOf().ControllerContext(ctx, session.ID, agentCandidate)
		if err != nil {
			t.Fatalf("projecting: %v", err)
		}
		pacing, _ := document["pacing"].(map[string]any)
		if pacing["accommodation_factor"] != interview.ExtraTimeFactor {
			t.Fatalf("pacing factor = %v, want %v from extra time", pacing["accommodation_factor"], interview.ExtraTimeFactor)
		}
		bargeIn, _ := document["barge_in"].(map[string]any)
		if bargeIn["mode"] != string(interview.BargeInDisabled) || bargeIn["from_accommodation"] != true {
			t.Fatalf("barge_in = %v, want automatic interruption off for push-to-talk", bargeIn)
		}
		speech, _ := document["speech"].(map[string]any)
		if speech["rate"] != interview.CaptionsRate || speech["from_accommodation"] != true {
			t.Fatalf("speech = %v, want the captions rate", speech)
		}
	}
}

func TestPracticeChoicesComeBackWithTheSession(t *testing.T) {
	// The live screen opens with what the prepare screen chose because the
	// session says so, which also survives a refresh of the live page.
	ctx := context.Background()
	session := briefSession(t, "practice", nil)
	adapter := interviewAdapter{sessions: interview.NewStore(usagePool)}

	if err := adapter.recordAdjustments(ctx, agentCandidate, session.ID,
		&api.SessionAdjustments{ExtraTime: true}); err != nil {
		t.Fatalf("recording: %v", err)
	}
	view, err := adapter.GetPractice(ctx, agentCandidate, session.ID)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	want := api.SessionAdjustments{ExtraTime: true}
	if view.Adjustments == nil || *view.Adjustments != want {
		t.Fatalf("adjustments = %+v, want %+v", view.Adjustments, want)
	}

	// Somebody else's session is not theirs to adjust, and is not
	// confirmed to exist.
	stranger := "00000000-0000-7000-8000-00000000dead"
	if err := adapter.recordAdjustments(ctx, stranger, session.ID,
		&api.SessionAdjustments{ExtraTime: false}); err != api.ErrSessionMissing {
		t.Fatalf("a stranger's record = %v, want ErrSessionMissing", err)
	}

	// No choices sent records nothing and refuses nothing.
	if err := adapter.recordAdjustments(ctx, agentCandidate, session.ID, nil); err != nil {
		t.Fatalf("a start without choices = %v", err)
	}
}
