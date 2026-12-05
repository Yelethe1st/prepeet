package main

// What a finished practice session shows its candidate: results, review,
// delivery, the recording, and the completion that produces them. Split from
// interview_adapter.go by concern (T-08); moved, not changed.
import (
	"context"
	"encoding/json"
	"errors"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
)

// DeliveryBaseline draws the caller's ranges from their own practice
// history, read under their own scope: a screening analysis is a
// tenant's row that scope cannot see, which is the whole guarantee.
func (a interviewAdapter) DeliveryBaseline(ctx context.Context, userID string) (api.BaselineView, error) {
	history, err := a.results.ArticulationHistory(ctx, evaluation.SessionRef{Mode: "practice", CandidateID: userID})
	if err != nil {
		return api.BaselineView{}, err
	}
	baseline := evaluation.DeriveBaseline(history)
	view := api.BaselineView{
		BaselineVersion: baseline.BaselineVersion, SessionsMeasured: baseline.SessionsMeasured,
		MinimumSessions: baseline.MinimumSessions, Ready: baseline.Ready,
		Ranges: map[string][2]float64{}, Note: baseline.Note,
	}
	for metric, span := range baseline.Ranges {
		view.Ranges[metric] = [2]float64{span.Low, span.High}
	}
	return view, nil
}

// Delivery answers the owner's stored delivery analysis, ownership first.
func (a interviewAdapter) Delivery(ctx context.Context, userID, sessionID string) (api.DeliveryAnalysisView, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.DeliveryAnalysisView{}, err
	}
	if _, err := a.sessions.Get(ctx, sessionID, "practice", userID, ""); err != nil {
		if errors.Is(err, interview.ErrNotFound) {
			return api.DeliveryAnalysisView{}, api.ErrSessionMissing
		}
		return api.DeliveryAnalysisView{}, err
	}
	articulation, err := a.results.ArticulationOf(ctx, evaluation.SessionRef{
		SessionID: sessionID, Mode: "practice", CandidateID: userID,
	})
	if errors.Is(err, evaluation.ErrNoArticulation) {
		// No row is not the same as not finished.
		//
		// The workflow records an omission when the session cannot afford an
		// optional stage, and a non-retryable failure when the analyser
		// refuses, and neither writes an analysis. Answering "not ready" to
		// both told the screen to keep polling every five seconds forever and
		// never gave the candidate the reason that was recorded for them.
		return api.DeliveryAnalysisView{}, a.deliveryStanding(ctx, userID, sessionID)
	}
	if err != nil {
		return api.DeliveryAnalysisView{}, err
	}
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: userID}
	given, err := a.results.InsightFeedbackFor(ctx, ref)
	if err != nil {
		return api.DeliveryAnalysisView{}, err
	}
	feedback := make([]api.InsightVerdictView, 0, len(given))
	for _, verdict := range given {
		feedback = append(feedback, api.InsightVerdictView{
			Kind: verdict.Kind, Key: verdict.Key,
			Dimension: verdict.Dimension, Helpful: verdict.Helpful,
		})
	}
	return api.DeliveryAnalysisView{
		SessionID: articulation.SessionID, Status: articulation.Status, Warnings: articulation.Warnings,
		CalculationVersion: articulation.CalculationVersion, PolicyVersion: articulation.PolicyVersion,
		Analysis: articulation.Document, CreatedAt: articulation.CreatedAt,
		Feedback: feedback,
	}, nil
}

// deliveryStanding decides what a missing analysis means.
//
// Pending only while nothing terminal has been recorded. The last outcome for
// the stage wins, because the table is append-only and a retry that succeeded
// after a failure is still a success.
func (a interviewAdapter) deliveryStanding(ctx context.Context, userID, sessionID string) error {
	outcomes, err := a.results.StageOutcomes(ctx, evaluation.SessionRef{
		SessionID: sessionID, Mode: "practice", CandidateID: userID,
	})
	if err != nil {
		// The standing cannot be read, so the honest answer is the one that
		// says nothing has happened yet rather than one that claims a result.
		return api.ErrDeliveryNotReady
	}

	var latest *evaluation.StageOutcome
	for i := range outcomes {
		if outcomes[i].Stage == evaluation.StageArticulation {
			latest = &outcomes[i]
		}
	}
	if latest == nil {
		return api.ErrDeliveryNotReady
	}

	switch {
	case latest.Status == "omitted":
		return api.ErrDeliveryOmitted
	case latest.Status == "failed" && !latest.Retryable:
		return api.ErrDeliveryFailed
	}
	// A retryable failure is still in flight: the workflow will try again.
	return api.ErrDeliveryNotReady
}

// RecordInsightFeedback stores one verdict about one generated insight,
// ownership first, exactly as Delivery reads it.
//
// The digest and policy version come from the analysis that is actually
// stored rather than from the request, so a client cannot attribute a
// verdict to an artifact that did not produce what it was looking at.
func (a interviewAdapter) RecordInsightFeedback(ctx context.Context, userID, sessionID string, verdict api.InsightFeedbackInput) error {
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if err != nil {
		if errors.Is(err, interview.ErrNotFound) {
			return api.ErrSessionMissing
		}
		return err
	}
	// IAM-06: a screening session is answered as missing, like every other
	// practice route, rather than with a refusal that says it exists. The
	// evaluation store's own refusal stays underneath as a second line.
	if session.Mode != "practice" {
		return api.ErrSessionMissing
	}

	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: userID}
	articulation, err := a.results.ArticulationOf(ctx, ref)
	if errors.Is(err, evaluation.ErrNoArticulation) {
		return api.ErrDeliveryNotReady
	}
	if err != nil {
		return err
	}

	// The key has to name something this analysis actually generated.
	//
	// Without this the caller chooses its own keys: the store checks the kind
	// against a closed set and refuses an empty key, and the unique constraint
	// happily accepts every distinct fabricated one. A candidate could write
	// unbounded rows against their own session and, worse, fill QUA-06's
	// per-artifact rates with verdicts about insights nobody was ever shown.
	// The measurement is the point of the table, so a verdict about nothing
	// is not merely junk, it is a wrong answer to the question the table
	// exists to answer.
	// Everything but the verdict itself comes from the stored analysis.
	//
	// The key must name something it generated, and the dimension is read
	// from it rather than accepted: the client used to supply that field and
	// nothing checked it, so a caller could pass a real key with a fabricated
	// dimension and corrupt per-dimension monitoring while passing the key
	// guard. The only thing the candidate actually decides here is whether it
	// described them.
	insight, found := resolveInsight(articulation.Document, verdict.Kind, verdict.Key)
	if !found {
		return api.ErrFeedbackUnknownInsight
	}

	err = a.results.RecordInsightFeedback(ctx, ref, evaluation.InsightVerdict{
		Kind: verdict.Kind, Key: verdict.Key, Dimension: insight.dimension,
		Helpful: verdict.Helpful,
		// The governed revision that generated it, not the transcript. The
		// input digest is unique per session, so aggregating by it would put
		// every candidate in a group of one.
		ArtifactDigest: insight.artifact,
		PolicyVersion:  articulation.PolicyVersion,
		InputDigest:    articulation.InputDigest,
	})
	switch {
	case errors.Is(err, evaluation.ErrScreeningFeedback):
		return api.ErrFeedbackPracticeOnly
	case errors.Is(err, evaluation.ErrUnknownInsightKind):
		return api.ErrFeedbackMissingBody
	}
	return err
}

// generatedInsight is what the stored analysis says about the insight a
// verdict names.
type generatedInsight struct {
	// dimension is the analysis's own attribution, never the client's.
	dimension string
	// artifact is the governed revision that generated it, which is what a
	// rate is aggregated by.
	artifact string
}

// resolveInsight finds the insight a verdict names in the stored analysis.
//
// Read from the document rather than from a list kept here, because the
// document is what the candidate was shown. A key that was valid for one
// session is not valid for another, and only the analysis knows which.
func resolveInsight(document json.RawMessage, kind, key string) (generatedInsight, bool) {
	if len(document) == 0 || key == "" {
		return generatedInsight{}, false
	}

	var analysis struct {
		Coaching struct {
			CoachingVersion string `json:"coaching_version"`
			Priorities      []struct {
				Dimension string `json:"dimension"`
				Drill     string `json:"drill"`
			} `json:"priorities"`
		} `json:"coaching"`
	}
	if err := json.Unmarshal(document, &analysis); err != nil {
		// An analysis that cannot be read is not one that generated this
		// insight. Refusing is the safe direction: the alternative accepts
		// everything the moment the document shape changes.
		return generatedInsight{}, false
	}

	// An analysis that does not say what generated it cannot have a verdict
	// attributed to anything, and "unknown" in the aggregation column is worse
	// than no row: it pools unrelated sessions under one name.
	artifact := analysis.Coaching.CoachingVersion
	if artifact == "" {
		return generatedInsight{}, false
	}

	for _, priority := range analysis.Coaching.Priorities {
		switch kind {
		case evaluation.InsightPriority:
			if priority.Dimension == key {
				return generatedInsight{dimension: priority.Dimension, artifact: artifact}, true
			}
		case evaluation.InsightDrill:
			// Only the drills this session chose. The other five are a menu
			// rather than something generated about this candidate, which is
			// the same rule the delivery screen renders by. The dimension is
			// the priority the drill was chosen for.
			if priority.Drill == key {
				return generatedInsight{dimension: priority.Dimension, artifact: artifact}, true
			}
		}
	}

	// Strengths are in the contract's vocabulary and nothing generates them
	// yet, so no key can name one. When ART-04 produces them this gains a
	// branch; until then accepting one would be accepting anything.
	return generatedInsight{}, false
}

// Review derives the coaching for the owner's evaluated session. The
// derivation is pure and gated: the coaching floor over the stored evidence and
// the sealed input, held to the fact-preservation gate before serving. A
// gate refusal or a missing input is a stated absence with the evaluation
// intact, exactly as PRC-02's third box demands - never a failed request.
func (a interviewAdapter) Review(ctx context.Context, userID, sessionID string) (api.ReviewView, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.ReviewView{}, err
	}
	if _, err := a.sessions.Get(ctx, sessionID, "practice", userID, ""); err != nil {
		if errors.Is(err, interview.ErrNotFound) {
			return api.ReviewView{}, api.ErrSessionMissing
		}
		return api.ReviewView{}, err
	}
	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: userID}
	if _, err := a.results.ResultOf(ctx, ref); err != nil {
		if errors.Is(err, evaluation.ErrNoResult) {
			return api.ReviewView{}, api.ErrResultNotReady
		}
		return api.ReviewView{}, err
	}

	unavailable := func(note string) api.ReviewView {
		return api.ReviewView{
			SessionID: sessionID, CoachingVersion: evaluation.CoachingVersion,
			CoachingAvailable: false, Note: note,
			Answers: []api.AnswerCoachingView{},
		}
	}
	intact := "Coaching could not be derived for this session. Your evaluation is complete and unaffected."

	key, err := objectstore.SealedInputKey("practice", "", userID, sessionID)
	if err != nil {
		return unavailable(intact), nil
	}
	body, err := a.documents.Fetch(ctx, key)
	if err != nil {
		return unavailable(intact), nil
	}
	sealed, err := evaluation.DecodeSealedInput(body)
	if err != nil {
		return unavailable(intact), nil
	}
	spans, err := a.results.List(ctx, ref)
	if err != nil {
		return api.ReviewView{}, err
	}

	review := withModelRewrite(ctx, a.results, ref, sealed, evaluation.Coach(sealed, spans))
	if err := evaluation.ValidateCoaching(sealed, review); err != nil {
		// The gate refused its own floor: a bug worth logging loudly, but
		// never one that touches the stored evaluation.
		return unavailable(intact), nil
	}

	view := api.ReviewView{
		SessionID: review.SessionID, CoachingVersion: review.CoachingVersion,
		CoachingAvailable: true, Answers: make([]api.AnswerCoachingView, 0, len(review.Answers)),
	}
	points := func(from []evaluation.CoachingPoint) []api.CoachingPointView {
		out := make([]api.CoachingPointView, 0, len(from))
		for _, point := range from {
			out = append(out, api.CoachingPointView{Statement: point.Statement, Quote: point.Quote})
		}
		return out
	}
	for _, answer := range review.Answers {
		encoded := api.AnswerCoachingView{
			Sequence:      answer.Sequence,
			Strengths:     points(answer.Strengths),
			Gaps:          points(answer.Gaps),
			Rewrite:       make([]api.RewritePartView, 0, len(answer.Rewrite)),
			RewriteSource: answer.RewriteSource,
		}
		for _, part := range answer.Rewrite {
			encoded.Rewrite = append(encoded.Rewrite, api.RewritePartView{Kind: part.Kind, Text: part.Text})
		}
		view.Answers = append(view.Answers, encoded)
	}
	return view, nil
}

// rewriteReader is what the review needs of the stored model rewrite.
type rewriteReader interface {
	CoachingRewriteOf(ctx context.Context, ref evaluation.SessionRef) (evaluation.CoachingRewrite, error)
}

// withModelRewrite lays a stored model rewrite over the floor's review,
// answer by answer behind the floor's own gate (PRC-02).
//
// Any failure to read or decode it leaves the floor standing, which is the
// coaching every session had before a model rewrite existed and is correct on
// its own: a missing improvement is not a reason to show the candidate an
// error where their coaching should be.
func withModelRewrite(ctx context.Context, stored rewriteReader, ref evaluation.SessionRef,
	sealed evaluation.SealedInput, review evaluation.Review) evaluation.Review {
	attempt, err := stored.CoachingRewriteOf(ctx, ref)
	if err != nil {
		return review
	}
	rewritten, err := evaluation.DecodeRewrite(attempt.Document)
	if err != nil {
		return review
	}
	return evaluation.ApplyRewrite(sealed, review, rewritten)
}

// recordingLinkTTL is how long a playback link lives.
//
// Long enough to open a results page and listen through a long answer,
// short enough that a link copied out of a browser's network tab is not a
// standing grant. The permission is the session cookie; this is a lease.
const recordingLinkTTL = 30 * time.Minute

// Recording answers time-bound links to the owner's own tracks.
//
// Every absence is a state with its own words rather than an error,
// because they mean different things to the person asking: a session that
// chose transcript only kept a promise, and a track that did not reach
// storage is a fault in the capture. Only the second is worth apologising
// for, and conflating them would apologise for keeping a promise.
func (a interviewAdapter) Recording(ctx context.Context, userID, sessionID string) (api.RecordingView, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.RecordingView{}, err
	}
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if err != nil {
		if errors.Is(err, interview.ErrNotFound) {
			return api.RecordingView{}, api.ErrSessionMissing
		}
		return api.RecordingView{}, err
	}
	view := api.RecordingView{SessionID: sessionID, Tracks: []api.RecordingTrackView{}}

	if session.RecordingPreference != "audio_and_transcript" {
		// Nothing was ever captured. Structural rather than remembered:
		// egress never started, so there is no object to presign.
		view.Status = api.RecordingNotRecorded
		return view, nil
	}

	tracks, err := a.sessions.MediaTracks(ctx, session)
	if err != nil {
		return api.RecordingView{}, err
	}
	if len(tracks) == 0 {
		view.Status = api.RecordingPending
		return view, nil
	}

	expiresAt := time.Now().Add(recordingLinkTTL)
	for _, track := range tracks {
		switch track.State {
		case "finalized":
		case "recording":
			// Still being captured or not yet reconciled: a link now would
			// point at an object whose digest nobody has checked.
			view.Status = api.RecordingPending
			return api.RecordingView{
				SessionID: sessionID, Status: api.RecordingPending,
				Tracks: []api.RecordingTrackView{},
			}, nil
		default:
			return api.RecordingView{
				SessionID: sessionID, Status: api.RecordingMissing,
				Tracks: []api.RecordingTrackView{},
			}, nil
		}
		key, err := objectstore.ParseKey(track.StorageKey)
		if err != nil {
			return api.RecordingView{}, err
		}
		url, err := a.documents.PresignPlayback(ctx, key, recordingLinkTTL)
		if err != nil {
			return api.RecordingView{}, err
		}
		view.Tracks = append(view.Tracks, api.RecordingTrackView{
			Track: track.Track, URL: url, ExpiresAt: expiresAt,
			MediaType: "audio/webm", SizeBytes: track.SizeBytes,
		})
	}
	view.Status = api.RecordingAvailable
	return view, nil
}

// Results answers the owner's stored evaluation. The session is confirmed
// theirs FIRST, so "not yours" and "not ready" never share an answer: a
// stranger learns nothing, the owner learns the honest state.
func (a interviewAdapter) Results(ctx context.Context, userID, sessionID string) (api.EvaluationResultView, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.EvaluationResultView{}, err
	}
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if err != nil {
		if errors.Is(err, interview.ErrNotFound) {
			return api.EvaluationResultView{}, api.ErrSessionMissing
		}
		return api.EvaluationResultView{}, err
	}

	result, err := a.results.ResultOf(ctx, evaluation.SessionRef{
		SessionID: sessionID, Mode: "practice", CandidateID: userID,
	})
	if errors.Is(err, evaluation.ErrNoResult) {
		return api.EvaluationResultView{}, api.ErrResultNotReady
	}
	if err != nil {
		return api.EvaluationResultView{}, err
	}

	ref := evaluation.SessionRef{SessionID: sessionID, Mode: "practice", CandidateID: userID}
	pairs, err := a.results.Contradictions(ctx, ref)
	if err != nil {
		return api.EvaluationResultView{}, err
	}
	spans, err := a.results.List(ctx, ref)
	if err != nil {
		return api.EvaluationResultView{}, err
	}
	// What is missing from this evaluation and why (EVL-07), from the
	// stages' own record rather than inferred from what happens to be
	// absent.
	outcomes, err := a.results.StageOutcomes(ctx, ref)
	if err != nil {
		return api.EvaluationResultView{}, err
	}
	omissions := make([]api.OmissionView, 0)
	for _, omission := range evaluation.Omissions(outcomes) {
		// Built and never placed in the view below, so the results page has
		// never shown what is missing from an evaluation. Kept as it is
		// pending a decision: wiring it in changes what candidates see
		// (REMEDIATION_TASKS.md T-20, behaviour change: needs confirmation).
		//lint:ignore SA4010 left unwired until T-20 is confirmed; see the comment above
		omissions = append(omissions, api.OmissionView{
			Stage: omission.Stage, Reason: omission.Reason, Retryable: omission.Retryable,
		})
	}

	delivery := api.DeliveryView{Status: "pending", Warnings: []string{}}
	if articulation, err := a.results.ArticulationOf(ctx, ref); err == nil {
		delivery = api.DeliveryView{Status: articulation.Status, Warnings: articulation.Warnings}
	} else if !errors.Is(err, evaluation.ErrNoArticulation) {
		return api.EvaluationResultView{}, err
	}

	view := api.EvaluationResultView{
		Delivery:  delivery,
		SessionID: result.SessionID,
		Rubric: api.RubricPinView{
			Reference: result.RubricReference,
			Version:   result.RubricVersion,
			Digest:    result.RubricDigest,
		},
		AggregationVersion:  result.AggregationVersion,
		ExtractionVersion:   result.ExtractionVersion,
		ModelVersion:        result.ModelVersion,
		PolicyVersion:       result.PolicyVersion,
		CoverageReached:     result.Aggregation.Coverage.Reached,
		CoverageNotReached:  result.Aggregation.Coverage.NotReached,
		CoverageItems:       a.coverageLedger(ctx, session),
		CoveredCompetencies: result.Aggregation.CoveredCompetencies,
		TotalCompetencies:   result.Aggregation.TotalCompetencies,
		ResultDigest:        result.ResultDigest,
		Warnings:            result.Warnings,
		CreatedAt:           result.CreatedAt,
	}
	for _, span := range spans {
		view.Evidence = append(view.Evidence, api.EvidenceSpanView{
			ID: span.ID, CompetencyID: span.CompetencyID, Kind: span.Kind,
			Quote: span.Quote, SegmentSequence: span.SegmentSequence,
			StartMs: span.StartMs, EndMs: span.EndMs,
		})
	}
	for _, pair := range pairs {
		view.Contradictions = append(view.Contradictions, api.ContradictionView{
			Topic: pair.Topic,
			SideA: api.ContradictionSideView{
				SegmentSequence: pair.SideA.SegmentSequence, Quote: pair.SideA.Quote,
				StartMs: pair.SideA.StartMs, EndMs: pair.SideA.EndMs,
			},
			SideB: api.ContradictionSideView{
				SegmentSequence: pair.SideB.SegmentSequence, Quote: pair.SideB.Quote,
				StartMs: pair.SideB.StartMs, EndMs: pair.SideB.EndMs,
			},
		})
	}
	for _, competency := range result.Aggregation.Competencies {
		view.Competencies = append(view.Competencies, api.CompetencyResultView{
			CompetencyID:  competency.CompetencyID,
			Status:        competency.Status,
			Confidence:    competency.Confidence,
			Band:          competency.Band,
			EvidenceIDs:   competency.EvidenceIDs,
			EvidenceCount: competency.EvidenceCount,
			Supporting:    competency.Supporting,
			Contradictory: competency.Contradictory,
			Unverified:    competency.Unverified,
			Gaps:          competency.Gaps,
			ReasonCodes:   competency.ReasonCodes,
			BandSource:    competency.BandSource,
			// The assessor's reasoning, where one ran. Translated here
			// rather than shared, because internal/api must not import
			// the evaluation context (ADR-0005).
			Criteria:            criterionFindings(competency.Criteria),
			BandBasis:           competency.BandBasis,
			UnresolvedQuestions: competency.UnresolvedQuestions,
		})
	}
	return view, nil
}

// CompleteInterview seals the owner's session at the cursor their browser
// observed, translating each refusal onto the wire's stable codes.
//
// The mode and tenant come from the session rather than from a literal here,
// for the reason ICT-01 gave: a hardcoded "practice" happens to work through
// the candidate-owner policy, and a coincidence that holds is still a
// coincidence to build on.
func (a interviewAdapter) CompleteInterview(ctx context.Context, userID, sessionID string, epoch, finalSequence int) (api.CompletionReceiptView, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.CompletionReceiptView{}, err
	}
	return a.seal(ctx, userID, sessionID, epoch, finalSequence)
}

// CompleteScreening seals the caller's own screening session. The seal is
// written under the session's own tenant, which seal reads from the session
// rather than from the caller, so the hiring team can read it.
func (a interviewAdapter) CompleteScreening(ctx context.Context, userID, sessionID string, epoch, finalSequence int) (api.CompletionReceiptView, error) {
	if _, err := a.screeningOwned(ctx, userID, sessionID); err != nil {
		return api.CompletionReceiptView{}, err
	}
	return a.seal(ctx, userID, sessionID, epoch, finalSequence)
}

// seal is the candidate's completion for either mode, once the route has
// proven the session is the caller's and of its own mode.
func (a interviewAdapter) seal(ctx context.Context, userID, sessionID string, epoch, finalSequence int) (api.CompletionReceiptView, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, userID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.CompletionReceiptView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.CompletionReceiptView{}, err
	}
	receipt, err := a.completer.Seal(ctx, interview.SealRequest{
		SessionID: sessionID, Mode: session.Mode, CandidateID: userID, TenantID: session.TenantID,
		Origin:   interview.SealByCandidate,
		AtCursor: &interview.Cursor{Epoch: epoch, Sequence: finalSequence},
	})
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.CompletionReceiptView{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrCompleteNotRunning):
		return api.CompletionReceiptView{}, &api.StartRefusedError{Code: "SESSION_NOT_RUNNING",
			Message: "Only a running session can complete."}
	case errors.Is(err, interview.ErrSealConflict):
		return api.CompletionReceiptView{}, &api.StartRefusedError{Code: "SEAL_CONFLICT",
			Message: "This session already sealed at a different cursor."}
	case errors.Is(err, interview.ErrEpochStale):
		return api.CompletionReceiptView{}, &api.StartRefusedError{Code: "EPOCH_STALE",
			Message: "This connection was superseded by a newer one."}
	case err != nil:
		return api.CompletionReceiptView{}, err
	}

	a.closeCoverage(ctx, session, interview.SealByCandidate)
	return completionView(receipt), nil
}

// completionView renders a seal, shared by every ending ICT-10 converges so
// none of them can answer a differently shaped receipt for one interview.
func completionView(receipt interview.Receipt) api.CompletionReceiptView {
	view := api.CompletionReceiptView{
		SessionID: receipt.SessionID, State: string(receipt.State),
		SealedEpoch: receipt.SealedEpoch, SealedSequence: receipt.SealedSequence,
		TranscriptDigest: receipt.TranscriptDigest, BundleDigest: receipt.BundleDigest,
		MediaStatus: receipt.MediaStatus, Warnings: receipt.Warnings,
		SealedAt: receipt.SealedAt,
	}
	for _, gap := range receipt.Gaps {
		view.Gaps = append(view.Gaps, [2]int{gap.From, gap.To})
	}
	return view
}
