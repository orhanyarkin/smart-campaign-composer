-- 0009 the worker's heartbeat (FR-OBS-01, A-23, D-26): the send loop writes it every
-- 5 s, and the dashboard and the status page say so when it is more than 15 s old.

CREATE TABLE worker_heartbeat (
	-- One worker sends (D-01), so the table holds one row.
	id      boolean PRIMARY KEY DEFAULT true CHECK (id),
	beat_at timestamptz NOT NULL
);
