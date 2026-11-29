//go:build integration

package identity_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

/*
Rotation, when two requests arrive together.

The rotation was four separate operations: read the row, check it was not
retired, retire it, insert the successor. Nothing held between the check and
the write, and the retiring statement discarded how many rows it had changed,
so two refreshes could both read the token as live, both believe they had
retired it, and both issue a valid descendant. A family with two live branches
is a family where reuse detection cannot say which branch is the thief.

The other half is what a rotation carries. A session knows which workspace it
is acting under, and losing that on refresh signs somebody out of the workspace
without signing them out.
*/

func TestOnlyOneOfTwoSimultaneousRefreshesIssuesASuccessor(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())

	var wait sync.WaitGroup
	issued := make(chan identity.Session, 2)
	refused := make(chan error, 2)
	wait.Add(2)
	for range 2 {
		go func() {
			defer wait.Done()
			rotated, err := service.Refresh(ctx, session.RefreshToken)
			if err != nil {
				refused <- err
				return
			}
			issued <- rotated
		}()
	}
	wait.Wait()
	close(issued)
	close(refused)

	if len(issued) != 1 {
		t.Fatalf("%d successors were issued from one refresh token, want exactly one: "+
			"a family with two live branches cannot say which branch is the thief",
			len(issued))
	}
	if len(refused) != 1 {
		t.Fatalf("%d refusals, want exactly one", len(refused))
	}
	for err := range refused {
		if !errors.Is(err, identity.ErrSessionInvalid) {
			t.Errorf("the loser was told %v, want the session is invalid", err)
		}
	}
}

func TestRotationKeepsTheWorkspaceTheSessionWasActingUnder(t *testing.T) {
	// A session carries its active tenant, and every capability decision reads
	// it. Dropping it on rotation signs somebody out of their workspace
	// without signing them out, and the first thing they notice is a screen
	// they had open refusing them.
	ctx := context.Background()
	service, members, ownerToken, tenantID := workspace(t, 61)
	owner, err := service.Lookup(ctx, ownerToken)
	if err != nil {
		t.Fatalf("owner lookup: %v", err)
	}

	email, session := joiner(t, service, 63)
	if _, err := members.Invite(ctx, tenantID, owner.UserID, email, "recruiter"); err != nil {
		t.Fatalf("invite: %v", err)
	}
	if err := service.SelectTenant(ctx, session.SessionToken, tenantID); err != nil {
		t.Fatalf("accepting: %v", err)
	}
	if _, err := service.Authorize(ctx, session.SessionToken, authz.CampaignRead); err != nil {
		t.Fatalf("before rotating: %v", err)
	}

	rotated, err := service.Refresh(ctx, session.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}

	after, err := service.Lookup(ctx, rotated.SessionToken)
	if err != nil {
		t.Fatalf("lookup after rotating: %v", err)
	}
	if after.ActiveTenantID != tenantID {
		t.Errorf("active tenant after rotating = %q, want %q", after.ActiveTenantID, tenantID)
	}
	if _, err := service.Authorize(ctx, rotated.SessionToken, authz.CampaignRead); err != nil {
		t.Errorf("a rotated session lost the workspace it was acting under: %v", err)
	}
}

func TestRotationDoesNotCountAsProvingWhoYouAre(t *testing.T) {
	// The property the existing code already had, held here because the change
	// beside it moves the same call. Refreshing is not authenticating, so a
	// capability that needs recent proof must not be satisfied by rotating.
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())

	rotated, err := service.Refresh(ctx, session.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if !rotated.AuthenticatedAt.Equal(session.AuthenticatedAt) {
		t.Errorf("authenticated at moved from %v to %v on a rotation",
			session.AuthenticatedAt, rotated.AuthenticatedAt)
	}
}

func TestASessionReportsTheTimesItStored(t *testing.T) {
	// PostgreSQL keeps microseconds and Go's clock on Linux has nanoseconds.
	// A session built from the clock rather than the stored row reported an
	// authentication time the database did not hold, so the same session read
	// back a moment later disagreed with itself by a fraction of a microsecond.
	// macOS clocks stop at microseconds, which is why this hid locally; the
	// clock here carries nanoseconds on every platform.
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second).Add(871493530 * time.Nanosecond)
	service := identity.NewService(identity.NewRepository(pool), func() time.Time { return base })
	session := register(t, service, uniqueAddress())

	stored, err := service.Lookup(ctx, session.SessionToken)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if !session.AuthenticatedAt.Equal(stored.AuthenticatedAt) {
		t.Errorf("signing in reported authenticated at %v and the database holds %v",
			session.AuthenticatedAt, stored.AuthenticatedAt)
	}
	if !session.ExpiresAt.Equal(stored.ExpiresAt) {
		t.Errorf("signing in reported expiry %v and the database holds %v",
			session.ExpiresAt, stored.ExpiresAt)
	}
}

// uniqueAddress is an address no earlier run has used.
//
// The package's usual helper derives from the test's own name, which is stable
// across runs and therefore collides the second time the same database sees
// it. A race test that can only be run once is a weak race test, and this one
// wants -count.
func uniqueAddress() string {
	return "refresh-" + strings.ToLower(id.New().String()) + "@example.com"
}

func TestReauthenticatingKeepsTheWorkspaceAndMovesTheProofForward(t *testing.T) {
	// The recovery a step-up refusal had none of. Somebody fifteen minutes into
	// a session is refused a capability that needs recent proof, and the only
	// route back was to sign out and in again, losing whatever was on screen.
	ctx := context.Background()
	service, members, ownerToken, tenantID := workspace(t, 64)
	owner, err := service.Lookup(ctx, ownerToken)
	if err != nil {
		t.Fatalf("owner lookup: %v", err)
	}
	email, session := joiner(t, service, 65)
	if _, err := members.Invite(ctx, tenantID, owner.UserID, email, "recruiter"); err != nil {
		t.Fatalf("invite: %v", err)
	}
	if err := service.SelectTenant(ctx, session.SessionToken, tenantID); err != nil {
		t.Fatalf("accepting: %v", err)
	}

	stepped, err := service.Reauthenticate(ctx, session.SessionToken, goodPassword)
	if err != nil {
		t.Fatalf("reauthenticate: %v", err)
	}

	if !stepped.AuthenticatedAt.After(session.AuthenticatedAt) {
		t.Errorf("the proof did not move forward: %v then %v",
			session.AuthenticatedAt, stepped.AuthenticatedAt)
	}
	if stepped.ActiveTenantID != tenantID {
		t.Errorf("active tenant = %q, want %q: proving who you are is not "+
			"leaving the workspace", stepped.ActiveTenantID, tenantID)
	}
	if stepped.SessionToken == session.SessionToken {
		t.Error("the session token survived a change in authority, which is a " +
			"fixation risk the rest of the system rotates to avoid")
	}
	// And the old one is gone, so one act left one live session.
	if _, err := service.Lookup(ctx, session.SessionToken); err == nil {
		t.Error("the session that was stepped up is still live beside its successor")
	}
}

func TestReauthenticatingWithTheWrongPasswordChangesNothing(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())

	if _, err := service.Reauthenticate(ctx, session.SessionToken, "not the password"); err == nil {
		t.Fatal("a wrong password proved who somebody was")
	}
	// The session they had still works: a failed attempt must not sign somebody
	// out, or a mistyped password becomes a denial of service against yourself.
	if _, err := service.Lookup(ctx, session.SessionToken); err != nil {
		t.Errorf("a failed reauthentication took the session with it: %v", err)
	}
}

func TestReauthenticatingNeedsTheSessionAndNotAnAddress(t *testing.T) {
	// The signature is the control. It takes the session it is stepping up, so
	// nobody can prove one person's password and have the answer applied to
	// another person's session.
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())
	other := register(t, service, uniqueAddress())

	stepped, err := service.Reauthenticate(ctx, session.SessionToken, goodPassword)
	if err != nil {
		t.Fatalf("reauthenticate: %v", err)
	}
	if stepped.UserID != session.UserID {
		t.Fatalf("stepped up %s while holding %s's session", stepped.UserID, session.UserID)
	}
	if stepped.UserID == other.UserID {
		t.Fatal("the wrong account was stepped up")
	}
}
