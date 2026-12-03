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
	adapter := privacyAdapter{store: privacy.NewStore(usagePool), exporter: fixedExport{body: []byte(`{"format":"prepeet-data-export/1"}`)}}

	filed, err := adapter.FileDataRequest(ctx, someone, "export", "")
	if err != nil {
		t.Fatalf("filing: %v", err)
	}
	if filed.State != "completed" || filed.Owner != privacy.Owner || filed.Kind != "export" {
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

// fixedExport stands in for the assembler, so the adapter's own behaviour
// is what is tested: an export request is answered with whatever the
// assembler produced, and a failure leaves it for the privacy team.
type fixedExport struct {
	body []byte
	err  error
}

func (f fixedExport) Assemble(context.Context, string) ([]byte, error) { return f.body, f.err }

func seededPerson(t *testing.T) string {
	t.Helper()
	someone := id.New().String()
	if _, err := usagePool.Exec(context.Background(), `INSERT INTO identity.users (id, email) VALUES ($1, $2)`,
		someone, "privacy-"+someone+"@example.com"); err != nil {
		t.Fatalf("seeding: %v", err)
	}
	return someone
}

func TestAnExportRequestIsAnsweredWithItsCopyAtOnce(t *testing.T) {
	ctx := context.Background()
	someone := seededPerson(t)
	body := []byte(`{"format":"prepeet-data-export/1","account":{"id":"x"}}`)
	adapter := privacyAdapter{store: privacy.NewStore(usagePool), exporter: fixedExport{body: body}}

	filed, err := adapter.FileDataRequest(ctx, someone, "export", "")
	if err != nil {
		t.Fatal(err)
	}
	if filed.State != "completed" || filed.Export == nil || filed.Export.ByteSize != len(body) {
		t.Fatalf("filed = %+v", filed)
	}
	copyOf, err := adapter.DownloadDataExport(ctx, someone, filed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(copyOf.Content) != string(body) || copyOf.Format != "prepeet-data-export/1" || copyOf.Digest != filed.Export.Digest {
		t.Fatalf("downloaded %+v", copyOf)
	}
	if _, err := adapter.DownloadDataExport(ctx, seededPerson(t), filed.ID); !errors.Is(err, api.ErrDataExportMissing) {
		t.Fatalf("another person: err = %v", err)
	}
}

func TestAnExportThatCannotBeAssembledWaitsForThePrivacyTeam(t *testing.T) {
	ctx := context.Background()
	someone := seededPerson(t)
	adapter := privacyAdapter{store: privacy.NewStore(usagePool), exporter: fixedExport{err: errors.New("documents unreachable")}}

	filed, err := adapter.FileDataRequest(ctx, someone, "export", "")
	if err != nil {
		t.Fatalf("filing failed with the assembly: %v", err)
	}
	// Filed, and received: a person's request is never lost to a failed
	// read, and a partial copy is never passed off as complete.
	if filed.State != "received" || filed.Export != nil {
		t.Fatalf("filed = %+v", filed)
	}
	queue, err := privacy.NewStore(usagePool).Queue(ctx, seededPerson(t))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, queued := range queue {
		found = found || queued.ID == filed.ID
	}
	if !found {
		t.Fatal("the unanswered export is not on the privacy team's queue")
	}
}

func TestOnlyAnExportRequestIsAssembled(t *testing.T) {
	ctx := context.Background()
	adapter := privacyAdapter{store: privacy.NewStore(usagePool), exporter: fixedExport{err: errors.New("must not be called")}}
	filed, err := adapter.FileDataRequest(ctx, seededPerson(t), "deletion", "")
	if err != nil || filed.State != "received" || filed.Export != nil {
		t.Fatalf("filed = %+v, err %v", filed, err)
	}
}
