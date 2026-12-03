package api

// The candidate's own confidence, before and after a practice session
// (PRG-06's eighth box).
//
// The product's rule is that confidence is collected only as an optional
// self-rating and never inferred from delivery or media. This surface is
// that collection and nothing more: a one-to-five answer for each phase,
// read back as the candidate gave it. It shares no shape with an evaluated
// reading, so it cannot be rendered as one.

import (
	"context"
	"errors"
	"net/http"
	"time"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// ConfidenceView is a session's two self-ratings, either absent when the
// candidate did not answer.
type ConfidenceView struct {
	Before *SelfRatingView
	After  *SelfRatingView
}

// SelfRatingView is one answer, as given.
type SelfRatingView struct {
	Rating     int
	ReportedAt time.Time
}

// ErrConfidenceInvalid refuses a rating off the one-to-five scale, a phase
// that is neither before nor after, or a request with no rating at all.
var ErrConfidenceInvalid = errors.New("api: a confidence rating is one to five, before or after")

// GetSessionConfidence answers the caller's own ratings for one of their
// practice sessions.
func (i *interviews) GetSessionConfidence(ctx context.Context, request prepeetapi.GetSessionConfidenceRequestObject) (prepeetapi.GetSessionConfidenceResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	confidence, err := i.flows.Confidence(ctx, principal.UserID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.GetSessionConfidence200JSONResponse{
		Body:    confidenceBody(confidence),
		Headers: prepeetapi.GetSessionConfidence200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// RateSessionConfidence records or corrects the caller's rating for one
// phase.
//
// The scale and the phase are checked here, before the store, so an
// out-of-range answer is a validation failure with the rule in it rather
// than a constraint error from the database.
func (i *interviews) RateSessionConfidence(ctx context.Context, request prepeetapi.RateSessionConfidenceRequestObject) (prepeetapi.RateSessionConfidenceResponseObject, error) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return i.authentication.rejectedSession(ctx), nil
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	phase := string(request.Phase)
	if request.Body == nil || request.Body.Rating < 1 || request.Body.Rating > 5 ||
		(phase != "before" && phase != "after") {
		return i.authentication.failed(ctx, ErrConfidenceInvalid), nil
	}
	confidence, err := i.flows.RecordConfidence(ctx, principal.UserID, request.SessionID.String(),
		phase, request.Body.Rating)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	return prepeetapi.RateSessionConfidence200JSONResponse{
		Body:    confidenceBody(confidence),
		Headers: prepeetapi.RateSessionConfidence200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// confidenceBody encodes the two ratings, leaving an unanswered phase out
// rather than sending it as a zero.
func confidenceBody(confidence ConfidenceView) prepeetapi.SessionConfidence {
	var body prepeetapi.SessionConfidence
	if confidence.Before != nil {
		body.Before = &prepeetapi.SelfRating{Rating: confidence.Before.Rating, ReportedAt: confidence.Before.ReportedAt}
	}
	if confidence.After != nil {
		body.After = &prepeetapi.SelfRating{Rating: confidence.After.Rating, ReportedAt: confidence.After.ReportedAt}
	}
	return body
}

var (
	_ prepeetapi.GetSessionConfidenceResponseObject  = failure{}
	_ prepeetapi.RateSessionConfidenceResponseObject = failure{}
)

func (f failure) VisitGetSessionConfidenceResponse(w http.ResponseWriter) error {
	return f.write(w)
}

func (f failure) VisitRateSessionConfidenceResponse(w http.ResponseWriter) error {
	return f.write(w)
}
