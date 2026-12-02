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
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/openapitest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// statusNow is the api's clock in the status tests.
var statusNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// statusOf asks for the status, and sets the heartbeat aside, so the rest compares as a
// value; whether a heartbeat came is in the report's Worker.Stale, which
// TestStatus_ReportsTheWorkerHeartbeat checks.
func statusOf(t *testing.T, pool *pgxpool.Pool, ms []migrate.Migration) (int, httpapi.StatusBody) {
	t.Helper()
	code, body := statusAt(t, pool, ms)
	body.Worker = nil
	return code, body
}

func statusAt(t *testing.T, pool *pgxpool.Pool, ms []migrate.Migration) (int, httpapi.StatusBody) {
	t.Helper()
	var logs bytes.Buffer
	h := testHandler(t, &logs, func(mux *http.ServeMux, logger *slog.Logger) {
		httpapi.RegisterStatus(mux, logger, httpapi.Status{
			Ping:        pool.Ping,
			Migrations:  func(ctx context.Context) error { return migrate.Check(ctx, pool, ms) },
			SeededUsers: func(ctx context.Context) (int, error) { return seed.CountUsers(ctx, pool) },
			Worker: func(ctx context.Context) (store.Worker, error) {
				return store.Heartbeat(ctx, pool, statusNow, time.UTC)
			},
			LLMProvider: string(config.LLMMock),
		})
	})
	rec := do(t, openapitest.Handler(t, h), http.MethodGet, "/api/status")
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

// Covers: FR-OBS-01
// The status page says whether the send loop runs: no heartbeat yet, a fresh one, and
// one past 15 s, which does not fail the report (A-23).
func TestStatus_ReportsTheWorkerHeartbeat(t *testing.T) {
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	pool, _ := pgtest.NewEmptyDatabase(t)
	if code, body := statusAt(t, pool, ms); code != http.StatusServiceUnavailable || body.Worker != nil {
		t.Fatalf("before migrating: %d, worker %+v; want no heartbeat read", code, body.Worker)
	}
	if _, err := migrate.Apply(t.Context(), pool, ms); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	code, body := statusAt(t, pool, ms)
	if code != http.StatusOK || body.Worker == nil || !body.Worker.Stale || body.Worker.LastBeatAt != nil {
		t.Fatalf("no heartbeat yet: %d, worker %+v; want 200 and a stale worker that never beat", code, body.Worker)
	}
	for _, c := range []struct {
		age   time.Duration
		stale bool
	}{{3 * time.Second, false}, {15 * time.Second, false}, {16 * time.Second, true}} {
		if _, err := pool.Exec(t.Context(),
			"INSERT INTO worker_heartbeat (id, beat_at) VALUES (true, $1) ON CONFLICT (id) DO UPDATE SET beat_at = $1",
			statusNow.Add(-c.age)); err != nil {
			t.Fatal(err)
		}
		code, body := statusAt(t, pool, ms)
		w := body.Worker
		if code != http.StatusOK || w == nil || w.Stale != c.stale || w.AgeSeconds == nil ||
			*w.AgeSeconds != int(c.age/time.Second) || w.LastBeatAt == nil {
			t.Errorf("heartbeat %s old: %d, worker %+v; want 200, stale %v", c.age, code, w, c.stale)
		}
	}
}
