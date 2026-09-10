//go:build integration

package content_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
)

// The loader against the real registry: git authors, the loader publishes,
// and the registry's guarantees hold against it like against anybody else.

func loader(t *testing.T, validators map[string]content.Validator) *content.Loader {
	t.Helper()
	// The loader's principals are real accounts - the audit trail's foreign
	// key insists, correctly, that an actor exists - so the harness's seeded
	// author and reviewer serve as the drafting and publishing services.
	return content.NewLoader(content.NewStore(pool), validators, authorID, reviewerID)
}

// envelopeFile writes one artifact file into dir.
func envelopeFile(t *testing.T, dir, name string, envelope content.Envelope) {
	t.Helper()
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("encoding: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
		t.Fatalf("writing: %v", err)
	}
}

func TestTheShippedArtifactsPublishAndResolve(t *testing.T) {
	// The real directory, the real files: what `contentctl publish` runs in
	// every environment. Read across the module boundary, hence -count=1.
	ctx := context.Background()
	load := loader(t, nil)

	outcomes, err := load.LoadDirectory(ctx, os.DirFS("../../../intelligence/artifacts"))
	if err != nil {
		t.Fatalf("loading the shipped artifacts: %v", err)
	}
	if len(outcomes) == 0 {
		t.Fatal("the shipped directory published nothing")
	}

	resolved, err := content.NewStore(pool).Resolve(ctx, "catalog", "")
	if err != nil {
		t.Fatalf("the catalogue did not resolve after loading: %v", err)
	}
	if resolved.Type != "catalogue" || resolved.Version == "" {
		t.Fatalf("resolved = %+v", resolved)
	}

	// Idempotence: the second run publishes nothing and changes nothing.
	again, err := load.LoadDirectory(ctx, os.DirFS("../../../intelligence/artifacts"))
	if err != nil {
		t.Fatalf("second load: %v", err)
	}
	for _, outcome := range again {
		if outcome.Action != "unchanged" {
			t.Fatalf("the second run did %s to %s@%s", outcome.Action, outcome.Reference, outcome.Version)
		}
	}
}

func TestAnEditedFileUnderAPublishedVersionIsRefused(t *testing.T) {
	// The in-place mutation the registry exists to prevent, attempted through
	// the loader's own front door.
	ctx := context.Background()
	dir := t.TempDir()
	load := loader(t, nil)

	envelopeFile(t, dir, "thing@1.json", content.Envelope{
		Type: "plan", Reference: "loader_thing", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"stages":["a"]}`),
	})
	if _, err := load.LoadDirectory(ctx, os.DirFS(dir)); err != nil {
		t.Fatalf("first publish: %v", err)
	}

	envelopeFile(t, dir, "thing@1.json", content.Envelope{
		Type: "plan", Reference: "loader_thing", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"stages":["a","sneaky"]}`),
	})
	if _, err := load.LoadDirectory(ctx, os.DirFS(dir)); !errors.Is(err, content.ErrArtifactMutated) {
		t.Fatalf("an edited published version = %v, want ErrArtifactMutated", err)
	}

	// A new version is the legitimate path, and it moves the pointer.
	envelopeFile(t, dir, "thing@2.json", content.Envelope{
		Type: "plan", Reference: "loader_thing", Version: "1.1.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"stages":["a","b"]}`),
	})
	envelopeFile(t, dir, "thing@1.json", content.Envelope{
		Type: "plan", Reference: "loader_thing", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"stages":["a"]}`),
	})
	if _, err := load.LoadDirectory(ctx, os.DirFS(dir)); err != nil {
		t.Fatalf("publishing the new version: %v", err)
	}
	resolved, err := content.NewStore(pool).Resolve(ctx, "loader_thing", "")
	if err != nil || resolved.Version != "1.1.0" {
		t.Fatalf("resolve after new version = %+v, %v", resolved, err)
	}
}

func TestAValidatorRefusesABodyBeforeItEntersTheRegistry(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	load := loader(t, map[string]content.Validator{
		"strict": func(json.RawMessage) error { return errors.New("no") },
	})

	envelopeFile(t, dir, "bad@1.json", content.Envelope{
		Type: "strict", Reference: "loader_bad", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{}`),
	})
	if _, err := load.LoadDirectory(ctx, os.DirFS(dir)); err == nil {
		t.Fatal("the refused body was loaded anyway")
	}
	if _, err := content.NewStore(pool).Resolve(ctx, "loader_bad", ""); !errors.Is(err, content.ErrNotFound) {
		t.Fatal("the refused body reached the registry")
	}
}

func TestAnAlreadyPublishedArtifactIsNotRevalidatedUnderTodaysRules(t *testing.T) {
	// The deploy break this ordering caused. A validator tightened after an
	// artifact was published would refuse that artifact on the next deploy,
	// even though nothing about it had changed and the registry had already
	// accepted it.
	//
	// Re-validating is re-litigating a decision already taken. Worse, the only
	// way out is to migrate every historical artifact, and migrating a
	// material artifact is a governance-gated activity that cannot run on a
	// deploy's timetable. So a tightened validator would hold every deploy
	// hostage to an approval queue.
	//
	// What must still be validated is anything new or changed, which the
	// tests below cover.
	ctx := context.Background()
	dir := t.TempDir()
	envelope := content.Envelope{
		Type: "prompt", Reference: "prompt/legacy-shape", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"shape":"old"}`),
	}
	envelopeFile(t, dir, "legacy.json", envelope)

	// Published when the validator accepted it.
	permissive := map[string]content.Validator{
		"prompt": func(json.RawMessage) error { return nil },
	}
	if _, err := loader(t, permissive).LoadDirectory(ctx, os.DirFS(dir)); err != nil {
		t.Fatalf("publishing under the old rules: %v", err)
	}

	// The rules tighten. The file has not changed.
	strict := map[string]content.Validator{
		"prompt": func(json.RawMessage) error {
			return errors.New("this shape is no longer accepted")
		},
	}
	outcomes, err := loader(t, strict).LoadDirectory(ctx, os.DirFS(dir))
	if err != nil {
		t.Fatalf("a tightened validator broke the redeploy of an unchanged artifact: %v", err)
	}
	if len(outcomes) != 1 || outcomes[0].Action != "unchanged" {
		t.Fatalf("outcomes = %+v", outcomes)
	}
}

func TestOneUnpublishableArtifactDoesNotTakeDownTheRest(t *testing.T) {
	// LoadDirectory used to stop at the first failure. Files are walked in
	// sorted order, so one bad artifact silently took down every artifact
	// sorted after it, and a deploy would end with a partial content set that
	// nothing announced: the run failed, so nobody looked at what had
	// published before it did.
	//
	// A deploy should publish everything it can and name everything it cannot.
	ctx := context.Background()
	dir := t.TempDir()
	envelopeFile(t, dir, "a-good.json", content.Envelope{
		Type: "prompt", Reference: "prompt/first-good", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"ok":true}`),
	})
	envelopeFile(t, dir, "b-bad.json", content.Envelope{
		Type: "prompt", Reference: "prompt/the-bad-one", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"ok":false}`),
	})
	envelopeFile(t, dir, "c-good.json", content.Envelope{
		Type: "prompt", Reference: "prompt/sorted-after-the-bad-one", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"ok":true}`),
	})

	picky := map[string]content.Validator{
		"prompt": func(body json.RawMessage) error {
			var doc struct {
				OK bool `json:"ok"`
			}
			if err := json.Unmarshal(body, &doc); err != nil {
				return err
			}
			if !doc.OK {
				return errors.New("refused")
			}
			return nil
		},
	}

	outcomes, err := loader(t, picky).LoadDirectory(ctx, os.DirFS(dir))
	if err == nil {
		t.Fatal("a directory with an unpublishable artifact reported success")
	}

	published := map[string]bool{}
	for _, outcome := range outcomes {
		if outcome.Action == "published" {
			published[outcome.Reference] = true
		}
	}
	if !published["prompt/first-good"] {
		t.Fatalf("the artifact before the failure did not publish: %+v", outcomes)
	}
	if !published["prompt/sorted-after-the-bad-one"] {
		t.Fatalf("one bad artifact took down the ones after it: %+v", outcomes)
	}
	// And the failure names the artifact, because a deploy log that says only
	// "validation refused the body" sends somebody to read five files.
	if !strings.Contains(err.Error(), "the-bad-one") && !strings.Contains(err.Error(), "b-bad.json") {
		t.Fatalf("the error does not name what failed: %v", err)
	}
}

func TestASupersededVersionStillInTheTreeIsNotRevalidated(t *testing.T) {
	// The half of the rule above that was missing, and a schema migration is
	// exactly where it bites.
	//
	// A tightened validator is usually tightened *by* publishing a successor:
	// plan schema 2.0 lands and 1.0 stops parsing. The predecessor's file has
	// to stay in the authoring tree, because the publication gate resolves a
	// rollback plan against that tree and refuses a plan naming a version it
	// cannot find. So the tree necessarily holds a file the current validator
	// refuses.
	//
	// The unchanged check asked whether this file was the *current* version
	// rather than whether it was published at all, so the moment the successor
	// took the pointer the predecessor fell through to validation and every
	// later deploy failed. Two gates that each hold on their own could not
	// hold together.
	ctx := context.Background()
	dir := t.TempDir()
	first := content.Envelope{
		Type: "prompt", Reference: "prompt/migrating-shape", Version: "1.0.0",
		SchemaVersion: "1.0", Body: json.RawMessage(`{"schema":"1.0"}`),
	}
	envelopeFile(t, dir, "shape@1.0.0.json", first)

	permissive := map[string]content.Validator{
		"prompt": func(json.RawMessage) error { return nil },
	}
	if _, err := loader(t, permissive).LoadDirectory(ctx, os.DirFS(dir)); err != nil {
		t.Fatalf("publishing the predecessor: %v", err)
	}

	// The successor lands, and with it a validator that only accepts 2.0.
	second := content.Envelope{
		Type: "prompt", Reference: "prompt/migrating-shape", Version: "2.0.0",
		SchemaVersion: "2.0", Body: json.RawMessage(`{"schema":"2.0"}`),
	}
	envelopeFile(t, dir, "shape@2.0.0.json", second)
	strict := map[string]content.Validator{
		"prompt": func(body json.RawMessage) error {
			if strings.Contains(string(body), `"2.0"`) {
				return nil
			}
			return errors.New("only schema 2.0 is accepted now")
		},
	}

	outcomes, err := loader(t, strict).LoadDirectory(ctx, os.DirFS(dir))
	if err != nil {
		t.Fatalf("the migration refused its own predecessor: %v", err)
	}
	actions := map[string]string{}
	for _, outcome := range outcomes {
		actions[outcome.Version] = outcome.Action
	}
	if actions["1.0.0"] != "unchanged" {
		t.Errorf("the superseded version was %q, want unchanged: a published artifact "+
			"nobody edited was re-litigated under rules written after it",
			actions["1.0.0"])
	}
	if actions["2.0.0"] != "published" {
		t.Errorf("the successor was %q, want published", actions["2.0.0"])
	}

	// And the deploy after that, with nothing changed at all, is quiet.
	again, err := loader(t, strict).LoadDirectory(ctx, os.DirFS(dir))
	if err != nil {
		t.Fatalf("the redeploy failed: %v", err)
	}
	for _, outcome := range again {
		if outcome.Action != "unchanged" {
			t.Errorf("%s@%s was %q on a redeploy that changed nothing",
				outcome.Reference, outcome.Version, outcome.Action)
		}
	}
}
