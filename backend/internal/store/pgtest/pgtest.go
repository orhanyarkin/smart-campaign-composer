// Package pgtest gives an integration test its own database on the Postgres server of
// the compose test profile (A-28). `make test` starts that server and sets the
// POSTGRES_* variables. A test that needs a database fails, never skips, when the
// server cannot be reached.
package pgtest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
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
	return newDatabase(t, "")
}

// NewDatabase creates a database with every embedded migration applied, for this test
// only, and drops it when the test ends. It is a copy of a template database that the
// first call in the test binary builds, so each package migrates once (A-28).
func NewDatabase(t testing.TB) (*pgxpool.Pool, config.Postgres) {
	t.Helper()
	tmpl, err := migratedTemplate(t)
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	return newDatabase(t, tmpl)
}

var template struct {
	once sync.Once
	name string
	err  error
}

// migratedTemplate returns the name of a database with the embedded migrations applied.
// The name carries a hash of the migrations, so the server, which outlives a test run,
// keeps one template per set of migrations and a changed file gets a new one. Test
// binaries run in parallel, so the build holds an advisory lock, and it happens under a
// temporary name that is renamed only once the migrations succeeded: a half-built
// template is never cloned.
func migratedTemplate(t testing.TB) (string, error) {
	// Settings runs outside Do: a t.Fatalf inside it would mark the Once done with no
	// template and no error.
	settings := Settings(t)
	template.once.Do(func() { template.name, template.err = buildTemplate(settings) })
	return template.name, template.err
}

func buildTemplate(settings config.Postgres) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	ms, err := migrate.Embedded()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, m := range ms {
		h.Write([]byte(m.Version + " " + m.Checksum + "\n"))
	}
	name := "tmpl_" + hex.EncodeToString(h.Sum(nil))[:16]

	admin := settings
	admin.Database = "postgres"
	adminPool, err := openAdmin(ctx, admin)
	if err != nil {
		return "", err
	}
	defer adminPool.Close()
	conn, err := adminPool.Acquire(ctx)
	if err != nil {
		return "", fmt.Errorf("connecting to build the template: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", templateLockKey); err != nil {
		return "", fmt.Errorf("taking the template lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", templateLockKey)
	}()

	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		return "", fmt.Errorf("looking for template %s: %w", name, err)
	}
	if exists {
		return name, nil
	}

	building := name + "_" + randomHex()
	// The names are hex digits only, quoted with pgx.Identifier.Sanitize called directly
	// in the SQL argument (NFR-SEC-06, D-13), as in newDatabase below.
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{building}.Sanitize()); err != nil {
		return "", fmt.Errorf("creating template %s: %w", building, err)
	}
	migrateErr := migrateDatabase(ctx, settings, building)
	if migrateErr == nil {
		_, migrateErr = conn.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{building}.Sanitize()+" RENAME TO "+pgx.Identifier{name}.Sanitize())
	}
	if migrateErr != nil {
		_, _ = conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{building}.Sanitize()+" WITH (FORCE)")
		return "", fmt.Errorf("building template %s: %w", name, migrateErr)
	}
	return name, nil
}

// migrateDatabase applies the embedded migrations to database and closes every
// connection to it, since Postgres copies a template only while nobody is connected.
func migrateDatabase(ctx context.Context, settings config.Postgres, database string) error {
	settings.Database = database
	pool, err := store.Open(ctx, settings, "pgtest")
	if err != nil {
		return err
	}
	defer pool.Close()
	ms, err := migrate.Embedded()
	if err != nil {
		return err
	}
	_, err = migrate.Apply(ctx, pool, ms)
	return err
}

// templateLockKey is the advisory lock key for building templates ("scc-tmpl" in ASCII).
const templateLockKey int64 = 0x7363632d746d706c

func openAdmin(ctx context.Context, admin config.Postgres) (*pgxpool.Pool, error) {
	adminPool, err := store.Open(ctx, admin, "pgtest")
	if err != nil {
		return nil, err
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		return nil, fmt.Errorf("the test Postgres server is not reachable (run the tests through `make test`): %w", err)
	}
	return adminPool, nil
}

func randomHex() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// newDatabase creates a database for this test, a copy of tmpl when tmpl is not empty.
func newDatabase(t testing.TB, tmpl string) (*pgxpool.Pool, config.Postgres) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin := Settings(t)
	admin.Database = "postgres"
	adminPool, err := openAdmin(ctx, admin)
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}

	name := "t_" + randomHex()
	// Postgres takes no bound parameter for a database name, so the name is generated
	// from hex digits and quoted with pgx.Identifier.Sanitize, called directly in the
	// SQL argument: the form NFR-SEC-06 and D-13 accept in this package only.
	if tmpl == "" {
		_, err = adminPool.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	} else {
		_, err = adminPool.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" TEMPLATE "+pgx.Identifier{tmpl}.Sanitize())
	}
	if err != nil {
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

// Outage takes the test database away, as a database outage would (NFR-REL-05): it
// refuses new connections and ends the open ones. The returned func brings it back, and
// runs at the test's end in any case.
func Outage(t testing.TB, settings config.Postgres) (restore func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin := settings
	admin.Database = "postgres"
	adminPool, err := openAdmin(ctx, admin)
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	// The name is one this package made; it is quoted with pgx.Identifier.Sanitize,
	// called directly in the SQL argument (NFR-SEC-06, D-13).
	if _, err := adminPool.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{settings.Database}.Sanitize()+" WITH ALLOW_CONNECTIONS false"); err != nil {
		adminPool.Close()
		t.Fatalf("pgtest: refusing connections to %s: %v", settings.Database, err)
	}
	if _, err := adminPool.Exec(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1", settings.Database); err != nil {
		t.Errorf("pgtest: ending the connections to %s: %v", settings.Database, err)
	}
	var once sync.Once
	restore = func() {
		once.Do(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if _, err := adminPool.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{settings.Database}.Sanitize()+" WITH ALLOW_CONNECTIONS true"); err != nil {
				t.Errorf("pgtest: allowing connections to %s again: %v", settings.Database, err)
			}
			adminPool.Close()
		})
	}
	t.Cleanup(restore)
	return restore
}
