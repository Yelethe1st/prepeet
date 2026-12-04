package api

// The optional improvement consent at the HTTP boundary (SEC-04).
//
// The prepare screen asks whether a practice session may be used to improve
// Prepeet and promises the answer can be changed later. These are the two
// halves of keeping that promise: seeing what was agreed, and withdrawing
// it, with the withdrawal saying in words what it stopped and what it kept.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// ImprovementConsents is what this package needs of the consent record,
// declared here per ADR-0005 and wired in cmd.
type ImprovementConsents interface {
	// ImprovementConsents answers the caller's consents, most recently
	// decided first.
	ImprovementConsents(ctx context.Context, userID string) ([]ImprovementConsentView, error)
	// WithdrawImprovementConsent withdraws one; ErrImprovementConsentMissing
	// when none is standing for that session, or it is somebody else's.
	WithdrawImprovementConsent(ctx context.Context, userID, sessionID string) (ImprovementConsentView, error)
}

// ImprovementConsentView is one session's standing.
type ImprovementConsentView struct {
	SessionID      string
	Permitted      bool
	ConsentVersion string
	GivenAt        *time.Time
	WithdrawnAt    *time.Time
}

// ErrImprovementConsentMissing is a withdrawal with nothing to withdraw.
// Absence and "not yours" share one answer.
var ErrImprovementConsentMissing = errors.New("api: no improvement consent standing for that session")

// What a withdrawal stopped and what it kept, said to the candidate.
//
// True today in the strongest sense: nothing yet uses a practice session to
// improve Prepeet, so nothing had begun that could not be stopped. Any use
// that arrives must ask the consent record first, which answers no from the
// moment this returns. The session itself is theirs and is untouched, and the
// record of the decision is kept because it is the evidence of what they
// agreed to and when.
const (
	withdrawalStopped = "This session will not be used to improve Prepeet from now on. " +
		"Nothing had used it yet, so there is nothing to undo."
	withdrawalRetained = "The session itself is unchanged: your transcript, results and " +
		"recording are still yours to review or delete. We keep a record that you gave " +
		"this consent and then withdrew it, with the dates, because that record is the " +
		"evidence of what you agreed to. It is kept even if you delete the session."
)

// improvementConsents handles the /me/improvement-consents operations.
type improvementConsents struct {
	authentication *authentication
	consents       ImprovementConsents
}

func (i *improvementConsents) caller(ctx context.Context) (string, failure, bool) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return "", i.authentication.rejectedSession(ctx), false
	}
	principal, err := i.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return "", i.authentication.failed(ctx, err), false
	}
	return principal.UserID, failure{}, true
}

// ListImprovementConsents answers the caller's improvement consents.
func (i *improvementConsents) ListImprovementConsents(ctx context.Context, _ prepeetapi.ListImprovementConsentsRequestObject) (prepeetapi.ListImprovementConsentsResponseObject, error) {
	userID, rejected, ok := i.caller(ctx)
	if !ok {
		return rejected, nil
	}
	consents, err := i.consents.ImprovementConsents(ctx, userID)
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.ImprovementConsentList{Consents: make([]prepeetapi.ImprovementConsent, 0, len(consents))}
	for _, consent := range consents {
		encoded, err := improvementConsentBody(consent)
		if err != nil {
			return nil, err
		}
		body.Consents = append(body.Consents, encoded)
	}
	return prepeetapi.ListImprovementConsents200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ListImprovementConsents200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// WithdrawImprovementConsent withdraws the caller's consent for one session.
func (i *improvementConsents) WithdrawImprovementConsent(ctx context.Context, request prepeetapi.WithdrawImprovementConsentRequestObject) (prepeetapi.WithdrawImprovementConsentResponseObject, error) {
	userID, rejected, ok := i.caller(ctx)
	if !ok {
		return rejected, nil
	}
	withdrawn, err := i.consents.WithdrawImprovementConsent(ctx, userID, request.SessionID.String())
	if err != nil {
		return i.authentication.failed(ctx, err), nil
	}
	encoded, err := improvementConsentBody(withdrawn)
	if err != nil {
		return nil, err
	}
	return prepeetapi.WithdrawImprovementConsent200JSONResponse{
		Body: prepeetapi.ImprovementWithdrawal{
			Consent: encoded, Stopped: withdrawalStopped, Retained: withdrawalRetained,
		},
		Headers: prepeetapi.WithdrawImprovementConsent200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func improvementConsentBody(view ImprovementConsentView) (prepeetapi.ImprovementConsent, error) {
	sessionID, err := uuid.Parse(view.SessionID)
	if err != nil {
		return prepeetapi.ImprovementConsent{}, err
	}
	return prepeetapi.ImprovementConsent{
		SessionID: sessionID, Permitted: view.Permitted, ConsentVersion: view.ConsentVersion,
		GivenAt: view.GivenAt, WithdrawnAt: view.WithdrawnAt,
	}, nil
}

func (f failure) VisitListImprovementConsentsResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f failure) VisitWithdrawImprovementConsentResponse(w http.ResponseWriter) error {
	return f.write(w)
}
