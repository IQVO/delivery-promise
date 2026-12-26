// Command api is the delivery-promise composition root: it wires the
// environment into the adapters, the adapters into the use cases and the use
// cases into the HTTP router, the Kafka consumer, the outbox relay and the
// clock-driven sweeper, all on real Postgres and real Kafka. There is no
// in-memory mode, no log sink and no consumer that is off.
//
// Environment:
//
//	HTTP_ADDR                     listen address (default :8080)
//	DATABASE_URL                  Postgres DSN (REQUIRED)
//	MIGRATIONS_DATABASE_URL       direct DSN for the boot migrations (default DATABASE_URL)
//	KAFKA_BROKERS                 comma-separated brokers (REQUIRED: relay, consumer, /readyz)
//	DELIVERY_PROMISE_CONSUMER_GROUP stable consumer group of the inbound consumer (REQUIRED)
//	OUTBOX_RELAY_INTERVAL         relay poll interval (Go duration or seconds, default 1s)
//	OUTBOX_MAX_ATTEMPTS           failures before the relay excludes a row (default 20, 0 = unlimited)
//	SWEEP_INTERVAL                clock-driven sweep interval (default 15s)
//	SHUTDOWN_DRAIN_DELAY          wait after flipping /readyz before closing (default 5s)
//	DELIVERY_REQUEST_FACTS_ENABLED          record one best-effort DeliveryRequestAnswered fact per answered quote/estimate (default false, ADR 0032)
//	DELIVERY_REQUEST_FACTS_QUEUE_SIZE       bounded in-memory queue of those facts; a full queue drops the newest (default 1000, max 100000)
//	DELIVERY_REQUEST_FACTS_FLUSH_INTERVAL   how often the background worker drains the queue (default 1s)
//	LOG_LEVEL                     debug|info|warn|error (default info)
//	OTEL_SERVICE_NAME             service.name of spans and metrics (default delivery-promise)
//	OTEL_EXPORTER_OTLP_ENDPOINT   Collector OTLP/gRPC endpoint (default telemetry.DefaultEndpoint); export never blocks
//	SERVICE_VERSION               service.version (default dev)
//	ENVIRONMENT                   deployment.environment.name (default local)
//
// GET /readyz is 200 only while Postgres answers a ping AND a Kafka broker
// answers a metadata request (verdict cached 3s, bounded 2s); /healthz is
// liveness only. The process exits non-zero when the relay, the consumer or
// the sweeper returns on its own, so the orchestrator restarts it.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/claudioed/delivery-promise/internal/application/errdesc"

	"github.com/jackc/pgx/v5/pgxpool"

	inboundhttp "github.com/claudioed/delivery-promise/internal/adapters/inbound/http"
	"github.com/claudioed/delivery-promise/internal/adapters/outbound/clock"
	"github.com/claudioed/delivery-promise/internal/adapters/outbound/ids"
	outboundkafka "github.com/claudioed/delivery-promise/internal/adapters/outbound/kafka"
	"github.com/claudioed/delivery-promise/internal/adapters/outbound/postgres"
	"github.com/claudioed/delivery-promise/internal/adapters/outbound/telemetry"
	"github.com/claudioed/delivery-promise/internal/application/ports"
	"github.com/claudioed/delivery-promise/internal/application/usecases"
	"github.com/claudioed/delivery-promise/internal/bootretry"
)

func main() {
	if err := run(context.Background()); err != nil {
		slog.Error("service exited with error", "error", errdesc.Safe(err))
		os.Exit(1)
	}
}

// run boots the service and serves until SIGINT/SIGTERM or until ctx is
// cancelled (the integration test stops the real entry point that way).
func run(ctx context.Context) error {
	logger := newLogger(orDefault(os.Getenv("LOG_LEVEL"), "info"))
	slog.SetDefault(logger)

	// Misconfiguration is refused before anything is opened or bound.
	rt, err := loadRuntime(os.Getenv)
	if err != nil {
		return err
	}

	// Telemetry comes up before the router is built (otelchimetric binds the
	// global MeterProvider at construction) and is flushed LAST: deferred before
	// the pool, so the final spans of the drain still leave the process.
	tel := loadTelemetryEnv(os.Getenv)
	flushTelemetry, err := startTelemetry(logger, tel)
	if err != nil {
		return err
	}
	defer flushTelemetry()

	pool, err := openPostgres(ctx, rt, logger)
	if err != nil {
		return err
	}
	// pool.Close is deferred FIRST of the adapters so it runs LAST of them, after
	// the HTTP drain, the consumer, the sweeper and the relay have stopped.
	defer pool.Close()

	// The business counter binds to the MeterProvider telemetry.Setup installed.
	promiseMetrics, err := telemetry.NewPromiseMetrics()
	if err != nil {
		return err
	}

	outbox := postgres.NewOutbox(pool, outboundkafka.NewEncoder())
	lateRiskMetrics, err := telemetry.NewLateRiskMetrics()
	if err != nil {
		return err
	}
	svc := buildService(pool, outbox, logger, promiseMetrics)
	svc.LateRisk = lateRiskMetrics
	facts, factsWorker, err := startRequestFacts(pool, outbox, os.Getenv, logger)
	if err != nil {
		return err
	}
	readiness := inboundhttp.NewReadiness(inboundhttp.DefaultReadinessTTL, inboundhttp.DefaultReadinessTimeout,
		inboundhttp.Dependency{Name: "postgres", Check: pool.Ping},
		inboundhttp.Dependency{Name: "kafka", Check: outboundkafka.NewBrokerCheck(rt.brokers).Check},
	)
	router := inboundhttp.NewRouter(&inboundhttp.Server{
		API:         svc,
		Readiness:   readiness,
		Idempotency: inboundhttp.RequireIdempotencyKey(pool, postgres.BindTx),
		Facts:       facts, // nil while DELIVERY_REQUEST_FACTS_ENABLED is off (the default)
	}, logger, tel.serviceName)
	httpServer := &http.Server{
		Addr:              rt.httpAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	consumer, closeConsumer := startConsumer(svc, rt, logger)
	sweep, closeSweeper := startSweeper(svc, os.Getenv, logger)
	relay, closeRelay := startOutboxRelay(outbox, rt, os.Getenv, logger)
	workers, closeWorkers := []*worker{consumer, sweep}, func() { closeConsumer(); closeSweeper() }
	if factsWorker != nil {
		// Stopped with the other workers, after the HTTP drain and before the
		// relay: its final drain appends outbox rows the relay still publishes.
		workers, closeWorkers = append(workers, factsWorker), func() { closeConsumer(); closeSweeper(); factsWorker.stop() }
	}
	return serve(ctx, logger, httpServer, readiness, workers, closeWorkers, relay, closeRelay)
}

// openPostgres runs the embedded migrations, then opens and pings the pool. The
// first outbound dial of an injected pod can be reset, so both retry with
// backoff; on exhaustion the LAST error is returned and the process refuses to
// boot.
func openPostgres(ctx context.Context, rt runtimeEnv, logger *slog.Logger) (*pgxpool.Pool, error) {
	if err := bootretry.Retry(ctx, logger, "run migrations", func() error { return postgres.RunMigrations(rt.migrationsURL) }); err != nil {
		return nil, err
	}
	pool, err := postgres.NewPool(ctx, rt.databaseURL)
	if err != nil {
		return nil, err
	}
	if err := bootretry.Retry(ctx, logger, "ping postgres", func() error { return pool.Ping(ctx) }); err != nil {
		pool.Close()
		return nil, err
	}
	logger.Info("postgres adapters configured")
	return pool, nil
}

// buildService wires the Postgres adapters into the use cases. metrics may be
// nil (a no-op, as in tests).
func buildService(pool *pgxpool.Pool, outbox *postgres.Outbox, logger *slog.Logger, metrics ports.PromiseMetrics) *usecases.Service {
	network := postgres.NewNetworkViews(pool)
	return usecases.New(usecases.Deps{
		UoW:               postgres.NewUnitOfWork(pool),
		Offers:            postgres.NewOfferRepository(pool),
		Promises:          postgres.NewPromiseRepository(pool),
		Books:             postgres.NewBookRepository(pool),
		Policies:          postgres.NewPolicyRepository(pool),
		Network:           network,
		Shipments:         postgres.NewShipmentViews(pool),
		TransitActuals:    postgres.NewTransitActuals(pool),
		TierEligibility:   postgres.NewNodeTierEligibility(pool),
		Calibration:       postgres.NewPromiseCalibrationView(pool),
		Disruptions:       postgres.NewDisruptions(pool),
		DepartureArrivals: postgres.NewDepartureArrivals(pool),
		Outbox:            outbox,
		Inbox:             postgres.NewInbox(pool),
		Clock:             clock.System{},
		IDs:               ids.UUID{},
		Logger:            logger,
		Metrics:           metrics,
	})
}

// serve runs httpServer until SIGINT/SIGTERM (or a listen error), then shuts
// down in the fleet order: (1) /readyz flips to 503, (2) wait the drain delay,
// (3) drain HTTP, (4) stop and await the consumer and sweeper, (5) stop and
// await the relay LAST so nothing committed above is stranded.
func serve(ctx context.Context, logger *slog.Logger, httpServer *http.Server, readiness *inboundhttp.Readiness,
	workers []*worker, closeWorkers func(), relay *worker, closeRelay func(),
) error {
	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", httpServer.Addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	died := watchWorkers(append([]*worker{relay}, workers...)...)
	select {
	case err := <-errCh:
		closeWorkers()
		closeRelay()
		return err
	case name := <-died:
		// A worker returned on its own: the service cannot run without it and
		// must not sit "alive" with a dead worker.
		closeWorkers()
		closeRelay()
		return fmt.Errorf("%s stopped unexpectedly: exiting so the orchestrator restarts the service", name)
	case <-sigCtx.Done():
	}

	readiness.SetNotReady()
	if delay := shutdownDrainDelay(os.Getenv(envShutdownDrainDelay), logger); delay > 0 {
		logger.Info("shutdown: readiness flipped to not-ready; waiting for traffic to drain", "drain_delay", delay.String())
		time.Sleep(delay)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	err := httpServer.Shutdown(shutdownCtx)

	closeWorkers()
	for _, w := range workers {
		await(logger, w)
	}
	closeRelay()
	await(logger, relay)
	return err
}

// watchWorkers returns a channel that receives the name of every worker that
// returns. A value read while the service is serving means a worker died.
func watchWorkers(workers ...*worker) <-chan string {
	died := make(chan string, len(workers))
	for _, w := range workers {
		go func() {
			<-w.done
			died <- w.name
		}()
	}
	return died
}

// await waits (bounded) for w to return.
func await(logger *slog.Logger, w *worker) {
	select {
	case <-w.done:
	case <-time.After(workerDrainTimeout):
		logger.Warn("worker did not stop before the shutdown drain deadline", "worker", w.name)
	}
}
