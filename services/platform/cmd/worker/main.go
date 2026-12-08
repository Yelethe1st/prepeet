// Command worker runs background delivery and, from PLT-06, the Temporal
// workflow and activity workers.
//
// Composition, evaluation, deletion and outbox delivery all run here rather
// than inside a request, because each has to survive a process restart without
// duplicating its effect. See docs/architecture/session-lifecycle.md.
//
// The worker is a separate binary from the api so that a backlog of evaluation
// work cannot starve the request path, and so the two scale independently.
//
// Implements part of PLT-01 and the delivery half of INT-02.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	sdkworker "go.temporal.io/sdk/worker"

	"github.com/Yelethe1st/prepeet/services/platform/cmd/wiring"
	"github.com/Yelethe1st/prepeet/services/platform/internal/billing"
	"github.com/Yelethe1st/prepeet/services/platform/internal/candidate"
	"github.com/Yelethe1st/prepeet/services/platform/internal/content"
	"github.com/Yelethe1st/prepeet/services/platform/internal/evaluation"
	"github.com/Yelethe1st/prepeet/services/platform/internal/identity"
	"github.com/Yelethe1st/prepeet/services/platform/internal/interview"
	"github.com/Yelethe1st/prepeet/services/platform/internal/notification"
	"github.com/Yelethe1st/prepeet/services/platform/internal/operations"
	"github.com/Yelethe1st/prepeet/services/platform/internal/privacy"
	"github.com/Yelethe1st/prepeet/services/platform/internal/progression"
	"github.com/Yelethe1st/prepeet/services/platform/internal/recruiting"
	"github.com/Yelethe1st/prepeet/services/platform/platform/broadcast"
	"github.com/Yelethe1st/prepeet/services/platform/platform/config"
	"github.com/Yelethe1st/prepeet/services/platform/platform/email"
	"github.com/Yelethe1st/prepeet/services/platform/platform/objectstore"
	"github.com/Yelethe1st/prepeet/services/platform/platform/outbox"
	"github.com/Yelethe1st/prepeet/services/platform/platform/realtime"
	"github.com/Yelethe1st/prepeet/services/platform/platform/telemetry"
	"github.com/Yelethe1st/prepeet/services/platform/platform/temporal"
)

// shutdownGrace bounds how long the process waits for in-flight delivery.
// Deliberately shorter than a typical orchestrator termination grace period, so
// the process exits on its own terms rather than being killed mid-delivery.
const shutdownGrace = 20 * time.Second

func main() {
	// A plain logger covers the window before configuration is read, which is
	// the window a configuration failure lands in.
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg := loadConfiguration(log)

	log, telemetryConfig := workerLogger(cfg)

	if cfg.DatabaseURL == "" {
		log.Error("PREPEET_DATABASE_URL is required: the worker's only job so far is to drain the outbox")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTelemetry, err := telemetry.Setup(ctx, telemetryConfig)
	if err != nil {
		log.Error("telemetry is not usable", slog.String("error", err.Error()))
		os.Exit(1)
	}

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("the database is not reachable", slog.String("error", telemetry.Scrub(err.Error())))
		os.Exit(1)
	}
	defer pool.Close()

	// Every stop main used to defer inside its nested blocks, unwound at exit
	// in reverse, which is the order those defers ran in (T-12).
	var stops stopStack
	defer stops.run()

	readiness := recomputeReadinessFor(pool)
	wakeups := listenForWakeups(ctx, pool, log, &stops)
	served := serveTaskQueues(ctx, cfg, pool, log, readiness, &stops)
	router := buildRouter(pool, served, readiness, log)

	dispatcher := outbox.NewDispatcher(outbox.New(pool), router, wakeupsOrNil(wakeups),
		outbox.DispatcherOptions{Logger: log})

	log.Info("worker started",
		slog.String("environment", string(cfg.Environment)),
		slog.Int("outbox_routes", len(router.Routes())))

	var group sync.WaitGroup
	startMonitors(ctx, cfg, pool, log, &group)

	// Run returns only when the context is cancelled, so this is the process
	// lifetime.
	if err := dispatcher.Run(ctx); err != nil {
		log.Error("the outbox dispatcher stopped", slog.String("error", telemetry.Scrub(err.Error())))
	}
	group.Wait()

	log.Info("worker shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := shutdownTelemetry(shutdownCtx); err != nil {
		log.Error("telemetry did not flush", slog.String("error", err.Error()))
	}
	log.Info("worker stopped")
}

// loadConfiguration reads the environment, or exits.
func loadConfiguration(log *slog.Logger) config.Config {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		log.Error("configuration is not usable", slog.String("error", err.Error()))
		os.Exit(1)
	}
	return cfg
}

// workerLogger answers the scrubbing, trace-correlated logger every later line
// goes through, and the telemetry configuration it was built from.
func workerLogger(cfg config.Config) (*slog.Logger, telemetry.Config) {
	telemetryConfig := telemetry.Config{
		ServiceName: "prepeet-worker",
		Environment: string(cfg.Environment),
		Endpoint:    cfg.OTLPEndpoint,
		SampleRatio: cfg.TraceSampleRatio,
		// Json unless the deployment asked otherwise, so nothing a log store
		// parses changes because somebody wanted to read it on a laptop.
		LogFormat: telemetry.Format(cfg.LogFormat),
		LogColour: telemetry.Colour(cfg.LogColour),
	}
	log := telemetry.NewLogger(telemetryConfig, os.Stdout)
	// The default too, so a package-level slog call is scrubbed and carries
	// its trace like every other line. Without this the promise above held
	// only for lines written through log, and an adapter logging through
	// slog directly wrote unscrubbed text to stderr (T-05).
	slog.SetDefault(log)
	return log, telemetryConfig
}

// The steps main takes (T-12). Each was a stretch of a 413-line main and is
// moved here unchanged, except that a defer becomes a push onto the stop
// stack main unwinds, so nothing stops earlier than it did.

// stopStack holds what main used to defer from inside nested blocks.
type stopStack []func()

// add pushes a stop.
func (s *stopStack) add(stop func()) { *s = append(*s, stop) }

// run stops everything in reverse order of starting, as defers would.
//
// A pointer receiver on purpose. `defer stops.run()` evaluates its receiver
// when the defer statement runs, before anything has been pushed; with a value
// receiver it captured the empty stack, nothing was stopped, the wakeup
// listener kept its connection, and pool.Close waited on it forever. Found by
// the shutdown smoke test, not by any suite.
func (s *stopStack) run() {
	for i := len(*s) - 1; i >= 0; i-- {
		(*s)[i]()
	}
}

// servedHandlers are the outbox handlers the task queues provide.
//
// extraction is the document_uploaded route and composition the
// session_created route, each set only when its task queue is actually
// being served; nil leaves the type unregistered so those events dead
// letter visibly instead of vanishing.
//
// erasure removes a deleted practice session's files (DEC-37), set only
// where object storage is built; without it the events dead letter,
// which is the visible form of "files are not being removed here".
type servedHandlers struct {
	extraction          outbox.HandlerFunc
	composition         outbox.HandlerFunc
	evidence            outbox.HandlerFunc
	evaluationFailure   outbox.HandlerFunc
	evaluationCompleted outbox.HandlerFunc
	erasure             outbox.HandlerFunc
	mediaStart          outbox.HandlerFunc
	grace               outbox.HandlerFunc
	deadline            outbox.HandlerFunc
}

// recomputeReadinessFor builds the readiness handler every deployment runs.
func recomputeReadinessFor(pool *pgxpool.Pool) outbox.HandlerFunc {
	// PRG-02: readiness, recomputed from the whole history whenever it
	// changes. Needs only the database, so it is built here for every
	// deployment.
	return recomputeReadiness(registryStandards{registry: content.NewStore(pool)},
		progression.NewStore(pool), time.Now)

}

// listenForWakeups opens the outbox wakeup listener, or answers nil and the
// dispatcher polls.
func listenForWakeups(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, stops *stopStack) *broadcast.Postgres {
	// The listener is established at startup rather than lazily, so a
	// permission or connectivity problem is a startup failure instead of a
	// silence somebody notices days later.
	wakeups, err := broadcast.NewPostgres(ctx, pool, log)
	if err != nil {
		// Not fatal. Without wakeups the dispatcher polls, which delivers
		// everything and only costs latency. Refusing to start would trade a
		// working dispatcher for a fast one.
		log.Warn("wakeups are unavailable; the dispatcher will poll only",
			slog.String("error", telemetry.Scrub(err.Error())))
		wakeups = nil
	} else {
		stops.add(func() { _ = wakeups.Close() })
	}

	return wakeups
}

// serveTaskQueues dials Temporal and serves every task queue this deployment
// can, answering the outbox handlers that start their workflows.
func serveTaskQueues(
	ctx context.Context, cfg config.Config, pool *pgxpool.Pool, log *slog.Logger,
	readiness outbox.HandlerFunc, stops *stopStack,
) servedHandlers {
	var served servedHandlers
	// Temporal is dialled before the dispatcher starts, so a process that
	// cannot reach it fails at startup rather than when the first workflow is
	// requested. It is not fatal yet, because no workflow exists to run and a
	// worker that refused to start would also stop draining the outbox, which
	// does work.
	workflows, err := temporal.Dial(ctx, temporal.Config{
		Address:   cfg.TemporalAddress,
		Namespace: cfg.TemporalNamespace,
		CertFile:  cfg.TemporalTLSCertFile,
		KeyFile:   cfg.TemporalTLSKeyFile,
		Logger:    log,
	})
	switch {
	case errors.Is(err, temporal.ErrNotConfigured):
		log.Info("no Temporal address is configured; this process will only drain the outbox")
	case err != nil:
		log.Error("Temporal is not reachable", slog.String("error", err.Error()))
	default:
		stops.add(workflows.Close)
		log.Info("connected to Temporal",
			slog.String("address", cfg.TemporalAddress),
			slog.String("namespace", cfg.TemporalNamespace))

		// The interview task queue: composition, and every session workflow
		// after it. Registered only when the intelligence plane is reachable
		// too, because a worker polling the queue without a composer would
		// take tasks it can only fail.
		if cfg.IntelligenceAddress == "" {
			log.Warn("no intelligence address is configured; the interview task queue is not being served")
		} else {
			composer, conn, err := newComposer(cfg.IntelligenceAddress, cfg.IntelligenceTLS, content.NewStore(pool), recruiting.NewStore(pool))
			if err != nil {
				log.Error("the intelligence plane is not usable", slog.String("error", err.Error()))
				os.Exit(1)
			}
			stops.add(func() { _ = conn.Close() })

			interviewWorker := sdkworker.New(workflows, interview.TaskQueue, sdkworker.Options{})
			interviewWorker.RegisterWorkflow(interview.CompositionWorkflow)
			activities := interview.NewActivities(interview.NewStore(pool), composer)
			interviewWorker.RegisterActivity(activities.Compose)
			interviewWorker.RegisterActivity(activities.MarkReady)
			interviewWorker.RegisterActivity(activities.MarkFailed)
			// SES-06: the grace timer that finalizes a reconnection window
			// nobody came back through, sealing with the same completion
			// path a candidate's own complete runs.
			interviewWorker.RegisterWorkflow(interview.GraceWorkflow)
			graceActivities := interview.NewGraceActivities(interview.NewStore(pool),
				graceCompleter(ctx, cfg, pool, log))
			interviewWorker.RegisterActivity(graceActivities.RemainingGrace)
			interviewWorker.RegisterActivity(graceActivities.ExpireGrace)
			// Criterion 12: the hard deadline, enforced by a timer rather
			// than by refusing proposals until the model volunteers to
			// end. Seals through the same completion path grace does.
			interviewWorker.RegisterWorkflow(interview.DeadlineWorkflow)
			deadlineActivities := interview.NewDeadlineActivities(
				interview.NewStore(pool), interview.NewEvents(interview.NewStore(pool)),
				graceCompleter(ctx, cfg, pool, log),
				pinnedPlans{sessions: interview.NewStore(pool), registry: content.NewStore(pool)})
			interviewWorker.RegisterActivity(deadlineActivities.RemainingUntilDeadline)
			interviewWorker.RegisterActivity(deadlineActivities.EnforceDeadline)
			if err := interviewWorker.Start(); err != nil {
				log.Error("the interview worker did not start", slog.String("error", err.Error()))
				os.Exit(1)
			}
			stops.add(interviewWorker.Stop)
			served.composition = startComposition(workflows, interview.NewStore(pool))
			served.grace = startGraceTimer(workflows)
			served.deadline = startDeadlineTimer(workflows)
			served.evaluationFailure = recordEvaluationFailure(interview.NewStore(pool))
			transition := recordEvaluationCompleted(interview.NewStore(pool))
			project := outsideStudy(candidate.NewStore(pool), appendObservations(evaluation.NewStore(pool), progression.NewStore(pool)))
			// Telling the candidate their results are ready (PRC-05).
			// Composed here because it needs four contexts and none of
			// them may see the others.
			tell := notifyResultsReady(resultsNotifier{
				sessions:   interview.NewStore(pool),
				profiles:   candidate.NewStore(pool),
				people:     identity.NewRepository(pool),
				mail:       notification.NewQueue(pool),
				pool:       pool,
				appBaseURL: cfg.WebBaseURL,
				log:        log,
			})
			// Personal requirement outcomes (PRG-06). Assigned below, where
			// object storage is built, because the judge reads the sealed
			// transcript from it; nil where no bucket is configured.
			var judge outbox.HandlerFunc
			// The model rewrite of the candidate's answers (PRC-02), started
			// once the evidence it is built from is stored. Assigned where the
			// evaluation worker is built; nil without one.
			var coach outbox.HandlerFunc
			served.evaluationCompleted = func(ctx context.Context, event outbox.Pending) error {
				// All idempotent, so a partial failure retries into the
				// same state: the transition is guarded by the machine,
				// the projections by their unique rows.
				if err := transition(ctx, event); err != nil {
					return err
				}
				if err := project(ctx, event); err != nil {
					return err
				}
				if err := readiness(ctx, event); err != nil {
					return err
				}
				if judge != nil {
					if err := judge(ctx, event); err != nil {
						return err
					}
				}
				if coach != nil {
					if err := coach(ctx, event); err != nil {
						return err
					}
				}
				// Last, and never able to fail the event: a courtesy on
				// top of a result that already exists must not hold the
				// state machine that publishes results for everybody else.
				return tell(ctx, event)
			}
			if cfg.LiveKitAPIURL != "" {
				recorderGrants, err := realtime.NewGrants(realtime.Config{
					URL: cfg.LiveKitURL, APIKey: cfg.LiveKitAPIKey, APISecret: cfg.LiveKitAPISecret,
				})
				if err != nil {
					log.Error("the egress signer is not usable", slog.String("error", err.Error()))
					os.Exit(1)
				}
				egress := realtime.NewEgress(recorderGrants, realtime.EgressConfig{
					APIURL: cfg.LiveKitAPIURL,
					S3: realtime.EgressS3{
						AccessKey: cfg.S3AccessKey, Secret: cfg.S3SecretKey,
						Region: cfg.S3Region, Endpoint: cfg.S3Endpoint,
						Bucket: cfg.S3Bucket, ForcePathStyle: cfg.S3UsePathStyle,
					},
				})
				served.mediaStart = startRecording(interview.NewStore(pool), egress)
			}
			log.Info("interview worker started",
				slog.String("task_queue", interview.TaskQueue),
				slog.String("intelligence", cfg.IntelligenceAddress))

			// The candidate task queue: CV extraction. It additionally needs
			// object storage, because the adapter presigns the fetch URL the
			// capability reads the document through. Without a bucket the
			// queue is not served and document_uploaded events dead letter,
			// which is the visible version of "extraction is off".
			if cfg.S3Bucket == "" {
				log.Warn("no S3 bucket is configured; the candidate task queue is not being served")
			} else {
				documents, err := objectstore.NewS3Store(ctx, objectstore.S3Config{
					Endpoint: cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
					AccessKey: cfg.S3AccessKey, SecretKey: cfg.S3SecretKey,
					UsePathStyle: cfg.S3UsePathStyle,
				})
				if err != nil {
					log.Error("object storage is not usable", slog.String("error", err.Error()))
					os.Exit(1)
				}

				// DEC-37: a deleted practice session's files, removed from the
				// same store that holds them.
				served.erasure = eraseSessionObjects(documents)

				evaluationWorker := sdkworker.New(workflows, evaluation.TaskQueue, sdkworker.Options{})
				evaluationWorker.RegisterWorkflow(evaluation.EvidenceWorkflow)
				// The bundle's own pins, read by digest: what the model
				// stages are judged against and what they may spend.
				pinned := bundleRubricSource{
					sessions: interview.NewStore(pool), registry: content.NewStore(pool),
				}
				completer := interview.NewCompleter(interview.NewStore(pool))
				judge = outsideStudy(candidate.NewStore(pool), judgeRequirements(interview.NewStore(pool), completer,
					documents, progression.NewStore(pool), time.Now))
				evidenceActivities := evaluation.NewActivities(
					evaluation.NewStore(pool), outbox.New(pool),
					newEvidence(conn, documents, completer, pinned), pinned).
					WithAssessor(newAssessment(conn, completer, pinned))
				evaluationWorker.RegisterActivity(evidenceActivities.ExtractAndStore)
				evaluationWorker.RegisterActivity(evidenceActivities.Assess)
				evaluationWorker.RegisterActivity(evidenceActivities.Aggregate)
				evaluationWorker.RegisterActivity(evidenceActivities.PublishFailed)
				evaluationWorker.RegisterWorkflow(evaluation.ArticulationWorkflow)
				articulationActivities := evaluation.NewArticulationActivities(
					evaluation.NewStore(pool),
					newArticulation(conn, documents, interview.NewCompleter(interview.NewStore(pool)))).
					WithPolicy(bundleRubricSource{
						sessions: interview.NewStore(pool), registry: content.NewStore(pool),
					})
				evaluationWorker.RegisterActivity(articulationActivities.AnalyzeAndStore)
				evaluationWorker.RegisterActivity(articulationActivities.RecordGaveUp)
				evaluationWorker.RegisterWorkflow(evaluation.CoachingWorkflow)
				coachingActivities := evaluation.NewCoachingActivities(
					evaluation.NewStore(pool), newCoaching(conn, documents, completer, pinned)).
					WithPolicy(bundleRubricSource{
						sessions: interview.NewStore(pool), registry: content.NewStore(pool),
					})
				evaluationWorker.RegisterActivity(coachingActivities.RewriteAndStore)
				if err := evaluationWorker.Start(); err != nil {
					log.Error("the evaluation worker did not start", slog.String("error", err.Error()))
					os.Exit(1)
				}
				stops.add(evaluationWorker.Stop)
				beginEvidence := startEvidence(workflows)
				beginArticulation := startArticulation(workflows)
				coach = startCoaching(workflows)
				served.evidence = func(ctx context.Context, event outbox.Pending) error {
					// Two workflows, two ids, no coupling: delivery analysis can
					// fail without the content evaluation ever hearing of it.
					if err := beginEvidence(ctx, event); err != nil {
						return err
					}
					return beginArticulation(ctx, event)
				}
				log.Info("evaluation worker started",
					slog.String("task_queue", evaluation.TaskQueue))

				candidateWorker := sdkworker.New(workflows, candidate.ExtractionTaskQueue, sdkworker.Options{})
				candidateWorker.RegisterWorkflow(candidate.ExtractionWorkflow)
				extractionActivities := candidate.NewExtractionActivities(
					candidate.NewStore(pool), newExtractor(conn, documents))
				candidateWorker.RegisterActivity(extractionActivities.Extract)
				candidateWorker.RegisterActivity(extractionActivities.StoreFacts)
				candidateWorker.RegisterActivity(extractionActivities.MarkExtractionOutcome)
				if err := candidateWorker.Start(); err != nil {
					log.Error("the candidate worker did not start", slog.String("error", err.Error()))
					os.Exit(1)
				}
				stops.add(candidateWorker.Stop)
				served.extraction = startExtraction(workflows)
				log.Info("candidate worker started",
					slog.String("task_queue", candidate.ExtractionTaskQueue))
			}
		}
	}

	return served
}

// buildRouter routes every outbox event type to its handler.
func buildRouter(pool *pgxpool.Pool, served servedHandlers, readiness outbox.HandlerFunc, log *slog.Logger) *outbox.Router {
	// ADR-0014's credits ride the same event as evidence, credit first, so a
	// session the unit says is free is corrected even while evaluation is
	// down or not served here. Every deployment has the database, so every
	// deployment credits; a worker without Temporal no longer dead letters
	// session_completed, and evaluation being off shows in its own absent
	// route logs instead.
	completed := both(creditCompleted(billing.NewLedger(pool)), served.evidence)
	router := routes(served.extraction, served.composition, completed, served.evaluationFailure, served.evaluationCompleted,
		both(served.mediaStart, served.deadline), served.grace)
	if served.erasure != nil {
		// Files first, then the readiness the remaining history supports.
		// Only where the files can be removed: without a bucket the event
		// still dead letters, which is how "files are not being removed
		// here" stays visible.
		router.Handle("interview.practice_session_erased.v1", both(served.erasure, readiness))
	}
	for eventType, disposition := range router.Routes() {
		log.Info("outbox route registered",
			slog.String("event_type", eventType),
			slog.String("disposition", disposition))
	}

	return router
}

// startMonitors runs the backlog monitor, the privacy deadline watch and the
// email sender beside the dispatcher.
func startMonitors(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, log *slog.Logger, group *sync.WaitGroup) {
	// The backlog monitor runs beside the dispatcher rather than inside it, on
	// purpose. The dispatcher's job is to drain the queue; noticing that it is
	// not draining fast enough is a different question, and one that has to
	// keep being asked while the dispatcher is stuck. Measured here rather than
	// in the api because this is the process that owns the queue, and because a
	// worker that has stopped draining is exactly the process whose silence
	// would otherwise be the only symptom. See OPS-03.
	backlog := operations.NewMonitor(wiring.NewBacklog(outbox.New(pool)), log)
	group.Add(1)
	go func() {
		defer group.Done()
		backlog.Run(ctx)
	}()

	// DEC-35 and DEC-38: the privacy queue's deadlines watched, so an
	// overdue or untouched request tells the team instead of waiting to be
	// noticed. Every worker has the database, so every worker watches.
	if cfg.PrivacyTeamEmail == "" {
		log.Warn("no privacy team address is configured; overdue data requests are logged and measured but nobody is emailed")
	}
	watch := newPrivacyWatch(privacy.NewStore(pool),
		queueDigest{pool: pool, queue: notification.NewQueue(pool)}, cfg.PrivacyTeamEmail, log, time.Now)
	group.Add(1)
	go func() {
		defer group.Done()
		watch.Run(ctx)
	}()

	// The email sender drains notification.emails beside the dispatcher. Not
	// starting is loud rather than fatal: a worker that refused to run would
	// also stop draining the outbox, but a worker silently without mail is
	// verification emails silently not arriving, so the warning names exactly
	// what is off.
	if cfg.SMTPAddress == "" {
		log.Warn("no SMTP address is configured; enqueued email will wait in notification.emails unsent")
	} else {
		transport, err := email.New(mailerConfig(cfg))
		if err != nil {
			log.Error("the email transport is not usable", slog.String("error", err.Error()))
			os.Exit(1)
		}
		sender := notification.NewSender(notification.NewQueue(pool), transport, log)
		group.Add(1)
		go func() {
			defer group.Done()
			// Run returns when the context ends or the queue cannot be read.
			// The second is the email sender stopping while the worker runs
			// on, so it is said rather than discarded.
			if err := sender.Run(ctx); err != nil && ctx.Err() == nil {
				log.Error("the email sender stopped", slog.String("error", err.Error()))
			}
		}()
		log.Info("email sender started", slog.String("smtp", cfg.SMTPAddress))
	}

}

// routes is the composition root for event delivery.
//
// The router fails on an unregistered type rather than treating it as nothing
// to do, so the first person to add a producer cannot forget the consumer. The
// event dead letters and somebody sees it.
//
// Handlers are registered here rather than by the packages that own them,
// because a bounded context must not know that another one consumes its events.
// See ADR-0005.
func routes(extraction, composition, evidence, evaluationFailure, evaluationCompleted, mediaStart, grace outbox.HandlerFunc) *outbox.Router {
	router := outbox.NewRouter()

	// PRO-03: an uploaded document starts its extraction workflow. Registered
	// only when the candidate task queue is being served; otherwise the events
	// dead letter, which is the visible form of "extraction is off here".
	if extraction != nil {
		router.Handle("candidate.document_uploaded.v1", extraction)
	}

	// CAT-04: a created session starts its composition workflow, so a crash
	// between the api's commit and the workflow start retries from the
	// outbox rather than stranding a session in composing.
	if composition != nil {
		router.Handle("interview.session_created.v1", composition)
	}

	// EVL-01: a completed session starts its evidence workflow (and, as
	// composed by the caller, ADR-0014's billing credit), and an
	// evaluation failure moves the session's state machine - the
	// cross-context act living here, the one place that sees both.
	if evidence != nil {
		router.Handle("interview.session_completed.v1", evidence)
	}
	if evaluationFailure != nil {
		router.Handle("evaluation.failed.v1", evaluationFailure)
	}
	if evaluationCompleted != nil {
		router.Handle("evaluation.completed.v1", evaluationCompleted)
	}
	// RTC-05 and criterion 12 both start from a started session: egress, and
	// the deadline timer. Composed by the caller, because the router takes
	// one handler per event.
	if mediaStart != nil {
		router.Handle("interview.session_started.v1", mediaStart)
	}

	// SES-06: an interrupted session's grace timer, one per drop. Without a
	// worker the events dead letter, which is the visible form of "nothing
	// is timing reconnection windows here".
	if grace != nil {
		router.Handle("interview.session_interrupted.v1", grace)
	}

	// Two events are produced today whose declared consumers do not exist
	// yet. Stated rather than left out, because the router treats an
	// unregistered type as an oversight and dead letters it, which is
	// exactly what happened: a session reaching ready dead lettered its
	// event ten times and raised a backlog alarm for something nobody had
	// forgotten to build, only forgotten to say.
	//
	// The reasons name what will consume them, so the day either lands the
	// grep for that ticket finds this line.
	router.Ignore("interview.session_ready.v1",
		"its declared consumers are notification and projection: INT-01 does not "+
			"send on composition, and no read model exists yet. Composition already "+
			"drives the session's own state machine through the workflow, so nothing "+
			"is lost by not delivering this one today.")
	router.Ignore("review.decision_recorded.v1",
		"its declared consumers are audit and integration: the audit trail is "+
			"written in the decision's own transaction rather than from this event, "+
			"and outbound delivery is INT-03. Without this line the first hiring "+
			"decision anybody records would dead letter.")

	// Further registrations land with the tickets that produce the events:
	//   INT-03 webhook delivery, PRC-02 processing, SCR-04 screening.

	return router
}

// wakeupsOrNil converts a typed nil into an untyped one.
//
// A *broadcast.Postgres that is nil stored in a broadcast.Broadcaster interface
// is not equal to nil, so the dispatcher's nil check would pass and it would
// then call a method on nothing. This is Go's most reliably rediscovered
// footgun, and the conversion is here rather than inline so it is visible.
func wakeupsOrNil(bus *broadcast.Postgres) broadcast.Broadcaster {
	if bus == nil {
		return nil
	}
	return bus
}

// mailerConfig is the transport the configuration decided on.
//
// A function rather than a literal at the call site because one of these
// fields is a decision made elsewhere: config reads the environment and
// says whether a relay without STARTTLS may be used at all, and a literal
// that omits it silently answers no. Local development then enqueues
// every verification email and sends none, and the log blames the relay.
func mailerConfig(cfg config.Config) email.Config {
	return email.Config{
		Address:  cfg.SMTPAddress,
		From:     cfg.EmailFrom,
		Username: cfg.SMTPUsername,
		Password: cfg.SMTPPassword,
		// The decision, carried rather than remade: only config can tell a
		// laptop running Mailpit from a production relay that quietly
		// stopped offering an upgrade.
		AllowPlaintext: cfg.SMTPAllowPlaintext,
	}
}
