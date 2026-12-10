//go:build integration

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
)

// A person reaching their own data through the server main builds.
//
// Every own-data capability in the catalogue is an owner capability: the
// policy allows it only when the request names an owner and the owner is the
// subject. identity.Authorize used to name none, so a route that authorized by
// one of these refused everybody: a person asking for a copy of their data, or
// for an accommodation, was told 403. The handler tests could not see it,
// because their identity is a stub that answers whatever the test says, and
// nothing drove these routes through the server main builds until this.

func TestASignedInCandidateReachesTheirOwnDataRoutes(t *testing.T) {
	handler, err := buildHandler(config.Config{Profile: config.ProfileScreening}, usagePool, nil, nil, nil)
	if err != nil {
		t.Fatalf("building the server: %v", err)
	}
	_, session := signedIn(t, wiredIdentity())

	for _, path := range []string{
		// Resolved by session alone: the control.
		"/api/v1/me/profile",
		// Authorized by privacy.request_own.
		"/api/v1/me/data-requests",
		// Authorized by session.participate.
		"/api/v1/screening/accommodations?campaignId=00000000-0000-7000-8000-0000000000aa",
	} {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.AddCookie(&http.Cookie{Name: api.SessionCookieName, Value: session.SessionToken})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code == http.StatusForbidden || response.Code == http.StatusUnauthorized {
				t.Fatalf("GET %s answered %d for the person whose data it is: %s",
					path, response.Code, response.Body.String())
			}
		})
	}
}
