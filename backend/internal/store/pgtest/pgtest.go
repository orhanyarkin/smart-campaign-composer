// Package pgtest gives an integration test its own database on the Postgres server of
// the compose test profile (A-28). `make test` starts that server and sets the
// POSTGRES_* variables. A test that needs a database fails, never skips, when the
// server cannot be reached.
package pgtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
)

// Settings returns the test server's connection settings from the environment.
func Settings(t testing.TB) config.Postgres {
	t.Helper()
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		t.Fatalf("pgtest: loading the test environment (run the tests through `make test`): %v", err)
	}
	return cfg.Postgres
}

// NewEmptyDatabase creates a database with nothing in it, for this test only, and drops
// it when the test ends. It returns a pool for it and its settings.
func NewEmptyDatabase(t testing.TB) (*pgxpool.Pool, config.Postgres) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin := Settings(t)
	admin.Database = "postgres"
	adminPool, err := store.Open(ctx, admin, "pgtest")
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatalf("pgtest: the test Postgres server is not reachable (run the tests through `make test`): %v", err)
	}

	var b [8]byte
	_, _ = rand.Read(b[:])
	name := "t_" + hex.EncodeToString(b[:])
	// Postgres takes no bound parameter for a database name, so the name is generated
	// from hex digits and quoted with pgx.Identifier.Sanitize, called directly in the
	// SQL argument: the form NFR-SEC-06 and D-13 accept in this package only.
	if _, err := adminPool.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		adminPool.Close()
		t.Fatalf("pgtest: creating database %s: %v", name, err)
	}

	settings := admin
	settings.Database = name
	pool, err := store.Open(ctx, settings, "test")
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := adminPool.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Errorf("pgtest: dropping database %s: %v", name, err)
		}
		adminPool.Close()
	})
	return pool, settings
}
