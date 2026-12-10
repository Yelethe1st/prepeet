//go:build integration

package main

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/platform/authz"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/ratelimit"
)

// The identity adapter against real PostgreSQL, wired as main wires it.
//
// Every method here is a few lines of forwarding and translation, which is why
// none of it was tested: the service has its own suite and the translation
// table has error_translation_test. What neither covers is the forwarding
// itself, and that is where a swapped argument or a session built from the
// wrong row hides. Both arguments to Authenticate are strings, both tokens in
// a session are strings, and a mistake there compiles and passes every unit
// test on either side of it.
//
// The emails go through the real queueMailer into notification.emails, and
// the tokens are read back out of what would have been sent, so a link the
// mailer built wrongly fails here rather than in somebody's inbox.

func wiredIdentity() identityAdapter {
	return identityAdapter{service: identity.NewService(identity.NewRepository(usagePool), time.Now).
		WithTokenFlows(identity.TokenFlows{
			Mailer: queueMailer{queue: notification.NewQueue(usagePool)},
			// The production rule, in memory so each test's cooldowns are its own.
			Resend:  ratelimit.NewMemory(ratelimit.Rule{Limit: 1, Window: time.Minute}, time.Now),
			BaseURL: "https://app.prepeet.test",
		})}
}

const adapterPassword = "a sufficiently long passphrase"

// registered creates a candidate through the adapter and answers the address.
func registered(t *testing.T, adapter identityAdapter) string {
	t.Helper()
	email := "adapter-" + id.New().String() + "@example.com"
	if err := adapter.Register(context.Background(), api.Registration{
		Email: email, Password: adapterPassword, AccountType: "candidate",
	}); err != nil {
		t.Fatalf("registering: %v", err)
	}
	return email
}

// signedIn registers a candidate and signs them in.
func signedIn(t *testing.T, adapter identityAdapter) (string, api.Session) {
	t.Helper()
	email := registered(t, adapter)
	session, err := adapter.Authenticate(context.Background(), email, adapterPassword)
	if err != nil {
		t.Fatalf("authenticating: %v", err)
	}
	return email, session
}

var (
	linkToken = regexp.MustCompile(`token=([A-Za-z0-9_\-]+)`)
	sixDigits = regexp.MustCompile(`\b(\d{6})\b`)
)

// lastEmail reads the newest message queued for an address from the template
// named. Through the migrator, because the application role writes the queue
// and has no business reading it back.
func lastEmail(t *testing.T, recipient, template string) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var body string
	if err := conn.QueryRow(ctx, `
		SELECT body FROM notification.emails
		WHERE recipient = $1 AND template = $2
		ORDER BY created_at DESC LIMIT 1`, recipient, template).Scan(&body); err != nil {
		t.Fatalf("no %s email queued for %s: %v", template, recipient, err)
	}
	return body
}

func emailsTo(t *testing.T, recipient string) int {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, usageAdminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var count int
	if err := conn.QueryRow(ctx,
		`SELECT count(*) FROM notification.emails WHERE recipient = $1`, recipient).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func tokenIn(t *testing.T, body string) string {
	t.Helper()
	match := linkToken.FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("no link in the email: %q", body)
	}
	return match[1]
}

func codeIn(t *testing.T, body string) string {
	t.Helper()
	match := sixDigits.FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("no code in the email: %q", body)
	}
	return match[1]
}

func TestASignedInSessionResolvesToThePersonWhoSignedIn(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	email, session := signedIn(t, adapter)

	principal, err := adapter.Lookup(ctx, session.SessionToken)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if principal.UserID != session.UserID || principal.UserID == "" {
		t.Fatalf("the session resolves to %q, the sign-in said %q", principal.UserID, session.UserID)
	}
	if !principal.AuthenticatedAt.Equal(session.AuthenticatedAt) {
		t.Fatalf("authenticated at %v, the sign-in said %v", principal.AuthenticatedAt, session.AuthenticatedAt)
	}
	if session.RefreshToken == "" || session.RefreshToken == session.SessionToken {
		t.Fatal("the refresh token is missing or is the session token")
	}

	described, err := adapter.DescribeSession(ctx, session.SessionToken, principal.UserID)
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if described.Email != email || described.EmailVerified {
		t.Fatalf("described %+v, want %s and not yet verified", described, email)
	}
	// A person practising alone belongs to no workspace and holds their own
	// bundle, which is what lets them start a session at all.
	if len(described.Memberships) != 0 {
		t.Fatalf("a candidate registration created memberships: %+v", described.Memberships)
	}
	if !slices.Contains(described.Capabilities, string(authz.SessionCreatePractice)) {
		t.Fatalf("capabilities %v do not include starting practice", described.Capabilities)
	}

	if !adapter.Holds(ctx, session.SessionToken, string(authz.SessionCreatePractice)) {
		t.Fatal("the session does not hold its own bundle")
	}
	if adapter.Holds(ctx, "not a session", string(authz.SessionCreatePractice)) {
		t.Fatal("a token nobody issued holds a capability")
	}
	if _, err := adapter.Authorize(ctx, session.SessionToken, string(authz.SessionCreatePractice)); err != nil {
		t.Fatalf("authorizing its own bundle: %v", err)
	}
	if _, err := adapter.Authorize(ctx, session.SessionToken, string(authz.CampaignCreate)); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("a candidate creating a campaign: %v, want refused", err)
	}
	if _, err := adapter.AuthorizeIn(ctx, session.SessionToken, string(authz.CampaignRead), id.New().String()); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("a candidate reading somebody's campaign: %v, want refused", err)
	}
}

func TestAWrongPasswordAndAnUnknownAddressAreOneAnswer(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	email := registered(t, adapter)

	_, wrong := adapter.Authenticate(ctx, email, "not the passphrase at all")
	_, unknown := adapter.Authenticate(ctx, "nobody-"+id.New().String()+"@example.com", adapterPassword)
	if !errors.Is(wrong, api.ErrCredentialsRejected) || !errors.Is(unknown, api.ErrCredentialsRejected) {
		t.Fatalf("wrong password: %v; unknown address: %v; want one refusal for both", wrong, unknown)
	}

	// Registering a taken address answers as a fresh one does, and sends
	// nothing a second time, so neither the response nor the inbox says the
	// address is in use.
	before := emailsTo(t, email)
	if err := adapter.Register(ctx, api.Registration{
		Email: email, Password: adapterPassword, AccountType: "candidate",
	}); err != nil {
		t.Fatalf("registering a taken address: %v, want the same answer as a new one", err)
	}
	if after := emailsTo(t, email); after != before {
		t.Fatalf("registering a taken address queued %d more email(s)", after-before)
	}
}

func TestARefreshKeepsTheOriginalProofAndAReusedOneEndsTheFamily(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	_, first := signedIn(t, adapter)

	rotated, err := adapter.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if rotated.SessionToken == first.SessionToken || rotated.RefreshToken == first.RefreshToken {
		t.Fatal("a refresh handed back the tokens it was given")
	}
	if rotated.UserID != first.UserID {
		t.Fatalf("a refresh moved the session to %q", rotated.UserID)
	}
	// Refreshing is not proving who you are, so it must not satisfy a
	// step-up check by moving this forward.
	if !rotated.AuthenticatedAt.Equal(first.AuthenticatedAt) {
		t.Fatalf("a refresh moved the proof from %v to %v", first.AuthenticatedAt, rotated.AuthenticatedAt)
	}
	if _, err := adapter.Lookup(ctx, rotated.SessionToken); err != nil {
		t.Fatalf("the rotated session does not resolve: %v", err)
	}

	// The old refresh token again: a thief or a confused client, and the
	// whole family goes, the live successor included.
	if _, err := adapter.Refresh(ctx, first.RefreshToken); !errors.Is(err, api.ErrSessionRejected) {
		t.Fatalf("a reused refresh token: %v, want rejected", err)
	}
	if _, err := adapter.Lookup(ctx, rotated.SessionToken); !errors.Is(err, api.ErrSessionRejected) {
		t.Fatalf("the successor survived its family being revoked: %v", err)
	}
}

func TestSteppingUpWithThePasswordRotatesTheSessionAndAWrongOneLeavesItAlone(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	_, session := signedIn(t, adapter)

	if _, err := adapter.Reauthenticate(ctx, session.SessionToken, "not the passphrase at all"); !errors.Is(err, api.ErrCredentialsRejected) {
		t.Fatalf("a wrong password: %v, want rejected", err)
	}
	if _, err := adapter.Lookup(ctx, session.SessionToken); err != nil {
		t.Fatalf("a wrong password at step-up signed the person out: %v", err)
	}

	stepped, err := adapter.Reauthenticate(ctx, session.SessionToken, adapterPassword)
	if err != nil {
		t.Fatalf("step-up: %v", err)
	}
	if stepped.SessionToken == session.SessionToken || stepped.UserID != session.UserID {
		t.Fatalf("step-up answered %+v for %s", stepped, session.UserID)
	}
	if stepped.AuthenticatedAt.Before(session.AuthenticatedAt) {
		t.Fatalf("the proof went backwards: %v before %v", stepped.AuthenticatedAt, session.AuthenticatedAt)
	}
	if _, err := adapter.Lookup(ctx, session.SessionToken); !errors.Is(err, api.ErrSessionRejected) {
		t.Fatalf("the session that stepped up still resolves: %v", err)
	}
}

func TestSteppingUpWithAnEmailedCode(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	email, session := signedIn(t, adapter)

	if err := adapter.SendReauthenticationCode(ctx, session.SessionToken); err != nil {
		t.Fatalf("sending the code: %v", err)
	}
	code := codeIn(t, lastEmail(t, email, "otp"))

	if _, err := adapter.ReauthenticateWithCode(ctx, session.SessionToken, wrongCode(code)); !errors.Is(err, api.ErrCodeIncorrect) {
		t.Fatalf("a wrong code: %v, want it named", err)
	}
	stepped, err := adapter.ReauthenticateWithCode(ctx, session.SessionToken, code)
	if err != nil {
		t.Fatalf("step-up with the code: %v", err)
	}
	if stepped.UserID != session.UserID || stepped.SessionToken == session.SessionToken {
		t.Fatalf("stepped up to %+v", stepped)
	}
}

func TestSigningOutEndsTheSessionAndSigningOutTwiceIsNotAnError(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	_, session := signedIn(t, adapter)

	if err := adapter.Revoke(ctx, session.SessionToken, "signed out"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := adapter.Lookup(ctx, session.SessionToken); !errors.Is(err, api.ErrSessionRejected) {
		t.Fatalf("a signed-out session resolves: %v", err)
	}
	if _, err := adapter.Refresh(ctx, session.RefreshToken); !errors.Is(err, api.ErrSessionRejected) {
		t.Fatalf("a signed-out session's refresh token still works: %v", err)
	}
	if err := adapter.Revoke(ctx, session.SessionToken, "signed out"); err != nil {
		t.Fatalf("a retried sign-out was told it failed: %v", err)
	}
}

func TestAWorkspaceSomebodyDoesNotBelongToCannotBeSelected(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	_, session := signedIn(t, adapter)

	if _, err := adapter.SelectTenant(ctx, session.SessionToken, id.New().String()); !errors.Is(err, api.ErrForbidden) {
		t.Fatalf("selecting a stranger's workspace: %v, want refused", err)
	}
	// Clearing the selection is always allowed, and the answer is what was
	// stored rather than what was asked for.
	principal, err := adapter.SelectTenant(ctx, session.SessionToken, "")
	if err != nil {
		t.Fatalf("clearing the workspace: %v", err)
	}
	if principal.ActiveTenantID != "" || principal.UserID != session.UserID {
		t.Fatalf("after clearing: %+v", principal)
	}
}

func TestANameIsStoredAsTheServerKeepsIt(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	_, session := signedIn(t, adapter)

	first, last, err := adapter.SaveName(ctx, session.UserID, "  Grace ", "Hopper  ")
	if err != nil {
		t.Fatalf("saving the name: %v", err)
	}
	if first != "Grace" || last != "Hopper" {
		t.Fatalf("stored %q %q, want the trimmed name", first, last)
	}
	described, err := adapter.Describe(ctx, session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if described.FirstName != "Grace" || described.LastName != "Hopper" {
		t.Fatalf("described as %q %q", described.FirstName, described.LastName)
	}
	if _, _, err := adapter.SaveName(ctx, session.UserID, strings.Repeat("a", 500), ""); err == nil {
		t.Fatal("a name past the limit was stored")
	}
}

func TestTheVerificationLinkFromRegistrationVerifiesOnce(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	email, session := signedIn(t, adapter)
	link := tokenIn(t, lastEmail(t, email, "verify-email"))

	// Registration just sent one, so asking again inside the minute is a
	// countdown rather than a second email.
	var cooldown *api.CooldownError
	if err := adapter.RequestTokenEmail(ctx, "verify_email", email); !errors.As(err, &cooldown) || cooldown.RetryAfter <= 0 {
		t.Fatalf("a resend inside the cooldown: %v, want a countdown", err)
	}

	if err := adapter.ConfirmEmailVerification(ctx, link); err != nil {
		t.Fatalf("verifying: %v", err)
	}
	if err := adapter.ConfirmEmailVerification(ctx, link); !errors.Is(err, api.ErrTokenUsed) {
		t.Fatalf("the same link twice: %v, want used", err)
	}
	if err := adapter.ConfirmEmailVerification(ctx, "never-issued"); !errors.Is(err, api.ErrTokenInvalid) {
		t.Fatalf("a link nobody sent: %v, want invalid", err)
	}
	described, err := adapter.Describe(ctx, session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if !described.EmailVerified {
		t.Fatal("the address is not verified after the link was followed")
	}
}

func TestAMagicLinkSignsInOnce(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	email, session := signedIn(t, adapter)

	if err := adapter.RequestTokenEmail(ctx, "magic_link", email); err != nil {
		t.Fatalf("requesting: %v", err)
	}
	link := tokenIn(t, lastEmail(t, email, "magic-link"))

	signed, err := adapter.ConsumeMagicLink(ctx, link)
	if err != nil {
		t.Fatalf("following the link: %v", err)
	}
	if signed.UserID != session.UserID || signed.SessionToken == "" {
		t.Fatalf("the link signed in as %+v, want %s", signed, session.UserID)
	}
	if _, err := adapter.ConsumeMagicLink(ctx, link); !errors.Is(err, api.ErrTokenUsed) {
		t.Fatalf("the same link twice: %v, want used", err)
	}
}

func TestAnEmailedCodeSignsInAndAWrongOneIsNamed(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	email, session := signedIn(t, adapter)

	if err := adapter.RequestTokenEmail(ctx, "otp", email); err != nil {
		t.Fatalf("requesting: %v", err)
	}
	code := codeIn(t, lastEmail(t, email, "otp"))

	if _, err := adapter.ConsumeOTP(ctx, email, wrongCode(code)); !errors.Is(err, api.ErrCodeIncorrect) {
		t.Fatalf("a wrong code: %v, want it named", err)
	}
	signed, err := adapter.ConsumeOTP(ctx, email, code)
	if err != nil {
		t.Fatalf("the right code: %v", err)
	}
	if signed.UserID != session.UserID {
		t.Fatalf("the code signed in as %q, want %q", signed.UserID, session.UserID)
	}
}

func TestAPasswordResetReplacesThePassword(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	email := registered(t, adapter)

	if err := adapter.RequestTokenEmail(ctx, "password_reset", email); err != nil {
		t.Fatalf("requesting: %v", err)
	}
	link := tokenIn(t, lastEmail(t, email, "password-reset"))

	if err := adapter.ConfirmPasswordReset(ctx, link, "short"); err == nil {
		t.Fatal("a password too short to keep was accepted")
	}
	const replacement = "an entirely different passphrase"
	if err := adapter.ConfirmPasswordReset(ctx, link, replacement); err != nil {
		t.Fatalf("resetting: %v", err)
	}
	if _, err := adapter.Authenticate(ctx, email, adapterPassword); !errors.Is(err, api.ErrCredentialsRejected) {
		t.Fatalf("the old password still signs in: %v", err)
	}
	if _, err := adapter.Authenticate(ctx, email, replacement); err != nil {
		t.Fatalf("the new password does not sign in: %v", err)
	}
}

func TestATokenEmailForNobodySendsNothingAndSaysNothing(t *testing.T) {
	ctx := context.Background()
	adapter := wiredIdentity()
	nobody := "nobody-" + id.New().String() + "@example.com"

	for _, kind := range []string{"verify_email", "password_reset", "magic_link", "otp"} {
		if err := adapter.RequestTokenEmail(ctx, kind, nobody); err != nil {
			t.Fatalf("%s for an unknown address: %v, want the same answer as a known one", kind, err)
		}
	}
	if sent := emailsTo(t, nobody); sent != 0 {
		t.Fatalf("%d email(s) queued for an address with no account", sent)
	}

	var invalid *api.ValidationError
	if err := adapter.RequestTokenEmail(ctx, "carrier_pigeon", nobody); !errors.As(err, &invalid) ||
		invalid.Fields[0].Field != "kind" {
		t.Fatalf("an unknown kind: %v, want it refused by name", err)
	}
}

// wrongCode is a six-digit code guaranteed not to be the one given.
func wrongCode(code string) string {
	if code == "000000" {
		return "111111"
	}
	return "000000"
}
