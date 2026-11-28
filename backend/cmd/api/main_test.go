package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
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
	h := newHandler(cfg, obs.NewLogger(&logs, slog.LevelInfo, "api"), pool, ms,
		clock.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)))

	for _, path := range []string{"/healthz", "/readyz", "/api/status", "/metrics"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200; body %s", path, rec.Code, rec.Body)
		}
		if path == "/api/status" {
			var body map[string]string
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
	}
	if !strings.Contains(logs.String(), `"service":"api"`) {
		t.Errorf("access log lines do not name the service: %s", logs.String())
	}
}
