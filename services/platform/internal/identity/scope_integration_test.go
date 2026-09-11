//go:build integration

package identity_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
)

/*
Scoped capabilities, decided rather than declared.

The catalogue has said since 0043 that changing a campaign needs an explicit
assignment to it, and no production code consulted that: Authorize built a
request naming only the tenant, so every capability declaring a campaign scope
was denied whatever the actor held. The routes that needed to work declared the
unscoped campaign.read instead and leaned entirely on a repository join, which
is one line of defence wearing the clothes of two.

These tests hold the decision rather than the declaration. The assignments come
from a port because they live in another context: recruiting owns who may reach
which campaign, and identity owns who is acting.
*/

// assignments is a scope source that answers from a fixed list.
type assignments struct {
	held []authz.Scope
	err  error
	// asked records what was resolved, so a test can prove the tenant was
	// carried and not assumed.
	asked []string
}

func (a *assignments) ScopesFor(_ context.Context, userID, tenantID string) ([]authz.Scope, error) {
	a.asked = append(a.asked, userID+"@"+tenantID)
	return a.held, a.err
}

func campaignScope(id string) authz.Scope {
	return authz.Scope{Kind: authz.ScopeCampaign, Value: id}
}

// recruiterIn signs somebody in, accepts them into the workspace as a
// recruiter, and answers their session token.
func recruiterIn(t *testing.T, service *identity.Service, members *identity.Members,
	ownerID, tenantID string, seed int) string {
	t.Helper()
	ctx := context.Background()
	email, session := joiner(t, service, seed)
	if _, err := members.Invite(ctx, tenantID, ownerID, email, "recruiter"); err != nil {
		t.Fatalf("invite: %v", err)
	}
	if err := service.SelectTenant(ctx, session.SessionToken, tenantID); err != nil {
		t.Fatalf("accepting: %v", err)
	}
	return session.SessionToken
}

func TestAScopedCapabilityNeedsAnAssignmentToThatCampaign(t *testing.T) {
	ctx := context.Background()
	service, members, ownerToken, tenantID := workspace(t, 40)
	owner, _ := service.Lookup(ctx, ownerToken)
	token := recruiterIn(t, service, members, owner.UserID, tenantID, 41)

	held := &assignments{held: []authz.Scope{campaignScope("campaign-a")}}
	service.WithScopes(held)

	// The campaign they were given.
	if _, err := service.AuthorizeIn(ctx, token, authz.CampaignManage, campaignScope("campaign-a")); err != nil {
		t.Fatalf("an assigned recruiter was refused their own campaign: %v", err)
	}

	// A campaign in the same workspace that nobody gave them.
	_, err := service.AuthorizeIn(ctx, token, authz.CampaignManage, campaignScope("campaign-b"))
	var forbidden *identity.ForbiddenError
	if !errors.As(err, &forbidden) {
		t.Fatalf("unassigned campaign = %v, want forbidden: membership of a tenant "+
			"is not authority over every campaign in it", err)
	}

	if len(held.asked) == 0 {
		t.Fatal("the assignments were never resolved, so the decision was not scoped")
	}
}

func TestAScopedCapabilityIsRefusedWhenNothingResolvesScopes(t *testing.T) {
	// Deny by default, and loudly. A deployment that forgot to wire the
	// resolver must refuse rather than fall back to the tenant, because
	// falling back is exactly the behaviour the scope exists to prevent.
	ctx := context.Background()
	service, members, ownerToken, tenantID := workspace(t, 42)
	owner, _ := service.Lookup(ctx, ownerToken)
	token := recruiterIn(t, service, members, owner.UserID, tenantID, 43)

	_, err := service.AuthorizeIn(ctx, token, authz.CampaignManage, campaignScope("campaign-a"))
	var forbidden *identity.ForbiddenError
	if !errors.As(err, &forbidden) {
		t.Fatalf("unwired resolver = %v, want forbidden", err)
	}
}

func TestAFailureToResolveScopesIsARefusalAndNotAnAllowance(t *testing.T) {
	ctx := context.Background()
	service, members, ownerToken, tenantID := workspace(t, 44)
	owner, _ := service.Lookup(ctx, ownerToken)
	token := recruiterIn(t, service, members, owner.UserID, tenantID, 45)

	service.WithScopes(&assignments{err: errors.New("the assignments could not be read")})

	_, err := service.AuthorizeIn(ctx, token, authz.CampaignManage, campaignScope("campaign-a"))
	if err == nil {
		t.Fatal("a read that failed was allowed")
	}
	// Not a denial. Both outcomes refuse the request, and only one of them is
	// honest: a denial says the actor lacks authority, when the truth is that
	// nobody could tell. Swallowing the read error allows nothing today and
	// everything the moment a capability stops being scoped, and it would
	// reach the audit trail as a permission decision that never happened.
	var forbidden *identity.ForbiddenError
	if errors.As(err, &forbidden) {
		t.Fatalf("a failed read was reported as a denial (%v): the assignments "+
			"were never read, so there was no decision to record", err)
	}
}

func TestAnAssignmentIsNotACapability(t *testing.T) {
	// The viewer role is assigned to the campaign and still cannot change it.
	// Scope narrows authority; it never creates it.
	ctx := context.Background()
	service, members, ownerToken, tenantID := workspace(t, 46)
	owner, _ := service.Lookup(ctx, ownerToken)

	email, session := joiner(t, service, 47)
	if _, err := members.Invite(ctx, tenantID, owner.UserID, email, "viewer"); err != nil {
		t.Fatalf("invite: %v", err)
	}
	if err := service.SelectTenant(ctx, session.SessionToken, tenantID); err != nil {
		t.Fatalf("accepting: %v", err)
	}
	service.WithScopes(&assignments{held: []authz.Scope{campaignScope("campaign-a")}})

	_, err := service.AuthorizeIn(ctx, session.SessionToken,
		authz.CampaignManage, campaignScope("campaign-a"))
	var forbidden *identity.ForbiddenError
	if !errors.As(err, &forbidden) {
		t.Fatalf("assigned viewer = %v, want forbidden", err)
	}
}

func TestAnUnscopedCapabilityDoesNotNeedAnAssignment(t *testing.T) {
	// campaign.read is unscoped on purpose: a recruiter may see which
	// campaigns exist before being assigned to one. Routing it through the
	// scoped path must not quietly start requiring one.
	ctx := context.Background()
	service, members, ownerToken, tenantID := workspace(t, 48)
	owner, _ := service.Lookup(ctx, ownerToken)
	token := recruiterIn(t, service, members, owner.UserID, tenantID, 49)

	service.WithScopes(&assignments{})

	if _, err := service.AuthorizeIn(ctx, token, authz.CampaignRead, campaignScope("campaign-b")); err != nil {
		t.Fatalf("an unscoped capability was refused for want of an assignment: %v", err)
	}
}
