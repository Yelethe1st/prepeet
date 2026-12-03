package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
)

// SEC-07's surface: a person files a request about their own data and reads
// where each stands. The requester is the session, never the body.

type stubDataRequests struct {
	requests []api.DataRequestView
	filed    api.DataRequestView
	export   api.DataExportView
	err      error

	sawRequest string

	sawUser, sawKind, sawDetail string
}

func (s *stubDataRequests) FileDataRequest(_ context.Context, userID, kind, detail string) (api.DataRequestView, error) {
	s.sawUser, s.sawKind, s.sawDetail = userID, kind, detail
	return s.filed, s.err
}

func (s *stubDataRequests) DownloadDataExport(_ context.Context, userID, requestID string) (api.DataExportView, error) {
	s.sawUser, s.sawRequest = userID, requestID
	return s.export, s.err
}

func (s *stubDataRequests) MyDataRequests(_ context.Context, userID string) ([]api.DataRequestView, error) {
	s.sawUser = userID
	return s.requests, s.err
}

const dataRequestUser = "00000000-0000-7000-8000-0000000000f9"

func serveDataRequests(t *testing.T, stub *stubDataRequests) http.Handler {
	t.Helper()
	return serveInterviews(t, &fakeInterviews{}, func(config *api.ServerConfig) {
		config.DataRequests = stub
		config.Identity = &fakeIdentity{
			principal: api.Principal{UserID: dataRequestUser},
			allowed:   []authz.Capability{authz.PrivacyRequestOwn},
		}
	})
}

func TestAFiledRequestIsTheCallersAndComesBackReceived(t *testing.T) {
	received := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	stub := &stubDataRequests{filed: api.DataRequestView{
		ID: "00000000-0000-7000-8000-0000000000d1", Kind: "correction", Detail: "My surname is Okafor.",
		State: "received", ReceivedAt: received, DueAt: received.Add(30 * 24 * time.Hour),
		Owner: "Prepeet privacy and data governance",
	}}
	response := doJSON(t, serveDataRequests(t, stub), http.MethodPost, "/api/v1/me/data-requests",
		`{"kind":"correction","detail":"My surname is Okafor."}`, sessionCookie())
	if response.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if stub.sawUser != dataRequestUser || stub.sawKind != "correction" || stub.sawDetail != "My surname is Okafor." {
		t.Fatalf("the port saw %q %q %q", stub.sawUser, stub.sawKind, stub.sawDetail)
	}
	var body map[string]any
	decodeInto(t, response, &body)
	if body["state"] != "received" || body["detail"] != "My surname is Okafor." ||
		body["owner"] != "Prepeet privacy and data governance" || body["due_at"] != "2027-01-01T10:00:00Z" {
		t.Fatalf("body = %v", body)
	}
	if events, ok := body["events"].([]any); !ok || len(events) != 0 {
		t.Fatalf("events = %v, want an empty list", body["events"])
	}
}

func TestTheCallersRequestsComeBackWithTheirProgress(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	stub := &stubDataRequests{requests: []api.DataRequestView{{
		ID: "00000000-0000-7000-8000-0000000000d2", Kind: "export", State: "partly_completed",
		ReceivedAt: at, DueAt: at.Add(time.Hour),
		Events: []api.DataRequestEventView{
			{State: "in_progress", Note: "Started.", RecordedAt: at},
			{State: "partly_completed", Note: "The hiring record is kept.", Evidence: "EXP-1042", RecordedAt: at},
		},
	}}}
	response := doJSON(t, serveDataRequests(t, stub), http.MethodGet, "/api/v1/me/data-requests", "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	var body struct {
		Requests []struct {
			State  string  `json:"state"`
			Detail *string `json:"detail"`
			Events []struct {
				State    string  `json:"state"`
				Note     string  `json:"note"`
				Evidence *string `json:"evidence"`
			} `json:"events"`
		} `json:"requests"`
	}
	decodeInto(t, response, &body)
	if len(body.Requests) != 1 || body.Requests[0].State != "partly_completed" || body.Requests[0].Detail != nil {
		t.Fatalf("requests = %+v", body.Requests)
	}
	events := body.Requests[0].Events
	if len(events) != 2 || events[0].Evidence != nil || events[1].Evidence == nil || *events[1].Evidence != "EXP-1042" {
		t.Fatalf("events = %+v", events)
	}
	if stub.sawUser != dataRequestUser {
		t.Fatalf("read for %q", stub.sawUser)
	}
}

func TestARequestThatCannotBeActedOnSaysWhy(t *testing.T) {
	stub := &stubDataRequests{err: api.Invalid("detail", "DETAIL_REQUIRED", "Say what is wrong.")}
	response := doJSON(t, serveDataRequests(t, stub), http.MethodPost, "/api/v1/me/data-requests",
		`{"kind":"correction"}`, sessionCookie())
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
}

func TestDataRequestsNeedASessionAndTheCapability(t *testing.T) {
	response := doJSON(t, serveDataRequests(t, &stubDataRequests{}), http.MethodGet, "/api/v1/me/data-requests", "")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("no session: %d", response.Code)
	}
	handler := serveInterviews(t, &fakeInterviews{}, func(config *api.ServerConfig) {
		config.DataRequests = &stubDataRequests{}
		config.Identity = &fakeIdentity{
			principal: api.Principal{UserID: dataRequestUser},
			allowed:   []authz.Capability{authz.InvitationManage},
		}
	})
	if response := doJSON(t, handler, http.MethodGet, "/api/v1/me/data-requests", "", sessionCookie()); response.Code != http.StatusForbidden {
		t.Fatalf("without the capability: %d", response.Code)
	}
}

const exportPath = "/api/v1/me/data-requests/00000000-0000-7000-8000-0000000000d2/export"

func TestAnAnsweredExportRequestCarriesItsCopy(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	stub := &stubDataRequests{requests: []api.DataRequestView{{
		ID: "00000000-0000-7000-8000-0000000000d2", Kind: "export", State: "completed",
		ReceivedAt: at, DueAt: at.Add(time.Hour),
		Export: &api.DataExportCopyView{
			Digest: "sha256:" + strings.Repeat("c", 64), ByteSize: 2048,
			CreatedAt: at, ExpiresAt: at.Add(7 * 24 * time.Hour),
		},
	}}}
	response := doJSON(t, serveDataRequests(t, stub), http.MethodGet, "/api/v1/me/data-requests", "", sessionCookie())
	var body struct {
		Requests []struct {
			Export *struct {
				Digest   string `json:"digest"`
				ByteSize int    `json:"byte_size"`
				Purged   bool   `json:"purged"`
			} `json:"export"`
		} `json:"requests"`
	}
	decodeInto(t, response, &body)
	if body.Requests[0].Export == nil || body.Requests[0].Export.ByteSize != 2048 || body.Requests[0].Export.Purged {
		t.Fatalf("export = %+v", body.Requests[0].Export)
	}
}

func TestTheCopyIsDownloadedAsItsExactContent(t *testing.T) {
	content := `{"format":"prepeet-data-export/1"}`
	stub := &stubDataRequests{export: api.DataExportView{
		Format: "prepeet-data-export/1", Digest: "sha256:" + strings.Repeat("d", 64),
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour), Content: []byte(content),
	}}
	response := doJSON(t, serveDataRequests(t, stub), http.MethodGet, exportPath, "", sessionCookie())
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body)
	}
	if stub.sawUser != dataRequestUser || stub.sawRequest != "00000000-0000-7000-8000-0000000000d2" {
		t.Fatalf("read for %q, request %q", stub.sawUser, stub.sawRequest)
	}
	var body map[string]any
	decodeInto(t, response, &body)
	if body["content"] != content || body["format"] != "prepeet-data-export/1" {
		t.Fatalf("body = %v", body)
	}
}

func TestAnExportThatCannotBeFetchedSaysWhy(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrDataExportMissing, http.StatusNotFound, "NOT_FOUND"},
		{api.ErrDataExportExpired, http.StatusGone, "EXPORT_EXPIRED"},
	}
	for _, c := range cases {
		response := doJSON(t, serveDataRequests(t, &stubDataRequests{err: c.err}), http.MethodGet, exportPath, "", sessionCookie())
		if response.Code != c.status {
			t.Errorf("%v answered %d, want %d", c.err, response.Code, c.status)
			continue
		}
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		decodeInto(t, response, &body)
		if body.Error.Code != c.code {
			t.Errorf("code = %q, want %q", body.Error.Code, c.code)
		}
	}
}
