// Command mockprovider is the mock SMS and email provider. In slice 0 it serves only
// /healthz, /readyz and /metrics on MOCK_PROVIDER_HTTP_ADDR; slice 5 adds the send API.
// `mockprovider healthcheck` probes /healthz for the Docker healthcheck.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	cfg, err := config.LoadMockProvider(os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mockprovider:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if len(args) == 1 && args[0] == "healthcheck" {
		url, err := obs.LocalURL(cfg.Addr, "/healthz")
		if err == nil {
			err = obs.Probe(ctx, url)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "mockprovider healthcheck:", err)
			return 1
		}
		return 0
	}

	logger := obs.NewLogger(os.Stdout, cfg.LogLevel, "mock-provider")
	logger.Info("starting", "app_env", cfg.AppEnv, "addr", cfg.Addr)
	srv := httpapi.NewServer(cfg.Addr, newHandler(logger, clock.System{}), logger)
	if err := httpapi.Serve(ctx, srv); err != nil {
		logger.Error("server stopped", "error", err)
		return 1
	}
	logger.Info("stopped")
	return 0
}

func newHandler(logger *slog.Logger, clk clock.Clock) http.Handler {
	m := obs.NewMetrics()
	mux := http.NewServeMux()
	obs.Register(mux, logger, m)
	return httpapi.Wrap(mux, logger, m, clk)
}
