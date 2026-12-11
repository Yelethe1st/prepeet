// Command api serves the public HTTP API to the browser.
//
// It is the only process the Next.js application talks to. The browser never
// reaches PostgreSQL, Temporal, object storage or the Python intelligence
// service directly, which is what keeps authorization decidable in one place.
//
// Implements part of PLT-01.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/api"
	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/catalog"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/internal/tenantadmin"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
	"github.com/Yelethe1st/prepeet/services/platform/platform/health"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
	"github.com/Yelethe1st/prepeet/services/platform/platform/oidc"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
	"github.com/Yelethe1st/prepeet/services/platform/platform/ratelimit"
	"github.com/Yelethe1st/prepeet/services/platform/platform/realtime"
	"github.com/Yelethe1st/prepeet/services/platform/platform/telemetry"
)

// shutdownGrace bounds how long a terminating process waits for in-flight
// requests. It is deliberately shorter than a typical orchestrator termination
// grace period so the process exits on its own terms rather than being killed.
const shutdownGrace = 20 * time.Second

func main() {
	// A plain logger covers the window before configuration is read, which is
	// the window a configuration failure lands in.
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg := loadConfiguration(log)
	log, shutdownTelemetry := startTelemetry(cfg)
	requireDatabaseURL(cfg, log)
	logRollout(cfg, log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool := openDatabase(ctx, cfg, log)
	defer pool.Close()
	checks := readiness(pool)
	uploads, grants := openMediaDependencies(ctx, cfg, log)

	handler, err := buildHandler(cfg, pool, uploads, grants, checks)
	if err != nil {
		// A wiring mistake is a startup failure rather than a nil dereference on
		// whichever request first needs the missing piece.
		log.Error("the API could not be built", slog.String("error", err.Error()))
		os.Exit(1)
	}

	serve(ctx, cfg, handler, shutdownTelemetry, log)
}

// The steps main takes, in its order (T-12). Each was a stretch of a 289-line
// main and is moved here unchanged; main now reads as the sequence of steps,
// and each step can be read on its own.

// loadConfiguration reads the environment, or exits: a process that starts
// with configuration it cannot use fails later and further from its cause.
func loadConfiguration(log *slog.Logger) config.Config {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		// Configuration failure is not recoverable and must not be retried. A
		// process that starts with configuration it cannot use fails later and
		// further from its cause.
		log.Error("configuration is not usable", slog.String("error", err.Error()))
		os.Exit(1)
	}

	return cfg
}

// startTelemetry answers the scrubbing, trace-correlated logger that every
// later line goes through, and the shutdown that flushes telemetry.
func startTelemetry(cfg config.Config) (*slog.Logger, telemetry.Shutdown) {
	telemetryConfig := telemetry.Config{
		ServiceName: "prepeet-api",
		Environment: string(cfg.Environment),
		Endpoint:    cfg.OTLPEndpoint,
		SampleRatio: cfg.TraceSampleRatio,
		// Json unless the deployment asked otherwise, so nothing a log store
		// parses changes because somebody wanted to read it on a laptop.
		LogFormat: telemetry.Format(cfg.LogFormat),
		LogColour: telemetry.Colour(cfg.LogColour),
	}

	// From here on every log line is scrubbed and carries its trace.
	log := telemetry.NewLogger(telemetryConfig, os.Stdout)
	// The default too, so a package-level slog call is scrubbed and carries
	// its trace like every other line. Without this the promise above held
	// only for lines written through log, and an adapter logging through
	// slog directly wrote unscrubbed text to stderr (T-05).
	slog.SetDefault(log)

	shutdownTelemetry, err := telemetry.Setup(context.Background(), telemetryConfig)
	if err != nil {
		// Telemetry that cannot start is a startup failure rather than a
		// degradation. A process running unobserved looks identical to a
		// healthy one until something goes wrong in it.
		log.Error("telemetry is not usable", slog.String("error", err.Error()))
		os.Exit(1)
	}

	return log, shutdownTelemetry
}

// requireDatabaseURL exits without a database to serve from.
func requireDatabaseURL(cfg config.Config, log *slog.Logger) {
	if cfg.DatabaseURL == "" {
		log.Error("PREPEET_DATABASE_URL is required: every request this process serves reads or writes it")
		os.Exit(1)
	}

}

// logRollout says which controller stage this process runs at.
func logRollout(cfg config.Config, log *slog.Logger) {
	// Said at startup because "which stage is this running at" is the first
	// question anybody asks about a controller incident, and reading it out of
	// the environment afterwards answers what the variable says now rather
	// than what the process started with.
	rollout := rolloutFrom(cfg.Controller)
	log.Info("controller rollout",
		slog.String("stage", string(rollout.Stage)),
		slog.String("version", rollout.Version),
		slog.Int("tenants", len(rollout.Tenants)),
		slog.Int("campaigns", len(rollout.Campaigns)),
		slog.Any("screening_gates_unmet", rollout.Screening.Missing()))

}

// openDatabase connects the pool, or exits.
func openDatabase(ctx context.Context, cfg config.Config, log *slog.Logger) *pgxpool.Pool {
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("the database is not reachable", slog.String("error", telemetry.Scrub(err.Error())))
		os.Exit(1)
	}
	return pool
}

// readiness answers the checks the readiness endpoint runs.
func readiness(pool *pgxpool.Pool) *health.Registry {
	checks := health.NewRegistry()
	// Readiness reports whether this process can serve traffic, so it checks the
	// dependency every request needs. The check returns a bare error rather than
	// a description: readiness output is public, and a message naming what failed
	// is an invitation to map the deployment.
	checks.Register("database", func(ctx context.Context) error {
		if err := pool.Ping(ctx); err != nil {
			return errors.New("unavailable")
		}
		return nil
	})

	return checks
}

// openMediaDependencies opens object storage and the room grant signer, or
// exits: both back surfaces a candidate would otherwise reach and find dead.
func openMediaDependencies(ctx context.Context, cfg config.Config, log *slog.Logger) (*objectstore.S3Store, *realtime.Grants) {
	// The document flows need object storage; without a bucket the API
	// refuses to start, because a candidate offered an upload button wired to
	// nothing would lose their file politely.
	if cfg.S3Bucket == "" {
		log.Error("PREPEET_S3_BUCKET is required: the document surface has nowhere to store")
		os.Exit(1)
	}
	uploads, err := objectstore.NewS3Store(ctx, objectstore.S3Config{
		Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
		AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey,
		UsePathStyle: cfg.S3UsePathStyle,
	})
	if err != nil {
		log.Error("object storage is not usable", slog.String("error", err.Error()))
		os.Exit(1)
	}
	// The room grant signer. Required for the same reason the bucket is: a
	// start button wired to a signer that cannot sign refuses politely at
	// the worst possible moment.
	grants, err := realtime.NewGrants(realtime.Config{
		URL: cfg.LiveKitURL, APIKey: cfg.LiveKitAPIKey, APISecret: cfg.LiveKitAPISecret,
	})
	if err != nil {
		log.Error("the realtime signer is not usable", slog.String("error", err.Error()))
		os.Exit(1)
	}

	return uploads, grants
}

// buildHandler wires every port to its adapter and builds the API.
func buildHandler(
	cfg config.Config, pool *pgxpool.Pool, uploads *objectstore.S3Store,
	grants *realtime.Grants, checks *health.Registry,
) (http.Handler, error) {
	candidateStore := candidate.NewStore(pool)
	candidates := candidateAdapter{
		service:   candidate.NewService(candidateStore),
		documents: candidate.NewDocuments(candidateStore, uploads, outbox.New(pool)),
	}

	// One identity service, shared by the two ports that need it: the one
	// that resolves a session and the one that records a read of restricted
	// content. Two constructions would be two services with two token flows,
	// which is not wrong so much as quietly wasteful and easy to let drift.
	identityService := identity.NewService(identity.NewRepository(pool), time.Now).
		WithTokenFlows(identity.TokenFlows{
			Mailer: queueMailer{queue: notification.NewQueue(pool)},
			// One email per address per flow per minute. The Postgres
			// counter, so every task shares the count and the cooldown a
			// person sees is the cooldown that holds.
			Resend:  ratelimit.NewPostgres(pool, ratelimit.Rule{Limit: 1, Window: time.Minute}, time.Now),
			BaseURL: cfg.WebBaseURL,
		}).
		// The storage is wired whether or not a provider is configured, so
		// adding one is a client and a map entry rather than a change here.
		// With none configured the endpoints still answer: the list is
		// empty and the sign-in screen shows email and password alone,
		// which is what a deployment without OAuth should look like.
		WithOAuth(identity.NewRepository(pool), oauthProviders(cfg)).
		// Who may reach which campaign lives in recruiting, and who is acting
		// lives in identity. This is the one place that may see both, so the
		// policy gets its scopes without either context reading the other's
		// tables (ADR-0005).
		WithScopes(campaignScopes{campaigns: recruiting.NewStore(pool)})

	invitations := newInvitationsAdapter(
		recruiting.NewStore(pool), notification.NewQueue(pool),
		tenantadmin.NewSettingsStore(pool),
		catalog.NewService(wiring.NewRegistry(content.NewStore(pool))),
		cfg.WebBaseURL)
	screening := newScreeningAdapter(
		recruiting.NewStore(pool), identityService,
		tenantadmin.NewSettingsStore(pool),
		catalog.NewService(wiring.NewRegistry(content.NewStore(pool))),
		interview.NewStore(pool), evaluation.NewStore(pool), content.NewStore(pool))
	// Set rather than passed: the constructor is already at its parameter
	// limit (ADR-0027), and the zero value is screening.
	screening.profile = cfg.Profile

	return api.NewServer(api.ServerConfig{
		Identity: identityAdapter{
			service: identityService,
			// Five minutes: long enough that the sign-in screen never waits on
			// a provider, short enough that an outage stops being offered
			// within one. A provider's availability is not a per-request fact.
			health:  oidc.NewHealth(5 * time.Minute),
			clients: oauthClients(cfg),
		},
		Candidates:  candidates,
		Documents:   candidates,
		Catalog:     newCatalogAdapter(content.NewStore(pool)),
		Members:     membersAdapter{members: identity.NewMembers(identity.NewRepository(pool))},
		Billing:     billingAdapter{ledger: billing.NewLedger(pool)},
		Progression: newProgressionAdapter(progression.NewStore(pool)),
		// Goals see two contexts: progression owns them, and evaluation
		// owns the delivery history a drill's goal is tracked from.
		Goals: goalsAdapter{history: progression.NewStore(pool), delivery: evaluation.NewStore(pool)},
		PersonalRequirements: personalRequirementsAdapter{
			history:   progression.NewStore(pool),
			sessions:  interview.NewStore(pool),
			catalogue: catalog.NewService(wiring.NewRegistry(content.NewStore(pool))),
			now:       time.Now,
		},
		// PRO-05: the person's own written-up examples, beside the profile
		// they belong to.
		EvidenceBank:            evidenceBankAdapter{store: candidateStore},
		ImprovementConsents:     improvementConsentAdapter{store: candidateStore},
		SensitiveReads:          identityAdapter{service: identityService},
		Settings:                settingsAdapter{settings: tenantadmin.NewSettingsStore(pool)},
		Recruiting:              newRecruitingAdapter(recruiting.NewStore(pool), content.NewStore(pool)),
		Invitations:             invitations,
		ScreeningInvitations:    screening,
		CandidateAccommodations: screening,
		DataRequests: privacyAdapter{
			store: privacy.NewStore(pool),
			// Every module that holds something about a person, read as that
			// person, through the same adapters their own pages use.
			exporter: exportAssembler{
				identity:   identityService,
				profiles:   candidate.NewService(candidateStore),
				examples:   candidateStore,
				documents:  candidate.NewDocuments(candidateStore, uploads, outbox.New(pool)),
				history:    progression.NewStore(pool),
				sessions:   interview.NewStore(pool),
				events:     interview.NewEvents(interview.NewStore(pool)),
				practice:   newInterviewAdapter(cfg, pool, uploads, grants, candidateStore),
				screening:  screening,
				recruiting: recruiting.NewStore(pool),
				requests:   privacy.NewStore(pool),
				now:        time.Now,
			},
		},
		RecruiterAccommodations: invitations,
		Requirements:            newRequirementsAdapter(recruiting.NewStore(pool), recruiting.NewRuleExtractor()),
		ReInvitations:           invitations,
		Roster: newRosterAdapter(recruiting.NewStore(pool),
			interview.NewStore(pool), evaluation.NewStore(pool)),
		// The workspace's interview plan library. Three things meet here and
		// only here: the registry that versions artifacts, the library that
		// decides what a workspace may do with one, and the reviewer that
		// knows what sitting a plan would be like.
		Plans: newPlanLibraryAdapter(tenantadmin.NewPlanLibrary(
			newArtifactRegistry(content.NewStore(pool)),
			newPlanReviewer(catalog.NewService(wiring.NewRegistry(content.NewStore(pool)))),
			newPlanUsage(recruiting.NewStore(pool)),
		)),
		Equivalence: newEquivalenceAdapter(interviewAdapter{
			catalogue: catalog.NewService(wiring.NewRegistry(content.NewStore(pool))),
			sessions:  interview.NewStore(pool),
			registry:  content.NewStore(pool),
			events:    interview.NewEvents(interview.NewStore(pool)),
		}),
		Reviews: newReviewAdapter(interview.NewStore(pool),
			evaluation.NewStore(pool), recruiting.NewStore(pool), uploads,
			content.NewStore(pool),
			catalog.NewService(wiring.NewRegistry(content.NewStore(pool)))),
		Decisions: newDecisionAdapter(interview.NewStore(pool),
			evaluation.NewStore(pool), recruiting.NewStore(pool)),
		Appeals:     newAppealAdapter(interview.NewStore(pool), recruiting.NewStore(pool)),
		Interviews:  newInterviewAdapter(cfg, pool, uploads, grants, candidateStore),
		Environment: cfg.Environment,
		Profile:     cfg.Profile,
		// Where this deployment's application is served from. Unsafe requests
		// naming another origin are refused, as the second control beside
		// SameSite. Derived from the same value emailed links are built with,
		// so there is one answer to "where does this deployment live".
		WebOrigin:  originOf(cfg.WebBaseURL),
		AgentToken: cfg.AgentToken,
		// SEC-10: the endpoints an attacker gets unlimited attempts at,
		// counted in PostgreSQL so the limit does not multiply by the
		// task count.
		AttemptsPerAddress: authLimiter(pool, cfg.AuthAttemptsPerAddress, cfg.AuthAttemptWindow),
		AttemptsPerNetwork: authLimiter(pool, cfg.AuthAttemptsPerNetwork, cfg.AuthAttemptWindow),
		TrustProxyHeaders:  cfg.TrustProxyHeaders,
		Health:             checks,
	})
}

// serve listens until the process is told to stop, then shuts the server down
// within the grace period and flushes telemetry.
func serve(ctx context.Context, cfg config.Config, handler http.Handler, shutdownTelemetry telemetry.Shutdown, log *slog.Logger) {
	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Info("api listening",
			slog.String("address", cfg.Address),
			slog.String("environment", string(cfg.Environment)),
			// ADR-0025: which product this deployment offers, said where
			// anyone checking production will look first.
			slog.String("profile", string(cfg.Profile)),
			// Said beside the address, so a run where questions were
			// refused on purpose is never read as a model misbehaving.
			slog.Int("local_refusal_drill", cfg.RefusalDrill))
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("api stopped serving", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	log.Info("api shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()

	serverErr := server.Shutdown(shutdownCtx)

	// Telemetry is flushed after the server stops and before the process exits,
	// because the spans buffered at this point describe whatever caused the
	// shutdown. Losing them loses the record of the incident.
	if err := shutdownTelemetry(shutdownCtx); err != nil {
		log.Error("telemetry did not flush", slog.String("error", err.Error()))
	}

	if serverErr != nil {
		log.Error("api shutdown was not clean", slog.String("error", serverErr.Error()))
		os.Exit(1)
	}
	log.Info("api stopped")
}

// newInterviewAdapter builds the interview port the served API uses.
//
// A constructor rather than a literal at the call site because every field
// here is something an endpoint dereferences, and a literal that quietly
// omits one is a nil pointer waiting for whichever request first needs the
// missing piece. Named, it can be built in a test and checked whole.
func newInterviewAdapter(
	cfg config.Config,
	pool *pgxpool.Pool,
	uploads *objectstore.S3Store,
	grants *realtime.Grants,
	candidateStore *candidate.Store,
) interviewAdapter {
	return interviewAdapter{
		profile:   cfg.Profile,
		drill:     newRefusalDrill(cfg.RefusalDrill),
		catalogue: catalog.NewService(wiring.NewRegistry(content.NewStore(pool))),
		sessions:  interview.NewStore(pool),
		registry:  content.NewStore(pool),
		starter: interview.NewStarter(interview.NewStore(pool),
			ledgerPort{ledger: billing.NewLedger(pool)}, grantsPort{grants: grants}),
		resumer:   interview.NewResumer(interview.NewStore(pool), grantsPort{grants: grants}),
		events:    interview.NewEvents(interview.NewStore(pool)),
		completer: completerWith(cfg, grants, uploads, pool),
		results:   evaluation.NewStore(pool),
		// The sealed evaluation input and the recorded tracks live in the
		// same bucket the completer writes them to. Both the practice
		// review and playback read it back, so the port that wrote the
		// object is the port that has to be able to fetch it.
		documents: uploads,
		// Extended thinking time is read from the fulfilled
		// accommodation, so a reconnection resolves the same pacing the
		// interview started with.
		accommodations: recruiting.NewStore(pool),
		// A practice interview is grounded in the person's own documents.
		// The same reader the profile uses, so a fact they corrected is
		// the fact the interviewer asks about.
		candidates: candidate.NewDocuments(candidateStore, uploads, outbox.New(pool)),
		consents:   candidateStore,
		// And ordered by what their own sessions have measured, which is the
		// same store the goals screen reads.
		history: progression.NewStore(pool),
		// The engine comparison's participants and arms live with the
		// candidate's other consents (ICT-21, DEC-41).
		study:   candidateStore,
		rollout: rolloutFrom(cfg.Controller),
	}
}

// completerWith wires completion's optional pipelines: the evaluation
// input always, and the media reconciliation whenever the egress API is
// configured (RTC-05). Without it, completion honestly records media as
// missing rather than pretending a recorder ran.
func completerWith(cfg config.Config, grants *realtime.Grants, uploads *objectstore.S3Store, pool *pgxpool.Pool) *interview.Completer {
	completer := interview.NewCompleter(interview.NewStore(pool)).WithEvaluationInput(
		wiring.NewSealedInputs(uploads),
		wiring.CompetenciesFrom(catalog.NewService(wiring.NewRegistry(content.NewStore(pool)))),
	).WithPlanBudget(planBudget(pool)).WithPlanSource(planSource(pool))
	if cfg.LiveKitAPIURL != "" {
		egress := realtime.NewEgress(grants, realtime.EgressConfig{
			APIURL: cfg.LiveKitAPIURL,
			S3: realtime.EgressS3{
				AccessKey: cfg.S3AccessKey, Secret: cfg.S3SecretKey,
				Region: cfg.S3Region, Endpoint: cfg.S3Endpoint,
				Bucket: cfg.S3Bucket, ForcePathStyle: cfg.S3UsePathStyle,
			},
		})
		completer = completer.WithMedia(egress, wiring.NewMediaProber(uploads))
	}
	return completer
}

// planBudget answers a session's target and asking seconds from its pinned
// plan, for the overrun measures.
//
// Zero when the plan cannot be read, which leaves those measures unset rather
// than compared against a number nobody chose for this interview. A session
// running a plan the current reader refuses is exactly that case, and
// measuring it against a default would report an overrun that never happened.
func planBudget(pool *pgxpool.Pool) func(context.Context, interview.Session) (int, int) {
	sessions := interview.NewStore(pool)
	registry := content.NewStore(pool)
	adapter := interviewAdapter{
		sessions: sessions, registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}
	return func(ctx context.Context, session interview.Session) (int, int) {
		plan, err := adapter.boundPlan(ctx, session)
		if err != nil {
			return 0, 0
		}
		target := plan.Time.TargetMinutes * 60
		return target, target - plan.Time.CloseReserveSeconds
	}
}

// rolloutFrom composes the deployment's controller settings into a policy.
//
// The mapping is deliberately dull and lives here rather than in the config
// package, which has no business knowing what an interview is. What it adds is
// the one thing configuration cannot express: an unrecognised stage name is
// not an error that stops the process, it is the loop that already works. A
// deployment that fat-fingers the stage runs interviews the way it ran them
// yesterday, which is the only failure mode nobody has to be told about.
func rolloutFrom(settings config.ControllerRollout) interview.RolloutPolicy {
	return interview.RolloutPolicy{
		Version:   interview.RolloutStageVersion,
		Stage:     interview.RolloutStage(settings.Stage),
		Tenants:   settings.Tenants,
		Campaigns: settings.Campaigns,
		Screening: interview.ScreeningGates{
			PlanApproved:                settings.PlanApproved,
			RouteApprovedForScreening:   settings.RouteApproved,
			JurisdictionDetermined:      settings.JurisdictionKnown,
			FairnessMeasurementApproved: settings.FairnessApproved,
			EquivalenceReporting:        settings.EquivalenceReports,
		},
	}
}

// planSource answers a session's pinned plan for the measures that are about
// what the plan owed. The same read boundPlan makes, handed across the
// context boundary as a function, for the reason planBudget is.
func planSource(pool *pgxpool.Pool) func(context.Context, interview.Session) (interview.Plan, error) {
	sessions := interview.NewStore(pool)
	registry := content.NewStore(pool)
	adapter := interviewAdapter{
		sessions: sessions, registry: registry,
		catalogue: catalog.NewService(wiring.NewRegistry(registry)),
	}
	return adapter.boundPlan
}

// originOf reduces a base URL to the scheme and host a browser sends.
//
// An Origin header is scheme, host and port, never a path, so the configured
// base URL is trimmed to match rather than compared whole. A value that does
// not parse yields empty, which disables the check: refusing every write
// because a URL was mistyped would take the deployment down for a
// misconfiguration that ought to be visible in a log line.
func originOf(baseURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}
