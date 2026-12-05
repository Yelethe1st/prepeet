package api

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// Who is calling, resolved once per request before any handler runs
// (ADR-0028).
//
// T-07 put the session lookup in one place, but each handler still had to
// call it, and a handler that forgot served whoever asked. Nothing made the
// omission visible. This middleware makes it impossible: every operation is
// refused at the level the contract declares for it before its handler is
// reached, so a forgotten check costs nothing worse than a redundant one.
//
// The declaration is x-prepeet-capability, which every operation must carry
// (capabilitiesIn refuses to start otherwise), and which a test holds in
// agreement with the operation's OpenAPI security requirement
// (contract_security_internal_test.go). So a new endpoint is protected by
// declaring it, not by remembering a call.
//
// Capability checks stay in the handlers. Which capability applies can depend
// on the campaign or session being touched, which only the handler knows.
// Those handlers still call identity.Authorize, which looks the session up
// again: one extra indexed read on capability operations, paid for the
// guarantee that no operation is served to an unresolved caller.

// principalContextKey carries the resolved caller to the handler.
type principalContextKey struct{}

// withPrincipal records the caller the middleware resolved.
func withPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, principal)
}

// principalFrom answers the caller the middleware resolved, if it resolved
// one. Public and service operations resolve no person.
func principalFrom(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalContextKey{}).(Principal)
	return principal, ok
}

// requireCaller refuses every operation at the level its declaration names:
//
//   - public: served as it is, with no lookup;
//   - service: the deployment's service token, compared in constant time, and
//     never a person's session; refused outright when no token is configured,
//     because then no internal surface exists;
//   - authenticated, or a named capability: a session the identity service
//     accepts, looked up once and handed to the handler;
//   - anything undeclared: refused, because serving an operation whose
//     requirement is unknown is the unsafe answer.
//
// Each refusal is the response handlers already gave for the same case, so
// moving the check here changes when it happens, not what anyone is told.
func requireCaller(auth *authentication, declarations map[string]string, serviceToken string) prepeetapi.StrictMiddlewareFunc {
	return func(f prepeetapi.StrictHandlerFunc, operationID string) prepeetapi.StrictHandlerFunc {
		declared, known := declarations[operationID]
		switch {
		case !known:
			return refuseEveryone(auth)
		case declared == publicOperation:
			return f
		case declared == serviceOperation:
			return requireServiceToken(auth, serviceToken, f)
		default:
			return requireSession(auth, f)
		}
	}
}

// requireServiceToken admits only the deployment's own service token.
func requireServiceToken(auth *authentication, serviceToken string, f prepeetapi.StrictHandlerFunc) prepeetapi.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		presented := bearerFromContext(ctx)
		if serviceToken == "" || presented == "" ||
			subtle.ConstantTimeCompare([]byte(presented), []byte(serviceToken)) != 1 {
			return auth.rejectedSession(ctx), nil
		}
		return f(ctx, w, r, request)
	}
}

// requireSession admits a session the identity service accepts, and hands the
// handler the principal it resolved to.
func requireSession(auth *authentication, f prepeetapi.StrictHandlerFunc) prepeetapi.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		presented := sessionTokenFromContext(ctx)
		if presented == "" {
			// Refused without reaching the identity service: a request with no
			// session cannot be authenticated whatever it would say, and asking
			// anyway is a database read anyone can make us do for free.
			return auth.rejectedSession(ctx), nil
		}
		principal, err := auth.identity.Lookup(ctx, presented)
		if err != nil {
			return auth.failed(ctx, err), nil
		}
		return f(withPrincipal(ctx, principal), w, r, request)
	}
}

// refuseEveryone answers an operation whose requirement is unknown.
func refuseEveryone(auth *authentication) prepeetapi.StrictHandlerFunc {
	return func(ctx context.Context, _ http.ResponseWriter, _ *http.Request, _ any) (any, error) {
		return auth.rejectedSession(ctx), nil
	}
}

// callerDeclarations reads every operation's declaration from the embedded
// contract, reserved words included, once at startup.
func callerDeclarations() (map[string]string, error) {
	spec, err := prepeetapi.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("api: reading the embedded contract: %w", err)
	}
	return declarationsIn(spec)
}

// declarationsIn is callerDeclarations without the embedded document, so it
// can be tested. Unlike capabilitiesIn it keeps the reserved words, because
// the middleware's whole job is to tell them apart.
func declarationsIn(spec *openapi3.T) (map[string]string, error) {
	declared := map[string]string{}
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			raw, ok := operation.Extensions[capabilityExtension]
			if !ok {
				return nil, fmt.Errorf("api: %s %s declares no %s", method, path, capabilityExtension)
			}
			value, err := asString(raw)
			if err != nil {
				return nil, fmt.Errorf("api: %s %s declares an unreadable %s: %w", method, path, capabilityExtension, err)
			}
			declared[operation.OperationID] = value
		}
	}
	return declared, nil
}
