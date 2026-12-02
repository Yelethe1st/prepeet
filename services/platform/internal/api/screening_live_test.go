package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
)

// The screening live room's routes. They are the practice protocol on their
// own paths, so the practice surface never acts on a screening session
// (IAM-06): each must reach the screening port, never the practice one, with
// the caller as the session cookie says, and keep every refusal's code.

const (
	liveCandidate = "00000000-0000-7000-8000-0000000000f9"
	liveSession   = "00000000-0000-7000-8000-0000000000e1"
	livePrefix    = "/api/v1/screening/sessions/" + liveSession
)

func serveScreeningLive(t *testing.T, interviews *fakeInterviews) http.Handler {
	t.Helper()
	return serveInterviews(t, interviews, func(config *api.ServerConfig) {
		config.Identity = &fakeIdentity{
			principal: api.Principal{UserID: liveCandidate},
			allowed:   []authz.Capability{authz.SessionParticipate},
		}
	})
}

func TestScreeningStartReachesTheScreeningPortAndAnswersTheGrant(t *testing.T) {
	interviews := &fakeInterviews{started: api.StartedInterview{
		Realtime: api.RoomGrantView{URL: "wss://rtc.local", Room: liveSession, Token: "tok-s",
			ExpiresAt: time.Date(2026, 12, 2, 12, 2, 0, 0, time.UTC)},
		Timing: api.TimingPolicyView{PolicyVersion: 2, ReconnectGraceSeconds: 90, MaxOverrunSeconds: 120},
	}}
	response := doJSON(t, serveScreeningLive(t, interviews), http.MethodPost, livePrefix+"/start", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if len(interviews.users) != 1 || interviews.users[0] != "screening-start:"+liveCandidate+":"+liveSession {
		t.Fatalf("the ports saw %v", interviews.users)
	}
	var body map[string]any
	decodeInto(t, response, &body)
	if _, present := body["session"]; present {
		t.Fatalf("a practice-shaped session rode the screening answer: %v", body)
	}
	realtime := body["realtime"].(map[string]any)
	timing := body["timing"].(map[string]any)
	if realtime["token"] != "tok-s" || timing["reconnect_grace_seconds"] != float64(90) {
		t.Fatalf("body = %v", body)
	}
}

func TestScreeningResumeAnswersTheRecoveryCursor(t *testing.T) {
	interviews := &fakeInterviews{resumed: api.ResumedInterview{
		Session:  api.InterviewSession{ConnectionEpoch: 2},
		Realtime: api.RoomGrantView{Token: "tok-r", Room: liveSession, ExpiresAt: time.Now()},
		Recovery: api.RecoveryView{PreviousEpoch: 1, AcceptedSequence: 4, Missing: [][2]int{{2, 3}}},
	}}
	response := doJSON(t, serveScreeningLive(t, interviews), http.MethodPost, livePrefix+"/resume", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		ConnectionEpoch int `json:"connection_epoch"`
		Recovery        struct {
			PreviousEpoch    int `json:"previous_epoch"`
			AcceptedSequence int `json:"accepted_sequence"`
			Missing          []struct {
				From int `json:"from"`
				To   int `json:"to"`
			} `json:"missing"`
		} `json:"recovery"`
	}
	decodeInto(t, response, &body)
	// The epoch the new connection speaks; without it the browser would be
	// guessing, and a wrong guess is a batch refused as stale.
	if body.ConnectionEpoch != 2 {
		t.Fatalf("connection_epoch = %d, want 2", body.ConnectionEpoch)
	}
	if body.Recovery.PreviousEpoch != 1 || body.Recovery.AcceptedSequence != 4 ||
		len(body.Recovery.Missing) != 1 || body.Recovery.Missing[0].From != 2 {
		t.Fatalf("recovery = %+v", body.Recovery)
	}
	if interviews.users[0] != "screening-resume:"+liveCandidate+":"+liveSession {
		t.Fatalf("the ports saw %v", interviews.users)
	}
}

func TestScreeningEventsRoundTrip(t *testing.T) {
	interviews := &fakeInterviews{
		ack: api.ControlAck{Epoch: 1, Accepted: 4},
		replayed: []api.ControlEventOut{{
			EventID: "00000000-0000-7000-8000-0000000000ee", Epoch: 1, Sequence: 4,
			Type: "transcript.segment.final", Payload: json.RawMessage(`{"text":"hi"}`),
			OccurredAt: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC),
		}},
	}
	handler := serveScreeningLive(t, interviews)

	response := doJSON(t, handler, http.MethodPost, livePrefix+"/events",
		`{"connection_epoch":1,"events":[{"event_id":"00000000-0000-7000-8000-0000000000ee","sequence":4,"type":"transcript.segment.final","payload":{"text":"hi"},"occurred_at":"2026-12-02T12:00:00Z"}]}`,
		sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("ingest status %d: %s", response.Code, response.Body)
	}
	if interviews.epoch != 1 || len(interviews.ingested) != 1 || interviews.ingested[0].Sequence != 4 {
		t.Fatalf("ingested epoch %d, %+v", interviews.epoch, interviews.ingested)
	}

	response = doJSON(t, handler, http.MethodGet, livePrefix+"/events?after_epoch=1&after_sequence=3", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("replay status %d: %s", response.Code, response.Body)
	}
	var list struct {
		Events []struct {
			Sequence int            `json:"sequence"`
			Payload  map[string]any `json:"payload"`
		} `json:"events"`
	}
	decodeInto(t, response, &list)
	if len(list.Events) != 1 || list.Events[0].Payload["text"] != "hi" {
		t.Fatalf("replayed %+v", list.Events)
	}
	want := []string{
		"screening-ingest:" + liveCandidate + ":" + liveSession,
		"screening-replay:" + liveCandidate + ":" + liveSession + ":1:3",
	}
	if len(interviews.users) != 2 || interviews.users[0] != want[0] || interviews.users[1] != want[1] {
		t.Fatalf("the ports saw %v, want %v", interviews.users, want)
	}
}

func TestAnEmptyScreeningReplayIsAnEmptyListNotNull(t *testing.T) {
	response := doJSON(t, serveScreeningLive(t, &fakeInterviews{}), http.MethodGet, livePrefix+"/events", "", sessionCookie())
	var list map[string]any
	decodeInto(t, response, &list)
	if events, ok := list["events"].([]any); !ok || len(events) != 0 {
		t.Fatalf("events = %v", list["events"])
	}
}

func TestScreeningCompleteSealsAtTheGivenCursor(t *testing.T) {
	interviews := &fakeInterviews{receipt: api.CompletionReceiptView{
		SessionID: liveSession, State: "finalizing", SealedEpoch: 2, SealedSequence: 9,
		SealedAt: time.Date(2026, 12, 2, 12, 40, 0, 0, time.UTC),
	}}
	response := doJSON(t, serveScreeningLive(t, interviews), http.MethodPost, livePrefix+"/complete",
		`{"connection_epoch":2,"final_sequence":9}`, sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if interviews.users[0] != "screening-complete:"+liveCandidate+":"+liveSession+":2:9" {
		t.Fatalf("the ports saw %v", interviews.users)
	}
}

func TestEachScreeningLiveRefusalKeepsItsStatus(t *testing.T) {
	cases := []struct {
		method, path, body string
		err                error
		status             int
		code               string
	}{
		{http.MethodPost, "/start", "", &api.StartRefusedError{Code: "QUOTA_EXHAUSTED", Message: "m"}, http.StatusConflict, "QUOTA_EXHAUSTED"},
		{http.MethodPost, "/resume", "", &api.StartRefusedError{Code: "GRACE_EXPIRED", Message: "m"}, http.StatusConflict, "GRACE_EXPIRED"},
		{http.MethodPost, "/events", `{"connection_epoch":1,"events":[]}`, &api.StartRefusedError{Code: "EPOCH_STALE", Message: "m"}, http.StatusConflict, "EPOCH_STALE"},
		{http.MethodPost, "/complete", `{"connection_epoch":1,"final_sequence":1}`, &api.StartRefusedError{Code: "SEAL_CONFLICT", Message: "m"}, http.StatusConflict, "SEAL_CONFLICT"},
		// Somebody else's session, or a practice one, is not found.
		{http.MethodGet, "/events", "", api.ErrSessionMissing, http.StatusNotFound, "NOT_FOUND"},
	}
	for _, c := range cases {
		response := doJSON(t, serveScreeningLive(t, &fakeInterviews{err: c.err}), c.method, livePrefix+c.path, c.body, sessionCookie())
		if response.Code != c.status {
			t.Errorf("%s %s answered %d, want %d", c.method, c.path, response.Code, c.status)
			continue
		}
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		decodeInto(t, response, &body)
		if body.Error.Code != c.code {
			t.Errorf("%s %s code = %q, want %q", c.method, c.path, body.Error.Code, c.code)
		}
	}
}

func TestTheScreeningLiveRoutesNeedASession(t *testing.T) {
	for _, path := range []string{"/start", "/resume", "/complete"} {
		response := doJSON(t, serveScreeningLive(t, &fakeInterviews{}), http.MethodPost, livePrefix+path, `{"connection_epoch":1,"final_sequence":1}`)
		if response.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session answered %d", path, response.Code)
		}
	}
}

func TestScreeningStartChecksTheCapability(t *testing.T) {
	// Unlike the practice routes, which only look the session up, the
	// screening routes ask authorization for the operation's capability.
	interviews := &fakeInterviews{}
	handler := serveInterviews(t, interviews, func(config *api.ServerConfig) {
		config.Identity = &fakeIdentity{
			principal: api.Principal{UserID: liveCandidate},
			allowed:   []authz.Capability{authz.InvitationManage},
		}
	})
	response := doJSON(t, handler, http.MethodPost, livePrefix+"/start", "", sessionCookie())
	if response.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", response.Code)
	}
	if len(interviews.users) != 0 {
		t.Fatalf("a refused caller reached the port: %v", interviews.users)
	}
}
