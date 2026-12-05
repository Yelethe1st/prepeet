package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
	"github.com/Yelethe1st/prepeet/services/platform/platform/httpserver"
)

// The practice profile (ADR-0025): production offers the practice product
// alone until screening's exit conditions are met. What serves employers is
// read from the contract's tags rather than listed here, so an operation
// added under recruiting or tenant is switched off without anybody having to
// remember it, and an operation with no tag at all stops the server.

// ErrScreeningNotOffered refuses a screen-mode session under the practice
// profile. The gate already answers 404 for every screening operation; this
// is the refusal behind it, at the adapters that create and start a session,
// so a wrongly tagged operation still cannot start one.
var ErrScreeningNotOffered = errors.New("api: this deployment does not offer screening")

// employerTags are the contract tags that serve employers.
var employerTags = map[string]bool{"recruiting": true, "tenant": true}

// profileSurface is what the practice profile switches off.
type profileSurface struct {
	// operations are the employer operations, by operation id.
	operations map[string]bool
	// capabilities are those only employer operations require, which the
	// session view withholds so no interface offers a control that is gone.
	capabilities map[string]bool
	// usedElsewhere are capabilities some practice operation requires.
	usedElsewhere map[string]bool
}

// profileSurfaceIn reads the employer surface from the contract. Every
// operation must carry a tag: one without could be serving employers, and
// the gate cannot tell.
func profileSurfaceIn(spec *openapi3.T) (profileSurface, error) {
	surface := profileSurface{
		operations: map[string]bool{}, capabilities: map[string]bool{}, usedElsewhere: map[string]bool{},
	}
	declared, err := declarationsIn(spec)
	if err != nil {
		return profileSurface{}, err
	}
	required := map[string]bool{}
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			if len(operation.Tags) == 0 {
				return profileSurface{}, fmt.Errorf("api: %s %s has no tag, so no profile can decide it", method, path)
			}
			employer := isEmployer(operation.Tags)
			surface.operations[operation.OperationID] = employer
			capability := declared[operation.OperationID]
			if reservedDeclaration(capability) {
				continue
			}
			if employer {
				required[capability] = true
			} else {
				surface.usedElsewhere[capability] = true
			}
		}
	}
	for capability := range required {
		if !surface.usedElsewhere[capability] {
			surface.capabilities[capability] = true
		}
	}
	for operation, employer := range surface.operations {
		if !employer {
			delete(surface.operations, operation)
		}
	}
	return surface, nil
}

func isEmployer(tags []string) bool {
	for _, tag := range tags {
		if employerTags[tag] {
			return true
		}
	}
	return false
}

// reservedDeclaration answers whether a declaration is a caller level rather
// than a capability name.
func reservedDeclaration(declared string) bool {
	return declared == "" || declared == publicOperation ||
		declared == authenticatedOperation || declared == serviceOperation
}

// profileGate answers 404 for every employer operation under practice. It
// runs before authentication, so a practice deployment does not even confirm
// that the operation exists.
func profileGate(profile config.Profile, surface profileSurface, auth *authentication) prepeetapi.StrictMiddlewareFunc {
	return func(f prepeetapi.StrictHandlerFunc, operationID string) prepeetapi.StrictHandlerFunc {
		if profile.OffersScreening() || !surface.operations[operationID] {
			return f
		}
		return func(ctx context.Context, _ http.ResponseWriter, _ *http.Request, _ any) (any, error) {
			return failure{
				status: http.StatusNotFound, code: string(prepeetapi.NOTFOUND),
				message:     "There is nothing at this address.",
				environment: auth.environment, requestID: httpserver.RequestIDFrom(ctx),
			}, nil
		}
	}
}

// offered is the session's capabilities as the profile lets it offer them.
func offered(profile config.Profile, surface profileSurface, held []string) []string {
	if profile.OffersScreening() {
		return held
	}
	kept := make([]string, 0, len(held))
	for _, capability := range held {
		if !surface.capabilities[capability] {
			kept = append(kept, capability)
		}
	}
	return kept
}

// employerSurface reads the surface from the embedded contract, once per
// process: the contract cannot change while it runs.
var employerSurface = sync.OnceValues(func() (profileSurface, error) {
	spec, err := prepeetapi.GetSpec()
	if err != nil {
		return profileSurface{}, fmt.Errorf("api: reading the embedded contract: %w", err)
	}
	return profileSurfaceIn(spec)
})
