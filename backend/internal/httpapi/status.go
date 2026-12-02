package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
)

// Status is what GET /api/status reports: whether the API reaches the database, whether
// the migrations are current, how many users the seed loaded, and which LLM provider is
// active. The status page reads it through nginx (NFR-OPS-01, DEL-01).
type Status struct {
	Ping        func(ctx context.Context) error
	Migrations  func(ctx context.Context) error // nil when current; wraps migrate.ErrPending when pending
	SeededUsers func(ctx context.Context) (int, error)
	// Worker reads the worker's heartbeat (FR-OBS-01, A-23).
	Worker      func(ctx context.Context) (store.Worker, error)
	LLMProvider string
}

// StatusBody is the JSON answer. The status is 200 when the database is ok and the
// migrations are current, and 503 otherwise, with the same shape. A 503 here is a
// health report, not a failed request, so it keeps these fields instead of the error
// envelope (NFR-REL-01): the status page shows which dependency is down.
type StatusBody struct {
	Database    string `json:"database"`     // ok | unavailable
	Migrations  string `json:"migrations"`   // current | pending | unknown
	SeededUsers int    `json:"seeded_users"` // 0 until the migrations are current and the seed ran
	LLMProvider string `json:"llm_provider"`
	// Worker is the send loop's heartbeat; null until the migrations are current. A
	// stale heartbeat does not fail the report: the api itself is up.
	Worker *store.Worker `json:"worker"`
}

const statusTimeout = 2 * time.Second

// RegisterStatus adds GET /api/status to mux.
func RegisterStatus(mux obs.Mux, logger *slog.Logger, s Status) {
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), statusTimeout)
		defer cancel()
		body := StatusBody{Database: "ok", Migrations: "current", LLMProvider: s.LLMProvider}
		switch err := s.Ping(ctx); {
		case err != nil:
			logger.WarnContext(ctx, "status: database unreachable", "request_id", RequestID(ctx), "error", err)
			body.Database, body.Migrations = "unavailable", "unknown"
		default:
			if err := s.Migrations(ctx); err != nil {
				body.Migrations = "unknown"
				if errors.Is(err, migrate.ErrPending) {
					body.Migrations = "pending"
				}
				logger.WarnContext(ctx, "status: migrations not current", "request_id", RequestID(ctx), "error", err)
				break
			}
			// The users table exists only once the migrations are current. A failed count
			// leaves 0 and does not fail the report: the database itself answered.
			n, err := s.SeededUsers(ctx)
			if err != nil {
				logger.WarnContext(ctx, "status: counting the seeded users", "request_id", RequestID(ctx), "error", err)
			}
			body.SeededUsers = n
			if w, err := s.Worker(ctx); err != nil {
				logger.WarnContext(ctx, "status: reading the worker's heartbeat", "request_id", RequestID(ctx), "error", err)
			} else {
				body.Worker = &w
			}
		}
		status := http.StatusOK
		if body.Database != "ok" || body.Migrations != "current" {
			status = http.StatusServiceUnavailable
		}
		WriteJSON(w, status, body)
	})
}
