//go:build integration

package identity_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The ways a provider sign-in fails, and the one way its creation races,
// against real PostgreSQL. The happy paths and the state checks are in
// oauth_integration_test.go; these are the branches no test reached.

// contestedRepository lets another sign-in win the race to create an account
// at the exact moment this one tries to, so the losing branch runs every time
// rather than whenever two goroutines happen to collide. The winner's insert
// is real, and so is the unique index the loser then fails on.
type contestedRepository struct {
	*identity.PostgresRepository
	winner    string
	createErr error
}

func (r *contestedRepository) CreateUserWithOAuthIdentity(
	ctx context.Context, userID, email, provider, subject string, name identity.Name,
) error {
	if r.winner != "" {
		if err := r.PostgresRepository.CreateUserWithOAuthIdentity(
			ctx, r.winner, email, provider, subject, name); err != nil {
			return err
		}
	}
	if r.createErr != nil {
		return r.createErr
	}
	return r.PostgresRepository.CreateUserWithOAuthIdentity(ctx, userID, email, provider, subject, name)
}

func contestedService(repo *contestedRepository, provider *stubProvider) *identity.Service {
	return identity.NewService(repo.PostgresRepository, time.Now).
		WithOAuth(repo, map[string]identity.Provider{"google": provider})
}

// signIn runs one complete round trip and answers the callback's result.
func signIn(t *testing.T, service *identity.Service) (identity.Session, error) {
	t.Helper()
	ctx := context.Background()
	begun, err := service.BeginOAuth(ctx, "google", "")
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	session, _, err := service.CompleteOAuth(ctx, "google", begun.State, "auth-code", begun.Transaction)
	return session, err
}

func TestTheLoserOfACreationRaceSignsIntoTheWinnersAccount(t *testing.T) {
	winner := id.New().String()
	repo := &contestedRepository{PostgresRepository: identity.NewRepository(pool), winner: winner}
	service := contestedService(repo, &stubProvider{identity: identity.ProviderIdentity{
		Subject: "google-" + id.New().String(), Email: newAddress(), EmailVerified: true,
	}})

	session, err := signIn(t, service)
	if err != nil {
		t.Fatalf("losing the race failed the sign-in rather than finding the account: %v", err)
	}
	if session.UserID != winner {
		t.Fatalf("signed in as %s, want the account the winner created (%s)", session.UserID, winner)
	}
}

func TestAnAccountThatCannotBeCreatedIsRefusedAndStrandsNoAddress(t *testing.T) {
	address := newAddress()
	repo := &contestedRepository{PostgresRepository: identity.NewRepository(pool),
		createErr: errors.New("the database refused the write")}
	service := contestedService(repo, &stubProvider{identity: identity.ProviderIdentity{
		Subject: "google-" + id.New().String(), Email: address, EmailVerified: true,
	}})

	if _, err := signIn(t, service); err == nil {
		t.Fatal("a sign-in whose account was never created issued a session")
	}
	// Nobody won a race, so there is nothing to read back, and the address
	// is still free for the next attempt.
	if _, _, err := repo.FindCredentialsByEmail(context.Background(), address); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("the address was taken by a failed sign-in: %v", err)
	}
}

func TestAProviderThatWillNotExchangeTheCodeSignsNobodyIn(t *testing.T) {
	service := oauthService(t, &stubProvider{err: errors.New("invalid_grant")})
	if _, err := signIn(t, service); err == nil {
		t.Fatal("a refused exchange issued a session")
	}
}

func TestAProviderAccountWithNoSubjectSignsNobodyIn(t *testing.T) {
	// The subject is the key every later sign-in finds the person by; an
	// account created without one could never be found again.
	service := oauthService(t, &stubProvider{identity: identity.ProviderIdentity{
		Email: newAddress(), EmailVerified: true,
	}})
	if _, err := signIn(t, service); err == nil {
		t.Fatal("an identity with no subject issued a session")
	}
}

func TestANewProviderAccountWithNoAddressCreatesNobody(t *testing.T) {
	// Nothing else identifies a new person: no account exists to link, and
	// one created without an address could not be told apart or reached.
	subject := "google-" + id.New().String()
	service := oauthService(t, &stubProvider{identity: identity.ProviderIdentity{
		Subject: subject, EmailVerified: true,
	}})
	if _, err := signIn(t, service); err == nil {
		t.Fatal("an identity with no address created an account")
	}
	if linked, err := identity.NewRepository(pool).FindOAuthIdentity(
		context.Background(), "google", subject); !errors.Is(err, identity.ErrNotFound) || linked != "" {
		t.Fatalf("the subject was linked to %q (%v)", linked, err)
	}
}

func TestACallbackForAnUnknownProviderIsRefusedBeforeAnythingIsSpent(t *testing.T) {
	ctx := context.Background()
	service := oauthService(t, &stubProvider{identity: identity.ProviderIdentity{
		Subject: "google-" + id.New().String(), Email: newAddress(), EmailVerified: true,
	}})
	begun, err := service.BeginOAuth(ctx, "google", "")
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, _, err := service.CompleteOAuth(ctx, "okta", begun.State, "auth-code", begun.Transaction); !errors.Is(err, identity.ErrOAuthProviderUnknown) {
		t.Fatalf("err = %v, want the provider refused", err)
	}
	// Refused before the state was consumed, so the real callback, which
	// names the provider it was begun with, still completes.
	if _, _, err := service.CompleteOAuth(ctx, "google", begun.State, "auth-code", begun.Transaction); err != nil {
		t.Fatalf("the genuine callback was spent by a refused one: %v", err)
	}
}

func TestASensitiveReadInAWorkspaceIsRecordedAgainstIt(t *testing.T) {
	ctx := context.Background()
	repo := identity.NewRepository(pool)
	service := identity.NewService(repo, time.Now)
	outcome, err := service.Register(ctx, identity.RegisterInput{
		Email: emailFor(t), Password: goodPassword,
		AccountType: identity.AccountOrganisation, OrganisationName: "Audit Test Org",
	})
	if err != nil {
		t.Fatalf("registering the organisation: %v", err)
	}
	subject := id.New().String()

	// A recruiter reading a candidate's transcript is a read inside a
	// workspace, and the tenant policy on audit.events only admits it with
	// the workspace set on the connection the row is written on.
	if err := service.RecordSensitiveRead(ctx, identity.SensitiveRead{
		ActorID: outcome.UserID, TenantID: outcome.TenantID, Action: "GetTranscript",
		SubjectType: "session", SubjectID: subject, Outcome: "allowed", RequestID: "req-tenanted",
	}); err != nil {
		t.Fatalf("RecordSensitiveRead: %v", err)
	}

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	var tenant string
	if err := admin.QueryRow(ctx,
		`SELECT tenant_id::text FROM audit.events WHERE subject_id = $1`, subject).Scan(&tenant); err != nil {
		t.Fatalf("no audit row was written for the read: %v", err)
	}
	if tenant != outcome.TenantID {
		t.Fatalf("the read was recorded against tenant %q, want %q", tenant, outcome.TenantID)
	}
}
