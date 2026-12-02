package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/openapitest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// Covers: FR-OBS-03, NFR-OPS-01
func TestAPIProcess_ServesHealthReadinessMetricsAndStatus(t *testing.T) {
	pool, settings := pgtest.NewEmptyDatabase(t)
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	if _, err := migrate.Apply(t.Context(), pool, ms); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	cfg := config.Config{AppEnv: config.EnvTest, Postgres: settings, LLMProvider: config.LLMMock}
	var logs bytes.Buffer
	h := mustHandler(t, cfg, obs.NewLogger(&logs, slog.LevelInfo, "api"), pool, ms,
		clock.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)))

	for _, path := range []string{"/healthz", "/readyz", "/api/status", "/metrics"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200; body %s", path, rec.Code, rec.Body)
		}
		if path == "/api/status" {
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("/api/status: %v", err)
			}
			if body["database"] != "ok" || body["migrations"] != "current" || body["llm_provider"] != "mock" {
				t.Errorf("/api/status = %v", body)
			}
		}
		if path == "/metrics" && !strings.Contains(rec.Body.String(), `route="GET /api/status"`) {
			t.Errorf("/metrics does not count the earlier /api/status request")
		}
		// The api serves the LLM series (FR-OBS-02).
		if path == "/metrics" && !strings.Contains(rec.Body.String(), "# TYPE scc_llm_attempts_total ") {
			t.Errorf("/metrics does not serve the LLM series")
		}
	}
	if !strings.Contains(logs.String(), `"service":"api"`) {
		t.Errorf("access log lines do not name the service: %s", logs.String())
	}
}

// Covers: NFR-SEC-04
func TestConfig_APIKeyNeverAppearsInLogsOrResponses(t *testing.T) {
	const key = "sk-ant-api03-test-key-that-must-never-be-printed"
	pool, settings := pgtest.NewEmptyDatabase(t)
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	if _, err := migrate.Apply(t.Context(), pool, ms); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// The configuration as the process loads it: the test environment, a key set, and
	// this test's database. The provider stays the mock, so no test reaches a real API
	// once the adapter exists (NFR-TST-01); the key is loaded and logged either way.
	overrides := map[string]string{"ANTHROPIC_API_KEY": key, "POSTGRES_DB": settings.Database}
	cfg, err := config.Load(func(k string) (string, bool) {
		if v, ok := overrides[k]; ok {
			return v, true
		}
		return os.LookupEnv(k)
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	secrets := []string{key, cfg.Postgres.Password.Reveal()}

	var logs, responses bytes.Buffer
	logger := obs.NewLogger(&logs, slog.LevelDebug, "api")
	obs.LogStart(logger, cfg)
	clk := clock.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	call := func(h http.Handler, method, path string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, nil))
		if rec.Code != want {
			t.Errorf("%s %s = %d, want %d; body %s", method, path, rec.Code, want, rec.Body)
		}
		responses.Write(rec.Body.Bytes())
		for name, values := range rec.Header() {
			responses.WriteString(name + ": " + strings.Join(values, ",") + "\n")
		}
	}

	// The real routes, healthy.
	h := mustHandler(t, cfg, logger, pool, ms, clk)
	for _, path := range []string{"/healthz", "/readyz", "/api/status", "/metrics"} {
		call(h, http.MethodGet, path, http.StatusOK)
	}
	call(h, http.MethodGet, "/api/no-such-route", http.StatusNotFound)
	call(h, http.MethodPost, "/api/status", http.StatusMethodNotAllowed)

	// The failure path: the database refuses connections, so the connection error,
	// which names the server, is logged.
	down := cfg.Postgres
	down.Port = 1
	downPool, err := store.Open(t.Context(), down, "api")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer downPool.Close()
	hDown := mustHandler(t, cfg, logger, downPool, ms, clk)
	call(hDown, http.MethodGet, "/readyz", http.StatusServiceUnavailable)
	call(hDown, http.MethodGet, "/api/status", http.StatusServiceUnavailable)
	if !strings.Contains(logs.String(), "readiness check failed") || !strings.Contains(logs.String(), "status: database unreachable") {
		t.Fatalf("the database errors were not logged, so the failure path was not tested: %s", logs.String())
	}

	for i, secret := range secrets {
		if strings.Contains(responses.String(), secret) {
			t.Errorf("secret %d appears in an API response", i)
		}
		if strings.Contains(logs.String(), secret) {
			t.Errorf("secret %d appears in the logs", i)
		}
	}
	for _, want := range []string{`"anthropic_api_key":"[redacted]"`, `"postgres_password":"[redacted]"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the startup line does not show %s: %s", want, logs.String())
		}
	}
}

// mustHandler builds the api handler or fails the test.
func mustHandler(t *testing.T, cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool, ms []migrate.Migration, clk clock.Clock) http.Handler {
	t.Helper()
	h, err := newHandler(cfg, logger, pool, ms, clk)
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}
	// Every answer is checked against the OpenAPI document (D-27).
	return openapitest.Handler(t, h)
}
