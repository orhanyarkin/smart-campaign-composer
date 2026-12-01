// Command worker sends the approved messages (FR-SND, D-01): the send loop of
// internal/sender over the Postgres queue, to the provider at PROVIDER_URL. It serves
// /healthz, /readyz and /metrics on WORKER_HTTP_ADDR. On SIGTERM it stops claiming,
// finishes the calls in flight and exits 0 (NFR-REL-03).
// `worker healthcheck` probes /readyz for the Docker healthcheck.
package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/provider"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if len(args) == 1 && args[0] == "healthcheck" {
		url, err := obs.LocalURL(cfg.WorkerAddr, "/readyz")
		if err == nil {
			err = obs.Probe(ctx, url)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "worker healthcheck:", err)
			return 1
		}
		return 0
	}

	logger := obs.NewLogger(os.Stdout, cfg.LogLevel, "worker")
	obs.LogStart(logger, cfg)
	pool, err := store.Open(ctx, cfg.Postgres, "worker")
	if err != nil {
		logger.Error("opening the database", "error", err)
		return 1
	}
	defer pool.Close()
	ms, err := migrate.Embedded()
	if err != nil {
		logger.Error("loading the migrations", "error", err)
		return 1
	}

	clk := clock.System{}
	h, sendMetrics := newHandler(logger, pool, ms, clk)
	s := &sender.Sender{
		Metrics:  sendMetrics,
		DB:       pool,
		Queue:    &queue.Postgres{DB: pool, Clock: clk, Lease: queue.DefaultLease},
		Provider: provider.NewHTTP(cfg.Send.ProviderURL, cfg.Send.ProviderTimeout, len(sender.Channels)*sender.InFlight, clk),
		Clock:    clk,
		Logger:   logger,
		Settings: cfg.Content.Settings(),
		Identity: sender.Identity{SMSSenderID: cfg.Send.SMSSenderID, EmailFromAddress: cfg.Send.EmailFromAddress},
		Rate:     cfg.Send.RatePerChannel,
		Policy:   sender.DefaultPolicy(seed()),
	}
	var sending sync.WaitGroup
	sending.Go(func() { s.Run(ctx) })

	srv := httpapi.NewServer(cfg.WorkerAddr, h, logger)
	logger.Info("listening", "addr", cfg.WorkerAddr)
	code := 0
	if err := httpapi.Serve(ctx, srv); err != nil {
		logger.Error("server stopped", "error", err)
		code = 1
		stop()
	}
	sending.Wait()
	logger.Info("stopped")
	return code
}

// seed seeds the retry jitter.
func seed() uint64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return binary.LittleEndian.Uint64(b[:])
}

// newHandler serves only the shared health and metrics endpoints. Its /metrics carries
// the send series too (FR-OBS-02), recorded by the Sender that gets the returned Metrics:
// the registry and the series are made here, in one place the process test calls.
func newHandler(logger *slog.Logger, pool *pgxpool.Pool, ms []migrate.Migration, clk clock.Clock) (http.Handler, *sender.Metrics) {
	m := obs.NewMetrics()
	send := sender.NewMetrics(m.Registry)
	mux := http.NewServeMux()
	obs.Register(mux, logger, m, store.ReadinessChecks(pool, ms)...)
	return httpapi.Wrap(mux, logger, m, clk), send
}
