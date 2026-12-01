// Package httpapi holds the HTTP plumbing every process shares: the JSON error
// envelope, panic recovery, request ids, access logs, the request metric and a server
// with timeouts (NFR-REL-01, FR-OBS-02).
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
)

// Error is the body of every API error: {code, message, details}. Code is a stable
// machine-readable word; message is safe to show. Neither ever carries a stack trace,
// SQL or personal data (NFR-REL-01).
type Error struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the error envelope. details may be nil.
func WriteError(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	WriteJSON(w, status, Error{Code: code, Message: message, Details: details})
}

// InternalError logs err with the request id and answers a generic 500. The error text
// stays in the log, which holds ids only, never in the response.
func InternalError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	id := RequestID(r.Context())
	logger.ErrorContext(r.Context(), "request failed", "request_id", id, "error", err)
	WriteError(w, http.StatusInternalServerError, "internal", "Beklenmeyen bir hata oluştu.",
		map[string]any{"request_id": id})
}

type ctxKey struct{}

// RequestID returns the id the middleware gave this request, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// validRequestID accepts an incoming X-Request-ID only if it is short and plain.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

func newRequestID() string {
	var b [12]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails on supported platforms
	return hex.EncodeToString(b[:])
}

// Wrap puts the shared middleware around h, outermost first: request id, metrics and
// access log, panic recovery, then JSON for the mux's own 404 and 405 answers.
func Wrap(h http.Handler, logger *slog.Logger, m *obs.Metrics, clk clock.Clock) http.Handler {
	return withRequestID(observe(recoverPanics(jsonMuxErrors(h), logger), logger, m, clk))
}

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if !validRequestID.MatchString(id) {
			id = newRequestID()
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
	})
}

var quietRoutes = map[string]bool{"GET /healthz": true, "GET /readyz": true, "GET /metrics": true}

// observe counts the request by route pattern and status, and writes one access log
// line. It logs the pattern, never the raw path or query, which can carry tokens.
func observe(next http.Handler, logger *slog.Logger, m *obs.Metrics, clk clock.Clock) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := clk.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		// ServeMux sets r.Pattern on this same request when a pattern matched.
		route := r.Pattern
		if route == "" {
			route = obs.UnmatchedRoute
		}
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		m.HTTPRequests.WithLabelValues(route, strconv.Itoa(status)).Inc()
		// Healthchecks and scrapes come every few seconds; they log at debug only.
		level := slog.LevelInfo
		if quietRoutes[route] {
			level = slog.LevelDebug
		}
		logger.Log(r.Context(), level, "http request",
			"request_id", RequestID(r.Context()),
			"method", r.Method,
			"route", route,
			"status", status,
			"duration_ms", clk.Now().Sub(start).Milliseconds(),
		)
	})
}

// recoverPanics turns a panic into a logged error and a generic 500. The panic value
// and stack go to the log only.
func recoverPanics(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler { //nolint:errorlint // the sentinel is compared by identity, as net/http does
				panic(v)
			}
			InternalError(w, r, logger, fmt.Errorf("panic: %v\n%s", v, debug.Stack()))
		}()
		next.ServeHTTP(w, r)
	})
}

// jsonMuxErrors replaces the plain-text 404 and 405 answers of http.ServeMux with the
// JSON envelope. Handlers that write their own JSON errors are left alone.
func jsonMuxErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&muxErrorWriter{ResponseWriter: w}, r)
	})
}

type muxErrorWriter struct {
	http.ResponseWriter
	swallow bool
}

func (w *muxErrorWriter) WriteHeader(status int) {
	if (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) &&
		strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		code, msg := "not_found", "Böyle bir adres yok."
		if status == http.StatusMethodNotAllowed {
			code, msg = "method_not_allowed", "Bu adres bu yöntemi desteklemiyor."
		}
		WriteError(w.ResponseWriter, status, code, msg, nil)
		w.swallow = true
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *muxErrorWriter) Write(b []byte) (int, error) {
	if w.swallow {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

func (w *muxErrorWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// statusWriter remembers the status code for the metric and the log line.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Server timeouts. A slow client cannot hold a connection open forever. Streaming
// handlers (SSE, later slices) extend their own write deadline through
// http.ResponseController.
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
	// ShutdownTimeout is how long in-flight requests get after SIGTERM (NFR-REL-03).
	ShutdownTimeout = 10 * time.Second
)

// NewServer returns an http.Server with the timeouts above. Its requests can tell when
// it starts to shut down (Stopping), so a stream that would stay open as long as its page
// does ends then, instead of holding the shutdown to its timeout.
func NewServer(addr string, h http.Handler, logger *slog.Logger) *http.Server {
	stopping := make(chan struct{})
	srv := &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    1 << 16,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(context.Background(), stoppingKey{}, (<-chan struct{})(stopping))
		},
	}
	var once sync.Once
	srv.RegisterOnShutdown(func() { once.Do(func() { close(stopping) }) })
	return srv
}

type stoppingKey struct{}

// Stopping returns a channel that is closed when the server serving the request whose
// context this is begins to shut down. A long-lived stream (the dashboard's) ends on it;
// an ordinary request does not need it, since Shutdown waits for it to finish. Outside
// such a server it returns nil, which never closes.
func Stopping(ctx context.Context) <-chan struct{} {
	ch, _ := ctx.Value(stoppingKey{}).(<-chan struct{})
	return ch
}

// Serve runs srv until ctx is done, then shuts it down gracefully.
func Serve(ctx context.Context, srv *http.Server) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", srv.Addr, err)
	}
	errs := make(chan error, 1)
	go func() { errs <- srv.Serve(ln) }()

	select {
	case err := <-errs:
		return fmt.Errorf("serving on %s: %w", srv.Addr, err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutting down %s: %w", srv.Addr, err)
	}
	if err := <-errs; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving on %s: %w", srv.Addr, err)
	}
	return nil
}
