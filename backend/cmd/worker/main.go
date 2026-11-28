// Command worker will send the queued messages (slice 5). For now it serves /healthz,
// /readyz and /metrics on WORKER_HTTP_ADDR and waits for a stop signal.
// `worker healthcheck` probes /readyz for the Docker healthcheck.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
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
	logger.Info("starting", "config", cfg)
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

	srv := httpapi.NewServer(cfg.WorkerAddr, newHandler(logger, pool, ms, clock.System{}), logger)
	logger.Info("listening", "addr", cfg.WorkerAddr)
	if err := httpapi.Serve(ctx, srv); err != nil {
		logger.Error("server stopped", "error", err)
		return 1
	}
	logger.Info("stopped")
	return 0
}

// newHandler serves only the shared health and metrics endpoints.
func newHandler(logger *slog.Logger, pool *pgxpool.Pool, ms []migrate.Migration, clk clock.Clock) http.Handler {
	m := obs.NewMetrics()
	mux := http.NewServeMux()
	obs.Register(mux, logger, m, store.ReadinessChecks(pool, ms)...)
	return httpapi.Wrap(mux, logger, m, clk)
}
