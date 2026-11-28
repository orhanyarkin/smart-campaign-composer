package store_test

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

type readiness struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func readyz(t *testing.T, pool *pgxpool.Pool, ms []migrate.Migration) (int, readiness) {
	t.Helper()
	mux := http.NewServeMux()
	obs.Register(mux, slog.New(slog.DiscardHandler), obs.NewMetrics(), store.ReadinessChecks(pool, ms)...)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
	var body readiness
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("/readyz body %q: %v", rec.Body, err)
	}
	return rec.Code, body
}

// Covers: FR-OBS-03
func TestReadyz_FailsWhenDatabaseUnavailable(t *testing.T) {
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}

	// Nothing listens on port 1.
	down, err := store.Open(t.Context(), config.Postgres{
		Host: "127.0.0.1", Port: 1, Database: "scc", User: "scc",
		Password: config.NewSecret("unused"), SSLMode: "disable",
		ConnectTimeout: time.Second, StatementTimeout: time.Second, MaxConns: 2,
	}, "test")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(down.Close)
	code, body := readyz(t, down, ms)
	if code != http.StatusServiceUnavailable || body.Status != "not_ready" || body.Checks["database"] != "failing" {
		t.Errorf("with the database down: %d %+v, want 503 not_ready with database failing", code, body)
	}

	// Reachable, but the migrations have not run: still not ready.
	pool, _ := pgtest.NewEmptyDatabase(t)
	code, body = readyz(t, pool, ms)
	if code != http.StatusServiceUnavailable || body.Checks["database"] != "ok" || body.Checks["migrations"] != "failing" {
		t.Errorf("with pending migrations: %d %+v, want 503 with database ok and migrations failing", code, body)
	}

	// Reachable and current: ready.
	if _, err := migrate.Apply(t.Context(), pool, ms); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	code, body = readyz(t, pool, ms)
	if code != http.StatusOK || body.Status != "ready" {
		t.Errorf("with a current database: %d %+v, want 200 ready", code, body)
	}
}

// Covers: NFR-REL-01
func TestStore_EverySessionHasAStatementTimeout(t *testing.T) {
	_, settings := pgtest.NewEmptyDatabase(t)
	settings.StatementTimeout = 1500 * time.Millisecond
	pool, err := store.Open(t.Context(), settings, "test")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	var timeout string
	if err := pool.QueryRow(t.Context(), "SHOW statement_timeout").Scan(&timeout); err != nil {
		t.Fatalf("SHOW statement_timeout: %v", err)
	}
	if timeout != "1500ms" {
		t.Errorf("statement_timeout = %q, want 1500ms", timeout)
	}
	// A query that would run longer is cancelled by the server, with SQLSTATE 57014
	// (query_canceled), not by some other error.
	_, err = pool.Exec(t.Context(), "SELECT pg_sleep(5)")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
		t.Errorf("a 5 s query under a 1.5 s statement timeout gave %v, want SQLSTATE 57014", err)
	}
}
