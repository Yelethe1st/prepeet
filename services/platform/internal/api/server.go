package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Yelethe1st/prepeet/packages/generated/go/prepeetapi"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
	"github.com/Yelethe1st/prepeet/services/platform/platform/health"
	"github.com/Yelethe1st/prepeet/services/platform/platform/httpserver"
)

// basePath is where the contract says this API lives.
//
// Taken from the contract's servers block rather than chosen here. ADR-0004
// puts the version in the path because a new version is a project rather than a
// release, and two places deciding the prefix is how they come to disagree.
const basePath = "/api/v1"

// ServerConfig is what the API layer needs to serve.
type ServerConfig struct {
	Identity Identity
	// Candidates serves the profile operations; owner-scoped by construction,
	// since the port takes only the session's own user.
	Candidates CandidateProfiles
	// Documents serves the CV flows, owner-scoped the same way.
	Documents CandidateDocuments
	// Catalog serves the interview catalogue from the artifact registry.
	Catalog Catalog
	// Interviews serves session creation from a validated selection.
	Interviews Interviews
	// Members serves workspace member administration.
	Members TenantMembers
	// Billing serves the usage and quota reads.
	Billing TenantBilling
	// Progression serves the candidate's own competency history.
	Progression Progression
	// Goals serves the candidate's own targets and their standing.
	Goals Goals
	// PersonalRequirements serves what the candidate wants a practice
	// session to look for, and the criteria that resolved to.
	PersonalRequirements PersonalRequirements
	// EvidenceBank serves the candidate's private written-up examples.
	EvidenceBank EvidenceBank
	// ImprovementConsents serves the optional improvement consent and its
	// withdrawal (SEC-04).
	ImprovementConsents ImprovementConsents
	// SensitiveReads records access to restricted content, for the operations
	// the contract declares auditable.
	SensitiveReads SensitiveReadAuditor
	// Settings serves the workspace configuration, read only.
	Settings TenantConfiguration
	// Recruiting serves SCR-01's campaign surface.
	Recruiting Recruiting
	// Invitations serves SCR-04's invitation surface.
	Invitations Invitations
	// ScreeningInvitations serves SCR-05's candidate-facing acceptance surface.
	ScreeningInvitations ScreeningInvitations
	// DataRequests serves SEC-07: a person's requests about their own data.
	DataRequests DataRequests
	// CandidateAccommodations serves SCR-06's candidate request and list.
	CandidateAccommodations CandidateAccommodations
	// RecruiterAccommodations serves SCR-06's recruiter decision.
	RecruiterAccommodations RecruiterAccommodations
	// Requirements serves SCR-03's job-context capture and requirement review.
	Requirements Requirements
	// ReInvitations serves SCR-08's re-invitation authorization.
	ReInvitations ReInvitations
	// Roster serves REV-01's candidate roster, composed in cmd from the
	// invitations, the interviews and the evaluation standing.
	Roster RosterReads
	// Equivalence answers whether a campaign offered its candidates the same
	// interview (criterion 17). Composed in cmd because the report joins
	// interviews, their pinned plans and the content registry, and only cmd
	// may see all three.
	Equivalence EquivalenceReads
	// Plans is the workspace's interview plan library, composed in cmd
	// because the library, the registry and the context that judges plan
	// bodies meet there and nowhere else.
	Plans PlanLibraryReads
	// Reviews serves REV-02's evidence-first review, composed in cmd from
	// interview, evaluation and recruiting.
	Reviews ScreeningReviews
	// Decisions serves REV-03's named human decisions.
	Decisions ReviewDecisions
	// Appeals serves REV-06's re-review workflow.
	Appeals     Appeals
	Environment config.Environment
	// Profile is what this deployment offers (ADR-0025). Unset behaves as
	// screening, so every existing caller is unchanged.
	Profile config.Profile
	// WebOrigin is the scheme and host this deployment's application is served
	// from, such as https://app.prepeet.com.
	//
	// Unsafe requests naming a different origin are refused. Empty disables the
	// check, which is a stated gap rather than a default: a deployment that has
	// not said what it serves cannot decide this, and guessing would refuse its
	// own traffic.
	WebOrigin string
	// AgentToken authenticates the voice agent's internal writes. Empty
	// disables the internal operations: they answer 401 to everything.
	AgentToken string
	// AttemptsPerAddress and AttemptsPerNetwork count authentication
	// attempts (SEC-10). Nil allows everything, which is a local run and
	// never a deployment.
	AttemptsPerAddress Limiter
	AttemptsPerNetwork Limiter
	// TrustProxyHeaders says the deployment sits behind a proxy whose
	// X-Forwarded-For may be believed. False means the transport's own
	// remote address is used, which nobody can forge.
	TrustProxyHeaders bool
	// Health is consulted by the readiness probe. Optional: a nil registry
	// reports ready, which is correct for a process with no dependencies.
	Health *health.Registry
}

// NewServer builds the HTTP handler for the whole API.
//
// It returns an error rather than panicking on a missing dependency, so a
// wiring mistake is a startup failure with a message rather than a nil
// dereference on the first request that happens to need it.
func NewServer(cfg ServerConfig) (http.Handler, error) {
	if cfg.Identity == nil {
		return nil, errors.New("api: an Identity is required")
	}
	if cfg.Candidates == nil {
		return nil, errors.New("api: a CandidateProfiles is required")
	}
	if cfg.Documents == nil {
		return nil, errors.New("api: a CandidateDocuments is required")
	}
	if cfg.Catalog == nil {
		return nil, errors.New("api: a Catalog is required")
	}
	if cfg.Interviews == nil {
		return nil, errors.New("api: an Interviews is required")
	}
	if cfg.Members == nil {
		return nil, errors.New("api: a TenantMembers is required")
	}
	if cfg.Billing == nil {
		return nil, errors.New("api: a TenantBilling is required")
	}
	if cfg.Progression == nil {
		return nil, errors.New("api: a Progression is required")
	}
	if cfg.Goals == nil {
		return nil, errors.New("api: a Goals is required")
	}
	if cfg.PersonalRequirements == nil {
		return nil, errors.New("api: a PersonalRequirements is required")
	}
	if cfg.EvidenceBank == nil {
		return nil, errors.New("api: an EvidenceBank is required")
	}
	if cfg.ImprovementConsents == nil {
		return nil, errors.New("api: an ImprovementConsents is required")
	}
	if cfg.Settings == nil {
		return nil, errors.New("api: a TenantConfiguration is required")
	}
	if cfg.Recruiting == nil {
		return nil, errors.New("api: a Recruiting is required")
	}
	if cfg.Invitations == nil {
		return nil, errors.New("api: an Invitations is required")
	}
	if cfg.ScreeningInvitations == nil {
		return nil, errors.New("api: a ScreeningInvitations is required")
	}
	if cfg.DataRequests == nil {
		return nil, errors.New("api: a DataRequests is required")
	}
	if cfg.CandidateAccommodations == nil {
		return nil, errors.New("api: a CandidateAccommodations is required")
	}
	if cfg.RecruiterAccommodations == nil {
		return nil, errors.New("api: a RecruiterAccommodations is required")
	}
	if cfg.Requirements == nil {
		return nil, errors.New("api: a Requirements is required")
	}
	if cfg.ReInvitations == nil {
		return nil, errors.New("api: a ReInvitations is required")
	}

	handlers := &server{
		authentication: authentication{
			identity:    cfg.Identity,
			environment: cfg.Environment,
			limits: limits{
				perAddress: cfg.AttemptsPerAddress,
				perNetwork: cfg.AttemptsPerNetwork,
			},
		},
		health: cfg.Health,
	}
	handlers.profile = profile{
		authentication: &handlers.authentication,
		candidates:     cfg.Candidates,
	}
	handlers.documents = documents{
		authentication: &handlers.authentication,
		flows:          cfg.Documents,
	}
	handlers.catalog = catalog{
		authentication: &handlers.authentication,
		source:         cfg.Catalog,
	}
	handlers.interviews = interviews{
		agentToken:     cfg.AgentToken,
		authentication: &handlers.authentication,
		flows:          cfg.Interviews,
	}
	handlers.members = members{
		authentication: &handlers.authentication,
		flows:          cfg.Members,
	}
	handlers.billingHandlers = billingHandlers{
		authentication: &handlers.authentication,
		ledger:         cfg.Billing,
	}
	handlers.progression = progression{
		authentication: &handlers.authentication,
		history:        cfg.Progression,
	}
	handlers.goalHandlers = goals{
		authentication: &handlers.authentication,
		goals:          cfg.Goals,
	}
	handlers.personalRequirements = personalRequirements{
		authentication: &handlers.authentication,
		requirements:   cfg.PersonalRequirements,
	}
	handlers.evidenceBank = evidenceBank{
		authentication: &handlers.authentication,
		bank:           cfg.EvidenceBank,
	}
	handlers.improvementConsents = improvementConsents{
		authentication: &handlers.authentication,
		consents:       cfg.ImprovementConsents,
	}
	handlers.settingsHandlers = settingsHandlers{
		authentication: &handlers.authentication,
		settings:       cfg.Settings,
	}
	handlers.campaignHandlers = campaignHandlers{
		authentication: &handlers.authentication,
		campaigns:      cfg.Recruiting,
	}
	handlers.invitationHandlers = invitationHandlers{
		authentication:          &handlers.authentication,
		campaigns:               cfg.Recruiting,
		invitations:             cfg.Invitations,
		recruiterAccommodations: cfg.RecruiterAccommodations,
		requirements:            cfg.Requirements,
		reInvitations:           cfg.ReInvitations,
	}
	handlers.rosterHandlers = rosterHandlers{
		authentication: &handlers.authentication,
		campaigns:      cfg.Recruiting,
		roster:         cfg.Roster,
	}
	handlers.planHandlers = planHandlers{
		authentication: &handlers.authentication,
		plans:          cfg.Plans,
	}
	handlers.equivalenceHandlers = equivalenceHandlers{
		authentication: &handlers.authentication,
		campaigns:      cfg.Recruiting,
		equivalence:    cfg.Equivalence,
	}
	handlers.reviewHandlers = reviewHandlers{
		authentication: &handlers.authentication,
		campaigns:      cfg.Recruiting,
		reviews:        cfg.Reviews,
	}
	handlers.decisionHandlers = decisionHandlers{
		authentication: &handlers.authentication,
		campaigns:      cfg.Recruiting,
		decisions:      cfg.Decisions,
	}
	handlers.appealHandlers = appealHandlers{
		authentication: &handlers.authentication,
		campaigns:      cfg.Recruiting,
		appeals:        cfg.Appeals,
	}
	handlers.dataRequestHandlers = dataRequestHandlers{
		authentication: &handlers.authentication,
		requests:       cfg.DataRequests,
	}
	handlers.screeningHandlers = screeningHandlers{
		authentication: &handlers.authentication,
		invitations:    cfg.ScreeningInvitations,
		accommodations: cfg.CandidateAccommodations,
	}

	middlewares, err := contractMiddlewares(cfg, &handlers.authentication)
	if err != nil {
		return nil, err
	}

	strict := prepeetapi.NewStrictHandlerWithOptions(handlers, middlewares,
		prepeetapi.StrictHTTPServerOptions{
			// The generated defaults answer with http.Error, which is plain
			// text. That would make a malformed body the one failure in this
			// API a client cannot parse, and docs/contracts/public-api.md says
			// every failure uses one envelope.
			RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
				httpserver.WriteError(w, r, http.StatusBadRequest,
					string(prepeetapi.VALIDATIONFAILED),
					"The request body could not be read.", false)
			},
			ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
				// Reached when writing a response fails partway. The status is
				// already sent, so this is best effort, and the error's own
				// text is not echoed for the usual reason.
				httpserver.WriteError(w, r, http.StatusInternalServerError,
					string(prepeetapi.INTERNAL),
					"Something went wrong on our side. Please try again.", true)
			},
		})

	return httpserver.New(httpserver.Config{
		Health: cfg.Health,
		// Inside the correlation identifier, so a refused cross-origin write
		// answers with a request id somebody can quote. It ran outside it
		// first, and answered with an empty one.
		//
		// It sees the health endpoints too, which is harmless: probes are GETs
		// and the rule only looks at methods that change something.
		Middleware: []func(http.Handler) http.Handler{refuseCrossOrigin(cfg.WebOrigin)},
		Routes: func(mux *http.ServeMux) {
			prepeetapi.HandlerWithOptions(strict, prepeetapi.StdHTTPServerOptions{
				BaseRouter: mux,
				BaseURL:    basePath,
				ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
					httpserver.WriteError(w, r, http.StatusBadRequest,
						string(prepeetapi.VALIDATIONFAILED),
						"The request could not be read.", false)
				},
			})
		},
	}), nil
}

// carryCredentials moves the session and refresh cookies, and the capability
// the contract declares for this operation, into the context.
//
// A strict middleware rather than an ordinary one, because this is the layer
// that still has both the raw request and the handler's context. An ordinary
// middleware could read the cookies but would have to smuggle them through the
// request context anyway, and would run before the generated router had decided
// which operation this is. The capability needs exactly that decision: the
// router has matched an operation by then, and its identifier is what indexes
// the contract's declaration.
func carryCredentials(trustProxy bool, required map[string]string) prepeetapi.StrictMiddlewareFunc {
	return func(f prepeetapi.StrictHandlerFunc, operationID string) prepeetapi.StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			ctx = withCredentials(ctx, r, trustProxy)
			return f(withRequiredCapability(ctx, required[operationID]), w, r, request)
		}
	}
}

// server implements the whole generated interface.
//
// It is a thin composition of per-area handlers rather than one type with every
// method, so adding the session endpoints does not mean adding methods to the
// type that serves authentication.
type server struct {
	authentication
	profile
	documents
	catalog
	interviews
	members
	billingHandlers
	progression
	goalHandlers
	personalRequirements
	evidenceBank
	improvementConsents
	settingsHandlers
	campaignHandlers
	invitationHandlers
	rosterHandlers
	planHandlers
	equivalenceHandlers
	reviewHandlers
	decisionHandlers
	appealHandlers
	screeningHandlers
	dataRequestHandlers
	health *health.Registry
}

// The probes are declared in the contract as well as served unversioned by
// platform/httpserver, because a contract that omitted them would be describing
// a different service from the one that runs. The orchestrator uses the
// unversioned paths; these exist so the document is complete and so the
// generated client can reach them.
func (s *server) GetLiveness(_ context.Context, _ prepeetapi.GetLivenessRequestObject) (prepeetapi.GetLivenessResponseObject, error) {
	return prepeetapi.GetLiveness200JSONResponse{
		Body:    prepeetapi.Liveness{Status: prepeetapi.Alive},
		Headers: prepeetapi.GetLiveness200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

func (s *server) GetReadiness(ctx context.Context, _ prepeetapi.GetReadinessRequestObject) (prepeetapi.GetReadinessResponseObject, error) {
	registry := s.health
	if registry == nil {
		registry = health.NewRegistry()
	}

	report := registry.Check(ctx)
	checks := make([]prepeetapi.HealthCheck, 0, len(report.Checks))
	for _, check := range report.Checks {
		checks = append(checks, prepeetapi.HealthCheck{
			Name:   check.Name,
			Status: prepeetapi.HealthCheckStatus(check.Status),
		})
	}

	body := prepeetapi.Readiness{
		Status: prepeetapi.ReadinessStatus(report.Status),
		Checks: checks,
	}
	// A probe answer is never cacheable. A cached readiness would keep traffic
	// flowing to a process that has already failed, which is the one caching
	// mistake that turns a degradation into an outage.
	if report.Status != health.StatusReady {
		return prepeetapi.GetReadiness503JSONResponse{
			Body:    body,
			Headers: prepeetapi.GetReadiness503ResponseHeaders{CacheControl: NoStore},
		}, nil
	}
	return prepeetapi.GetReadiness200JSONResponse{
		Body:    body,
		Headers: prepeetapi.GetReadiness200ResponseHeaders{CacheControl: NoStore},
	}, nil
}

var _ prepeetapi.StrictServerInterface = (*server)(nil)

// refuseCrossOrigin turns away state-changing requests from another origin.
//
// The second control beside SameSite, which was the only one. SameSite is
// worth having and it lives entirely in the browser: it depends on that
// browser implementing it, and Lax deliberately lets a top-level navigation
// carry the cookie, which is the shape a form posting from another site takes.
// A campaign decision or a candidate invitation is worth more than one defence
// somebody else ships.
//
// Unsafe methods only. A read changes nothing, so refusing one buys no safety
// and costs every link somebody follows.
func refuseCrossOrigin(allowed string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if allowed == "" || !unsafeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			// A missing header is allowed, and the reason is a compatibility
			// policy rather than an oversight. Every non-browser caller omits
			// it, and so do some browsers on same-origin requests; refusing
			// would break those to close a hole that needs a browser to
			// exploit, and the browser cases that matter do send it.
			if origin := r.Header.Get("Origin"); origin != "" && origin != allowed {
				httpserver.WriteError(w, r, http.StatusForbidden,
					"CROSS_ORIGIN_REFUSED",
					"That request came from another site and was not carried out.", false)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// unsafeMethod reports whether a method may change something.
func unsafeMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// contractMiddlewares builds the strict middleware chain from the contract.
//
// Everything here reads the embedded document once at startup, and a document
// the server cannot read is a wiring failure worth refusing to start for: every
// authorization decision depends on it, and starting without it would mean
// serving with the doors open.
//
// Order matters and reads backwards. The generated router wraps in slice
// order, so the last entry is outermost and runs first:
//
//  1. carryCredentials puts the cookies, bearer and declared capability in the
//     context;
//  2. requireCaller refuses anyone the operation's declaration does not admit,
//     and resolves the session once (ADR-0028);
//  3. auditSensitiveReads, innermost, names who read, and so only ever sees
//     a caller that was resolved.
func contractMiddlewares(cfg ServerConfig, auth *authentication) ([]prepeetapi.StrictMiddlewareFunc, error) {
	required, err := requiredCapabilities()
	if err != nil {
		return nil, err
	}
	declarations, err := callerDeclarations()
	if err != nil {
		return nil, err
	}
	// ADR-0025. Read here, where the gate is built, so an untagged operation
	// stops the server; the session view reads the same surface through auth.
	employer, err := employerSurface()
	if err != nil {
		return nil, err
	}
	auth.operating, auth.employer = cfg.Profile, employer

	// Which reads are events. Refused at construction rather than at the first
	// read, for the same reason: a contract declaring an audit the deployment
	// cannot write is a promise nothing keeps.
	auditable, err := sensitiveOperations()
	if err != nil {
		return nil, err
	}
	if len(auditable) > 0 && cfg.SensitiveReads == nil {
		return nil, fmt.Errorf(
			"api: the contract declares %d sensitive read(s) and no SensitiveReadAuditor was given",
			len(auditable))
	}

	return []prepeetapi.StrictMiddlewareFunc{
		auditSensitiveReads(cfg.SensitiveReads, cfg.Identity, auditable, cfg.Environment),
		requireCaller(auth, declarations, cfg.AgentToken),
		carryCredentials(cfg.TrustProxyHeaders, required),
		// Last, so outermost: an employer operation under practice is not
		// found before anything authenticates it (ADR-0025).
		profileGate(cfg.Profile, employer, auth),
	}, nil
}
