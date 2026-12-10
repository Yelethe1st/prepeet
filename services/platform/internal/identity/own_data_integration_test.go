//go:build integration

package identity_test

import (
	"context"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
)

// A person may exercise their own-data capabilities on their own behalf.
//
// Every one of them is an owner capability, which the policy allows only when
// the request names an owner and that owner is the subject. Authorize named
// none, so each was refused for everybody, and every route that authorized by
// one (a data request, an accommodation, a screening session) answered 403 to
// the person whose data it was. A session acting through Authorize acts for
// its own subject, and saying so is what lets the owner rule hold: a tenant
// capability still cannot reach somebody's own data, because the policy never
// lets one satisfy an owner requirement.

func TestASessionMayUseItsOwnDataCapabilitiesForItself(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	email := emailFor(t)
	if _, err := service.Register(ctx, identity.RegisterInput{
		Email: email, Password: goodPassword, AccountType: identity.AccountCandidate,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	session, err := service.Authenticate(ctx, email, goodPassword)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}

	owned := 0
	for _, capability := range authz.CapabilitiesOf(authz.RoleCandidate) {
		requirement, _ := authz.Describe(capability)
		if !requirement.Owner {
			continue
		}
		owned++
		if _, err := service.Authorize(ctx, session.SessionToken, capability); err != nil {
			t.Errorf("Authorize %s for the owner: %v", capability, err)
		}
		if _, err := service.AuthorizeIn(ctx, session.SessionToken, capability,
			authz.Scope{Kind: authz.ScopeCampaign, Value: "any"}); err != nil {
			t.Errorf("AuthorizeIn %s for the owner: %v", capability, err)
		}
	}
	if owned == 0 {
		t.Fatal("the candidate bundle holds no own-data capability, so this proves nothing")
	}
}
