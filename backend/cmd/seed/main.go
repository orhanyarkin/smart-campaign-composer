// Command seed loads the deterministic seed data and exits. In slice 0 it is a job
// skeleton: it checks that the migrations are current and loads nothing yet. Slice 1
// adds the 5,000 users and the re-anchoring (FR-SEED-01).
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

const runTimeout = 2 * time.Minute

func main() { os.Exit(run()) }

func run() int {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		return 1
	}
	logger := obs.NewLogger(os.Stdout, cfg.LogLevel, "seed")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()

	pool, err := store.Open(ctx, cfg.Postgres, "seed")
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
	if err := migrate.Check(ctx, pool, ms); err != nil {
		logger.Error("the migrations are not current; run migrate first", "error", err)
		return 1
	}
	logger.Info("seed: nothing to load yet; slice 1 adds the users (FR-SEED-01)")
	return 0
}
