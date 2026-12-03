package api

// The candidate's private evidence bank at the HTTP boundary (PRO-05).
//
// Owner scoping is the absence of a parameter: the session decides whose
// bank, as it decides whose profile. An example is a note the candidate
// wrote, not a score, and nothing that evaluates reads one; a deletion
// therefore answers nothing, because nothing else changes.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	prepeetapi "github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
)

// EvidenceBank is what this package needs of the candidate's examples,
// declared here per ADR-0005 and wired in cmd.
type EvidenceBank interface {
	// Examples answers the owner's examples, most recently changed first.
	Examples(ctx context.Context, userID string) ([]EvidenceExampleView, error)
	// CreateExample stores a new example. A refusal arrives as an
	// EvidenceExampleRefused error carrying the reason.
	CreateExample(ctx context.Context, userID string, input EvidenceExampleInput) (EvidenceExampleView, error)
	// UpdateExample rewrites one; ErrEvidenceExampleMissing when it is not
	// the caller's.
	UpdateExample(ctx context.Context, userID, exampleID string, input EvidenceExampleInput) (EvidenceExampleView, error)
	// DeleteExample removes one; ErrEvidenceExampleMissing when it is not
	// the caller's.
	DeleteExample(ctx context.Context, userID, exampleID string) error
}

// EvidenceExampleInput is an example as the candidate wrote it.
type EvidenceExampleInput struct {
	Title      string
	Competency string
	Situation  string
	Task       string
	Action     string
	Result     string
}

// EvidenceExampleView is one stored example.
type EvidenceExampleView struct {
	ID string
	EvidenceExampleInput
	// Draft says a STAR part is still empty.
	Draft     bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ErrEvidenceExampleMissing says the example is not the caller's. Absence
// and "not yours" share one answer.
var ErrEvidenceExampleMissing = errors.New("api: no such example")

// ErrEvidenceExampleInvalid refuses an example that cannot be stored.
var ErrEvidenceExampleInvalid = errors.New("api: EXAMPLE_INVALID")

// evidenceRefusal carries the candidate context's own sentence.
type evidenceRefusal struct{ reason string }

func (e evidenceRefusal) Error() string {
	return fmt.Sprintf("%v: %s", ErrEvidenceExampleInvalid, e.reason)
}
func (e evidenceRefusal) Unwrap() error { return ErrEvidenceExampleInvalid }

// EvidenceExampleRefused builds a refusal carrying the reason a candidate
// should read.
func EvidenceExampleRefused(reason string) error { return evidenceRefusal{reason: reason} }

// evidenceBank handles the /me/evidence-bank operations.
type evidenceBank struct {
	authentication *authentication
	bank           EvidenceBank
}

func (e *evidenceBank) caller(ctx context.Context) (string, failure, bool) {
	presented := sessionTokenFromContext(ctx)
	if presented == "" {
		return "", e.authentication.rejectedSession(ctx), false
	}
	principal, err := e.authentication.identity.Lookup(ctx, presented)
	if err != nil {
		return "", e.authentication.failed(ctx, err), false
	}
	return principal.UserID, failure{}, true
}

// ListEvidenceExamples answers the caller's evidence bank.
func (e *evidenceBank) ListEvidenceExamples(ctx context.Context, _ prepeetapi.ListEvidenceExamplesRequestObject) (prepeetapi.ListEvidenceExamplesResponseObject, error) {
	userID, rejected, ok := e.caller(ctx)
	if !ok {
		return rejected, nil
	}
	examples, err := e.bank.Examples(ctx, userID)
	if err != nil {
		return e.authentication.failed(ctx, err), nil
	}
	body := prepeetapi.EvidenceExampleList{Examples: make([]prepeetapi.EvidenceExample, 0, len(examples))}
	for _, example := range examples {
		encoded, err := evidenceExampleBody(example)
		if err != nil {
			return nil, err
		}
		body.Examples = append(body.Examples, encoded)
	}
	return prepeetapi.ListEvidenceExamples200JSONResponse{
		Body:    body,
		Headers: prepeetapi.ListEvidenceExamples200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// CreateEvidenceExample writes a new example.
func (e *evidenceBank) CreateEvidenceExample(ctx context.Context, request prepeetapi.CreateEvidenceExampleRequestObject) (prepeetapi.CreateEvidenceExampleResponseObject, error) {
	userID, rejected, ok := e.caller(ctx)
	if !ok {
		return rejected, nil
	}
	if request.Body == nil {
		return e.authentication.failed(ctx, EvidenceExampleRefused("the request carried no example")), nil
	}
	created, err := e.bank.CreateExample(ctx, userID, evidenceInputOf(*request.Body))
	if err != nil {
		return e.authentication.failed(ctx, err), nil
	}
	encoded, err := evidenceExampleBody(created)
	if err != nil {
		return nil, err
	}
	return prepeetapi.CreateEvidenceExample201JSONResponse{
		Body:    encoded,
		Headers: prepeetapi.CreateEvidenceExample201ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// UpdateEvidenceExample rewrites one of the caller's examples.
func (e *evidenceBank) UpdateEvidenceExample(ctx context.Context, request prepeetapi.UpdateEvidenceExampleRequestObject) (prepeetapi.UpdateEvidenceExampleResponseObject, error) {
	userID, rejected, ok := e.caller(ctx)
	if !ok {
		return rejected, nil
	}
	if request.Body == nil {
		return e.authentication.failed(ctx, EvidenceExampleRefused("the request carried no example")), nil
	}
	updated, err := e.bank.UpdateExample(ctx, userID, request.ExampleID.String(), evidenceInputOf(*request.Body))
	if err != nil {
		return e.authentication.failed(ctx, err), nil
	}
	encoded, err := evidenceExampleBody(updated)
	if err != nil {
		return nil, err
	}
	return prepeetapi.UpdateEvidenceExample200JSONResponse{
		Body:    encoded,
		Headers: prepeetapi.UpdateEvidenceExample200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

// DeleteEvidenceExample removes one of the caller's examples.
func (e *evidenceBank) DeleteEvidenceExample(ctx context.Context, request prepeetapi.DeleteEvidenceExampleRequestObject) (prepeetapi.DeleteEvidenceExampleResponseObject, error) {
	userID, rejected, ok := e.caller(ctx)
	if !ok {
		return rejected, nil
	}
	if err := e.bank.DeleteExample(ctx, userID, request.ExampleID.String()); err != nil {
		return e.authentication.failed(ctx, err), nil
	}
	return prepeetapi.DeleteEvidenceExample204Response{
		Headers: prepeetapi.DeleteEvidenceExample204ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func evidenceInputOf(body prepeetapi.EvidenceExampleInput) EvidenceExampleInput {
	input := EvidenceExampleInput{Title: body.Title}
	for field, value := range map[*string]*string{
		&input.Competency: body.Competency, &input.Situation: body.Situation,
		&input.Task: body.Task, &input.Action: body.Action, &input.Result: body.Result,
	} {
		if value != nil {
			*field = *value
		}
	}
	return input
}

// evidenceExampleBody encodes one example. An unfiled example carries no
// competency rather than an empty one.
func evidenceExampleBody(example EvidenceExampleView) (prepeetapi.EvidenceExample, error) {
	id, err := uuid.Parse(example.ID)
	if err != nil {
		return prepeetapi.EvidenceExample{}, err
	}
	body := prepeetapi.EvidenceExample{
		ID: id, Title: example.Title,
		Situation: example.Situation, Task: example.Task, Action: example.Action, Result: example.Result,
		Draft: example.Draft, CreatedAt: example.CreatedAt, UpdatedAt: example.UpdatedAt,
	}
	if example.Competency != "" {
		competency := example.Competency
		body.Competency = &competency
	}
	return body, nil
}

var (
	_ prepeetapi.ListEvidenceExamplesResponseObject  = failure{}
	_ prepeetapi.CreateEvidenceExampleResponseObject = failure{}
	_ prepeetapi.UpdateEvidenceExampleResponseObject = failure{}
	_ prepeetapi.DeleteEvidenceExampleResponseObject = failure{}
)

func (f failure) VisitListEvidenceExamplesResponse(w http.ResponseWriter) error  { return f.write(w) }
func (f failure) VisitCreateEvidenceExampleResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitUpdateEvidenceExampleResponse(w http.ResponseWriter) error { return f.write(w) }
func (f failure) VisitDeleteEvidenceExampleResponse(w http.ResponseWriter) error { return f.write(w) }
