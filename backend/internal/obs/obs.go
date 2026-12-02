// Package obs holds what every process shares for observability: the JSON logger, the
// Prometheus registry with the HTTP series, and the /healthz, /readyz and /metrics
// endpoints (FR-OBS-02, FR-OBS-03, NFR-SEC-03).
package obs

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// NewLogger returns a JSON logger that tags every line with the service name. Log ids,
// never names, email addresses or phone numbers (NFR-SEC-03).
func NewLogger(w io.Writer, level slog.Level, service string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})).With("service", service)
}

// LogStart writes the line the api and the worker log first: "starting", with their
// settings. The settings print themselves through slog.LogValuer, so their
// secrets show as "[redacted]" (NFR-SEC-04).
func LogStart(logger *slog.Logger, settings slog.LogValuer) {
	logger.Info("starting", "config", settings)
}

// UnmatchedRoute is the route label for a request that matched no pattern. The raw path
// is never a label, so labels stay a fixed set (FR-OBS-02).
const UnmatchedRoute = "unmatched"

// Metrics is a process's Prometheus registry and the series it records.
type Metrics struct {
	Registry *prometheus.Registry
	// HTTPRequests counts requests by route pattern and status code.
	HTTPRequests *prometheus.CounterVec
}

// NewMetrics returns a fresh registry with the Go and process collectors and the
// HTTP series.
func NewMetrics() *Metrics {
	m := &Metrics{
		Registry: prometheus.NewRegistry(),
		HTTPRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "scc_http_requests_total",
			Help: "HTTP requests by route pattern and status code.",
		}, []string{"route", "code"}),
	}
	m.Registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.HTTPRequests,
	)
	return m
}

// Check is one readiness dependency, such as the database or the migration state.
type Check struct {
	Name string
	// Run returns nil when the dependency is ready.
	Run func(ctx context.Context) error
}

// readyTimeout bounds all readiness checks together.
const readyTimeout = 2 * time.Second

// Mux is what the processes add their routes to: an *http.ServeMux, or in the api's
// route test a wrapper that also records each pattern, so the test compares the routes
// the api really registers with its OpenAPI document (D-27).
type Mux interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// Register adds GET /healthz, GET /readyz and GET /metrics to mux.
//   - /healthz says the process is up. It checks nothing else.
//   - /readyz runs every check and answers 503 when one fails. The body names the
//     failed checks but never carries their errors, which are logged instead.
func Register(mux Mux, logger *slog.Logger, m *Metrics, checks ...Check) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		results := make(map[string]string, len(checks))
		status := http.StatusOK
		for _, c := range checks {
			if err := c.Run(ctx); err != nil {
				logger.WarnContext(ctx, "readiness check failed", "check", c.Name, "error", err)
				results[c.Name] = "failing"
				status = http.StatusServiceUnavailable
				continue
			}
			results[c.Name] = "ok"
		}
		body := map[string]any{"status": "ready", "checks": results}
		if status != http.StatusOK {
			body["status"] = "not_ready"
		}
		writeJSON(w, status, body)
	})

	mux.Handle("GET /metrics", promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{}))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
