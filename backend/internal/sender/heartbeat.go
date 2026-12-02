package sender

import (
	"context"
	"time"
)

// HeartbeatEvery is how often the send loop writes its heartbeat (A-23). The api counts
// a heartbeat stale after three of these (FR-OBS-01).
const HeartbeatEvery = 5 * time.Second

// heartbeatSQL writes the one heartbeat row, of the worker that holds the send lock (D-01).
const heartbeatSQL = `INSERT INTO worker_heartbeat (id, beat_at) VALUES (true, $1)
ON CONFLICT (id) DO UPDATE SET beat_at = EXCLUDED.beat_at`

// queueDepthSQL counts the deliveries that wait to be sent, per channel, for the
// scc_queue_depth series (FR-OBS-02), retries waiting out their backoff included. A send
// scheduled for later is not a backlog, so its deliveries count only once its time has
// come: the claim's own guard on the approval's send time (B-1, D-29; the
// slice-reviewer's M2).
const queueDepthSQL = `SELECT d.channel, count(*) FROM deliveries d JOIN approvals a ON a.campaign_id = d.campaign_id
WHERE d.status = 'queued' AND (a.send_at IS NULL OR a.send_at <= $1) GROUP BY d.channel`

// heartbeat writes the heartbeat right away, then every Heartbeat while the send loop
// runs, so the dashboard can tell a worker that stopped from a send that waits (D-26).
func (s *Sender) heartbeat(ctx context.Context) {
	for ctx.Err() == nil {
		if _, err := s.DB.Exec(ctx, heartbeatSQL, s.Clock.Now()); err != nil && ctx.Err() == nil {
			s.Logger.WarnContext(ctx, "writing the heartbeat failed; trying again", "error", err)
		}
		sleep(ctx, s.heartbeatEvery())
	}
}

func (s *Sender) heartbeatEvery() time.Duration {
	if s.Heartbeat > 0 {
		return s.Heartbeat
	}
	return HeartbeatEvery
}

// watchQueueDepth reads the queue depth as often as the heartbeat is written, in a loop
// of its own: a count over a long queue never delays the heartbeat, which would show the
// worker as stopped while it sends (the slice-reviewer's finding 6).
func (s *Sender) watchQueueDepth(ctx context.Context) {
	if s.Metrics == nil {
		return
	}
	for ctx.Err() == nil {
		s.readQueueDepth(ctx)
		sleep(ctx, s.heartbeatEvery())
	}
}

func (s *Sender) readQueueDepth(ctx context.Context) {
	rows, err := s.DB.Query(ctx, queueDepthSQL, s.Clock.Now())
	if err != nil {
		if ctx.Err() == nil {
			s.Logger.WarnContext(ctx, "reading the queue depth failed", "error", err)
		}
		return
	}
	defer rows.Close()
	depth := map[string]int{}
	for rows.Next() {
		var (
			ch string
			n  int
		)
		if err := rows.Scan(&ch, &n); err != nil {
			return
		}
		depth[ch] = n
	}
	if rows.Err() != nil {
		return
	}
	for _, ch := range Channels {
		s.Metrics.queueDepth.WithLabelValues(ch).Set(float64(depth[ch]))
	}
}
