//go:build integration

package content_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
)

// What the registry refuses, against real PostgreSQL. The lifecycle tests
// walk the paths that succeed; these are the ones a catalogue author, a
// reviewer racing another, or a damaged row would take.

func TestAPinnedBodyThatNoLongerMatchesItsDigestIsNeverServed(t *testing.T) {
	// A session's record quotes whatever its pin resolves to. If the stored
	// body has changed under the digest, serving it would put words into a
	// past interview, so the read refuses rather than returning it. Published
	// rows cannot be edited even by the migrator, so the damage is done to a
	// draft, whose body the trigger leaves editable; the read checks every
	// row alike.
	ctx := context.Background()
	draft := draftFor(t, reference(t), "1.0.0", "original")

	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx,
		`UPDATE content.artifacts SET body = '{"tone":"structured","marker":"altered"}' WHERE id = $1`,
		draft.ID); err != nil {
		t.Fatalf("damaging the body: %v", err)
	}

	if _, err := content.NewStore(pool).GetByDigest(ctx, draft.Digest, ""); !errors.Is(err, content.ErrDigestMismatch) {
		t.Fatalf("err = %v, want the altered body refused as ErrDigestMismatch", err)
	}
}

func TestADigestNothingWasPublishedUnderIsNotFound(t *testing.T) {
	digest, err := content.DigestOf(json.RawMessage(`{"never":"drafted"}`))
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	if _, err := content.NewStore(pool).GetByDigest(context.Background(), digest, ""); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestABodyThatIsNotJSONCannotBeDrafted(t *testing.T) {
	// The digest is computed over the canonical JSON; a body with no
	// canonical form has no identity to pin, so nothing is written.
	_, err := content.NewStore(pool).CreateDraft(context.Background(), content.Draft{
		Type: "persona", Reference: reference(t), Version: "1.0.0", SchemaVersion: "1.0",
		Body: json.RawMessage(`{"tone":`), CreatedBy: authorID,
	})
	if err == nil {
		t.Fatal("a body that is not JSON was drafted")
	}
	if versions, err := content.NewStore(pool).Versions(context.Background(), reference(t), ""); err != nil || len(versions) != 0 {
		t.Fatalf("the refused draft left %d versions behind (%v)", len(versions), err)
	}
}

func TestTransitionCannotPublishAndCannotSkipReview(t *testing.T) {
	ctx := context.Background()
	store := content.NewStore(pool)
	draft := draftFor(t, reference(t), "1.0.0", "unreviewed")

	// Publication has duties Transition does not enforce (two people, the
	// pointer, the audit row), so the general move refuses it even from
	// approved.
	if _, err := store.Transition(ctx, approve(t, draft), content.StatusPublished); err == nil {
		t.Fatal("Transition published a version, bypassing the separation of duties")
	}

	other := draftFor(t, reference(t), "1.0.1", "skipping")
	if _, err := store.Transition(ctx, other, content.StatusApproved); err == nil {
		t.Fatal("a draft was approved without being validated")
	}
	still, err := store.Get(ctx, other.ID, "")
	if err != nil || still.Status != content.StatusDraft {
		t.Fatalf("the refused move left the draft as %s (%v)", still.Status, err)
	}
}

func TestAMoveFromAStatusThatHasSinceChangedIsRefusedAsStale(t *testing.T) {
	// Two reviewers hold the same draft; the first moves it. The second's
	// copy still says draft, which is a legal place to move from, so only
	// the database can tell it is out of date.
	ctx := context.Background()
	store := content.NewStore(pool)
	held := draftFor(t, reference(t), "1.0.0", "contested")

	if _, err := store.Transition(ctx, held, content.StatusValidating); err != nil {
		t.Fatalf("first move: %v", err)
	}
	if _, err := store.Transition(ctx, held, content.StatusValidating); !errors.Is(err, content.ErrStaleStatus) {
		t.Fatalf("err = %v, want the second move refused as stale", err)
	}
}

func TestOnlyAnApprovedVersionCanBePublished(t *testing.T) {
	ctx := context.Background()
	store := content.NewStore(pool)
	ref := reference(t)
	draft := draftFor(t, ref, "1.0.0", "unapproved")

	if _, err := store.Publish(ctx, draft, reviewerID); err == nil {
		t.Fatal("a draft was published without review")
	}
	if _, err := store.Resolve(ctx, ref, ""); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("the refused publication pointed the reference anyway: %v", err)
	}
}

func TestPublishingAVersionTwiceIsRefusedAsStale(t *testing.T) {
	// The second of two reviewers to press publish holds a copy that still
	// says approved. Accepting it would write a second audit row for one
	// publication and repoint the reference at a version already serving.
	ctx := context.Background()
	store := content.NewStore(pool)
	approved := approve(t, draftFor(t, reference(t), "1.0.0", "twice"))

	if _, err := store.Publish(ctx, approved, reviewerID); err != nil {
		t.Fatalf("first publication: %v", err)
	}
	if _, err := store.Publish(ctx, approved, reviewerID); !errors.Is(err, content.ErrStaleStatus) {
		t.Fatalf("err = %v, want the second publication refused as stale", err)
	}
}

func TestRollingBackToAVersionThatNeverExistedIsNotFound(t *testing.T) {
	ctx := context.Background()
	store := content.NewStore(pool)
	ref := reference(t)
	published, err := store.Publish(ctx, approve(t, draftFor(t, ref, "1.0.0", "serving")), reviewerID)
	if err != nil {
		t.Fatalf("publish: %v", err)
	}

	if _, err := store.Rollback(ctx, ref, "0.9.0", "", reviewerID); !errors.Is(err, content.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	// The version serving is untouched: not deprecated, still pointed at.
	current, err := store.Resolve(ctx, ref, "")
	if err != nil || current.ID != published.ID || current.Status != content.StatusPublished {
		t.Fatalf("the refused rollback moved the reference to %+v (%v)", current, err)
	}
}
