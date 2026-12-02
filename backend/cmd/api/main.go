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
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/anthropic"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/mock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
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

	h, err := newHandler(cfg, logger, pool, ms, clock.System{})
	if err != nil {
		logger.Error("building the handler", "error", err)
		return 1
	}
	srv := httpapi.NewServer(cfg.APIAddr, h, logger)
	logger.Info("listening", "addr", cfg.APIAddr)
	if err := httpapi.Serve(ctx, srv); err != nil {
		logger.Error("server stopped", "error", err)
		return 1
	}
	logger.Info("stopped")
	return 0
}

// newHandler wires the routes behind the shared middleware.
func newHandler(cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool, ms []migrate.Migration, clk clock.Clock) (http.Handler, error) {
	m := obs.NewMetrics()
	mux := http.NewServeMux()
	if err := register(mux, m, cfg, logger, pool, ms, clk); err != nil {
		return nil, err
	}
	return httpapi.Wrap(mux, logger, m, clk), nil
}

// register adds every route of the api to mux. backend/api/openapi.yaml describes each
// of them, and the route test runs this function to keep the two equal (D-27).
func register(mux obs.Mux, m *obs.Metrics, cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool, ms []migrate.Migration, clk clock.Clock) error {
	client, streamer, err := llmClients(cfg, clk)
	if err != nil {
		return err
	}
	llmMetrics := llm.NewMetrics(m.Registry)
	api := &campaign.API{
		DB: pool, Clock: clk, Logger: logger,
		Audience: &campaign.Audience{
			DB: pool, Clock: clk, Logger: logger, Client: client, Metrics: llmMetrics,
			Call: cfg.LLM.Audience, StageTimeout: cfg.LLM.StageTimeout, Zone: cfg.DisplayZone,
		},
		Content: &campaign.Content{
			DB: pool, Clock: clk, Logger: logger, Client: streamer, Metrics: llmMetrics,
			Call: cfg.LLM.Content, StageTimeout: cfg.LLM.StageTimeout, Settings: cfg.Content.Settings(),
		},
		Approvals: &campaign.Approvals{
			DB: pool, Clock: clk, Settings: cfg.Content.Settings(), Zone: cfg.DisplayZone,
		},
	}
	api.Register(mux)
	obs.Register(mux, logger, m, store.ReadinessChecks(pool, ms)...)
	httpapi.RegisterStatus(mux, logger, httpapi.Status{
		Ping:        pool.Ping,
		Migrations:  func(ctx context.Context) error { return migrate.Check(ctx, pool, ms) },
		SeededUsers: func(ctx context.Context) (int, error) { return seed.CountUsers(ctx, pool) },
		Worker: func(ctx context.Context) (store.Worker, error) {
			return store.Heartbeat(ctx, pool, clk.Now(), cfg.DisplayZone)
		},
		LLMProvider: string(cfg.LLMProvider),
	})
	return nil
}

// demoPace is the pause between the demo LLM's streamed pieces, so the copy fills the
// screen at about the speed Claude writes it.
const demoPace = 25 * time.Millisecond

// llmClients returns the LLM of both calls: the demo LLM by default, or the Anthropic
// adapter when LLM_PROVIDER=anthropic (A-06). The audience call gets it per catalog,
// since the demo needs the city names; the content call streams.
func llmClients(cfg config.Config, clk clock.Clock) (func(segment.Catalog) llm.Client, llm.Streamer, error) {
	if cfg.LLMProvider != config.LLMAnthropic {
		demo := mock.NewDemo(nil)
		demo.Pace = demoPace
		return func(cat segment.Catalog) llm.Client { return mock.NewDemo(cat.Cities) }, demo, nil
	}
	c, err := anthropic.New(anthropic.Options{APIKey: cfg.AnthropicAPIKey, MaxRetries: cfg.LLM.MaxRetries, Clock: clk})
	if err != nil {
		return nil, nil, err
	}
	return func(segment.Catalog) llm.Client { return c }, c, nil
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
