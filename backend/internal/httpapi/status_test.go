package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

func statusOf(t *testing.T, pool *pgxpool.Pool, ms []migrate.Migration) (int, httpapi.StatusBody) {
	t.Helper()
	var logs bytes.Buffer
	h := testHandler(t, &logs, func(mux *http.ServeMux, logger *slog.Logger) {
		httpapi.RegisterStatus(mux, logger, httpapi.Status{
			Ping:        pool.Ping,
			Migrations:  func(ctx context.Context) error { return migrate.Check(ctx, pool, ms) },
			SeededUsers: func(ctx context.Context) (int, error) { return seed.CountUsers(ctx, pool) },
			LLMProvider: string(config.LLMMock),
		})
	})
	rec := do(t, h, http.MethodGet, "/api/status")
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var body httpapi.StatusBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("/api/status body %q: %v", rec.Body, err)
	}
	return rec.Code, body
}

// Covers: NFR-OPS-01
func TestStatusAPI_ReportsDatabaseAndMigrationState(t *testing.T) {
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	pool, _ := pgtest.NewEmptyDatabase(t)

	code, body := statusOf(t, pool, ms)
	want := httpapi.StatusBody{Database: "ok", Migrations: "pending", LLMProvider: "mock"}
	if code != http.StatusServiceUnavailable || body != want {
		t.Errorf("before migrating: %d %+v, want 503 %+v", code, body, want)
	}

	if _, err := migrate.Apply(t.Context(), pool, ms); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	code, body = statusOf(t, pool, ms)
	want = httpapi.StatusBody{Database: "ok", Migrations: "current", LLMProvider: "mock"}
	if code != http.StatusOK || body != want {
		t.Errorf("after migrating: %d %+v, want 200 %+v", code, body, want)
	}

	if _, err := seed.Load(t.Context(), pool, seed.DefaultRNGSeed, time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("seed.Load: %v", err)
	}
	code, body = statusOf(t, pool, ms)
	want = httpapi.StatusBody{Database: "ok", Migrations: "current", SeededUsers: seed.UserCount, LLMProvider: "mock"}
	if code != http.StatusOK || body != want {
		t.Errorf("after seeding: %d %+v, want 200 %+v", code, body, want)
	}

	down, err := store.Open(t.Context(), config.Postgres{
		Host: "127.0.0.1", Port: 1, Database: "scc", User: "scc",
		Password: config.NewSecret("unused"), SSLMode: "disable",
		ConnectTimeout: time.Second, StatementTimeout: time.Second, MaxConns: 1,
	}, "test")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(down.Close)
	code, body = statusOf(t, down, ms)
	want = httpapi.StatusBody{Database: "unavailable", Migrations: "unknown", LLMProvider: "mock"}
	if code != http.StatusServiceUnavailable || body != want {
		t.Errorf("with the database down: %d %+v, want 503 %+v", code, body, want)
	}
}
