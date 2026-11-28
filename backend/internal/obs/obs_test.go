package obs_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
)

func get(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
	return rec
}

// failing is a readiness check whose error text must stay out of the response.
var failing = obs.Check{Name: "database", Run: func(context.Context) error {
	return errors.New("dial tcp 10.0.0.5:5432: connect: connection refused")
}}

// Covers: FR-OBS-03
func TestHealthz_OKWithoutDependencies(t *testing.T) {
	mux := http.NewServeMux()
	obs.Register(mux, slog.New(slog.DiscardHandler), obs.NewMetrics(), failing)

	rec := get(t, mux, "/healthz")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("/healthz with a failing dependency: %d %s, want 200 {\"status\":\"ok\"}", rec.Code, rec.Body)
	}

	// /readyz does report the dependency, by name only.
	rec = get(t, mux, "/readyz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz with a failing dependency: %d, want 503", rec.Code)
	}
	var body struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("/readyz body: %v", err)
	}
	if body.Status != "not_ready" || body.Checks["database"] != "failing" {
		t.Errorf("/readyz body = %+v, want not_ready with database failing", body)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("/readyz leaks the check's error: %s", rec.Body)
	}
}

// metricsAfter serves the given requests through the shared middleware, then returns
// the /metrics text.
func metricsAfter(t *testing.T, targets ...string) string {
	t.Helper()
	m := obs.NewMetrics()
	mux := http.NewServeMux()
	logger := slog.New(slog.DiscardHandler)
	obs.Register(mux, logger, m)
	mux.HandleFunc("GET /api/campaigns/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	h := httpapi.Wrap(mux, logger, m, clock.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)))
	for _, target := range targets {
		get(t, h, target)
	}
	body, err := io.ReadAll(get(t, mux, "/metrics").Body)
	if err != nil {
		t.Fatalf("reading /metrics: %v", err)
	}
	return string(body)
}

// requiredSeries grows with each slice; slice 7 completes the FR-OBS-02 list.
var requiredSeries = []string{
	"scc_http_requests_total",
}

// Covers: FR-OBS-02
func TestMetrics_ExposesRequiredSeries(t *testing.T) {
	text := metricsAfter(t, "/healthz")
	for _, name := range requiredSeries {
		if !strings.Contains(text, "# TYPE "+name+" ") {
			t.Errorf("/metrics does not expose %s", name)
		}
	}
}

// Covers: FR-OBS-02
func TestMetrics_LabelsComeFromFixedSets(t *testing.T) {
	text := metricsAfter(t,
		"/api/campaigns/0b9c6c1e-1111-4222-8333-444455556666",
		"/r/Ab3dE9xQ?url=https://evil.example",
		"/unsubscribe/jane@example.com",
		"/healthz",
	)

	allowedRoutes := map[string]bool{
		"GET /api/campaigns/{id}": true,
		"GET /healthz":            true,
		"GET /readyz":             true,
		"GET /metrics":            true,
		obs.UnmatchedRoute:        true,
	}
	series := regexp.MustCompile(`(?m)^scc_http_requests_total\{code="([^"]*)",route="([^"]*)"\} `)
	matches := series.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		t.Fatalf("no scc_http_requests_total samples in:\n%s", text)
	}
	for _, m := range matches {
		code, route := m[1], m[2]
		if !regexp.MustCompile(`^[1-5][0-9][0-9]$`).MatchString(code) {
			t.Errorf("code label %q is not an HTTP status", code)
		}
		if !allowedRoutes[route] {
			t.Errorf("route label %q is not a registered pattern", route)
		}
	}
	for _, raw := range []string{"0b9c6c1e", "Ab3dE9xQ", "evil.example", "jane@example.com"} {
		if strings.Contains(text, raw) {
			t.Errorf("a raw path value %q leaked into the metrics", raw)
		}
	}
}
