//go:build integration

package identity_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/platform/password"
)

// Proving who you are again with a password, for the accounts that have none.
// A candidate who arrived through an invitation, or through a provider, never
// set one. Stepping up with a password must refuse them exactly as it refuses
// a wrong password, so the answer cannot be used to learn how an account was
// made, and must leave the session they hold alone, so a refusal never signs
// anybody out. The emailed code (ReauthenticateWithCode) is their way back.

func TestAnAccountWithAnEmptyCredentialCannotStepUpWithAPassword(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	// Accepting an invitation writes the person with an empty credential.
	_, session, err := service.ProvisionCandidateSession(ctx, uniqueAddress())
	if err != nil {
		t.Fatalf("provisioning: %v", err)
	}

	if _, err := service.Reauthenticate(ctx, session.SessionToken, ""); !errors.Is(err, identity.ErrCredentialsInvalid) {
		t.Fatalf("an empty password against an empty credential: err = %v, want ErrCredentialsInvalid", err)
	}
	if _, err := service.Reauthenticate(ctx, session.SessionToken, goodPassword); !errors.Is(err, identity.ErrCredentialsInvalid) {
		t.Fatalf("err = %v, want the same refusal as a wrong password", err)
	}
	if _, err := service.Lookup(ctx, session.SessionToken); err != nil {
		t.Fatalf("a refused step-up took the session with it: %v", err)
	}
}

func TestAnAccountWithNoCredentialAtAllIsRefusedTheSameWay(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())
	// No credential row: how an account made only through a provider reads.
	admin(t, `DELETE FROM identity.credentials WHERE user_id = $1`, session.UserID)

	if _, err := service.Reauthenticate(ctx, session.SessionToken, goodPassword); !errors.Is(err, identity.ErrCredentialsInvalid) {
		t.Fatalf("err = %v, want ErrCredentialsInvalid", err)
	}
	if _, err := service.Lookup(ctx, session.SessionToken); err != nil {
		t.Fatalf("a refused step-up took the session with it: %v", err)
	}
}

func TestASessionThatIsNoLongerLiveCannotBeSteppedUp(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())
	stepped, err := service.Reauthenticate(ctx, session.SessionToken, goodPassword)
	if err != nil {
		t.Fatalf("stepping up: %v", err)
	}

	// The predecessor was revoked by the step-up, and a made-up token never
	// existed; neither is proof of anything, however good the password.
	for name, token := range map[string]string{
		"the stepped-up predecessor": session.SessionToken,
		"a token nobody issued":      "not-a-session",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.Reauthenticate(ctx, token, goodPassword); !errors.Is(err, identity.ErrSessionInvalid) {
				t.Fatalf("err = %v, want ErrSessionInvalid", err)
			}
		})
	}
	if _, err := service.Lookup(ctx, stepped.SessionToken); err != nil {
		t.Fatalf("the successor stopped working: %v", err)
	}
}

func TestSteppingUpUpgradesAHashMadeUnderWeakerParameters(t *testing.T) {
	// Somebody who stays signed in for weeks may never log in again, so the
	// step-up is the other moment the plaintext is in hand to rehash with.
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())
	weak, err := password.HashWith(goodPassword, password.Params{
		Memory: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32,
	})
	if err != nil {
		t.Fatalf("HashWith: %v", err)
	}
	admin(t, `UPDATE identity.credentials SET password_hash = $2 WHERE user_id = $1`, session.UserID, weak)

	if _, err := service.Reauthenticate(ctx, session.SessionToken, goodPassword); err != nil {
		t.Fatalf("a hash under old parameters did not step up: %v", err)
	}
	after := storedHash(t, session.UserID)
	if after == weak {
		t.Fatal("the stored hash was not upgraded after a successful step-up")
	}
	if result, err := password.Verify(after, goodPassword); err != nil || !result.Match || result.NeedsUpgrade {
		t.Fatalf("upgraded hash: %+v err=%v, want a current hash of the same password", result, err)
	}
}

// admin runs one statement as the schema owner, past row security, for the
// states a test needs that no flow in the service produces on demand.
func admin(t *testing.T, statement string, args ...any) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, statement, args...); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}
