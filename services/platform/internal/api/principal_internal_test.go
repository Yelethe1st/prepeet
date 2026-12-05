package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

/*
The caller is resolved once, before any handler runs (ADR-0028).

A handler that forgot to check who was calling used to be a quiet hole: it
served whoever asked. These pin the middleware that makes forgetting
impossible, by refusing at the operation's declared level before the handler
is reached.
*/

// lookupOnly is an Identity that can only look sessions up. Any other call
// panics through the nil embedded interface, which is the point: the
// middleware must not reach for anything else.
type lookupOnly struct {
	Identity
	principal Principal
	err       error
	lookups   []string
}

func (l *lookupOnly) Lookup(_ context.Context, token string) (Principal, error) {
	l.lookups = append(l.lookups, token)
	return l.principal, l.err
}

// serve runs one operation through the middleware with the given
// credentials and reports whether the handler ran, what it saw, and what was
// answered.
type served struct {
	reached  bool
	seen     Principal
	resolved bool
	response any
}

func serve(t *testing.T, identity Identity, declarations map[string]string, serviceToken, operation string, creds credentials) served {
	t.Helper()
	var out served
	handler := func(ctx context.Context, _ http.ResponseWriter, _ *http.Request, _ any) (any, error) {
		out.reached = true
		out.seen, out.resolved = principalFrom(ctx)
		return "handled", nil
	}
	auth := &authentication{identity: identity}
	wrapped := requireCaller(auth, declarations, serviceToken)(handler, operation)

	ctx := context.WithValue(context.Background(), credentialsKey, creds)
	response, err := wrapped(ctx, httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), nil)
	if err != nil {
		t.Fatalf("the middleware returned an error rather than a response: %v", err)
	}
	out.response = response
	return out
}

func refusedWith(t *testing.T, response any, status int) {
	t.Helper()
	refusal, ok := response.(failure)
	if !ok {
		t.Fatalf("answered %#v, want a refusal", response)
	}
	if refusal.status != status {
		t.Errorf("refused with %d, want %d", refusal.status, status)
	}
}

var declarations = map[string]string{
	"readPublic":    publicOperation,
	"readMine":      authenticatedOperation,
	"manageMembers": "tenant.member_manage",
	"writeTimeline": serviceOperation,
}

func TestASessionOperationWithNoSessionIsRefusedBeforeTheHandler(t *testing.T) {
	t.Parallel()

	identity := &lookupOnly{}
	for _, operation := range []string{"readMine", "manageMembers"} {
		got := serve(t, identity, declarations, "", operation, credentials{})
		if got.reached {
			t.Errorf("%s reached its handler with no session", operation)
		}
		refusedWith(t, got.response, http.StatusUnauthorized)
	}
	if len(identity.lookups) != 0 {
		t.Errorf("an absent session was looked up %d times; a missing cookie needs no database round trip", len(identity.lookups))
	}
}

func TestASessionTheIdentityRejectsIsRefusedBeforeTheHandler(t *testing.T) {
	t.Parallel()

	identity := &lookupOnly{err: ErrSessionRejected}
	got := serve(t, identity, declarations, "", "readMine", credentials{session: "expired"})
	if got.reached {
		t.Error("a rejected session reached the handler")
	}
	refusedWith(t, got.response, http.StatusUnauthorized)
}

func TestAValidSessionReachesTheHandlerWithItsPrincipal(t *testing.T) {
	t.Parallel()

	identity := &lookupOnly{principal: Principal{UserID: "user-1"}}
	got := serve(t, identity, declarations, "", "manageMembers", credentials{session: "good"})
	if !got.reached {
		t.Fatalf("a valid session was refused: %#v", got.response)
	}
	if !got.resolved || got.seen.UserID != "user-1" {
		t.Errorf("the handler saw %+v (resolved %v), want the looked-up principal", got.seen, got.resolved)
	}
	if len(identity.lookups) != 1 {
		t.Errorf("looked up %d times, want once", len(identity.lookups))
	}
}

func TestAPublicOperationIsServedWithoutAnyLookup(t *testing.T) {
	t.Parallel()

	identity := &lookupOnly{err: errors.New("must not be called")}
	got := serve(t, identity, declarations, "", "readPublic", credentials{session: "anything"})
	if !got.reached {
		t.Error("a public operation was refused")
	}
	if len(identity.lookups) != 0 {
		t.Error("a public operation looked the session up")
	}
}

func TestAServiceOperationNeedsTheServiceTokenExactly(t *testing.T) {
	t.Parallel()

	identity := &lookupOnly{}
	for name, tc := range map[string]struct {
		configured, presented string
		served                bool
	}{
		"the right token":                {"secret", "secret", true},
		"no token":                       {"secret", "", false},
		"the wrong token":                {"secret", "guess", false},
		"no token configured, none sent": {"", "", false},
		"no token configured, one sent":  {"", "secret", false},
	} {
		got := serve(t, identity, declarations, tc.configured, "writeTimeline", credentials{bearer: tc.presented})
		if got.reached != tc.served {
			t.Errorf("%s: reached the handler %v, want %v", name, got.reached, tc.served)
		}
		if !tc.served {
			refusedWith(t, got.response, http.StatusUnauthorized)
		}
	}
	if len(identity.lookups) != 0 {
		t.Error("a service operation looked a session up")
	}
}

func TestAServiceOperationDoesNotAcceptASession(t *testing.T) {
	t.Parallel()

	got := serve(t, &lookupOnly{principal: Principal{UserID: "user-1"}}, declarations, "secret", "writeTimeline",
		credentials{session: "good"})
	if got.reached {
		t.Error("a person's session reached an internal operation")
	}
}

func TestSignedInUsesThePrincipalTheMiddlewareResolved(t *testing.T) {
	t.Parallel()

	identity := &lookupOnly{err: errors.New("signedIn looked the session up a second time")}
	auth := &authentication{identity: identity}
	ctx := withPrincipal(context.Background(), Principal{UserID: "user-1"})

	principal, refusal := auth.signedIn(ctx)
	if refusal != nil {
		t.Fatalf("refused: %+v", *refusal)
	}
	if principal.UserID != "user-1" || len(identity.lookups) != 0 {
		t.Errorf("got %+v after %d lookups, want the resolved principal and none", principal, len(identity.lookups))
	}
}

func TestDeclarationsAreReadForEveryOperationIncludingTheReservedWords(t *testing.T) {
	t.Parallel()

	operation := func(id, declared string) *openapi3.Operation {
		return &openapi3.Operation{OperationID: id, Extensions: map[string]any{capabilityExtension: declared}}
	}
	paths := openapi3.NewPaths()
	paths.Set("/a", &openapi3.PathItem{Get: operation("readPublic", publicOperation)})
	paths.Set("/b", &openapi3.PathItem{Get: operation("writeTimeline", serviceOperation)})
	paths.Set("/c", &openapi3.PathItem{Get: operation("manageMembers", "tenant.member_manage")})

	got, err := declarationsIn(&openapi3.T{Paths: paths})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"readPublic": publicOperation, "writeTimeline": serviceOperation, "manageMembers": "tenant.member_manage",
	} {
		if got[id] != want {
			t.Errorf("%s declared %q, want %q", id, got[id], want)
		}
	}
}

func TestAnUndeclaredOperationIsRefusedRatherThanServed(t *testing.T) {
	t.Parallel()

	// capabilitiesIn refuses to start when an operation declares nothing, so
	// this cannot happen with the real contract. If it ever did, serving it
	// would be the unsafe answer.
	got := serve(t, &lookupOnly{}, declarations, "", "neverDeclared", credentials{session: "good"})
	if got.reached {
		t.Error("an operation with no declaration was served")
	}
}

func TestTheReadAuditNamesTheResolvedCallerWithoutAnotherLookup(t *testing.T) {
	t.Parallel()

	identity := &lookupOnly{err: errors.New("the audit looked the session up again")}
	ctx := withPrincipal(context.Background(), Principal{UserID: "user-1", ActiveTenantID: "tenant-1"})

	actor, tenant, resolved := readerFrom(ctx, identity)
	if !resolved || actor != "user-1" || tenant != "tenant-1" {
		t.Errorf("named %q in %q (resolved %v), want the resolved caller", actor, tenant, resolved)
	}
	if len(identity.lookups) != 0 {
		t.Errorf("looked the session up %d times, want none", len(identity.lookups))
	}
}
