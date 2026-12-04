package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	api "github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/platform/id"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
	"github.com/Yelethe1st/prepeet/services/platform/platform/realtime"
)

// interviewAdapter presents session creation as the port the API declared.
// It is the enforcement point CAT-03 left open: the one place that sees both
// the catalogue and the interview context, so the selection is validated
// against the former before the latter ever hears about it.
type interviewAdapter struct {
	catalogue *catalog.Service
	sessions  *interview.Store
	registry  *content.Store
	starter   *interview.Starter
	resumer   *interview.Resumer
	events    *interview.Events
	completer *interview.Completer
	results   *evaluation.Store
	documents *objectstore.S3Store
	// accommodations answers what was actually applied to a session, which
	// is where extended thinking time comes from. Read rather than held, so
	// it survives a reconnection and a restart by construction.
	accommodations *recruiting.Store
	// candidates answers what a person's own documents said about them, which
	// grounds a practice interview in the work they have actually done. Nil
	// where grounding is not wired, and a nil reader leaves a session
	// ungrounded rather than failing it.
	candidates candidateFacts
	// consents records the prepare screen's optional improvement consent
	// (SEC-04). Nil where it is not wired, and a start that asks to record
	// one is then refused rather than started with the yes dropped.
	consents improvementRecorder
	// history is the candidate's own prior observations, which decide which
	// competency a practice session reaches first (PRC-06). Read rather than
	// held, so a session composed today sees what yesterday's measured.
	history *progression.Store
	// rollout is how far the controller is switched on for this deployment.
	//
	// The zero value decides off for every session, which is the only safe
	// reading: a deployment must not acquire the controller by upgrading, and
	// an adapter built without saying what stage it runs at has nobody's
	// decision behind it.
	rollout interview.RolloutPolicy
	// speechAbandonedAfter bounds how long a directive may sit 'speaking'
	// before the projection records the worker speaking it as gone. Zero is
	// the domain's own bound; a test sets it to the past so the release can
	// be observed without waiting two minutes.
	speechAbandonedAfter time.Duration
}

// abandonBound answers the bound in force.
func (a interviewAdapter) abandonBound() time.Duration {
	if a.speechAbandonedAfter == 0 {
		return interview.SpeechAbandonedAfter
	}
	return a.speechAbandonedAfter
}

// rolloutFor answers what the controller may do for one session.
func (a interviewAdapter) rolloutFor(session interview.Session) interview.RolloutDecision {
	return interview.DecideRollout(a.rollout, interview.SessionFacts{
		Mode: session.Mode, TenantID: session.TenantID, CampaignID: session.CampaignID,
	})
}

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

// IngestEvents accepts one control batch under the owner's practice scope.
func (a interviewAdapter) IngestEvents(ctx context.Context, userID, sessionID string, epoch int, events []api.ControlEventIn) (api.ControlAck, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.ControlAck{}, err
	}
	return a.ingest(ctx, sessionID, "practice", userID, "", epoch, events)
}

// IngestScreeningEvents accepts one control batch for the caller's own
// screening session, written under the employer's tenant: a screening
// conversation is a hiring record, and one written under the candidate's
// authority would be invisible to the people who ran the campaign.
func (a interviewAdapter) IngestScreeningEvents(ctx context.Context, userID, sessionID string, epoch int, events []api.ControlEventIn) (api.ControlAck, error) {
	session, err := a.screeningOwned(ctx, userID, sessionID)
	if err != nil {
		return api.ControlAck{}, err
	}
	return a.ingest(ctx, sessionID, "screening", userID, session.TenantID, epoch, events)
}

func (a interviewAdapter) ingest(ctx context.Context, sessionID, mode, userID, tenantID string, epoch int, events []api.ControlEventIn) (api.ControlAck, error) {
	batch := make([]interview.ControlEvent, 0, len(events))
	for _, event := range events {
		batch = append(batch, interview.ControlEvent{
			EventID: event.EventID, Epoch: epoch, Sequence: event.Sequence,
			Type: event.Type, Payload: event.Payload, OccurredAt: event.OccurredAt,
		})
	}
	ack, err := a.events.Ingest(ctx, sessionID, mode, userID, tenantID, epoch, batch)
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ControlAck{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrEpochStale):
		return api.ControlAck{}, &api.StartRefusedError{Code: "EPOCH_STALE",
			Message: "This connection was superseded by a newer one. Resume to continue; the newer connection owns the session."}
	case errors.Is(err, interview.ErrNoAttempt):
		return api.ControlAck{}, &api.StartRefusedError{Code: "NO_ATTEMPT",
			Message: "The session has no active connection attempt. Start it first."}
	case err != nil:
		return api.ControlAck{}, err
	}

	out := api.ControlAck{Epoch: ack.Epoch, Accepted: ack.Accepted}
	for _, gap := range ack.Missing {
		out.Missing = append(out.Missing, [2]int{gap.From, gap.To})
	}
	for _, outcome := range ack.Outcomes {
		out.Outcomes = append(out.Outcomes, api.ControlOutcome{
			EventID: outcome.EventID, Status: outcome.Status, Reason: outcome.Reason,
		})
	}
	return out, nil
}

// Transcript answers the assembled read model under the owner's scope.
func (a interviewAdapter) Transcript(ctx context.Context, userID, sessionID string) (api.TranscriptView, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.TranscriptView{}, err
	}
	transcript, err := a.events.AssembleTranscript(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.TranscriptView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.TranscriptView{}, err
	}
	view := api.TranscriptView{OrphanCorrections: transcript.OrphanCorrections}
	redoBySequence := map[int]string{}
	if parent, err := a.sessions.Get(ctx, sessionID, "practice", userID, ""); err == nil {
		if redos, err := a.sessions.Redos(ctx, parent); err == nil {
			for _, redo := range redos {
				redoBySequence[redo.Sequence] = redo.RedoSessionID
			}
		}
	}
	for _, segment := range transcript.Segments {
		encoded := api.TranscriptSegmentView{
			Epoch: segment.Epoch, Sequence: segment.Sequence, Type: segment.Type,
			Speaker: segment.Speaker, Text: segment.Text,
			StartMs: segment.StartMs, EndMs: segment.EndMs,
			Confidence: segment.Confidence, Superseded: segment.Superseded,
			CorrectedBySequence: segment.CorrectedBySequence, Supersedes: segment.Supersedes,
			RedoSessionID: redoBySequence[segment.Sequence],
		}
		for _, word := range segment.Words {
			encoded.Words = append(encoded.Words, api.TranscriptWordView{
				Word: word.Word, StartMs: word.StartMs, EndMs: word.EndMs, Confidence: word.Confidence,
			})
		}
		view.Segments = append(view.Segments, encoded)
	}
	return view, nil
}

// ReplayEvents answers the durable timeline after a cursor.
func (a interviewAdapter) ReplayEvents(ctx context.Context, userID, sessionID string, afterEpoch, afterSequence int) ([]api.ControlEventOut, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return nil, err
	}
	return a.replay(ctx, sessionID, "practice", userID, "", afterEpoch, afterSequence)
}

// ReplayScreeningEvents answers the caller's own screening timeline, read
// under the employer's tenant where it was written.
func (a interviewAdapter) ReplayScreeningEvents(ctx context.Context, userID, sessionID string, afterEpoch, afterSequence int) ([]api.ControlEventOut, error) {
	session, err := a.screeningOwned(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	return a.replay(ctx, sessionID, "screening", userID, session.TenantID, afterEpoch, afterSequence)
}

func (a interviewAdapter) replay(ctx context.Context, sessionID, mode, userID, tenantID string, afterEpoch, afterSequence int) ([]api.ControlEventOut, error) {
	replayed, err := a.events.Replay(ctx, sessionID, mode, userID, tenantID, afterEpoch, afterSequence)
	if errors.Is(err, interview.ErrNotFound) {
		return nil, api.ErrSessionMissing
	}
	if err != nil {
		return nil, err
	}
	out := make([]api.ControlEventOut, 0, len(replayed))
	for _, event := range replayed {
		out = append(out, api.ControlEventOut{
			EventID: event.EventID, Epoch: event.Epoch, Sequence: event.Sequence,
			Type: event.Type, Payload: event.Payload, OccurredAt: event.OccurredAt,
		})
	}
	return out, nil
}

// ledgerPort narrows billing to the port interview declares, translating
// the sentinels so interview never imports billing.
type ledgerPort struct {
	ledger *billing.Ledger
}

func (l ledgerPort) ReserveStart(ctx context.Context, tenantID, sessionID, mode string) error {
	err := l.ledger.ReserveStart(ctx, tenantID, sessionID, mode)
	switch {
	case errors.Is(err, billing.ErrQuotaExhausted):
		return interview.ErrStartQuotaExhausted
	case errors.Is(err, billing.ErrAlreadyMetered):
		return interview.ErrLedgerAlreadyMetered
	}
	return err
}

// interviewerAgent is the name the voice worker registers under, and so the
// name a room has to ask for by. The two spellings are one string in two
// repositories, which is why a mismatch shows up as a silent empty room
// rather than an error: the SFU has no opinion about a name nobody claims.
const interviewerAgent = "interviewer"

// grantsPort narrows the realtime signer to the port interview declares.
//
// Asking for the interviewer lives here rather than in the interview package
// because which worker serves a room is a property of the realtime plane, not
// of the session: the domain decides that an interview happens, and this
// decides who the SFU sends to conduct it.
type grantsPort struct {
	grants *realtime.Grants
}

func (g grantsPort) MintJoin(room, identity string, ttl time.Duration) (interview.RoomGrant, error) {
	grant, err := g.grants.MintJoin(realtime.JoinRequest{
		Room: room, Identity: identity, TTL: ttl, Agent: interviewerAgent,
	})
	if err != nil {
		return interview.RoomGrant{}, err
	}
	return interview.RoomGrant{
		URL: grant.URL, Room: grant.Room, Token: grant.Token, ExpiresAt: grant.ExpiresAt,
	}, nil
}

// practiceOwned proves the session is the caller's own practice session.
//
// The owner scope the practice routes read under admits a candidate's
// screening sessions as well as their practice ones (migration 0059), so a
// read alone would let a practice route start, write into or seal a
// screening interview under the candidate's own authority, and reserve the
// employer's quota through the practice door. IAM-06 says each practice
// route refuses the mode; this is that refusal, answered as not found so
// the practice surface learns nothing about screening.
func (a interviewAdapter) practiceOwned(ctx context.Context, userID, sessionID string) error {
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.ErrSessionMissing
	}
	if err != nil {
		return err
	}
	if session.Mode != "practice" {
		return api.ErrSessionMissing
	}
	return nil
}

// screeningOwned proves the session is the caller's own screening session
// and answers it, so the caller can act under the tenant it names. The read
// is the owner-scoped one: the tenant-scoped commands that follow do not
// check the candidate themselves, so this read is their authorization.
func (a interviewAdapter) screeningOwned(ctx context.Context, userID, sessionID string) (interview.Session, error) {
	session, err := a.sessions.GetScreeningForCandidate(ctx, sessionID, userID)
	if errors.Is(err, interview.ErrNotFound) {
		return interview.Session{}, api.ErrSessionMissing
	}
	return session, err
}

// DeletePractice deletes one of the caller's own practice sessions, its
// retakes and everything derived from them (DEC-37). The practice check
// comes first, so a screening session reads as missing here exactly as it
// does on every other practice route; the function underneath refuses one
// again on its own.
func (a interviewAdapter) DeletePractice(ctx context.Context, userID, sessionID string) (api.PracticeErasedView, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.PracticeErasedView{}, err
	}
	erased, err := a.sessions.ErasePractice(ctx, userID, sessionID, interview.Actor{ID: userID, Type: "user"})
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.PracticeErasedView{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrEraseBusy):
		return api.PracticeErasedView{}, api.ErrPracticeSessionBusy
	case err != nil:
		return api.PracticeErasedView{}, err
	}
	return api.PracticeErasedView{SessionIDs: erased.SessionIDs, Removed: erased.Removed}, nil
}

// startRefusal translates each distinct start refusal onto the wire's
// stable codes, the same for practice and screening.
func startRefusal(err error) error {
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ErrSessionMissing
	case errors.Is(err, interview.ErrStartExpired):
		return &api.StartRefusedError{Code: "SESSION_EXPIRED",
			Message: "This session has expired. Set up a fresh interview; nothing you configured is lost."}
	case errors.Is(err, interview.ErrStartAlreadyStarted):
		return &api.StartRefusedError{Code: "SESSION_ALREADY_STARTED",
			Message: "This session has already started."}
	case errors.Is(err, interview.ErrStartNotReady):
		return &api.StartRefusedError{Code: "SESSION_NOT_READY",
			Message: "This session is not ready to start yet."}
	case errors.Is(err, interview.ErrStartQuotaExhausted):
		return &api.StartRefusedError{Code: "QUOTA_EXHAUSTED",
			Message: "This workspace is at capacity right now. The hiring team has been told; nothing you did caused this."}
	}
	return err
}

func startedView(started interview.Started) api.StartedInterview {
	return api.StartedInterview{
		Timing: api.TimingPolicyView{
			PolicyVersion:         started.Timing.Version,
			ReconnectGraceSeconds: started.Timing.ReconnectGraceSeconds,
			MaxOverrunSeconds:     started.Timing.MaxOverrunSeconds,
		},
		Realtime: api.RoomGrantView{
			URL: started.Grant.URL, Room: started.Grant.Room,
			Token: started.Grant.Token, ExpiresAt: started.Grant.ExpiresAt,
		},
	}
}

// StartPractice runs the start command for the owner's practice session and
// translates each distinct refusal onto the wire's stable codes.
func (a interviewAdapter) StartPractice(ctx context.Context, userID, sessionID string, adjustments *api.SessionAdjustments, improvement bool) (api.StartedInterview, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.StartedInterview{}, err
	}
	if err := a.recordAdjustments(ctx, userID, sessionID, adjustments); err != nil {
		return api.StartedInterview{}, err
	}
	if improvement {
		if err := a.recordImprovementConsent(ctx, userID, sessionID); err != nil {
			return api.StartedInterview{}, err
		}
	}
	started, err := a.starter.Start(ctx, sessionID, "practice", userID, "")
	if err != nil {
		return api.StartedInterview{}, startRefusal(err)
	}
	session, err := a.GetPractice(ctx, userID, sessionID)
	if err != nil {
		return api.StartedInterview{}, err
	}
	view := startedView(started)
	view.Session = session
	return view, nil
}

// recordAdjustments writes the prepare screen's choices onto the session
// before start reads it, so the first pacing decision already honours them.
//
// A session past ready keeps what it had and the start command below gives
// the refusal that names why, because "already started" is the true answer
// and "your choices could not be saved" would only be a symptom of it. A
// failed start leaves the choices on a session that is still ready, which
// is harmless: the next press records its own.
func (a interviewAdapter) recordAdjustments(ctx context.Context, userID, sessionID string, adjustments *api.SessionAdjustments) error {
	if adjustments == nil {
		return nil
	}
	err := a.sessions.RecordAdjustments(ctx,
		interview.Session{ID: sessionID, Mode: "practice", CandidateID: userID},
		interview.Adjustments{
			Captions: adjustments.Captions, PushToTalk: adjustments.PushToTalk,
			ExtraTime: adjustments.ExtraTime,
		})
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ErrSessionMissing
	case errors.Is(err, interview.ErrAdjustmentsClosed):
		return nil
	}
	return err
}

// improvementRecorder is the consent record the start path writes a yes to.
type improvementRecorder interface {
	GiveImprovementConsent(ctx context.Context, userID, sessionID, consentVersion string) error
}

// recordImprovementConsent records the optional improvement consent before
// the session starts, against the consent text version the prepare screen
// showed. A start that fails afterwards leaves a consent for a session that
// never ran, which the candidate can see and withdraw like any other.
func (a interviewAdapter) recordImprovementConsent(ctx context.Context, userID, sessionID string) error {
	if a.consents == nil {
		return errors.New("interview: an improvement consent was given but nothing records it")
	}
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.ErrSessionMissing
	}
	if err != nil {
		return err
	}
	version := session.ConsentVersion
	if version == "" {
		// A session from before consent texts were versioned. Said as such
		// rather than given a version nobody showed the candidate.
		version = "unrecorded"
	}
	return a.consents.GiveImprovementConsent(ctx, userID, sessionID, version)
}

// StartScreening runs the start command for the caller's own screening
// session under the employer's tenant, where the quota it reserves lives.
func (a interviewAdapter) StartScreening(ctx context.Context, userID, sessionID string) (api.StartedInterview, error) {
	session, err := a.screeningOwned(ctx, userID, sessionID)
	if err != nil {
		return api.StartedInterview{}, err
	}
	started, err := a.starter.Start(ctx, sessionID, "screening", userID, session.TenantID)
	if err != nil {
		return api.StartedInterview{}, startRefusal(err)
	}
	return startedView(started), nil
}

// resumeRefusal translates each distinct resume refusal.
func resumeRefusal(err error) error {
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ErrSessionMissing
	case errors.Is(err, interview.ErrResumeNotResumable):
		return &api.StartRefusedError{Code: "SESSION_NOT_RESUMABLE",
			Message: "No interview is in flight to resume. Start the session, or review what it already holds."}
	case errors.Is(err, interview.ErrResumeGraceExpired):
		return &api.StartRefusedError{Code: "GRACE_EXPIRED",
			Message: "The reconnection window has passed. What you said was kept and is being finalized; nothing you did caused this."}
	case errors.Is(err, interview.ErrEpochStale):
		return &api.StartRefusedError{Code: "EPOCH_STALE",
			Message: "Another connection resumed this session first. That connection owns it now."}
	}
	return err
}

func resumedView(resumed interview.Resumed) api.ResumedInterview {
	view := api.ResumedInterview{
		Realtime: api.RoomGrantView{
			URL: resumed.Grant.URL, Room: resumed.Grant.Room,
			Token: resumed.Grant.Token, ExpiresAt: resumed.Grant.ExpiresAt,
		},
		Timing: api.TimingPolicyView{
			PolicyVersion:         resumed.Timing.Version,
			ReconnectGraceSeconds: resumed.Timing.ReconnectGraceSeconds,
			MaxOverrunSeconds:     resumed.Timing.MaxOverrunSeconds,
		},
		Recovery: api.RecoveryView{
			PreviousEpoch:    resumed.PreviousEpoch,
			AcceptedSequence: resumed.AcceptedSequence,
			Missing:          make([][2]int, 0, len(resumed.Missing)),
		},
	}
	for _, gap := range resumed.Missing {
		view.Recovery.Missing = append(view.Recovery.Missing, [2]int{gap.From, gap.To})
	}
	return view
}

// ResumePractice opens the next connection attempt for the owner's practice
// session, translating each refusal onto the wire's stable codes.
func (a interviewAdapter) ResumePractice(ctx context.Context, userID, sessionID string) (api.ResumedInterview, error) {
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.ResumedInterview{}, err
	}
	resumed, err := a.resumer.Resume(ctx, sessionID, "practice", userID, "")
	if err != nil {
		return api.ResumedInterview{}, resumeRefusal(err)
	}
	session, err := a.GetPractice(ctx, userID, sessionID)
	if err != nil {
		return api.ResumedInterview{}, err
	}
	view := resumedView(resumed)
	view.Session = session
	return view, nil
}

// ResumeScreening opens the next connection attempt for the caller's own
// screening session, under the employer's tenant.
func (a interviewAdapter) ResumeScreening(ctx context.Context, userID, sessionID string) (api.ResumedInterview, error) {
	session, err := a.screeningOwned(ctx, userID, sessionID)
	if err != nil {
		return api.ResumedInterview{}, err
	}
	resumed, err := a.resumer.Resume(ctx, sessionID, "screening", userID, session.TenantID)
	if err != nil {
		return api.ResumedInterview{}, resumeRefusal(err)
	}
	view := resumedView(resumed)
	view.Session.ConnectionEpoch = resumed.Session.ConnectionEpoch
	return view, nil
}

// PracticeConsent answers the currently published consent text.
func (a interviewAdapter) PracticeConsent(ctx context.Context) (api.PracticeConsent, error) {
	document, version, err := a.currentConsent(ctx)
	if err != nil {
		return api.PracticeConsent{}, err
	}
	return api.PracticeConsent{
		Version:    version,
		Title:      document.Title,
		Statements: document.Statements,
		AudioAndTranscript: api.ConsentChoiceView{
			Label:       document.Choices.AudioAndTranscript.Label,
			Explanation: document.Choices.AudioAndTranscript.Explanation,
			Forfeits:    document.Choices.AudioAndTranscript.Forfeits,
		},
		TranscriptOnly: api.ConsentChoiceView{
			Label:       document.Choices.TranscriptOnly.Label,
			Explanation: document.Choices.TranscriptOnly.Explanation,
			Forfeits:    document.Choices.TranscriptOnly.Forfeits,
		},
	}, nil
}

// currentConsent resolves and parses the published consent text. Platform
// content: practice has no tenant, so no tenant override applies.
func (a interviewAdapter) currentConsent(ctx context.Context) (interview.ConsentDocument, string, error) {
	artifact, err := a.registry.Resolve(ctx, interview.ConsentReference, "")
	if err != nil {
		return interview.ConsentDocument{}, "", fmt.Errorf("resolving the consent text: %w", err)
	}
	document, err := interview.ParseConsent(artifact.Body)
	if err != nil {
		return interview.ConsentDocument{}, "", err
	}
	return document, artifact.Version, nil
}

func (a interviewAdapter) CreatePractice(ctx context.Context, userID string, selection api.InterviewSelection) (api.InterviewSession, error) {
	// Practice reads the platform catalogue: a practice session has no
	// tenant, by the schema's own CHECK, so no tenant override applies.
	catalogue, err := a.catalogue.Catalogue(ctx, "")
	if err != nil {
		return api.InterviewSession{}, err
	}
	if refused := selectionErrors(catalogue, selection); refused != nil {
		return api.InterviewSession{}, refused
	}

	// The consent version must be the one currently published: a session may
	// only record a version whose exact words the person was actually shown,
	// and a stale one means the text changed under them - the wizard
	// refetches and shows the new words rather than silently upgrading the
	// agreement.
	_, currentVersion, err := a.currentConsent(ctx)
	if err != nil {
		return api.InterviewSession{}, err
	}
	if selection.Recording.ConsentVersion != currentVersion {
		return api.InterviewSession{}, api.Invalid("recording.consent_version", "CONSENT_STALE",
			"The consent text has changed since it was shown. Review the current text and choose again.")
	}

	// The advert rides the session config, which is what composition pins and
	// what a replay resolves. Stored rather than looked up later because a
	// person may edit or delete the description afterwards, and a rehearsal
	// has to stay explicable: a reviewer asking why a question was asked needs
	// the words the interview was actually prepared against.
	settings := map[string]any{
		"discipline": selection.Discipline,
		"role":       selection.Role,
		"shape":      selection.Shape,
		"minutes":    selection.Minutes,
		"persona":    selection.Persona,
	}
	if selection.JobDescription != "" {
		settings["job_description"] = selection.JobDescription
	}
	// Personal requirements are pinned into the config for the same
	// reason: the config is what composition pins into the bundle, and a
	// requirement edited after this moment is a new version for the next
	// session rather than a change to what this one looks for.
	pinned, err := a.chosenRequirements(ctx, userID, selection.RequirementIDs)
	if err != nil {
		return api.InterviewSession{}, err
	}
	if len(pinned) > 0 {
		settings["requirements"] = pinned
	}
	config, err := json.Marshal(settings)
	if err != nil {
		return api.InterviewSession{}, fmt.Errorf("encoding the selection: %w", err)
	}

	session := interview.Session{
		ID:          id.New().String(),
		Mode:        "practice",
		CandidateID: userID,
		// The blueprint is the shape's plan artifact: what composition will
		// resolve and pin. The full selection rides the bundle through the
		// session's own config.
		BlueprintID:         "plan/" + selection.Shape,
		Config:              config,
		RecordingPreference: selection.Recording.Preference,
		ConsentVersion:      selection.Recording.ConsentVersion,
	}
	actor := interview.Actor{ID: userID, Type: "user"}
	if err := a.sessions.Create(ctx, session, actor); err != nil {
		return api.InterviewSession{}, err
	}

	// Straight into composing: creation IS the request to compose, and a
	// draft that waited for a second command would be a state the wizard
	// has no button for. The workflow itself starts from the created event
	// in the worker, so a crash between here and there retries from the
	// outbox rather than losing the composition.
	created, err := a.sessions.Get(ctx, session.ID, session.Mode, session.CandidateID, "")
	if err != nil {
		return api.InterviewSession{}, err
	}
	composing, err := a.sessions.Transition(ctx, created, interview.StateComposing, interview.Effects{}, actor)
	if err != nil {
		return api.InterviewSession{}, err
	}

	return api.InterviewSession{
		ID: composing.ID, Mode: composing.Mode, State: string(composing.State),
		Config:              selection,
		Requirements:        pinnedRequirementsOf(composing.Config),
		RecordingPreference: composing.RecordingPreference,
		ConsentVersion:      composing.ConsentVersion,
		CreatedAt:           composing.CreatedAt,
	}, nil
}

// GetPractice reads one practice session under its owner's scope. Absence
// and somebody else's session answer identically, because the store's own
// scoping makes the row not exist for anyone but the owner.
func (a interviewAdapter) GetPractice(ctx context.Context, userID, sessionID string) (api.InterviewSession, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.InterviewSession{}, err
	}
	session, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.InterviewSession{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.InterviewSession{}, err
	}

	var selection api.InterviewSelection
	var config struct {
		Discipline string `json:"discipline"`
		Role       string `json:"role"`
		Shape      string `json:"shape"`
		Minutes    int    `json:"minutes"`
		Persona    string `json:"persona"`
	}
	if err := json.Unmarshal(session.Config, &config); err == nil {
		selection = api.InterviewSelection{
			Discipline: config.Discipline, Role: config.Role,
			Shape: config.Shape, Minutes: config.Minutes, Persona: config.Persona,
		}
	}

	view := api.InterviewSession{
		ID: session.ID, Mode: session.Mode, State: string(session.State),
		Config:              selection,
		RecordingPreference: session.RecordingPreference,
		ConsentVersion:      session.ConsentVersion,
		FailureCode:         session.FailureCode,
		ConnectionEpoch:     session.ConnectionEpoch,
		AcceptedSequence:    session.AcceptedSequence,
		RedoOf:              redoOfView(session.Config),
		Requirements:        pinnedRequirementsOf(session.Config),
		Adjustments: &api.SessionAdjustments{
			Captions: session.Adjustments.Captions, PushToTalk: session.Adjustments.PushToTalk,
			ExtraTime: session.Adjustments.ExtraTime,
		},
		CreatedAt: session.CreatedAt,
	}
	// The durable receipt rides the session once sealed, so the complete
	// screen survives navigation: the same GET answers it forever.
	switch session.State {
	case interview.StateFinalizing, interview.StateEvaluating,
		interview.StateReviewReady, interview.StateEvaluationFailed, interview.StateArchived:
		receipt, err := a.completer.SealOf(ctx, sessionID, "practice", userID, "")
		if err == nil {
			view.Seal = &api.SealView{
				SealedAt:    receipt.SealedAt,
				MediaStatus: receipt.MediaStatus,
				Warnings:    receipt.Warnings,
				SealedBy:    string(receipt.SealedBy),
			}
		}
	}
	return view, nil
}

// CreateRedo creates the retake session for one of the owner's answers,
// translating each refusal onto the wire's stable codes.
func (a interviewAdapter) CreateRedo(ctx context.Context, userID, sessionID string, sequence int) (api.InterviewSession, error) {
	// IAM-06: the owner scope below admits the candidate's screening
	// sessions too, so the mode is proven before anything is read.
	if err := a.practiceOwned(ctx, userID, sessionID); err != nil {
		return api.InterviewSession{}, err
	}
	parent, err := a.sessions.Get(ctx, sessionID, "practice", userID, "")
	if errors.Is(err, interview.ErrNotFound) {
		return api.InterviewSession{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.InterviewSession{}, err
	}
	created, err := a.sessions.CreateRedo(ctx, a.events, parent, sequence, interview.Actor{ID: userID, Type: "user"})
	switch {
	case errors.Is(err, interview.ErrRedoNotAllowed):
		return api.InterviewSession{}, &api.StartRefusedError{Code: "REDO_NOT_ALLOWED",
			Message: "This session does not offer a redo: only a practice session with results does."}
	case errors.Is(err, interview.ErrRedoExists):
		return api.InterviewSession{}, &api.StartRefusedError{Code: "REDO_EXISTS",
			Message: "This answer has already been redone; one retake per question."}
	case errors.Is(err, interview.ErrRedoTurnUnknown):
		return api.InterviewSession{}, &api.StartRefusedError{Code: "REDO_TURN_UNKNOWN",
			Message: "That turn is not one of your answers in this session."}
	case err != nil:
		return api.InterviewSession{}, err
	}
	return a.GetPractice(ctx, userID, created.ID)
}

// redoOfView reads a session config's retake origin, nil when none.
func redoOfView(config json.RawMessage) *api.RedoOfView {
	var parsed struct {
		RedoOf *interview.RedoOf `json:"redo_of"`
	}
	if err := json.Unmarshal(config, &parsed); err != nil || parsed.RedoOf == nil {
		return nil
	}
	return &api.RedoOfView{SessionID: parsed.RedoOf.SessionID, Sequence: parsed.RedoOf.Sequence, Question: parsed.RedoOf.Question}
}

// Brief assembles the interviewer's brief entirely from the session's own
// pins: the plan body, and the persona and role, each resolved by the digest
// the bundle froze, so the agent runs exactly what was composed however far
// the registry has moved on since.
//
// Persona and role used to be looked up in the catalogue's current head while
// the plan beside them was pinned. Editing a role while a campaign was open
// therefore briefed later candidates differently, and every session's bundle
// asserted the same configuration throughout: candidates on one campaign
// interviewed to different briefs under one pinned record, with nothing in
// the record able to say so. ICT-02 closed that by pinning the catalogue at
// composition and reading it here by digest.
//
// The session is resolved from the candidate alone, and everything scoped
// afterwards uses the mode and tenant it carries. The agent observes a room
// and a participant; it is in no position to state which tenant owns the
// conversation, so it is not asked to.
func (a interviewAdapter) Brief(ctx context.Context, sessionID, candidateID string) (api.BriefView, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.BriefView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.BriefView{}, err
	}
	var config struct {
		Role    string `json:"role"`
		Persona string `json:"persona"`
		Minutes int    `json:"minutes"`
	}
	if err := json.Unmarshal(session.Config, &config); err != nil {
		return api.BriefView{}, fmt.Errorf("decoding the session config: %w", err)
	}

	bundle, err := a.sessions.Bundle(ctx, session.ID, session.Mode, candidateID, session.TenantID)
	if err != nil {
		return api.BriefView{}, err
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return api.BriefView{}, fmt.Errorf("decoding the bundle: %w", err)
	}

	brief := api.BriefView{SessionID: session.ID, Minutes: config.Minutes, RedoOf: redoOfView(session.Config)}
	var catalogueDigest string
	for _, pin := range pinned.PinnedInputs {
		switch pin.ArtifactType {
		case "plan":
			plan, err := a.registry.GetByDigest(ctx, pin.Digest, session.TenantID)
			if err != nil {
				return api.BriefView{}, fmt.Errorf("resolving the pinned plan: %w", err)
			}
			brief.Plan = plan.Body
		case "catalogue":
			catalogueDigest = pin.Digest
		}
	}

	// A bundle composed before ICT-02 pins no catalogue. Falling back to the
	// current one would be the exact drift this closed, and would do it
	// silently, so an unpinnable brief refuses instead.
	if catalogueDigest == "" {
		return api.BriefView{}, api.ErrBriefUnpinned
	}
	catalogue, err := a.catalogue.ByDigest(ctx, catalogueDigest, session.TenantID)
	if err != nil {
		return api.BriefView{}, err
	}
	for _, persona := range catalogue.Personas {
		if persona.ID == config.Persona {
			brief.PersonaName, brief.PersonaStyle, brief.PersonaAbout = persona.Name, persona.Style, persona.Description
		}
	}
	for _, role := range catalogue.Roles {
		if role.ID == config.Role {
			brief.RoleTitle, brief.Competencies = role.Title, role.Competencies
		}
	}
	return brief, nil
}

// SubmitProposal is the only route from a model to a candidate's ears.
//
// It folds the session's current state, validates the proposal against it, and
// on acceptance commits a directive before returning. The order is the whole
// point: the record of what the interviewer was authorized to say exists
// before the words do, so a worker that dies between this call returning and
// the audio starting leaves something the next worker can act on.
//
// A refusal is an outcome rather than an error, because the two kinds call for
// different moves. Stale means the world advanced while the model was
// thinking, which is ordinary in a live conversation and is answered by
// recomputing. Terminal means the proposal will never be admissible, and is
// answered by a plan-aware fallback or a different action.
func (a interviewAdapter) SubmitProposal(ctx context.Context, sessionID, candidateID string, in api.ProposalIn) (api.ProposalOutcomeView, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.ProposalOutcomeView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}

	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}
	runtime := interview.RuntimeInputs{
		SessionID: session.ID, BundleDigest: session.BundleDigest, Plan: plan,
	}
	events, state, err := a.foldedState(ctx, session, runtime, candidateID)
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}
	timing, err := a.sessions.TimingPolicyByVersion(ctx, session.TimingPolicyVersion)
	if err != nil {
		timing = interview.TimingPolicy{}
	}

	proposal := interview.ActionProposal{
		SchemaVersion: in.SchemaVersion, ProposalID: in.ProposalID,
		SessionID:       session.ID,
		ConnectionEpoch: in.ConnectionEpoch, BasedOnCursor: in.BasedOnCursor,
		ExpectedStateDigest: in.ExpectedStateDigest,
		Action:              interview.ActionKind(in.Action), StageID: in.StageID,
		TopicID: in.TopicID, Content: in.Content, ReasonCode: in.ReasonCode,
		SourceSegmentIDs: in.SourceSegmentIDs, RequestedWaitMS: in.RequestedWaitMS,
		ObligationID: in.ObligationID,
		Provenance: interview.ModelProvenance{
			Route: in.Route, Model: in.Model, ModelRevision: in.ModelRevision,
			PromptVersion: in.PromptVersion, PolicyVersion: in.PolicyVersion,
		},
	}
	for _, target := range in.CoverageTargets {
		proposal.CoverageTargets = append(proposal.CoverageTargets,
			interview.CoverageTarget{ItemID: target.ItemID, Dimensions: target.Dimensions})
	}
	if len(in.Interpretation) > 0 {
		// Decoded through the same JSON the model sent, so a field the
		// interpreter does not know about is dropped here rather than
		// silently believed further in.
		encoded, err := json.Marshal(in.Interpretation)
		if err != nil {
			return api.ProposalOutcomeView{}, err
		}
		var reading interview.AnswerInterpretation
		if err := json.Unmarshal(encoded, &reading); err != nil {
			return api.ProposalOutcomeView{
				Result:     string(interview.ProposalTerminal),
				ReasonCode: interview.RefusalUngroundedInterpretation,
				Detail:     "the reading attached to this proposal does not decode",
			}, nil
		}
		proposal.Interpretation = &reading
	}
	for _, update := range in.CoverageUpdates {
		proposal.CoverageUpdates = append(proposal.CoverageUpdates, interview.CoverageUpdate{
			ItemID: update.ItemID, Dimension: update.Dimension,
			Status:             interview.ExplorationStatus(update.Status),
			EvidenceSegmentIDs: update.EvidenceSegmentIDs,
		})
	}

	ledger := coverageFrom(plan, events)
	outcome := interview.Validation{
		Inputs: runtime, State: state, Mode: session.Mode, Timing: timing,
		RecentQuestions:   questionsAsked(events),
		CandidateSegments: candidateSegmentIDs(events),
		Coverage:          ledger,
	}.Validate(proposal)

	// Recorded for every outcome, accepted or not, in its own table rather
	// than the timeline: a control event would advance the cursor a proposal
	// binds itself to, and judging one would then make the next one stale
	// for a reason that had nothing to do with the conversation.
	//
	// Not fatal. A refusal rate is worth having and is worth less than the
	// interview it describes.
	_ = a.sessions.RecordOutcome(ctx, session, proposal, outcome)

	view := api.ProposalOutcomeView{
		Result: string(outcome.Result), ReasonCode: outcome.ReasonCode, Detail: outcome.Detail,
	}
	if outcome.Result != interview.ProposalAccepted && outcome.Result != interview.ProposalNormalized {
		return view, nil
	}

	// The rollout gate again, and deliberately after RecordOutcome. What the
	// controller would have said is the measurement a shadow stage exists to
	// take, so it is judged and recorded in full; what changes here is only
	// whether the judgement becomes a directive.
	//
	// Withholding the projection is the gate that matters, and an agent
	// holding one issued before the stage moved would otherwise keep speaking
	// under a permission the deployment has withdrawn. Rolling back would
	// then mean waiting out every live session rather than taking effect.
	if decision := a.rolloutFor(session); !decision.MaySpeak() {
		return api.ProposalOutcomeView{
			Result:     string(interview.ProposalTerminal),
			ReasonCode: interview.RefusalControllerNotDriving,
			Detail:     decision.Reason,
		}, nil
	}

	// Persist before speak. Everything above this line is a computation that
	// could be repeated; from here the interviewer owes the candidate words.
	// What the interviewer acted on, as the transcript stood when the
	// proposal was computed. A correction landing afterwards changes the
	// record and never this, which is criterion 18's whole requirement.
	actedOn, err := interview.HeardDigest(events, proposal.ConnectionEpoch, proposal.BasedOnCursor)
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}
	directive, err := a.sessions.AcceptDirective(ctx, session, outcome.Normalized, actedOn)
	if errors.Is(err, interview.ErrDirectiveInFlight) {
		// Another utterance is already owed or being spoken. Accepting a
		// second would be two questions racing into one candidate's ears,
		// and the model's next proposal should be computed after the first
		// has landed.
		return api.ProposalOutcomeView{
			Result:     string(interview.ProposalStaleRecompute),
			ReasonCode: "DIRECTIVE_IN_FLIGHT",
			Detail:     "an utterance is already owed or being spoken for this session",
		}, nil
	}
	if err != nil {
		return api.ProposalOutcomeView{}, err
	}

	// What this proposal changed about the ledger, written after the
	// directive because coverage describes an interview that is happening: an
	// opportunity recorded for a question that was never authorized would say
	// the candidate had a chance they did not get. And an opportunity is held
	// as proposed until the question is heard (see deliverCoverage), because
	// authorized is not the same as asked either.
	if facts := coverageFacts(outcome.Normalized, ledger, candidateSegmentIDs(events)); len(facts) > 0 {
		a.recordCoverage(ctx, session, awaitingDelivery(facts, directive.ID))
	}
	// Acceptance is not delivery. The fold records the obligation only from
	// a final segment containing its complete pinned words and obligation id.

	// The snapshot is written here rather than on a timer, because an
	// accepted directive is the boundary the spec names: it is the moment the
	// interview's position actually changed.
	if err := a.sessions.SaveRuntimeSnapshot(ctx, session, state); err != nil {
		// A snapshot is an acceleration. Losing one costs a replay on the
		// next read and costs the candidate nothing, so it never fails an
		// utterance the interviewer has already been authorized to say.
		_ = err
	}

	view.Directive = &api.AcceptedDirectiveView{
		DirectiveID: directive.ID, Action: string(directive.Action),
		StageID: directive.StageID, TopicID: directive.TopicID,
		Content: directive.Content, Status: string(directive.Status),
	}
	return view, nil
}

// ReportSpeech records what the candidate actually heard.
//
// "started" claims the directive, and the claim is what makes a redelivered
// one spoken once: only a directive still owed moves to speaking, so a second
// worker is told it lost rather than starting a copy over the first.
func (a interviewAdapter) ReportSpeech(ctx context.Context, sessionID, candidateID, directiveID, event, heardText string) (api.DirectiveStateView, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.DirectiveStateView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.DirectiveStateView{}, err
	}

	switch event {
	case "started":
		directive, claimed, err := a.sessions.ClaimForSpeech(ctx, session, directiveID)
		if err != nil {
			return api.DirectiveStateView{}, err
		}
		if !claimed {
			// Somebody else has it. Reporting the current state rather than
			// an error is what lets the loser carry on without speaking.
			current, found, err := a.sessions.DirectiveInFlight(ctx, session)
			if err != nil {
				return api.DirectiveStateView{}, err
			}
			state := api.DirectiveStateView{DirectiveID: directiveID, Claimed: false}
			if found && current.ID == directiveID {
				state.Status = string(current.Status)
			} else {
				state.Status = string(interview.DirectiveSpoken)
			}
			return state, nil
		}
		return api.DirectiveStateView{
			DirectiveID: directive.ID, Status: string(directive.Status), Claimed: true,
		}, nil

	case "completed", "interrupted":
		status := interview.DirectiveSpoken
		if event == "interrupted" {
			status = interview.DirectiveInterrupted
		}
		if err := a.sessions.FinishSpeech(ctx, session, directiveID, status, heardText); err != nil {
			return api.DirectiveStateView{}, err
		}
		if status == interview.DirectiveSpoken {
			a.deliverCoverage(ctx, session, directiveID)
		}
		return api.DirectiveStateView{
			DirectiveID: directiveID, Status: string(status), Claimed: true,
		}, nil
	}
	return api.DirectiveStateView{}, &api.StartRefusedError{Code: "UNKNOWN_SPEECH_EVENT",
		Message: "That is not a way speech can be reported."}
}

// ControllerContext builds the state the model reasons from (ICT-13).
//
// Everything here is folded from the session's own accepted events against
// its own pinned plan, which is what makes it a projection rather than a
// second record: hand the same session to two workers and they compute the
// same context, and neither of them holds anything the events do not say.
//
// The coverage ledger is rebuilt from the plan on each call rather than
// stored. That is the honest floor until ICT-12's updates are folded into
// runtime state: what it holds today is the plan's obligations and their
// starting state, which is enough for the model to see what is owed and not
// yet enough to see what has been explored.
func (a interviewAdapter) ControllerContext(ctx context.Context, sessionID, candidateID string) (map[string]any, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return nil, api.ErrSessionMissing
	}
	if err != nil {
		return nil, err
	}

	// The rollout gate, and the place it belongs. A session is controlled
	// exactly when the agent holds a projection, so withholding one is what
	// makes the shadow guarantee real: the interview runs the loop it always
	// ran, the controller observes it from the events, and there is no path
	// from a proposal to a candidate's ears because there are no proposals.
	//
	// Refusing further in would have been worse than not gating at all. The
	// agent speaks only what a directive authorizes, so an observing session
	// that still received a projection would propose, be refused, and sit
	// there in silence with a candidate in the room.
	if decision := a.rolloutFor(session); !decision.MaySpeak() {
		return nil, nil
	}

	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return nil, err
	}
	runtime := interview.RuntimeInputs{
		SessionID: session.ID, BundleDigest: session.BundleDigest, Plan: plan,
	}
	events, state, err := a.foldedState(ctx, session, runtime, candidateID)
	if err != nil {
		return nil, err
	}

	// Speech a dead worker left in flight is recorded as interrupted before
	// the in-flight read, or the deadlock is served to the new worker as a
	// directive it can never claim.
	if _, err := a.sessions.AbandonStaleSpeech(ctx, session, a.abandonBound()); err != nil {
		return nil, err
	}
	var pending *interview.Directive
	if owed, found, err := a.sessions.DirectiveInFlight(ctx, session); err != nil {
		return nil, err
	} else if found {
		pending = &owed
	}
	timing, err := a.sessions.TimingPolicyByVersion(ctx, session.TimingPolicyVersion)
	if err != nil {
		// A session with no stamped policy is judged by the plan's own
		// ceiling alone, which is stricter than nothing and does not fail
		// the turn a candidate is waiting on.
		timing = interview.TimingPolicy{}
	}

	pacing, bargeIn, speech := a.interactionPolicies(ctx, session)
	context := interview.Project(interview.ProjectionInputs{
		Speech:    speech,
		Pending:   pending,
		Grounding: a.groundingFor(ctx, session),
		Runtime:   runtime, State: state, Mode: session.Mode,
		Coverage: coverageFrom(plan, events), Timing: timing,
		RecentQuestions: questionsAsked(events),
		Turns:           interview.AssembleTurns(speechSignals(events, pacing), pacing),
		Interviewer:     interviewerSaid(events),
		Pacing:          pacing,
		BargeIn:         bargeIn,
	})
	encoded, err := json.Marshal(context)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		return nil, err
	}
	return document, nil
}

// boundPlan resolves the session's pinned plan and binds its role coverage.
//
// Both pins come from the bundle, so a session composed months ago runs the
// plan and the catalogue it was composed against however far the registry has
// moved on. A bundle that pins no plan is a session the controller cannot run,
// and saying so beats running an empty one.
func (a interviewAdapter) boundPlan(ctx context.Context, session interview.Session) (interview.Plan, error) {
	bundle, err := a.sessions.Bundle(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
	if err != nil {
		return interview.Plan{}, err
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return interview.Plan{}, fmt.Errorf("decoding the bundle: %w", err)
	}

	var plan interview.Plan
	var found bool
	var catalogueDigest string
	var rubricDigest string
	for _, pin := range pinned.PinnedInputs {
		switch pin.ArtifactType {
		case "plan":
			artifact, err := a.registry.GetByDigest(ctx, pin.Digest, session.TenantID)
			if err != nil {
				return interview.Plan{}, fmt.Errorf("resolving the pinned plan: %w", err)
			}
			if plan, err = interview.ParsePlan(artifact.Body); err != nil {
				return interview.Plan{}, fmt.Errorf("the pinned plan does not run: %w", err)
			}
			found = true
		case "catalogue":
			catalogueDigest = pin.Digest
		case "rubric":
			rubricDigest = pin.Digest
		}
	}
	if !found {
		return interview.Plan{}, api.ErrBriefUnpinned
	}

	// A retake runs one question, not its parent's interview (PRC-03). It
	// pins the parent's plan so the disclosures are the parent's own words,
	// and is derived from it here, before any role binding, so no coverage
	// the parent owed is ever owed by the retake or closed as unreached
	// when it ends.
	if redo := redoOfView(session.Config); redo != nil {
		return interview.RetakePlan(plan, redo.Question)
	}

	// A role-sourced coverage stage binds here, where the pinned catalogue
	// says which competencies the role actually has. A plan with no such
	// stage binds to itself.
	competencies, err := a.roleCompetencies(ctx, session, catalogueDigest)
	if err != nil {
		return interview.Plan{}, err
	}
	// The candidate's own history decides which of them this session reaches
	// first (PRC-06). Order only: BindRole takes the slice in the order it is
	// given and every competency is still bound, so a wrong reading costs a
	// sequence rather than a topic.
	targeting := a.targetingFor(ctx, session, competencies, rubricDigest)
	return plan.BindRole(targeting.Order)
}

// targetingFor orders a practice session's competencies by what the
// candidate's own sessions have measured.
//
// Never fatal. A history that cannot be read leaves the plan's own order,
// exactly as an unreadable document leaves a session ungrounded: the interview
// the plan describes is always a correct interview, and refusing to compose
// one because a read model was slow would cost somebody their practice.
func (a interviewAdapter) targetingFor(
	ctx context.Context, session interview.Session, competencies []string, rubricDigest string,
) interview.Targeting {
	untargeted := interview.Targeting{Version: interview.TargetingVersion, Order: competencies}
	if a.history == nil {
		return untargeted
	}
	bands := a.pinnedBands(ctx, session, rubricDigest)
	if len(bands) == 0 {
		return untargeted
	}
	return orderFromHistory(ctx, a.history, session, competencies, bands)
}

// composingHistory is what composition reads from the candidate's history:
// whether it may, and then what it says.
type composingHistory interface {
	PersonalisationEnabled(ctx context.Context, owner progression.Owner) (bool, error)
	History(ctx context.Context, owner progression.Owner) ([]progression.Observation, error)
}

// orderFromHistory asks the candidate's switch before it reads anything
// (PRG-06). Turning personalisation off is the candidate saying their
// history should stop shaping what they are asked, and a session ordered by
// it anyway would be the switch honoured by nothing, which it was until this
// read existed. A switch that cannot be read is treated as off: when it is
// unclear whether the history may be used, the plan's own order is the one
// that cannot be wrong about consent.
func orderFromHistory(ctx context.Context, history composingHistory, session interview.Session,
	competencies, bands []string) interview.Targeting {

	untargeted := interview.Targeting{Version: interview.TargetingVersion, Order: competencies}
	owner := progression.Owner{
		Mode: session.Mode, CandidateID: session.CandidateID, TenantID: session.TenantID,
	}
	enabled, err := history.PersonalisationEnabled(ctx, owner)
	if err != nil || !enabled {
		return untargeted
	}
	observations, err := history.History(ctx, owner)
	if err != nil {
		return untargeted
	}
	return interview.TargetOrder(session.Mode, competencies, bands, standingsOf(observations))
}

// pinnedBands reads the band scale out of the rubric this session pinned.
//
// The session's own rubric rather than today's, for the reason every other
// stage resolves by digest: a scale that moved after composition describes a
// different measurement, and ranking this session's readings against it would
// compare two things that were never comparable.
func (a interviewAdapter) pinnedBands(
	ctx context.Context, session interview.Session, digest string,
) []string {
	if digest == "" {
		return nil
	}
	artifact, err := a.registry.GetByDigest(ctx, digest, session.TenantID)
	if err != nil {
		return nil
	}
	rubric, err := evaluation.ParseRubric(artifact.Body)
	if err != nil {
		return nil
	}
	bands := make([]string, 0, len(rubric.Bands))
	for _, band := range rubric.Bands {
		bands = append(bands, band.ID)
	}
	return bands
}

// standingsOf folds a candidate's observation history into one standing per
// competency.
//
// Append-only history, so the rows are the record and this is a read over
// them. A superseded row still counts as a reading that happened; what it does
// not do is supply the band, because a correction exists precisely because the
// earlier reading was wrong about that.
func standingsOf(observations []progression.Observation) []interview.CompetencyStanding {
	superseded := make(map[string]bool, len(observations))
	for _, observation := range observations {
		if observation.Supersedes != "" {
			superseded[observation.Supersedes] = true
		}
	}
	byCompetency := map[string]*interview.CompetencyStanding{}
	// When each competency's standing band was read. Kept apart from the
	// standing's own ObservedAt, which moves on every reading: comparing the
	// band's date against a field the same loop had already advanced meant
	// the first band seen always won and a candidate who improved was ranked
	// on the session they had moved past.
	bandAt := map[string]time.Time{}
	for _, observation := range observations {
		standing, known := byCompetency[observation.CompetencyID]
		if !known {
			standing = &interview.CompetencyStanding{CompetencyID: observation.CompetencyID}
			byCompetency[observation.CompetencyID] = standing
		}
		if observation.Status == "assessed" && observation.Band != "" {
			standing.Assessed++
		} else {
			standing.Unassessed++
		}
		if observation.ObservedAt.After(standing.ObservedAt) {
			standing.ObservedAt = observation.ObservedAt
		}
		// The most recent reading that placed a band and was not corrected. A
		// thin session after a placed one says nothing about the competency,
		// so it does not erase what the placed one said.
		if superseded[observation.ID] || observation.Band == "" {
			continue
		}
		if standing.Band == "" || observation.ObservedAt.After(bandAt[observation.CompetencyID]) {
			standing.Band = observation.Band
			standing.BandAt = observation.ObservedAt
			bandAt[observation.CompetencyID] = observation.ObservedAt
		}
	}
	standings := make([]interview.CompetencyStanding, 0, len(byCompetency))
	for _, standing := range byCompetency {
		standings = append(standings, *standing)
	}
	return standings
}

// CampaignEquivalence answers whether a campaign gave its candidates the same
// chance (criterion 17).
//
// Built from what each interview actually did rather than from anything held
// alongside it: the plan comes from each session's own pinned bundle, and the
// coverage is folded from that session's own durable events. A stored
// equivalence number would be a second record of the interview, and the first
// time it disagreed with the timeline nobody would know which to believe.
//
// A session that cannot be read is skipped rather than fatal. One malformed
// bundle among forty interviews must not take away the answer for the other
// thirty-nine, and the report says how many it compared so a shrinking count
// is visible rather than silent.
func (a interviewAdapter) CampaignEquivalence(
	ctx context.Context, tenantID, campaignID string,
) (interview.EquivalenceReport, error) {
	sessions, err := a.sessions.CampaignSessions(ctx, tenantID, campaignID)
	if err != nil {
		return interview.EquivalenceReport{}, err
	}

	records := make([]interview.SessionOpportunity, 0, len(sessions))
	for _, listed := range sessions {
		record, ok := a.opportunityOf(ctx, tenantID, listed)
		if !ok {
			continue
		}
		records = append(records, record)
	}
	return interview.CompareOpportunity(campaignID, records), nil
}

// opportunityOf builds one interview's record of what it offered.
//
// Nothing here reads how the candidate answered, and there is nowhere in
// SessionOpportunity to put it if it did. The comparison this feeds is read by
// the same people who decide on candidates, and a number about opportunity
// sitting beside a number about quality would be read as one number.
func (a interviewAdapter) opportunityOf(
	ctx context.Context, tenantID string, listed interview.CampaignSession,
) (interview.SessionOpportunity, bool) {
	session, err := a.sessions.SessionForAgent(ctx, listed.ID, listed.CandidateID)
	if err != nil {
		return interview.SessionOpportunity{}, false
	}
	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		// A session whose plan cannot be resolved offered an interview nobody
		// can describe, so it is not comparable to one that can. Counting it
		// as an empty interview would report every candidate on it as having
		// been denied everything.
		return interview.SessionOpportunity{}, false
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode,
		listed.CandidateID, tenantID, 0, 0)
	if err != nil {
		return interview.SessionOpportunity{}, false
	}

	ledger := coverageFrom(plan, events)
	record := interview.SessionOpportunity{
		SessionID: session.ID, CandidateID: session.CandidateID,
		// From the session's own state rather than from whether it recorded
		// anything. An interview that connected and then produced nothing has
		// still happened to somebody, and it is exactly the interview a
		// fairness report most needs to see: reading it as not-started would
		// hide the worst case behind the same silence as a candidate who has
		// not sat down yet.
		Started:       hasBegun(listed.State),
		PlanDigest:    planDigestOf(ctx, a, session),
		PlanReference: plan.Shape,
		Offered:       map[string]int{},
		Unreached:     map[string]interview.UnreachedReason{},
	}
	for _, item := range ledger.Items() {
		if item.Required {
			record.RequiredItems = append(record.RequiredItems, item.ID)
		}
		if item.Status != interview.CoverageNotStarted {
			record.Offered[item.ID] = 1
		}
		if item.UnreachedReason != "" {
			record.Unreached[item.ID] = item.UnreachedReason
		}
	}
	sort.Strings(record.RequiredItems)

	record.FollowUpLimit, record.FollowUpsByItem = followUpsFrom(plan, events)
	return record, true
}

// hasBegun says whether an interview ever reached the candidate.
//
// Everything from connecting onwards, including the states an interview ends
// badly in. A session that failed to finalize was still sat, and leaving it
// out would quietly drop the candidates whose interviews went worst from the
// count of who was treated equally.
func hasBegun(state interview.State) bool {
	switch state {
	case interview.StateDraft, interview.StateComposing,
		interview.StateCompositionFailed, interview.StateReady, interview.StateExpired:
		return false
	default:
		return true
	}
}

// planDigestOf reads the plan digest the session pinned.
//
// The digest rather than the reference decides comparability: two candidates
// on plan/shape_screen at different versions sat different interviews, and a
// report that compared them would be comparing two things by the name they
// happen to share.
func planDigestOf(ctx context.Context, a interviewAdapter, session interview.Session) string {
	bundle, err := a.sessions.Bundle(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID)
	if err != nil {
		return ""
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return ""
	}
	for _, pin := range pinned.PinnedInputs {
		if pin.ArtifactType == "plan" {
			return pin.Digest
		}
	}
	return ""
}

// followUpsFrom counts adaptive probing per coverage item, and the plan's own
// bound on it.
//
// The bound is the tightest any coverage stage sets. A plan whose stages
// disagree is one where the answer to "was this bounded" depends on where the
// interview happened to be, and the strict reading is the one that protects
// the candidate who was probed hardest.
func followUpsFrom(
	plan interview.Plan, events []interview.ControlEvent,
) (int, map[string]int) {
	limit := 0
	for _, stage := range plan.Stages {
		if stage.MaxFollowUpsPerTopic == nil {
			continue
		}
		if limit == 0 || *stage.MaxFollowUpsPerTopic < limit {
			limit = *stage.MaxFollowUpsPerTopic
		}
	}

	counts := map[string]int{}
	for _, event := range events {
		if event.Type != "runtime.coverage.updated" {
			continue
		}
		var fact interview.CoverageEvent
		if err := json.Unmarshal(event.Payload, &fact); err != nil {
			continue
		}
		if fact.Kind == "offered" && fact.ItemID != "" {
			counts[fact.ItemID]++
		}
	}
	// The first opportunity on an item is the question the plan owed, not an
	// adaptive probe. Counting it would report every plan as exceeding a bound
	// of zero.
	for item, count := range counts {
		if count <= 1 {
			delete(counts, item)
			continue
		}
		counts[item] = count - 1
	}
	return limit, counts
}

// roleCompetencies reads the session's role out of its pinned catalogue.
func (a interviewAdapter) roleCompetencies(ctx context.Context, session interview.Session, catalogueDigest string) ([]string, error) {
	if catalogueDigest == "" {
		return nil, api.ErrBriefUnpinned
	}
	var config struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(session.Config, &config); err != nil {
		return nil, fmt.Errorf("decoding the session config: %w", err)
	}
	catalogue, err := a.catalogue.ByDigest(ctx, catalogueDigest, session.TenantID)
	if err != nil {
		return nil, err
	}
	for _, role := range catalogue.Roles {
		if role.ID != config.Role {
			continue
		}
		ids := make([]string, 0, len(role.Competencies))
		for _, name := range role.Competencies {
			ids = append(ids, catalog.CompetencyID(name))
		}
		return ids, nil
	}
	return nil, fmt.Errorf("the pinned catalogue has no role %q", config.Role)
}

// closeCoverage records why anything the plan owed was never reached.
//
// The obligation this shares with evaluation's NOT_DISCUSSED: an unreached
// item is the plan's gap, or the clock's, or the network's, and never the
// candidate's silence. Leaving it as "not started" would put a bare fraction
// in front of a reviewer, who would read it as a statement about the person.
//
// The reason comes from what actually ended the interview, which is the only
// honest source: a grace expiry took the opportunity away, a deadline ran out
// of time, and an interviewer or candidate ending simply never got there.
//
// Written after the seal, deliberately. Coverage is a process fact rather than
// conversation, so a sealed transcript still takes it, and writing it first
// would push events past the cursor the browser asserted and turn an ordinary
// completion into a seal conflict.
func (a interviewAdapter) closeCoverage(ctx context.Context, session interview.Session, origin interview.SealOrigin) {
	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		return
	}

	reason := interview.UnreachedNotScheduled
	switch origin {
	case interview.SealByGraceExpiry, interview.SealByProviderFailure:
		// Either way the interview stopped before it could reach them, and
		// neither is the plan deciding not to ask.
		reason = interview.UnreachedInterruption
	case interview.SealByDeadline:
		reason = interview.UnreachedTimeExpired
	}

	ledger := coverageFrom(plan, events)
	var facts []interview.CoverageEvent
	for _, entry := range ledger.Items() {
		if entry.Status != interview.CoverageNotStarted {
			continue
		}
		facts = append(facts, interview.CoverageEvent{
			ItemID: entry.ID, Kind: "unreached", Reason: reason,
		})
	}
	if len(facts) > 0 {
		a.recordCoverage(ctx, session, facts)
	}
}

// recordCoverage lands the ledger's changes in the timeline.
//
// Not fatal. A directive has already been authorized and the candidate is
// waiting; losing a coverage fact costs the reviewer a line of provenance,
// and refusing the utterance costs them the interview. The imbalance is not
// close, and the fact can be re-derived from the transcript afterwards.
func (a interviewAdapter) recordCoverage(ctx context.Context, session interview.Session, facts []interview.CoverageEvent) {
	batch := make([]interview.ControlEvent, 0, len(facts))
	for _, fact := range facts {
		payload, err := json.Marshal(fact)
		if err != nil {
			continue
		}
		batch = append(batch, interview.ControlEvent{
			EventID: id.New().String(), Type: "runtime.coverage.updated",
			Payload: payload, OccurredAt: time.Now().UTC(),
		})
	}
	if len(batch) == 0 {
		return
	}
	_, _ = a.events.IngestAsService(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, batch)
}

// coverageFrom folds the ledger out of the accepted events.
//
// Folded rather than stored in a table of its own, for the reason the runtime
// state is: a second place to hold coverage is a second thing that can
// disagree with the transcript it was derived from, and the transcript is what
// a reviewer would be shown.
//
// A fact the ledger cannot take is logged past rather than fatal. It was
// validated when it was accepted, so a refusal here means the fold and the
// timeline disagree, which is a bug in the fold and not a reason to fail an
// interview somebody is sitting in.
func coverageFrom(plan interview.Plan, events []interview.ControlEvent) *interview.Coverage {
	ledger := interview.NewCoverage(plan)
	for _, event := range events {
		if event.Type != "runtime.coverage.updated" {
			continue
		}
		var fact interview.CoverageEvent
		if err := json.Unmarshal(event.Payload, &fact); err != nil {
			continue
		}
		_ = ledger.Apply(fact)
	}
	return ledger
}

// coverageFacts is what an accepted proposal changed about the ledger.
//
// A proposal's targets are an intention to ask, and become an offered
// opportunity. Its updates are observations about what the candidate already
// said, and become explorations. Keeping them separate is what stops asking
// about a topic from recording it as covered.
func coverageFacts(proposal interview.ActionProposal, ledger *interview.Coverage,
	candidateSegments map[string]bool,
) []interview.CoverageEvent {
	var facts []interview.CoverageEvent

	// Observations first: they describe the answer that has already been
	// given, and the ledger requires a response before an exploration.
	for _, update := range proposal.CoverageUpdates {
		if err := ledger.Explored(update, candidateSegments); err != nil {
			// Refused without pretending the dimension was explored, which
			// is the whole point of validating a claim about somebody's
			// answer rather than recording it.
			continue
		}
		facts = append(facts, interview.CoverageEvent{
			ItemID: update.ItemID, Kind: "explored",
			Dimension: update.Dimension, Status: update.Status,
		})
	}

	// A decline in the reading is about the item last offered: the candidate
	// was asked about it and chose to move on. Recorded before the targets,
	// because the proposal carrying the reading is the next question, which
	// may itself be the one respectful alternative.
	if proposal.Interpretation != nil && proposal.Interpretation.Intent == interview.IntentDecline {
		if declined, offered := ledger.LastOffered(); offered {
			if err := ledger.Declined(declined); err == nil {
				facts = append(facts, interview.CoverageEvent{ItemID: declined, Kind: "declined"})
			}
		}
	}

	for _, target := range proposal.CoverageTargets {
		if err := ledger.Offered(target.ItemID, proposal.BasedOnCursor); err != nil {
			// Already offered. A follow-up is a second question about an
			// item whose opportunity was given once, and spends one of the
			// probes the stage allows it; the scheduler and the validator
			// both count these.
			if proposal.Action == interview.ActionFollowUp {
				if err := ledger.FollowedUp(target.ItemID); err == nil {
					facts = append(facts, interview.CoverageEvent{ItemID: target.ItemID, Kind: "followed_up"})
				}
			}
			continue
		}
		facts = append(facts, interview.CoverageEvent{
			ItemID: target.ItemID, Kind: "offered", Cursor: proposal.BasedOnCursor,
		})
	}
	return facts
}

// awaitingDelivery holds the opportunities in a proposal's facts until the
// directive they ride on is heard.
//
// Offers and follow-ups depend on the question reaching the candidate, so
// they are written as proposed facts naming the directive. Explorations and
// declines are readings of the answer already given, which happened whether
// or not the next question is ever spoken, and stand as they are.
func awaitingDelivery(facts []interview.CoverageEvent, directiveID string) []interview.CoverageEvent {
	held := make([]interview.CoverageEvent, 0, len(facts))
	for _, fact := range facts {
		if fact.Kind == "offered" || fact.Kind == "followed_up" {
			fact = interview.CoverageEvent{
				ItemID: fact.ItemID, Kind: interview.CoverageProposed, Becomes: fact.Kind,
				Cursor: fact.Cursor, DirectiveID: directiveID,
			}
		}
		held = append(held, fact)
	}
	return held
}

// deliverCoverage turns a spoken directive's proposed opportunities into
// recorded ones.
//
// Only a directive spoken in full. A question cut off by the candidate is
// not the opportunity the plan owes, so the item stays owed and the
// scheduler asks for it again; a question never spoken at all is closed as
// unreached when the interview ends. Erring this way costs a candidate a
// repeated question at worst, and erring the other way costs them a chance
// the record says they had.
//
// Not fatal, for recordCoverage's reason. Idempotent, because a worker may
// report the same delivery twice, and a second offer would read as a
// follow-up nobody asked.
func (a interviewAdapter) deliverCoverage(ctx context.Context, session interview.Session, directiveID string) {
	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		return
	}
	var proposed []interview.CoverageEvent
	for _, event := range events {
		if event.Type != "runtime.coverage.updated" {
			continue
		}
		var fact interview.CoverageEvent
		if err := json.Unmarshal(event.Payload, &fact); err != nil || fact.DirectiveID != directiveID {
			continue
		}
		if fact.Kind != interview.CoverageProposed {
			// Already delivered.
			return
		}
		proposed = append(proposed, fact)
	}
	if len(proposed) == 0 {
		return
	}

	ledger := coverageFrom(plan, events)
	var delivered []interview.CoverageEvent
	for _, fact := range proposed {
		real := interview.CoverageEvent{
			ItemID: fact.ItemID, Kind: fact.Becomes, Cursor: fact.Cursor, DirectiveID: directiveID,
		}
		// Through the ledger, so a fact it can no longer take is not
		// written: the item was offered by another directive in between.
		if err := ledger.Apply(real); err != nil {
			continue
		}
		delivered = append(delivered, real)
	}
	if len(delivered) > 0 {
		a.recordCoverage(ctx, session, delivered)
	}
}

// candidateSegmentIDs is the set of segments the candidate authored.
//
// An exploration claim must cite one of these. A claim grounded in the
// interviewer's own question would record a dimension as covered because it
// was asked about, which is the model marking its own homework.
func candidateSegmentIDs(events []interview.ControlEvent) map[string]bool {
	authored := map[string]bool{}
	for _, event := range events {
		if event.Type != "transcript.segment.final" && event.Type != "transcript.segment.corrected" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker == "candidate" {
			authored[event.EventID] = true
		}
	}
	return authored
}

// speechSignals turns durable events into the assembler's inputs.
//
// Assembly runs here, over the events, rather than in the agent's own memory.
// One algorithm over the durable record means a resumed session assembles the
// same answer a replay does, and it means an answer cannot change shape
// because a different worker picked the session up.
//
// A recognition final is a chunk of recognition and not a finished answer, so
// what closes a turn is silence past the candidate's own tolerance, an
// explicit ending, or the length bound. The events carry the first two; the
// gaps between segments carry the silence.
//
// An ending the browser recorded is held rather than folded where it lands.
// The candidate presses done when they finish speaking, and the final for
// what they had just said is usually recognised after the press, so it sits
// later in the record. Folded at once, the press closed the answer without
// that sentence and the sentence opened an answer of its own. Held, it closes
// the answer when the record settles it: the agent's own boundary, which it
// posts after waiting out the same flush and which then speaks for the
// ending; the interviewer speaking; or the end of the record, which is a
// worker that stopped before posting its boundary.
func speechSignals(events []interview.ControlEvent, pacing interview.PacingPolicy) []interview.SpeechSignal {
	var signals []interview.SpeechSignal
	var lastSpeechMS int64
	var haveSpeech bool
	var held *interview.SpeechSignal

	// release folds a held ending, timed at the last thing said before it.
	release := func() {
		if held == nil {
			return
		}
		held.AtMS = lastSpeechMS
		signals = append(signals, *held)
		held = nil
		haveSpeech = false
	}

	for _, event := range events {
		switch event.Type {
		case "transcript.segment.final", "transcript.segment.corrected":
			var segment struct {
				Speaker    string  `json:"speaker"`
				Text       string  `json:"text"`
				StartMs    int64   `json:"start_ms"`
				EndMs      int64   `json:"end_ms"`
				Confidence float64 `json:"confidence"`
			}
			if err := json.Unmarshal(event.Payload, &segment); err != nil {
				continue
			}
			if segment.Speaker != "candidate" {
				// The interviewer speaking is the end of the candidate's
				// turn by construction: a question could not have been asked
				// while they were still answering.
				release()
				if haveSpeech {
					signals = append(signals, interview.SpeechSignal{
						Kind: interview.SignalSilence,
						AtMS: lastSpeechMS + pacing.EffectiveSilenceMS(),
					})
					haveSpeech = false
				}
				continue
			}
			// Silence since the last thing they said, so a pause long enough
			// to end an answer does, and a pause inside one does not.
			if haveSpeech && segment.StartMs > lastSpeechMS {
				signals = append(signals, interview.SpeechSignal{
					Kind: interview.SignalSilence, AtMS: segment.StartMs,
				})
			}
			signals = append(signals, interview.SpeechSignal{
				Kind: interview.SignalFinalSegment, SegmentID: event.EventID,
				Text: segment.Text, StartMS: segment.StartMs, EndMS: segment.EndMs,
				Confidence: segment.Confidence,
			})
			lastSpeechMS, haveSpeech = segment.EndMs, true

		case "candidate.push_to_talk_released":
			// The candidate let go of the key, which is them saying they
			// have finished. Deliberate, and so better information than
			// any threshold over their audio. Held until the record settles
			// the answer, so the sentence still being recognised is part of
			// it; a second press before then is the same ending.
			if held == nil {
				held = &interview.SpeechSignal{Kind: interview.SignalPushToTalkReleased}
			}

		case "candidate.done_answering":
			// The accessible explicit ending, from a control the candidate
			// can reach. Deliberate, like a release, and the only ending
			// there is for somebody whose turn mode does not close on
			// silence. Held the same way.
			if held == nil {
				held = &interview.SpeechSignal{Kind: interview.SignalDoneAnswering}
			}

		case "turn.boundary":
			// The agent's own assembled boundary, which says how the answer
			// ended. It used to fold to "done answering" whatever the kind,
			// which counted every silence timeout as an explicit ending and
			// left the assembler with nothing to assemble. The kind maps to
			// the signal the agent actually saw, so the server's fold and the
			// agent's agree turn for turn.
			var boundary struct {
				Speaker        string `json:"speaker"`
				CompletionKind string `json:"completion_kind"`
			}
			if err := json.Unmarshal(event.Payload, &boundary); err != nil || boundary.Speaker != "candidate" {
				continue
			}
			// The agent's boundary is the ending it saw after its own
			// flush, so it speaks for any press still held rather than
			// closing the answer a second time.
			held = nil
			signals = append(signals, boundarySignal(boundary.CompletionKind, lastSpeechMS, pacing))
			haveSpeech = false

		case "connection.lost":
			signals = append(signals, interview.SpeechSignal{
				Kind: interview.SignalConnectionLost, AtMS: lastSpeechMS,
			})
		case "connection.resumed":
			signals = append(signals, interview.SpeechSignal{
				Kind: interview.SignalConnectionResumed, AtMS: lastSpeechMS,
			})
		}
	}
	release()
	return signals
}

// extraTimeFactor widens the silence tolerance for somebody granted extra
// thinking time.
//
// Doubling rather than a small increment. The point of extra time is that the
// pause which reads as "finished" for most people reads as "still thinking"
// for this person, and a ten per cent adjustment would not change which side
// of the threshold they fall on. It changes the clock and never the scoring:
// response latency is excluded from evaluation for every candidate, so there
// is nothing here for extra time to distort.
const extraTimeFactor = 2.0

// pacingFor is the session's own pacing policy, including any accommodation.
//
// Read from the fulfilled accommodation record rather than held anywhere, so
// it survives a reconnection and an agent restart by construction: a worker
// picking this session up resolves the same policy from the same durable row,
// and there is no in-memory copy to be lost with the process that held it.
//
// A record that cannot be read leaves the unaccommodated default rather than
// failing, and the default is never the shorter one. Erring towards more room
// costs a slightly slower interview; erring the other way cuts somebody off
// mid-thought, and to them it looks like the system deciding they had
// finished.
func (a interviewAdapter) pacingFor(ctx context.Context, session interview.Session) interview.PacingPolicy {
	pacing, _ := a.interactionPolicy(ctx, session)
	return pacing
}

// interactionPolicy resolves how this session is conducted: how long a silence
// may run, and whether the candidate may cut the interviewer off.
//
// Both come from the same applied accommodations, so they are resolved
// together and the record is read once. They are the two halves of one
// question the spec calls interaction policy, and splitting the read would
// mean a session could carry an accommodation in one half and not the other
// because a query failed between them.
//
// A record that cannot be read leaves the unaccommodated defaults rather than
// failing. Erring towards more room costs a slightly slower interview; erring
// the other way cuts somebody off mid-thought, and to them it looks like the
// system deciding they had finished.
// personaInterruption answers the pinned persona's interruption mode, or empty.
//
// Empty for everything that cannot be resolved - no catalogue pinned, a
// catalogue that predates the field, a persona that leaves it unset - because
// the platform default is a working policy and a session should not lose its
// interruption behaviour to a read that did not come back. What it must never
// do is guess: an unrecognised value is empty rather than a mode, so a typo in
// a catalogue leaves the default rather than switching interruption off.
func (a interviewAdapter) personaInterruption(
	ctx context.Context, session interview.Session,
) interview.BargeInMode {
	if a.catalogue == nil {
		return ""
	}
	var config struct {
		Persona string `json:"persona"`
	}
	if err := json.Unmarshal(session.Config, &config); err != nil || config.Persona == "" {
		return ""
	}
	bundle, err := a.sessions.Bundle(ctx, session.ID, session.Mode, session.CandidateID, session.TenantID)
	if err != nil {
		return ""
	}
	var pinned struct {
		PinnedInputs []struct {
			ArtifactType string `json:"artifact_type"`
			Digest       string `json:"digest"`
		} `json:"pinned_inputs"`
	}
	if err := json.Unmarshal(bundle, &pinned); err != nil {
		return ""
	}
	for _, pin := range pinned.PinnedInputs {
		if pin.ArtifactType != "catalogue" {
			continue
		}
		catalogue, err := a.catalogue.ByDigest(ctx, pin.Digest, session.TenantID)
		if err != nil {
			return ""
		}
		for _, persona := range catalogue.Personas {
			if persona.ID != config.Persona {
				continue
			}
			switch interview.BargeInMode(persona.Interruption) {
			case interview.BargeInStop:
				return interview.BargeInStop
			case interview.BargeInDuck:
				return interview.BargeInDuck
			default:
				// Including "disabled". Switching automatic interruption off
				// is an accessibility decision about one candidate, not a
				// style a persona may adopt for everybody who picks it.
				return ""
			}
		}
	}
	return ""
}

// adjustmentsFor is what this session runs with, from whichever record
// answers for its mode.
//
// Screening reads the accommodations a recruiter granted and the start
// command applied. Practice reads the choices the candidate made on the
// prepare screen (PRO-01), recorded on the session before it started. Both
// arrive in the same vocabulary so one mapping turns them into pacing: a
// practice candidate who asks for extra time gets exactly the clock a
// screening candidate granted it gets, and no second interpretation of
// "extra time" can drift from the first.
//
// A record that cannot be read leaves the session unadjusted rather than
// failing it, which is the same reading the screening path always had.
func (a interviewAdapter) adjustmentsFor(ctx context.Context, session interview.Session) []recruiting.Adjustment {
	if session.Mode == "practice" {
		var chosen []recruiting.Adjustment
		if session.Adjustments.Captions {
			chosen = append(chosen, recruiting.AdjustmentCaptions)
		}
		if session.Adjustments.PushToTalk {
			chosen = append(chosen, recruiting.AdjustmentPushToTalk)
		}
		if session.Adjustments.ExtraTime {
			chosen = append(chosen, recruiting.AdjustmentExtraTime)
		}
		return chosen
	}
	if a.accommodations == nil || session.TenantID == "" {
		return nil
	}
	applied, err := a.accommodations.AccommodationsForSession(ctx, session.TenantID, session.ID)
	if err != nil {
		return nil
	}
	adjustments := make([]recruiting.Adjustment, 0, len(applied))
	for _, each := range applied {
		adjustments = append(adjustments, each.Adjustment)
	}
	return adjustments
}

func (a interviewAdapter) interactionPolicy(
	ctx context.Context, session interview.Session,
) (interview.PacingPolicy, interview.BargeInPolicy) {
	pacing, bargeIn, _ := a.interactionPolicies(ctx, session)
	return pacing, bargeIn
}

// captionsRate is how much slower the interviewer speaks for somebody reading
// captions alongside. Slow enough that the caption line and the voice arrive
// together, fast enough that it is still a person talking.
const captionsRate = 0.85

// captionsFactor widens the silence tolerance for the same candidate: reading
// a caption and then answering takes longer than hearing and answering.
const captionsFactor = 1.5

// interactionPolicies resolves everything an accommodation changes about how
// the interview listens and speaks: pacing, interruption and voice.
//
// Read from the fulfilled accommodation on every projection rather than held
// anywhere, which is what makes criterion 19 true by construction: a
// reconnecting browser and a restarted agent both compute the same policy
// from the same durable row, and there is no in-memory copy to lose.
//
// Four adjustments, each mapped to what it changes and nothing else. Extra
// time widens the silence tolerance. Push-to-talk switches automatic
// interruption off, because every audio threshold over that microphone is now
// measuring something the candidate did not offer as speech. Captions slow
// the voice and widen the tolerance, because the candidate is reading and
// then answering. The alternative path puts the turn in explicit mode, so a
// pause is a pause and only the candidate ends an answer - the accommodation
// for somebody who thinks in silences or speaks through a device, and a mode
// rather than a longer tolerance because no tolerance is long enough for
// every pause.
func (a interviewAdapter) interactionPolicies(
	ctx context.Context, session interview.Session,
) (interview.PacingPolicy, interview.BargeInPolicy, interview.SpeechPolicy) {
	pacing := interview.PacingPolicy{
		Version:              interview.PacingPolicyVersion,
		SilenceToleranceMS:   2_000,
		MaximumAnswerMS:      180_000,
		FlushAfterDoneMS:     1_500,
		AccommodationFactor:  1,
		PersonaPatienceScale: 1,
	}
	// The unaccommodated default, which lives in the domain rather than here:
	// the agent's mirror of the decision is proven against a table generated
	// from the same function, and a threshold that moved in this file alone
	// would leave the two enforcing different rules.
	bargeIn := interview.DefaultBargeInPolicy()

	// The persona's own interruption behaviour, where the pinned catalogue
	// gives one. Personas differ in how hard they interrupt and the catalogue
	// says so in prose - "Interrupts less politely than Ama" - which is not
	// something to infer from: a copy edit would change what a candidate
	// hears, and nobody editing that sentence would expect to.
	//
	// Read before the accommodations below, so an accommodation still
	// overrides a persona rather than the other way round. A persona is an
	// interview style; an accommodation is somebody's access to the
	// interview, and style never wins that argument.
	if mode := a.personaInterruption(ctx, session); mode != "" {
		bargeIn.Mode = mode
	}

	speech := interview.DefaultSpeechPolicy()
	for _, adjustment := range a.adjustmentsFor(ctx, session) {
		switch adjustment {
		case recruiting.AdjustmentExtraTime:
			pacing.AccommodationFactor = extraTimeFactor
		case recruiting.AdjustmentCaptions:
			speech = interview.SpeechPolicy{
				Version: interview.SpeechPolicyVersion, Rate: captionsRate, FromAccommodation: true,
			}
			if pacing.AccommodationFactor < captionsFactor {
				pacing.AccommodationFactor = captionsFactor
			}
		case recruiting.AdjustmentAlternativePath:
			pacing.TurnMode = interview.TurnModeExplicit
			// Nothing over the open microphone may interrupt somebody whose
			// answer is ended only by them; the deliberate press still does.
			bargeIn.Mode = interview.BargeInDisabled
			bargeIn.FromAccommodation = true
		case recruiting.AdjustmentPushToTalk:
			// Push-to-talk replaces the open microphone with a control the
			// candidate holds, so every audio threshold over that microphone
			// is now measuring something they did not offer as speech.
			// Automatic interruption goes off with it.
			//
			// The deliberate press still interrupts: DecideBargeIn ranks it
			// above a disabled mode, because switching off the automatic kind
			// must not leave this candidate with no way to stop the
			// interviewer at all.
			bargeIn.Mode = interview.BargeInDisabled
			bargeIn.FromAccommodation = true
		}
	}
	return pacing, bargeIn, speech
}

// questionsAsked lists the interviewer's own words from the event stream, so
// the model can avoid repeating one rather than be refused for it.
func questionsAsked(events []interview.ControlEvent) []string {
	var asked []string
	for _, event := range events {
		if event.Type != "transcript.segment.final" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
			Text    string `json:"text"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker == "interviewer" && segment.Text != "" {
			asked = append(asked, segment.Text)
		}
	}
	return asked
}

// interviewerSaid is what the interviewer said, as heard, oldest first.
//
// For the projection's conversation, which a worker joining a session already
// under way resumes from. The final segment's text is what the candidate heard,
// so an interrupted question is read back as far as it got. An empty final is
// a wait or an ending, which said nothing and has nothing to restore. A final
// with no action predates actions being recorded and was a question, which is
// how the runtime fold reads it as well.
func interviewerSaid(events []interview.ControlEvent) []interview.InterviewerUtterance {
	var said []interview.InterviewerUtterance
	for _, event := range events {
		if event.Type != "transcript.segment.final" {
			continue
		}
		var segment struct {
			Speaker string `json:"speaker"`
			Text    string `json:"text"`
			StartMs int64  `json:"start_ms"`
			Action  string `json:"action"`
		}
		if err := json.Unmarshal(event.Payload, &segment); err != nil {
			continue
		}
		if segment.Speaker != "interviewer" || segment.Text == "" {
			continue
		}
		action := segment.Action
		if action == "" {
			action = string(interview.ActionAskQuestion)
		}
		said = append(said, interview.InterviewerUtterance{
			SegmentID: event.EventID, Text: segment.Text, Action: action, StartMS: segment.StartMs,
		})
	}
	return said
}

// EndAsService seals on the interviewer's own request (ICT-10).
//
// No cursor arrives with the request, because the agent does not know one.
// The server seals at what is accepted now, which is what puts a final
// segment that landed while the ending was in flight under the seal rather
// than after it.
//
// A session another ending already sealed answers that seal rather than
// refusing: the endings race by design, and the one that lost was still a
// legitimate request to end an interview that has now ended.
func (a interviewAdapter) EndAsService(ctx context.Context, sessionID, candidateID, reason string) (api.CompletionReceiptView, error) {
	origin, known := serviceEndings[reason]
	if !known {
		return api.CompletionReceiptView{}, &api.StartRefusedError{Code: "UNKNOWN_END_REASON",
			Message: "That is not a way the interviewer can end an interview."}
	}
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.CompletionReceiptView{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.CompletionReceiptView{}, err
	}

	// The ask is recorded before the seal is attempted, so a request that
	// never became a seal is visible as its own condition (ICT-03) rather
	// than inferred from a session that expired with an interviewer nearby.
	// A refusal here is logged by not being fatal: failing the ending
	// because its own measurement could not be written would trade a real
	// interview for a number.
	payload, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil {
		return api.CompletionReceiptView{}, err
	}
	_, _ = a.events.IngestAsService(ctx, sessionID, session.Mode, candidateID, session.TenantID,
		[]interview.ControlEvent{{
			EventID: id.New().String(), Type: "interviewer.end_requested",
			Payload: payload, OccurredAt: time.Now().UTC(),
		}})

	receipt, err := a.completer.Seal(ctx, interview.SealRequest{
		SessionID: sessionID, Mode: session.Mode,
		CandidateID: candidateID, TenantID: session.TenantID,
		Origin: origin,
	})
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.CompletionReceiptView{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrCompleteNotRunning):
		return api.CompletionReceiptView{}, &api.StartRefusedError{Code: "SESSION_NOT_RUNNING",
			Message: "There is no interview in progress to end."}
	case err != nil:
		return api.CompletionReceiptView{}, err
	}
	a.closeCoverage(ctx, session, origin)
	return completionView(receipt), nil
}

// serviceEndings are the endings that reach the server through the agent.
// The candidate's own completion arrives from the browser and grace expiry
// from the server's own timer, so neither is here.
var serviceEndings = map[string]interview.SealOrigin{
	"interviewer":      interview.SealByInterviewer,
	"deadline":         interview.SealByDeadline,
	"retake":           interview.SealByRetake,
	"provider_failure": interview.SealByProviderFailure,
}

// IngestServiceEvents lands the agent's events under the candidate it
// heard, the server assigning epoch and sequences. NO_ATTEMPT when no
// connection epoch is open yet: the agent spoke before anyone joined.
//
// The session decides the write's authority. Resolving it first is what
// makes a screening conversation land as the tenant's: the agent asserted
// a mode that defaulted to practice while this path supplied no tenant at
// all, and the two errors concealed each other until a screening session
// was written under its candidate's own scope.
func (a interviewAdapter) IngestServiceEvents(ctx context.Context, sessionID, candidateID string, events []api.ControlEventIn) (api.ControlAck, error) {
	session, err := a.sessions.SessionForAgent(ctx, sessionID, candidateID)
	if errors.Is(err, interview.ErrNotFound) {
		return api.ControlAck{}, api.ErrSessionMissing
	}
	if err != nil {
		return api.ControlAck{}, err
	}

	batch := make([]interview.ControlEvent, 0, len(events))
	for _, event := range events {
		batch = append(batch, interview.ControlEvent{
			EventID: event.EventID, Type: event.Type,
			Payload: event.Payload, OccurredAt: event.OccurredAt,
		})
	}
	ack, err := a.events.IngestAsService(ctx, sessionID, session.Mode, candidateID, session.TenantID, batch)
	switch {
	case errors.Is(err, interview.ErrNotFound):
		return api.ControlAck{}, api.ErrSessionMissing
	case errors.Is(err, interview.ErrNoAttempt):
		return api.ControlAck{}, &api.StartRefusedError{Code: "NO_ATTEMPT",
			Message: "No connection epoch is open for this session yet."}
	case err != nil:
		return api.ControlAck{}, err
	}
	out := api.ControlAck{Epoch: ack.Epoch, Accepted: ack.Accepted}
	for _, gap := range ack.Missing {
		out.Missing = append(out.Missing, [2]int{gap.From, gap.To})
	}
	for _, outcome := range ack.Outcomes {
		out.Outcomes = append(out.Outcomes, api.ControlOutcome{
			EventID: outcome.EventID, Status: outcome.Status, Reason: outcome.Reason,
		})
	}
	return out, nil
}

// MySessions answers the owner's whole practice history, newest first.
func (a interviewAdapter) MySessions(ctx context.Context, userID string) ([]api.InterviewSession, error) {
	sessions, err := a.sessions.ListMine(ctx, "practice", userID, "")
	if err != nil {
		return nil, err
	}
	views := make([]api.InterviewSession, 0, len(sessions))
	for _, session := range sessions {
		// The owner scope lists the candidate's screening sessions as well,
		// and a practice history that showed them would link each to
		// practice pages that refuse it (IAM-06). Screening is the
		// invitation surface's to show.
		if session.Mode != "practice" {
			continue
		}
		var config struct {
			Discipline string `json:"discipline"`
			Role       string `json:"role"`
			Shape      string `json:"shape"`
			Minutes    int    `json:"minutes"`
			Persona    string `json:"persona"`
		}
		_ = json.Unmarshal(session.Config, &config)
		views = append(views, api.InterviewSession{
			ID: session.ID, Mode: session.Mode, State: string(session.State),
			Config: api.InterviewSelection{
				Discipline: config.Discipline, Role: config.Role,
				Shape: config.Shape, Minutes: config.Minutes, Persona: config.Persona,
			},
			RecordingPreference: session.RecordingPreference,
			ConsentVersion:      session.ConsentVersion,
			FailureCode:         session.FailureCode,
			ConnectionEpoch:     session.ConnectionEpoch,
			AcceptedSequence:    session.AcceptedSequence,
			CreatedAt:           session.CreatedAt,
		})
	}
	return views, nil
}

// selectionErrors maps the catalogue's refusals onto the API's validation
// error, every field at once.
func selectionErrors(catalogue catalog.Catalogue, selection api.InterviewSelection) *api.ValidationError {
	refusals := catalogue.Validate(catalog.Selection{
		Discipline: selection.Discipline,
		Role:       selection.Role,
		Shape:      selection.Shape,
		Minutes:    selection.Minutes,
		Persona:    selection.Persona,
	})
	if len(refusals) == 0 {
		return nil
	}
	fields := make([]api.FieldError, 0, len(refusals))
	for _, refusal := range refusals {
		fields = append(fields, api.FieldError{
			Field: refusal.Field, Code: refusal.Code, Message: refusal.Message,
		})
	}
	return &api.ValidationError{Fields: fields}
}

// groundingFor assembles what a practice session may be grounded in.
//
// Two sources, both already stored with provenance and neither previously
// read by anything: the advert the person pinned when they created the
// session, and the facts extraction read out of their own documents.
//
// A failure to read either leaves the session ungrounded rather than failing
// it. A rehearsal that is less informed than it could have been is a worse
// rehearsal; a rehearsal that would not start because a document store was
// briefly unavailable is no rehearsal at all.
func (a interviewAdapter) groundingFor(
	ctx context.Context, session interview.Session,
) interview.Grounding {
	inputs := interview.GroundingInputs{Mode: session.Mode}
	if session.Mode != "practice" {
		// Built anyway, so the projection carries the stated reason rather
		// than a silent absence somebody would read as a failure.
		return interview.BuildGrounding(inputs)
	}

	var config struct {
		JobDescription string `json:"job_description"`
	}
	if err := json.Unmarshal(session.Config, &config); err == nil &&
		strings.TrimSpace(config.JobDescription) != "" {
		inputs.JobRequirements = jobLines(config.JobDescription)
	}

	inputs.Facts = a.pinnedFacts(ctx, session)
	return interview.BuildGrounding(inputs)
}

// pinnedFacts is what the interview was told about the candidate, frozen the
// first time it asked.
//
// The live profile is read only until a pin exists. An edit made after that,
// or a document reviewed mid-interview, belongs to the next session, because
// this one's questions were chosen from what the interviewer had been told.
//
// A profile that cannot be read is not pinned: an empty pin would freeze an
// outage into the brief, and the next read may succeed. A pin that cannot be
// written leaves this read grounded in the live profile, which is what every
// read did before pins existed, rather than failing the question.
func (a interviewAdapter) pinnedFacts(ctx context.Context, session interview.Session) []interview.GroundingFact {
	if a.candidates == nil {
		return nil
	}
	// The pin first, so a pinned session never reads the profile again.
	if pinned, found, err := a.sessions.GroundingPin(ctx, session); err == nil && found {
		return pinned
	}
	live, err := a.candidates.EffectiveFacts(ctx, session.CandidateID)
	if err != nil {
		return nil
	}
	facts := groundingFacts(live)
	pinned, err := a.sessions.PinGrounding(ctx, session, facts)
	if err != nil {
		return facts
	}
	return pinned
}

// candidateFacts is what grounding reads of a person's own documents.
// *candidate.Documents in production; an interface so a test can edit a
// profile between two reads without uploading and extracting a document.
type candidateFacts interface {
	EffectiveFacts(ctx context.Context, userID string) ([]candidate.EffectiveFact, error)
}

// jobLines splits an advert into the sentences a model is shown.
//
// Lines rather than a wall of text, and the whole description is not sent: the
// model is told what the job asks for, not given an advert to read. Bounded by
// BuildGrounding, so a very long description contributes its opening rather
// than crowding out the conversation.
func jobLines(description string) []string {
	var lines []string
	for _, line := range strings.Split(description, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(line, "-*• \t"))
		// Short lines are headings and page furniture, and a heading offered
		// as something the job asks for reads as a requirement nobody wrote.
		if len(trimmed) < 12 {
			continue
		}
		lines = append(lines, trimmed)
	}
	return lines
}

// groundingFacts maps the candidate context's facts onto the interview's.
//
// The correction travels with the reading it corrects rather than replacing
// it here, because which one to use is the interview's rule to apply and not
// this adapter's to decide.
func groundingFacts(facts []candidate.EffectiveFact) []interview.GroundingFact {
	grounded := make([]interview.GroundingFact, 0, len(facts))
	for _, fact := range facts {
		value := spokenFact(fact)
		if value == "" {
			continue
		}
		grounded = append(grounded, interview.GroundingFact{
			Kind: fact.Kind, Value: value,
			// EffectiveFact already resolves the correction, so the value is
			// the person's own where they gave one.
			Confidence: 1,
		})
	}
	return grounded
}

// factWords names, per kind, the field that says the fact in words.
//
// Extraction stores each fact as an object (a role's title, a skill's name, an
// achievement's text) and a correction must be one too. A date range is left
// out because a span of years is not a subject to ask about, and unparsed text
// because it is what the extractor could not read: said aloud as a fact it
// would be a guess about somebody's life presented as established.
var factWords = map[string]string{
	"role":        "title",
	"skill":       "name",
	"achievement": "text",
}

// spokenFact is a fact as the interviewer may say it, or empty when it is not
// something to raise by name. A plain string is said as it is.
func spokenFact(fact candidate.EffectiveFact) string {
	var plain string
	if err := json.Unmarshal(fact.Value, &plain); err == nil {
		return strings.TrimSpace(plain)
	}
	field, speakable := factWords[fact.Kind]
	if !speakable {
		return ""
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(fact.Value, &object); err != nil {
		return ""
	}
	var words string
	if err := json.Unmarshal(object[field], &words); err != nil {
		return ""
	}
	return strings.TrimSpace(words)
}

// coverageLedger answers what happened to each competency, and why.
//
// The same read for practice and for screening. It lived on the review adapter
// with "screening" written into it, so a practice candidate was shown a list of
// competencies that never came up and no reason for any of them - which is the
// bare-fraction problem one step along. A list headed "these never came up"
// invites the reader to supply the missing half themselves, and the half
// somebody supplies about their own interview is not a kind one.
//
// Nil where the session's plan cannot be read or the events cannot be
// replayed, which is a session with no ledger rather than a session whose
// ledger is empty: the surfaces say the reason is unavailable rather than
// inventing one.
func (a interviewAdapter) coverageLedger(
	ctx context.Context, session interview.Session,
) []api.ReviewCoverageItemView {
	plan, err := a.boundPlan(ctx, session)
	if err != nil {
		return nil
	}
	events, err := a.events.Replay(ctx, session.ID, session.Mode,
		session.CandidateID, session.TenantID, 0, 0)
	if err != nil {
		return nil
	}

	var items []api.ReviewCoverageItemView
	for _, entry := range coverageFrom(plan, events).Items() {
		items = append(items, api.ReviewCoverageItemView{
			CompetencyID: entry.ID,
			Status:       string(entry.Status),
			Reason:       string(entry.UnreachedReason),
			Explanation:  entry.Explanation,
		})
	}
	return items
}

// foldedState answers the session's events and its folded runtime state,
// resuming from the last snapshot where there is one it can trust.
//
// The snapshot was written after every accepted directive and read by
// nothing, so the verified-resume path - the one criterion 4 is about - never
// ran outside a test. It runs here for both live entry points. The events are
// still replayed in full, because the coverage ledger, the recent questions
// and the turn assembly are derived from the whole stream and a snapshot of
// the fold does not carry them; what the snapshot saves is the fold, and what
// it proves is that the fold and the stream agree.
//
// A refused snapshot is not an error. Resume refuses one it cannot trust - a
// digest that does not match, another bundle's, a schema this fold does not
// speak - and the durable stream is always available and always correct, so
// the fall-back is a full fold rather than a failed turn. The refusal is
// still worth having: it is the only signal that a snapshot writer and a
// fold reader have come apart.
func (a interviewAdapter) foldedState(
	ctx context.Context, session interview.Session, runtime interview.RuntimeInputs, candidateID string,
) ([]interview.ControlEvent, interview.RuntimeState, error) {
	events, err := a.events.Replay(ctx, session.ID, session.Mode, candidateID, session.TenantID, 0, 0)
	if err != nil {
		return nil, interview.RuntimeState{}, err
	}

	snapshot, found, err := a.sessions.RuntimeSnapshot(ctx, session)
	if err == nil && found {
		// Sequences restart per connection epoch and the replay is ordered by
		// the pair, so the tail is everything after the snapshot's (epoch,
		// cursor) and not everything with a larger sequence: a fact recorded
		// early in a later epoch has a small sequence and is still new.
		tail := events[:0:0]
		for _, event := range events {
			after := event.Epoch > snapshot.ConnectionEpoch ||
				(event.Epoch == snapshot.ConnectionEpoch && event.Sequence > snapshot.FoldedCursor)
			if after {
				tail = append(tail, event)
			}
		}
		if state, err := interview.Resume(runtime, snapshot, tail); err == nil {
			return events, state, nil
		}
	}

	state, err := interview.Fold(runtime, events)
	if err != nil {
		return nil, interview.RuntimeState{}, err
	}
	return events, state, nil
}

// boundarySignal is the speech signal an assembled boundary stands for.
//
// A silence timeout is placed one tolerance after the last speech, which is
// where the agent's assembler saw it; an explicit ending is placed at the
// last speech, which is when the candidate acted. A boundary that names no
// kind is from an agent that predates the field, and is read as the explicit
// ending it always was.
func boundarySignal(kind string, lastSpeechMS int64, pacing interview.PacingPolicy) interview.SpeechSignal {
	switch interview.CompletionKind(kind) {
	case interview.CompletedBySilence, interview.CompletedByMaximumLength, interview.CompletedByEndOfStream:
		return interview.SpeechSignal{
			Kind: interview.SignalSilence, AtMS: lastSpeechMS + pacing.EffectiveSilenceMS(),
		}
	case interview.CompletedByPushToTalk:
		return interview.SpeechSignal{Kind: interview.SignalPushToTalkReleased, AtMS: lastSpeechMS}
	default:
		return interview.SpeechSignal{Kind: interview.SignalDoneAnswering, AtMS: lastSpeechMS}
	}
}

// criterionFindings translates the evaluation context's per-criterion
// findings into the port's shape.
//
// Here in cmd rather than shared, for ADR-0005's reason: internal/api may
// not import internal/evaluation, and this composition root is the one
// place allowed to see both.
func criterionFindings(findings []evaluation.CriterionFinding) []api.CriterionFindingView {
	if len(findings) == 0 {
		return nil
	}
	views := make([]api.CriterionFindingView, 0, len(findings))
	for _, finding := range findings {
		views = append(views, api.CriterionFindingView{
			CriterionID:           finding.CriterionID,
			Status:                finding.Status,
			Band:                  finding.Band,
			SupportingEvidenceIDs: finding.SupportingEvidenceIDs,
			LimitingEvidenceIDs:   finding.LimitingEvidenceIDs,
			Basis:                 finding.Basis,
			HigherAnchorGap:       finding.HigherAnchorGap,
		})
	}
	return views
}
