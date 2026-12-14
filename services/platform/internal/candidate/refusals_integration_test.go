//go:build integration

package candidate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/temporal"

	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
)

// What the candidate's own records refuse or order, against real PostgreSQL:
// the branches the happy-path tests beside these never reached.

func TestARefusedSaveLeavesTheProfileAsItWas(t *testing.T) {
	// Saving replaces the whole record, so a save refused halfway through
	// validation must not have replaced anything.
	ctx := context.Background()
	if _, err := service().SaveProfile(ctx, amaraID, candidate.Profile{
		Seniority: "senior", Disciplines: []string{"Go"},
	}); err != nil {
		t.Fatalf("save: %v", err)
	}

	_, err := service().SaveProfile(ctx, amaraID, candidate.Profile{
		Seniority:  "principal",
		QuietHours: candidate.QuietHours{Set: true, StartMinute: 1320, EndMinute: 420, Zone: "Mars/Olympus_Mons"},
	})
	if !errors.Is(err, candidate.ErrTimeZoneUnknown) {
		t.Fatalf("err = %v, want ErrTimeZoneUnknown", err)
	}

	kept, err := service().GetProfile(ctx, amaraID)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if kept.Seniority != "senior" || len(kept.Disciplines) != 1 {
		t.Fatalf("the refused save changed the profile: %+v", kept)
	}
}

func TestImprovementConsentsAreListedByTheirLatestDecision(t *testing.T) {
	// The privacy screen lists what the person did most recently first, and
	// a withdrawal is a decision: withdrawing an old consent brings it to the
	// top, above one given after it was.
	ctx := context.Background()
	store := candidate.NewStore(pool)
	older, newer := id.New().String(), id.New().String()

	for _, session := range []string{older, newer} {
		if err := store.GiveImprovementConsent(ctx, amaraID, session, "1.0.0"); err != nil {
			t.Fatalf("giving: %v", err)
		}
	}
	if _, err := store.WithdrawImprovementConsent(ctx, amaraID, older); err != nil {
		t.Fatalf("withdrawing: %v", err)
	}

	consents, err := store.ImprovementConsents(ctx, amaraID)
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	var order []string
	for _, consent := range consents {
		if consent.SessionID == older || consent.SessionID == newer {
			order = append(order, consent.SessionID)
		}
	}
	if len(order) != 2 || order[0] != older {
		t.Fatalf("order = %v, want the withdrawn consent (%s) first", order, older)
	}
}

func TestRecordingConsentsAreTheOwnersNewestFirst(t *testing.T) {
	// The rows are written by a trigger on interview's session creation,
	// which this package does not own, so they are seeded as that trigger
	// writes them.
	ctx := context.Background()
	earlier, later, theirs := id.New().String(), id.New().String(), id.New().String()
	now := time.Now().UTC().Truncate(time.Microsecond)

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("admin connect: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	for _, row := range []struct {
		session, owner, keeps string
		at                    time.Time
	}{
		{earlier, priyaID, "audio_and_transcript", now.Add(-time.Hour)},
		{later, priyaID, "transcript_only", now},
		{theirs, amaraID, "audio_and_transcript", now.Add(time.Minute)},
	} {
		if _, err := admin.Exec(ctx, `
			INSERT INTO candidate.recording_consents
				(session_id, user_id, recording_preference, consent_version, given_at)
			VALUES ($1, $2, $3, '2.0.0', $4)`, row.session, row.owner, row.keeps, row.at); err != nil {
			t.Fatalf("seeding: %v", err)
		}
	}

	consents, err := candidate.NewStore(pool).RecordingConsents(ctx, priyaID)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	var mine []candidate.RecordingConsent
	for _, consent := range consents {
		if consent.SessionID == theirs {
			t.Fatal("somebody else's recording consent was listed")
		}
		if consent.SessionID == earlier || consent.SessionID == later {
			mine = append(mine, consent)
		}
	}
	if len(mine) != 2 || mine[0].SessionID != later || mine[1].SessionID != earlier {
		t.Fatalf("consents = %+v, want the later session first", mine)
	}
	if mine[0].RecordingPreference != "transcript_only" || mine[0].ConsentVersion != "2.0.0" || !mine[0].GivenAt.Equal(now) {
		t.Fatalf("the evidence did not come back as written: %+v", mine[0])
	}
}

func TestAStoredDocumentCannotBeAborted(t *testing.T) {
	// Abort is for an upload that stalled. The row's own guard would refuse
	// to mark a stored CV failed, but by then the object store has been
	// asked to abort an upload that already completed, answers that there
	// is no such upload, and abort's clean-up deletes the object: the
	// person's CV bytes gone under a record still saying stored. So the
	// refusal must come first, and the object must survive it.
	ctx := context.Background()
	service := documents(t)
	stored := uploadCV(t, service, amaraID, []byte("%PDF-1.7 arrived whole"))

	if err := service.AbortUpload(ctx, amaraID, stored.ID); !errors.Is(err, candidate.ErrDocumentState) {
		t.Fatalf("err = %v, want ErrDocumentState", err)
	}
	versions, err := service.List(ctx, amaraID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, version := range versions {
		if version.ID == stored.ID && version.State != "stored" {
			t.Fatalf("the refused abort left the document %s", version.State)
		}
	}
	if _, err := startS3(t).Head(ctx, storedKey(t, stored.ID)); err != nil {
		t.Fatalf("the stored CV's object did not survive the refused abort: %v", err)
	}
}

func TestAnExtractorThatDeclaresItCannotReadTheDocumentIsNotRetried(t *testing.T) {
	ctx := context.Background()
	stored := uploadCV(t, documents(t), amaraID, []byte("%PDF-1.7 a scanned image"))
	input := candidate.ExtractionInput{DocumentID: stored.ID, CandidateID: amaraID}

	_, err := candidate.NewExtractionActivities(candidate.NewStore(pool), &fakeExtractor{
		failure: &candidate.ExtractFailure{Code: "UNSUPPORTED_DOCUMENT", Message: "no text layer"},
	}).Extract(ctx, input)

	// The code rides to the outcome handler, which marks the document
	// unsupported; retrying would only ask the same question again.
	var application *temporal.ApplicationError
	if !errors.As(err, &application) || !application.NonRetryable() || application.Type() != "UNSUPPORTED_DOCUMENT" {
		t.Fatalf("err = %v, want a non-retryable error typed UNSUPPORTED_DOCUMENT", err)
	}
}

func TestAnExtractorThatMayRecoverIsLeftToRetry(t *testing.T) {
	ctx := context.Background()
	stored := uploadCV(t, documents(t), amaraID, []byte("%PDF-1.7 a busy plane"))
	input := candidate.ExtractionInput{DocumentID: stored.ID, CandidateID: amaraID}

	failure := &candidate.ExtractFailure{Code: "PROVIDER_TIMEOUT", Message: "later", Retryable: true}
	_, err := candidate.NewExtractionActivities(candidate.NewStore(pool), &fakeExtractor{failure: failure}).
		Extract(ctx, input)

	var application *temporal.ApplicationError
	if errors.As(err, &application) && application.NonRetryable() {
		t.Fatalf("a retryable failure was made final: %v", err)
	}
	if !errors.Is(err, failure) {
		t.Fatalf("err = %v, want the extractor's own failure passed through", err)
	}
}

func TestFactsForADocumentAlreadyDecidedAreNotStored(t *testing.T) {
	// A replay of StoreFacts arriving after the document was marked
	// unsupported must not leave proposals beside that verdict: the whole
	// write is refused, facts and all.
	ctx := context.Background()
	stored := uploadCV(t, documents(t), priyaID, []byte("%PDF-1.7 decided"))
	activities := candidate.NewExtractionActivities(candidate.NewStore(pool), &fakeExtractor{})
	input := candidate.ExtractionInput{DocumentID: stored.ID, CandidateID: priyaID}

	if err := activities.MarkExtractionOutcome(ctx, input, "unsupported"); err != nil {
		t.Fatalf("marking unsupported: %v", err)
	}
	if err := activities.StoreFacts(ctx, input, cvFacts()); !errors.Is(err, candidate.ErrDocumentState) {
		t.Fatalf("err = %v, want ErrDocumentState", err)
	}
	if rows := factRows(t, priyaID, stored.ID); len(rows) != 0 {
		t.Fatalf("%d facts were left beside the unsupported verdict", len(rows))
	}
}
