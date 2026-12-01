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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/sender"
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

// The series each process registers beside the HTTP series, as cmd/api and cmd/worker
// do; their process tests check that wiring.
var (
	apiSeries    = func(m *obs.Metrics) { llm.NewMetrics(m.Registry) }
	workerSeries = func(m *obs.Metrics) { sender.NewMetrics(m.Registry) }
)

// metricsAfter serves the given requests through the shared middleware of a process
// whose own series register adds, then returns the /metrics text.
func metricsAfter(t *testing.T, register func(*obs.Metrics), targets ...string) string {
	t.Helper()
	m := obs.NewMetrics()
	register(m)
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

// requiredSeries is the FR-OBS-02 list, served by the api and the worker together.
var requiredSeries = []string{
	"scc_llm_attempts_total",
	"scc_llm_request_duration_seconds",
	"scc_deliveries_total",
	"scc_provider_requests_total",
	"scc_provider_request_duration_seconds",
	"scc_queue_depth",
	"scc_channel_paused",
	"scc_http_requests_total",
}

// Covers: FR-OBS-02
// Every series is listed with samples before anything happened, so a scrape before the
// first send or LLM call already shows it.
func TestMetrics_ExposesRequiredSeries(t *testing.T) {
	text := metricsAfter(t, apiSeries, "/healthz") + metricsAfter(t, workerSeries, "/healthz")
	for _, name := range requiredSeries {
		if !strings.Contains(text, "# TYPE "+name+" ") {
			t.Errorf("/metrics does not expose %s", name)
		}
		sample := regexp.MustCompile(`(?m)^` + name + `(_bucket|_count|_sum)?[{ ]`)
		if !sample.MatchString(text) {
			t.Errorf("/metrics lists %s with no sample", name)
		}
	}
	// A labelled series shows each value of its set at zero from the start.
	for _, line := range []string{
		`scc_deliveries_total{channel="sms",status="skipped_no_consent"} 0`,
		`scc_provider_requests_total{channel="email",result="rate_limited"} 0`,
		`scc_channel_paused{channel="email"} 0`,
		`scc_queue_depth{channel="sms"} 0`,
	} {
		if !strings.Contains(text, line+"\n") {
			t.Errorf("/metrics does not start with %s", line)
		}
	}
}

// fixedLabels are the label values the send and LLM series may carry (FR-OBS-02); the
// HTTP series' route and code are checked apart. "le" is a histogram's bucket bound.
var fixedLabels = map[string][]string{
	"channel": {"sms", "email"},
	"status":  {"accepted", "failed", "failed_validation", "skipped_no_consent", "unknown"},
	"result":  {"accepted", "permanent", "retryable", "rate_limited", "unknown"},
	"stage":   {"audience", "content"},
	"outcome": {"valid", "invalid", "refused", "error", "canceled"},
	"reason": {
		"none", "invalid_json", "schema_violation", "rule_violation", "max_tokens",
		"unexpected_stop", "refusal", "timeout", "unavailable", "request_rejected", "canceled",
	},
}

// Covers: FR-OBS-02
func TestMetrics_LabelsComeFromFixedSets(t *testing.T) {
	// The send and LLM series: no campaign, user or free-text label.
	sample := regexp.MustCompile(`(?m)^(scc_\w+)\{([^}]*)\} `)
	pair := regexp.MustCompile(`(\w+)="([^"]*)"`)
	for _, m := range sample.FindAllStringSubmatch(metricsAfter(t, apiSeries)+metricsAfter(t, workerSeries), -1) {
		if m[1] == "scc_http_requests_total" {
			continue
		}
		for _, kv := range pair.FindAllStringSubmatch(m[2], -1) {
			key, value := kv[1], kv[2]
			if key == "le" {
				continue
			}
			allowed, ok := fixedLabels[key]
			if !ok {
				t.Errorf("%s has a label %q outside the fixed sets", m[1], key)
				continue
			}
			if !slices.Contains(allowed, value) {
				t.Errorf("%s{%s=%q}: the value is not in its fixed set", m[1], key, value)
			}
		}
	}

	text := metricsAfter(t, apiSeries,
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
