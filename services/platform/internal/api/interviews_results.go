package api

// What a finished interview answers: the recording, transcript, results,
// delivery, review and requirement outcomes. Split from interviews.go by
// concern (T-09); moved, not changed.
import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// GetRecording answers time-bound links to the session's own tracks.
//
// The absence cases are answers rather than errors, because each means
// something different to the person asking and only one of them is a
// fault: "you chose not to record this" is a promise kept.
func (i *interviews) GetRecording(ctx context.Context, request prepeetapi.GetRecordingRequestObject) (prepeetapi.GetRecordingResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}

	recording, err := i.flows.Recording(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	sessionID, err := uuid.Parse(recording.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the recording's session id is not a uuid: %w", err)
	}

	body := prepeetapi.RecordingView{
		SessionID: sessionID,
		Status:    prepeetapi.RecordingViewStatus(recording.Status),
		Note:      RecordingNote(recording.Status),
		Tracks:    make([]recordingTrackBody, 0, len(recording.Tracks)),
	}
	for _, track := range recording.Tracks {
		size := int(track.SizeBytes)
		body.Tracks = append(body.Tracks, recordingTrackBody{
			ExpiresAt: track.ExpiresAt, MediaType: track.MediaType, SizeBytes: &size,
			Track: prepeetapi.RecordingViewTracksTrack(track.Track), URL: track.URL,
		})
	}
	return prepeetapi.GetRecording200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetRecording200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetTranscript answers the assembled transcript.
func (i *interviews) GetTranscript(ctx context.Context, request prepeetapi.GetTranscriptRequestObject) (prepeetapi.GetTranscriptResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}

	transcript, err := i.flows.Transcript(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	body := prepeetapi.TranscriptView{
		Segments:          make([]prepeetapi.TranscriptSegment, 0, len(transcript.Segments)),
		OrphanCorrections: transcript.OrphanCorrections,
	}
	if body.OrphanCorrections == nil {
		body.OrphanCorrections = []int{}
	}
	for _, segment := range transcript.Segments {
		encoded := prepeetapi.TranscriptSegment{
			Epoch: segment.Epoch, Sequence: segment.Sequence,
			Type:    prepeetapi.TranscriptSegmentType(segment.Type),
			Speaker: prepeetapi.TranscriptSegmentSpeaker(segment.Speaker),
			Text:    segment.Text, StartMs: segment.StartMs, EndMs: segment.EndMs,
			Confidence: float32(segment.Confidence), Superseded: segment.Superseded,
		}
		if segment.CorrectedBySequence != 0 {
			linked := segment.CorrectedBySequence
			encoded.CorrectedBySequence = &linked
		}
		if segment.Supersedes != 0 {
			linked := segment.Supersedes
			encoded.Supersedes = &linked
		}
		if segment.RedoSessionID != "" {
			redo, err := uuid.Parse(segment.RedoSessionID)
			if err != nil {
				return i.authentication.failed(ctx, err), nil
			}
			encoded.RedoSessionID = &redo
		}
		if len(segment.Words) > 0 {
			transcriptWords := make([]struct {
				Confidence float32 `json:"confidence"`
				EndMs      int     `json:"end_ms"`
				StartMs    int     `json:"start_ms"`
				W          string  `json:"w"`
			}, 0, len(segment.Words))
			for _, word := range segment.Words {
				transcriptWords = append(transcriptWords, struct {
					Confidence float32 `json:"confidence"`
					EndMs      int     `json:"end_ms"`
					StartMs    int     `json:"start_ms"`
					W          string  `json:"w"`
				}{Confidence: float32(word.Confidence), EndMs: word.EndMs, StartMs: word.StartMs, W: word.Word})
			}
			encoded.Words = &transcriptWords
		}
		body.Segments = append(body.Segments, encoded)
	}
	return prepeetapi.GetTranscript200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetTranscript200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetResults answers the stored evaluation with sufficiency and coverage.
func (i *interviews) GetResults(ctx context.Context, request prepeetapi.GetResultsRequestObject) (prepeetapi.GetResultsResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}

	result, err := i.flows.Results(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}

	sessionID, err := uuid.Parse(result.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the result's session id is not a uuid: %w", err)
	}
	body := prepeetapi.EvaluationResultView{
		SessionID:           sessionID,
		AggregationVersion:  result.AggregationVersion,
		ExtractionVersion:   result.ExtractionVersion,
		ModelVersion:        result.ModelVersion,
		PolicyVersion:       result.PolicyVersion,
		Competencies:        make([]prepeetapi.CompetencyResultView, 0, len(result.Competencies)),
		CoveredCompetencies: result.CoveredCompetencies,
		TotalCompetencies:   result.TotalCompetencies,
		ResultDigest:        result.ResultDigest,
		Warnings:            result.Warnings,
		CreatedAt:           result.CreatedAt,
	}
	body.Rubric.Reference = result.Rubric.Reference
	body.Rubric.Version = result.Rubric.Version
	body.Rubric.Digest = result.Rubric.Digest
	body.Coverage.Reached = result.CoverageReached
	body.Coverage.NotReached = result.CoverageNotReached
	if body.Coverage.Reached == nil {
		body.Coverage.Reached = []string{}
	}
	if body.Coverage.NotReached == nil {
		body.Coverage.NotReached = []string{}
	}
	if len(result.CoverageItems) > 0 {
		items := make([]struct {
			CompetencyID string                                              `json:"competency_id"`
			Explanation  *string                                             `json:"explanation,omitempty"`
			Reason       *prepeetapi.EvaluationResultViewCoverageItemsReason `json:"reason,omitempty"`
			Status       prepeetapi.EvaluationResultViewCoverageItemsStatus  `json:"status"`
		}, 0, len(result.CoverageItems))
		for _, item := range result.CoverageItems {
			encoded := struct {
				CompetencyID string                                              `json:"competency_id"`
				Explanation  *string                                             `json:"explanation,omitempty"`
				Reason       *prepeetapi.EvaluationResultViewCoverageItemsReason `json:"reason,omitempty"`
				Status       prepeetapi.EvaluationResultViewCoverageItemsStatus  `json:"status"`
			}{
				CompetencyID: item.CompetencyID,
				Status:       prepeetapi.EvaluationResultViewCoverageItemsStatus(item.Status),
			}
			// The reason and the sentence travel together, so a surface
			// cannot render one without the other and end up back at a bare
			// list of names.
			if item.Reason != "" {
				reason := prepeetapi.EvaluationResultViewCoverageItemsReason(item.Reason)
				encoded.Reason = &reason
				explanation := item.Explanation
				encoded.Explanation = &explanation
			}
			items = append(items, encoded)
		}
		body.Coverage.Items = &items
	}
	if body.Warnings == nil {
		body.Warnings = []string{}
	}
	body.Evidence = make([]prepeetapi.EvidenceSpanView, 0, len(result.Evidence))
	for _, span := range result.Evidence {
		body.Evidence = append(body.Evidence, prepeetapi.EvidenceSpanView{
			ID: span.ID, CompetencyID: span.CompetencyID,
			Kind:  prepeetapi.EvidenceSpanViewKind(span.Kind),
			Quote: span.Quote, SegmentSequence: span.SegmentSequence,
			StartMs: span.StartMs, EndMs: span.EndMs,
		})
	}
	body.Contradictions = make([]prepeetapi.ContradictionView, 0, len(result.Contradictions))
	for _, pair := range result.Contradictions {
		encoded := prepeetapi.ContradictionView{Topic: pair.Topic}
		if encoded.Topic == nil {
			encoded.Topic = []string{}
		}
		encoded.SideA = prepeetapi.ContradictionSideView{
			SegmentSequence: pair.SideA.SegmentSequence, Quote: pair.SideA.Quote,
			StartMs: pair.SideA.StartMs, EndMs: pair.SideA.EndMs,
		}
		encoded.SideB = prepeetapi.ContradictionSideView{
			SegmentSequence: pair.SideB.SegmentSequence, Quote: pair.SideB.Quote,
			StartMs: pair.SideB.StartMs, EndMs: pair.SideB.EndMs,
		}
		body.Contradictions = append(body.Contradictions, encoded)
	}
	// The framing ships from the server so no consumer can drop or reword
	// it: unverified does not mean untrue, and a contradiction is a
	// question, not a conclusion.
	body.Framing.Unverified = FramingUnverified
	body.Framing.Contradictions = FramingContradictions
	body.Framing.Confidence = FramingConfidence
	body.Omissions = make([]struct {
		Note      string `json:"note"`
		Reason    string `json:"reason"`
		Retryable bool   `json:"retryable"`
		Stage     string `json:"stage"`
	}, 0, len(result.Omissions))
	for _, omission := range result.Omissions {
		body.Omissions = append(body.Omissions, struct {
			Note      string `json:"note"`
			Reason    string `json:"reason"`
			Retryable bool   `json:"retryable"`
			Stage     string `json:"stage"`
		}{
			Note: omissionNote(omission), Reason: omission.Reason,
			Retryable: omission.Retryable, Stage: omission.Stage,
		})
	}
	body.Delivery.Status = prepeetapi.EvaluationResultViewDeliveryStatus(result.Delivery.Status)
	if body.Delivery.Status == "" {
		body.Delivery.Status = "pending"
	}
	body.Delivery.Warnings = result.Delivery.Warnings
	if body.Delivery.Warnings == nil {
		body.Delivery.Warnings = []string{}
	}
	body.Delivery.Note = result.Delivery.Note
	if body.Delivery.Status == "not_assessable" {
		body.Delivery.Note = FramingDeliveryNotAssessable
	}
	for _, competency := range result.Competencies {
		encoded := prepeetapi.CompetencyResultView{
			CompetencyID:  competency.CompetencyID,
			Status:        prepeetapi.CompetencyResultViewStatus(competency.Status),
			Confidence:    prepeetapi.CompetencyResultViewConfidence(competency.Confidence),
			EvidenceIds:   competency.EvidenceIDs,
			EvidenceCount: competency.EvidenceCount,
			Supporting:    competency.Supporting,
			Contradictory: competency.Contradictory,
			Unverified:    competency.Unverified,
			Gaps:          competency.Gaps,
			ReasonCodes:   competency.ReasonCodes,
		}
		if encoded.ReasonCodes == nil {
			encoded.ReasonCodes = []string{}
		}
		if encoded.EvidenceIds == nil {
			encoded.EvidenceIds = []string{}
		}
		if competency.Band != "" {
			band := competency.Band
			encoded.Band = &band
		}
		if competency.BandSource != "" {
			source := competency.BandSource
			encoded.BandSource = &source
		}
		if competency.BandBasis != "" {
			basis := competency.BandBasis
			encoded.BandBasis = &basis
		}
		if len(competency.UnresolvedQuestions) > 0 {
			questions := competency.UnresolvedQuestions
			encoded.UnresolvedQuestions = &questions
		}
		if findings := criterionFindings(competency.Criteria); findings != nil {
			encoded.Criteria = findings
		}
		body.Competencies = append(body.Competencies, encoded)
	}
	return prepeetapi.GetResults200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetResults200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetDeliveryBaseline answers the caller's personal delivery ranges.
func (i *interviews) GetDeliveryBaseline(ctx context.Context, _ prepeetapi.GetDeliveryBaselineRequestObject) (prepeetapi.GetDeliveryBaselineResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}
	baseline, err := i.flows.DeliveryBaseline(ctx, principal.UserID)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	ranges := map[string]struct {
		High float32 `json:"high"`
		Low  float32 `json:"low"`
	}{}
	for metric, span := range baseline.Ranges {
		ranges[metric] = struct {
			High float32 `json:"high"`
			Low  float32 `json:"low"`
		}{High: float32(span[1]), Low: float32(span[0])}
	}
	return prepeetapi.GetDeliveryBaseline200JSONResponse{
		Body: prepeetapi.DeliveryBaseline{
			BaselineVersion: baseline.BaselineVersion, SessionsMeasured: baseline.SessionsMeasured,
			MinimumSessions: baseline.MinimumSessions, Ready: baseline.Ready,
			Ranges: ranges, Note: baseline.Note,
		},
		Headers: prepeetapi.GetDeliveryBaseline200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetDelivery answers the stored delivery analysis.
func (i *interviews) GetDelivery(ctx context.Context, request prepeetapi.GetDeliveryRequestObject) (prepeetapi.GetDeliveryResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}
	delivery, err := i.flows.Delivery(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	sessionID, err := uuid.Parse(delivery.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the delivery's session id is not a uuid: %w", err)
	}
	var analysis map[string]any
	if len(delivery.Analysis) > 0 {
		if err := json.Unmarshal(delivery.Analysis, &analysis); err != nil {
			return nil, fmt.Errorf("api: the stored analysis is not an object: %w", err)
		}
	}
	if analysis == nil {
		analysis = map[string]any{}
	}
	warnings := delivery.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	note := ""
	if delivery.Status == "not_assessable" {
		note = FramingDeliveryNotAssessable
	}
	return prepeetapi.GetDelivery200JSONResponse{
		Body: prepeetapi.DeliveryView{
			SessionID: sessionID, Status: prepeetapi.DeliveryViewStatus(delivery.Status),
			Warnings: warnings, Note: note,
			CalculationVersion: delivery.CalculationVersion, PolicyVersion: delivery.PolicyVersion,
			Analysis: analysis, CreatedAt: delivery.CreatedAt,
			InsightFeedback: insightVerdicts(delivery.Feedback),
		},
		Headers: prepeetapi.GetDelivery200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// insightVerdicts maps the port's verdicts onto the contract's.
//
// A nil slice rather than an empty one would serialise as null, and a screen
// reading null where it expects a list is a screen that crashes on the
// candidate who has never pressed anything, which is most of them.
func insightVerdicts(given []InsightVerdictView) *[]prepeetapi.InsightVerdict {
	verdicts := make([]prepeetapi.InsightVerdict, 0, len(given))
	for _, verdict := range given {
		mapped := prepeetapi.InsightVerdict{
			InsightKind: prepeetapi.InsightVerdictInsightKind(verdict.Kind),
			InsightKey:  verdict.Key,
			Helpful:     verdict.Helpful,
		}
		if verdict.Dimension != "" {
			dimension := verdict.Dimension
			mapped.Dimension = &dimension
		}
		verdicts = append(verdicts, mapped)
	}
	return &verdicts
}

// RecordInsightFeedback stores one verdict about one generated insight.
//
// 204 and nothing back, because nothing changed: the verdict is a report
// about the coaching, not a way to edit it, and returning the coaching again
// would suggest otherwise.
func (i *interviews) RecordInsightFeedback(ctx context.Context, request prepeetapi.RecordInsightFeedbackRequestObject) (prepeetapi.RecordInsightFeedbackResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}
	if request.Body == nil {
		return i.authentication.failed(ctx, ErrFeedbackMissingBody), nil
	}

	dimension := ""
	if request.Body.Dimension != nil {
		dimension = *request.Body.Dimension
	}
	err := i.flows.RecordInsightFeedback(ctx, principal.UserID, request.SessionID.String(),
		InsightFeedbackInput{
			Kind:      string(request.Body.InsightKind),
			Key:       request.Body.InsightKey,
			Dimension: dimension,
			Helpful:   request.Body.Helpful,
		})
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.RecordInsightFeedback204Response{
		Headers: prepeetapi.RecordInsightFeedback204ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetReview answers the derived coaching review.
func (i *interviews) GetReview(ctx context.Context, request prepeetapi.GetReviewRequestObject) (prepeetapi.GetReviewResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}

	review, err := i.flows.Review(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	sessionID, err := uuid.Parse(review.SessionID)
	if err != nil {
		return nil, fmt.Errorf("api: the review's session id is not a uuid: %w", err)
	}

	body := prepeetapi.ReviewView{
		SessionID:         sessionID,
		CoachingVersion:   review.CoachingVersion,
		CoachingAvailable: review.CoachingAvailable,
		Answers:           make([]prepeetapi.AnswerCoachingView, 0, len(review.Answers)),
	}
	if review.Note != "" {
		note := review.Note
		body.Note = &note
	}
	points := func(from []CoachingPointView) []prepeetapi.CoachingPointView {
		out := make([]prepeetapi.CoachingPointView, 0, len(from))
		for _, point := range from {
			out = append(out, prepeetapi.CoachingPointView{Statement: point.Statement, Quote: point.Quote})
		}
		return out
	}
	for _, answer := range review.Answers {
		source := answer.RewriteSource
		if source == "" {
			// An adapter that predates the field arranged nothing by model.
			source = "floor"
		}
		encoded := prepeetapi.AnswerCoachingView{
			Sequence:      answer.Sequence,
			Strengths:     points(answer.Strengths),
			Gaps:          points(answer.Gaps),
			RewriteSource: prepeetapi.AnswerCoachingViewRewriteSource(source),
		}
		for _, part := range answer.Rewrite {
			encoded.Rewrite = append(encoded.Rewrite, struct {
				Kind prepeetapi.AnswerCoachingViewRewriteKind `json:"kind"`
				Text string                                   `json:"text"`
			}{Kind: prepeetapi.AnswerCoachingViewRewriteKind(part.Kind), Text: part.Text})
		}
		if encoded.Rewrite == nil {
			encoded.Rewrite = []struct {
				Kind prepeetapi.AnswerCoachingViewRewriteKind `json:"kind"`
				Text string                                   `json:"text"`
			}{}
		}
		body.Answers = append(body.Answers, encoded)
	}
	return prepeetapi.GetReview200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetReview200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// GetRequirementOutcomes answers what a practice session showed about the
// personal requirements it pinned.
func (i *interviews) GetRequirementOutcomes(ctx context.Context, request prepeetapi.GetRequirementOutcomesRequestObject) (prepeetapi.GetRequirementOutcomesResponseObject, error) {
	principal, refused := i.authentication.signedIn(ctx)
	if refused != nil {
		return *refused, nil
	}
	outcomes, err := i.flows.RequirementOutcomes(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.RequirementOutcomeList{
		Outcomes: make([]prepeetapi.SessionRequirementOutcome, 0, len(outcomes)),
	}
	for _, outcome := range outcomes {
		id, err := uuid.Parse(outcome.RequirementID)
		if err != nil {
			return nil, err
		}
		encoded := prepeetapi.SessionRequirementOutcome{
			RequirementID: id, Version: outcome.Version, Intent: outcome.Intent,
			Judged:       outcome.Judged,
			Criteria:     make([]prepeetapi.RequirementCriterion, 0, len(outcome.Criteria)),
			Demonstrated: emptyIfNil(outcome.Demonstrated),
			Missing:      emptyIfNil(outcome.Missing),
			Evidence:     emptyIfNil(outcome.Evidence),
			NextActions:  emptyIfNil(outcome.NextActions),
		}
		for _, criterion := range outcome.Criteria {
			encoded.Criteria = append(encoded.Criteria, prepeetapi.RequirementCriterion{
				ID: criterion.ID, Statement: criterion.Statement, Observable: criterion.Observable,
			})
		}
		// Present only once judged, so an unjudged entry cannot render as
		// a result, and a reason only where the outcome needs one.
		if outcome.Judged && outcome.Outcome != "" {
			value := prepeetapi.SessionRequirementOutcomeOutcome(outcome.Outcome)
			encoded.Outcome = &value
		}
		if outcome.Reason != "" {
			reason := prepeetapi.SessionRequirementOutcomeReason(outcome.Reason)
			encoded.Reason = &reason
		}
		body.Outcomes = append(body.Outcomes, encoded)
	}
	return prepeetapi.GetRequirementOutcomes200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetRequirementOutcomes200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// emptyIfNil answers an empty list for a nil one, so the wire never says
// "absent" where it means "none".
func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func (f failure) VisitGetRequirementOutcomesResponse(w http.ResponseWriter) error { return f.write(w) }
