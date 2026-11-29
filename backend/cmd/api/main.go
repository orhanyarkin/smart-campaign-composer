// Command api serves the REST API on API_HTTP_ADDR, plus /healthz, /readyz and
// /metrics. `api healthcheck` probes /readyz for the Docker healthcheck.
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
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if len(args) == 1 && args[0] == "healthcheck" {
		return healthcheck(ctx, cfg.APIAddr)
	}

	logger := obs.NewLogger(os.Stdout, cfg.LogLevel, "api")
	obs.LogStart(logger, cfg)
	pool, err := store.Open(ctx, cfg.Postgres, "api")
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

	srv := httpapi.NewServer(cfg.APIAddr, newHandler(cfg, logger, pool, ms, clock.System{}), logger)
	logger.Info("listening", "addr", cfg.APIAddr)
	if err := httpapi.Serve(ctx, srv); err != nil {
		logger.Error("server stopped", "error", err)
		return 1
	}
	logger.Info("stopped")
	return 0
}

// newHandler wires the routes behind the shared middleware.
func newHandler(cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool, ms []migrate.Migration, clk clock.Clock) http.Handler {
	m := obs.NewMetrics()
	mux := http.NewServeMux()
	obs.Register(mux, logger, m, store.ReadinessChecks(pool, ms)...)
	httpapi.RegisterStatus(mux, logger, httpapi.Status{
		Ping:        pool.Ping,
		Migrations:  func(ctx context.Context) error { return migrate.Check(ctx, pool, ms) },
		SeededUsers: func(ctx context.Context) (int, error) { return seed.CountUsers(ctx, pool) },
		LLMProvider: string(cfg.LLMProvider),
	})
	return httpapi.Wrap(mux, logger, m, clk)
}

func healthcheck(ctx context.Context, addr string) int {
	url, err := obs.LocalURL(addr, "/readyz")
	if err == nil {
		err = obs.Probe(ctx, url)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "api healthcheck:", err)
		return 1
	}
	return 0
}
