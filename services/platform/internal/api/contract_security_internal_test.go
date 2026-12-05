package api

import (
	"sort"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

/*
Two declarations of who may call an operation must say the same thing (ADR-0028).

The contract states it twice. `security` is what the generated router, the
generated clients and anyone reading the document see. `x-prepeet-capability` is
what this server actually enforces, through the strict middleware and the
handlers. Nothing tied them together, so an operation could be documented as
public while the server demanded a session, or, worse, documented as needing a
session while declared public here and served to anyone.

The rule each reserved word implies:

  - public: anonymous callers are allowed, either because security is
    explicitly empty or because one alternative is the empty requirement `{}`,
    which is how logout says its session cookie is optional;
  - service: the deployment's service token and nothing else;
  - authenticated, or a named capability: a signed-in session, which is the
    document's global default and must not have been replaced by the service
    token.
*/

const (
	sessionScheme = "sessionCookie"
	serviceScheme = "serviceToken"
)

// effectiveSecurity is what OpenAPI says applies to an operation: its own
// requirement when it states one (an empty list included, which means none),
// and the document's global requirement otherwise.
func effectiveSecurity(spec *openapi3.T, operation *openapi3.Operation) openapi3.SecurityRequirements {
	if operation.Security != nil {
		return *operation.Security
	}
	return spec.Security
}

// schemesIn lists every scheme named by any alternative in a requirement.
func schemesIn(requirements openapi3.SecurityRequirements) map[string]bool {
	schemes := map[string]bool{}
	for _, alternative := range requirements {
		for scheme := range alternative {
			schemes[scheme] = true
		}
	}
	return schemes
}

// allowsAnonymous reports whether a caller with no credential satisfies the
// requirement: an empty list, or an alternative that names no scheme.
func allowsAnonymous(requirements openapi3.SecurityRequirements) bool {
	if len(requirements) == 0 {
		return true
	}
	for _, alternative := range requirements {
		if len(alternative) == 0 {
			return true
		}
	}
	return false
}

// securityDisagreements answers every operation whose two declarations differ,
// as "METHOD /path (operationId): reason", sorted so a failure reads the same
// on every run.
func securityDisagreements(spec *openapi3.T) []string {
	var found []string
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			raw, declared := operation.Extensions[capabilityExtension]
			if !declared {
				// capabilitiesIn already refuses this at startup; repeating it
				// here would report one fault twice.
				continue
			}
			capability, err := asString(raw)
			if err != nil {
				continue
			}

			requirements := effectiveSecurity(spec, operation)
			schemes := schemesIn(requirements)
			where := method + " " + path + " (" + operation.OperationID + "): "

			switch capability {
			case publicOperation:
				if !allowsAnonymous(requirements) {
					found = append(found, where+"declared public, but the document requires a credential")
				}
			case serviceOperation:
				if allowsAnonymous(requirements) || len(schemes) != 1 || !schemes[serviceScheme] {
					found = append(found, where+"declared service, but the document does not require the service token alone")
				}
			default:
				if !schemes[sessionScheme] || allowsAnonymous(requirements) {
					found = append(found, where+"declared "+capability+", but the document does not require a session")
				}
				if schemes[serviceScheme] {
					found = append(found, where+"declared "+capability+", but the document also accepts the service token")
				}
			}
		}
	}
	sort.Strings(found)
	return found
}

func TestTheContractsTwoDeclarationsOfWhoMayCallAgree(t *testing.T) {
	t.Parallel()

	spec, err := prepeetapi.GetSpec()
	if err != nil {
		t.Fatalf("reading the embedded contract: %v", err)
	}
	for _, disagreement := range securityDisagreements(spec) {
		t.Error(disagreement)
	}
}

// declared builds a one-operation document with a global session requirement,
// the shape openapi.yaml has, and the given operation-level security.
func declared(capability string, security *openapi3.SecurityRequirements) *openapi3.T {
	operation := &openapi3.Operation{
		OperationID: "readThing",
		Extensions:  map[string]any{capabilityExtension: capability},
		Security:    security,
	}
	paths := openapi3.NewPaths()
	paths.Set("/thing", &openapi3.PathItem{Get: operation})
	return &openapi3.T{
		Paths:    paths,
		Security: openapi3.SecurityRequirements{{sessionScheme: []string{}}},
	}
}

func requiring(schemes ...string) *openapi3.SecurityRequirements {
	requirement := openapi3.SecurityRequirement{}
	for _, scheme := range schemes {
		requirement[scheme] = []string{}
	}
	return &openapi3.SecurityRequirements{requirement}
}

func none() *openapi3.SecurityRequirements {
	return &openapi3.SecurityRequirements{}
}

// optionalSession is logout's shape: anonymous, or with a session.
func optionalSession() *openapi3.SecurityRequirements {
	return &openapi3.SecurityRequirements{{}, {sessionScheme: []string{}}}
}

func TestDeclarationsThatAgreeAreAccepted(t *testing.T) {
	t.Parallel()

	for name, spec := range map[string]*openapi3.T{
		"public with no credential":          declared(publicOperation, none()),
		"public with an optional session":    declared(publicOperation, optionalSession()),
		"service with the service token":     declared(serviceOperation, requiring(serviceScheme)),
		"authenticated inheriting a session": declared(authenticatedOperation, nil),
		"a capability inheriting a session":  declared("tenant.member_manage", nil),
		"a capability naming a session":      declared("tenant.member_manage", requiring(sessionScheme)),
	} {
		if found := securityDisagreements(spec); len(found) != 0 {
			t.Errorf("%s was refused: %v", name, found)
		}
	}
}

func TestDeclarationsThatDisagreeAreRefused(t *testing.T) {
	t.Parallel()

	for name, spec := range map[string]*openapi3.T{
		// The dangerous direction: the document promises a session and the
		// server would serve anyone.
		"public while the document inherits a session":  declared(publicOperation, nil),
		"service while the document inherits a session": declared(serviceOperation, nil),
		"service accepting a session as well":           declared(serviceOperation, requiring(serviceScheme, sessionScheme)),
		"authenticated with no credential":              declared(authenticatedOperation, none()),
		"a capability reachable by the service token":   declared("tenant.member_manage", requiring(serviceScheme)),
		"authenticated with the session optional":       declared(authenticatedOperation, optionalSession()),
		"service with the token optional":               declared(serviceOperation, &openapi3.SecurityRequirements{{}, {serviceScheme: []string{}}}),
	} {
		if found := securityDisagreements(spec); len(found) == 0 {
			t.Errorf("%s was accepted", name)
		}
	}
}
