package api_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
)

/*
Every role against every operation, decided by the real policy.

The contract test beside this one asks whether a handler requested the
capability the contract declares. That is a question about plumbing, and it
passed while a read-only viewer could create a campaign, open somebody else's,
issue invitations and decide accommodations: the declaration itself was the
defect, and a test that only checks the declaration is consulted cannot see
one.

This runs the actual catalogue. For each operation it takes the capability the
contract declares, asks the policy whether each role's bundle holds it, and
holds the answer against what the operation does. The rule it enforces is the
one the role descriptions already promise in words: a role that says it "cannot
record a decision, send an invitation or change anything" must be refused by
every unsafe method in the contract.
*/

// mutating reports whether an operation changes something.
//
// By HTTP method rather than by a list of names, because a list is a thing to
// forget to add to. A new write route is covered by this the day it is
// written.
func mutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// isCapability reports whether a declaration names one.
//
// Three sentinels are not capabilities and are enforced elsewhere: public
// operations need no credential, authenticated ones need only a live session,
// and service ones are the agent's bearer token rather than a person's
// authority.
func isCapability(declared string) bool {
	switch declared {
	case publicOperation, authenticatedOperation, serviceOperation:
		return false
	}
	return true
}

// readOnlyRoles are the bundles whose own stated purpose is oversight without
// authority.
var readOnlyRoles = []authz.Role{authz.RoleViewer}

func TestNoReadOnlyRoleHoldsACapabilityThatChangesSomething(t *testing.T) {
	t.Parallel()
	spec := contract(t)

	for _, role := range readOnlyRoles {
		held := authz.CapabilitiesOf(role)
		for path, item := range spec.Paths.Map() {
			for method, operation := range item.Operations() {
				if !mutating(method) {
					continue
				}
				declared, present := declaredCapability(t, operation)
				if !present || !isCapability(declared) {
					continue
				}
				requirement, known := authz.Describe(authz.Capability(declared))
				if !known {
					t.Errorf("%s %s declares %q, which the catalogue does not define",
						method, path, declared)
					continue
				}
				// Own-data capabilities are about the caller's own rows and are
				// enforced structurally: the port takes the session's own user
				// and cannot be handed somebody else's.
				if requirement.Owner {
					continue
				}
				if slices.Contains(held, authz.Capability(declared)) {
					t.Errorf("the %s role holds %q, which authorises %s %s: "+
						"a role described as read-only can change something",
						role, declared, method, path)
				}
			}
		}
	}
}

func TestEveryCampaignWriteIsDecidedAgainstThatCampaign(t *testing.T) {
	// Scope is what separates "a member of this workspace" from "somebody put
	// on this campaign". A write under /campaigns/{campaignId} that declares
	// an unscoped capability is authorised by tenant membership alone, however
	// carefully the repository join is written afterwards.
	//
	// Creating a campaign is the one exception and it cannot be otherwise:
	// there is no campaign yet, so there is nothing to be assigned to.
	t.Parallel()
	spec := contract(t)
	checked := 0

	for path, item := range spec.Paths.Map() {
		if !strings.HasPrefix(path, "/campaigns/{campaignId}") {
			continue
		}
		for method, operation := range item.Operations() {
			if !mutating(method) {
				continue
			}
			declared, present := declaredCapability(t, operation)
			if !present || !isCapability(declared) {
				continue
			}
			requirement, known := authz.Describe(authz.Capability(declared))
			if !known || requirement.Owner {
				continue
			}
			if requirement.Scope != authz.ScopeCampaign {
				t.Errorf("%s %s declares %q, which carries no campaign scope: "+
					"tenant membership alone would authorise it", method, path, declared)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no campaign writes were found, so this test proves nothing")
	}
	t.Logf("%d campaign writes, each decided against the campaign", checked)
}

func TestTheRolesThatMayStartACampaignAreTheOnesThatMayRunOne(t *testing.T) {
	// campaign.create has to be unscoped, so nothing narrows it after the
	// fact. The bundle it sits in is therefore the whole control, and it
	// belongs only to roles that could have run the campaign anyway.
	t.Parallel()
	for _, role := range authz.Roles() {
		held := authz.CapabilitiesOf(role)
		creates := slices.Contains(held, authz.CampaignCreate)
		manages := slices.Contains(held, authz.CampaignManage)
		if creates && !manages {
			t.Errorf("the %s role may create a campaign and may not manage one, "+
				"so it can make something it cannot then be refused on", role)
		}
	}
}

func TestEveryCapabilityThatReachesSomebodyElseNeedsAConfirmedAddress(t *testing.T) {
	// The declared policy, held against the catalogue rather than against a
	// list kept here. Verification gates what spends somebody else's time or
	// standing, so a tenant capability that changes something must declare it,
	// and one that only reads must not: refusing a read would leave a member
	// staring at a workspace they belong to and cannot see.
	//
	// Reading is identified by name, which is the one place in these tests a
	// name is load-bearing. The alternative is a list of capabilities, and a
	// list is the thing somebody forgets when they add the next one.
	t.Parallel()

	for _, capability := range authz.All() {
		requirement, known := authz.Describe(capability)
		if !known || !requirement.Tenant {
			continue
		}
		reads := strings.HasSuffix(string(capability), ".read") ||
			strings.Contains(string(capability), "_read") ||
			capability == authz.EvaluationReadScreen ||
			capability == authz.EvaluationCompare ||
			capability == authz.AppealRaise
		switch {
		case reads && requirement.Verified:
			t.Errorf("%s only reads and needs a confirmed address, so a member "+
				"waiting for an email cannot see the workspace they joined", capability)
		case !reads && !requirement.Verified:
			t.Errorf("%s changes something inside a workspace and needs no "+
				"confirmed address, so an address nobody can reach may spend "+
				"somebody else's time", capability)
		}
	}
}
