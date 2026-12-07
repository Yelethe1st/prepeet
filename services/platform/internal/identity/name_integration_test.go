//go:build integration

package identity_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
)

// Saving what somebody is called, against real PostgreSQL. The answer is
// what was stored, so an interface never shows a copy the server does not
// have; both halves travel together, so "clear my surname" is a thing a person
// can say; and an empty half is stored as nobody having said.

func storedName(t *testing.T, userID string) identity.Name {
	t.Helper()
	user, err := identity.NewRepository(pool).FindUserByID(context.Background(), userID)
	if err != nil {
		t.Fatalf("reading the user: %v", err)
	}
	return user.Name
}

func TestASavedNameIsAnsweredAsStored(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())

	saved, err := service.SaveName(ctx, session.UserID, identity.Name{First: "  Ada ", Last: "Lovelace\t"})
	if err != nil {
		t.Fatalf("saving: %v", err)
	}
	want := identity.Name{First: "Ada", Last: "Lovelace"}
	if saved != want {
		t.Fatalf("answered %+v, want the trimmed %+v", saved, want)
	}
	if stored := storedName(t, session.UserID); stored != want {
		t.Fatalf("stored %+v, want %+v", stored, want)
	}
}

func TestClearingTheSurnameLeavesOnlyTheFirstName(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())
	if _, err := service.SaveName(ctx, session.UserID, identity.Name{First: "Ada", Last: "Lovelace"}); err != nil {
		t.Fatal(err)
	}

	if _, err := service.SaveName(ctx, session.UserID, identity.Name{First: "Ada", Last: "   "}); err != nil {
		t.Fatalf("clearing: %v", err)
	}
	if stored := storedName(t, session.UserID); stored != (identity.Name{First: "Ada"}) {
		t.Fatalf("stored %+v, want the surname cleared and the first name kept", stored)
	}

	// And nobody named at all is a choice too: every surface then falls
	// back to the address.
	if _, err := service.SaveName(ctx, session.UserID, identity.Name{}); err != nil {
		t.Fatalf("clearing both: %v", err)
	}
	if stored := storedName(t, session.UserID); !stored.Empty() {
		t.Fatalf("stored %+v, want no name", stored)
	}
}

func TestANameTheRulesRefuseIsNotStored(t *testing.T) {
	ctx := context.Background()
	service := newService(t)
	session := register(t, service, uniqueAddress())
	if _, err := service.SaveName(ctx, session.UserID, identity.Name{First: "Ada"}); err != nil {
		t.Fatal(err)
	}

	for name, refused := range map[string]struct {
		name identity.Name
		want error
	}{
		"a control character": {identity.Name{First: "Ada\x00"}, identity.ErrNameInvalid},
		"too long":            {identity.Name{Last: strings.Repeat("a", 1_000)}, identity.ErrNameTooLong},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.SaveName(ctx, session.UserID, refused.name); !errors.Is(err, refused.want) {
				t.Fatalf("err = %v, want %v", err, refused.want)
			}
			if stored := storedName(t, session.UserID); stored != (identity.Name{First: "Ada"}) {
				t.Fatalf("a refused name changed what was stored to %+v", stored)
			}
		})
	}
}
