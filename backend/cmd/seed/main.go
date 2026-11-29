// Command seed loads the deterministic seed data on the first start, re-anchors the
// event times on every later start (FR-SEED-01), and exits. It runs after migrate and
// before the api and the worker (compose.yaml).
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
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
	res, err := seed.Load(ctx, pool, seed.DefaultRNGSeed, clock.System{}.Now())
	if err != nil {
		logger.Error("loading the seed", "error", err)
		return 1
	}
	if res.Loaded {
		logger.Info("seed loaded", "users", res.Users)
	} else {
		logger.Info("seed already loaded; event times re-anchored", "users", res.Users, "shift", res.Shift.String())
	}
	return 0
}
