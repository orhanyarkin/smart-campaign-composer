// Command migrate applies the embedded migrations and exits (NFR-REL-04). Compose runs
// it once before the api, worker and seed start; running it again is a no-op.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
)

// runTimeout bounds the whole run, lock wait included.
const runTimeout = 2 * time.Minute

func main() { os.Exit(run()) }

func run() int {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		return 1
	}
	logger := obs.NewLogger(os.Stdout, cfg.LogLevel, "migrate")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()

	pool, err := store.Open(ctx, cfg.Postgres, "migrate")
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
	applied, err := migrate.Apply(ctx, pool, ms)
	if err != nil {
		logger.Error("migrating", "applied", applied, "error", err)
		return 1
	}
	logger.Info("migrations current", "applied", applied, "known", len(ms))
	return 0
}
