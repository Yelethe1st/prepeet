//go:build integration

package main

import (
	"context"
	"errors"
	"testing"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// The data-request port as the server composes it: a request the privacy
// rules refuse comes back as a field error the screen can show, and a filed
// one carries the owner the person is told answers it.

func TestAFiledRequestCarriesItsOwnerAndComesBackInTheList(t *testing.T) {
	ctx := context.Background()
	someone := id.New().String()
	if _, err := usagePool.Exec(ctx, `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		someone, "privacy-"+someone+"@example.com"); err != nil {
		t.Fatalf("seeding: %v", err)
	}
	adapter := privacyAdapter{store: privacy.NewStore(usagePool)}

	filed, err := adapter.FileDataRequest(ctx, someone, "export", "")
	if err != nil {
		t.Fatalf("filing: %v", err)
	}
	if filed.State != "received" || filed.Owner != privacy.Owner || filed.Kind != "export" {
		t.Fatalf("filed = %+v", filed)
	}
	mine, err := adapter.MyDataRequests(ctx, someone)
	if err != nil || len(mine) != 1 || mine[0].ID != filed.ID || mine[0].Owner != privacy.Owner {
		t.Fatalf("mine = %+v, err %v", mine, err)
	}
}

func TestARequestTheRulesRefuseIsAFieldError(t *testing.T) {
	adapter := privacyAdapter{store: privacy.NewStore(usagePool)}
	cases := []struct {
		kind, detail, field, code string
	}{
		{"correction", "", "detail", "DETAIL_REQUIRED"},
		{"export", "please", "detail", "DETAIL_NOT_ASKED"},
		{"everything", "", "kind", "KIND_UNKNOWN"},
	}
	for _, c := range cases {
		_, err := adapter.FileDataRequest(context.Background(), id.New().String(), c.kind, c.detail)
		var invalid *api.ValidationError
		if !errors.As(err, &invalid) || invalid.Fields[0].Field != c.field || invalid.Fields[0].Code != c.code {
			t.Errorf("%s/%q: err = %v, want %s on %s", c.kind, c.detail, err, c.code, c.field)
		}
	}
}
