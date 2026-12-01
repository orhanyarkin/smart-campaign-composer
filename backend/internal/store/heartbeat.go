package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HeartbeatStale is the age past which the worker's heartbeat says that its send loop
// stopped: three of its 5 s beats missed (A-23, FR-OBS-01).
const HeartbeatStale = 15 * time.Second

// Worker is the worker's heartbeat, as the dashboard and the status page report it
// (FR-OBS-01).
type Worker struct {
	// LastBeatAt is the last heartbeat (RFC 3339 in the zone asked for), null when the
	// worker never ran.
	LastBeatAt *string `json:"last_beat_at"`
	// AgeSeconds is how old that heartbeat is, in whole seconds, on the reader's clock.
	AgeSeconds *int `json:"age_seconds"`
	// Stale is set when the heartbeat is older than HeartbeatStale, or never came.
	Stale bool `json:"stale"`
}

const heartbeatSQL = "SELECT beat_at FROM worker_heartbeat WHERE id"

// Heartbeat reads the worker's heartbeat as of now, its time in zone.
func Heartbeat(ctx context.Context, db *pgxpool.Pool, now time.Time, zone *time.Location) (Worker, error) {
	var at time.Time
	err := db.QueryRow(ctx, heartbeatSQL).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return Worker{Stale: true}, nil
	}
	if err != nil {
		return Worker{}, fmt.Errorf("reading the worker's heartbeat: %w", err)
	}
	if zone == nil {
		zone = time.UTC
	}
	s := at.In(zone).Format(time.RFC3339)
	age := max(0, int(now.Sub(at)/time.Second))
	return Worker{LastBeatAt: &s, AgeSeconds: &age, Stale: now.Sub(at) > HeartbeatStale}, nil
}
