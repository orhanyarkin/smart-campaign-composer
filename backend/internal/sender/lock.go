package sender

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// LockKey is the Postgres advisory lock that only one sender holds at a time ("scc-send"
// in ASCII, as an int64). The limiter and the 429 pause live in the process (D-01), so a
// second worker that sent beside the first would double the rate of every channel
// (FR-SND-02, the code tour's B4). A worker that does not hold the lock stands by.
const LockKey int64 = 0x7363632d73656e64

// lockEvery is how often a standby tries the lock, and how often the holder checks that
// its lock connection is still alive.
const lockEvery = time.Second

// lockCheckTimeout bounds the holder's check, so a connection that hangs counts as lost.
const lockCheckTimeout = 2 * time.Second

const (
	takeLockSQL  = "SELECT pg_try_advisory_lock($1)"
	checkLockSQL = "SELECT 1"
	dropLockSQL  = "SELECT pg_advisory_unlock($1)"
)

// takeLock returns a connection of its own that holds LockKey, once it does. The lock
// belongs to that session, so a pooled connection cannot hold it. It tries again every
// lockEvery while another worker holds the lock or the database cannot be reached, and
// returns nil when ctx ends.
func (s *Sender) takeLock(ctx context.Context) *pgx.Conn {
	var conn *pgx.Conn
	standing := false
	for ctx.Err() == nil {
		if conn == nil {
			c, err := pgx.ConnectConfig(ctx, s.DB.Config().ConnConfig)
			if err != nil {
				if ctx.Err() == nil {
					s.Logger.WarnContext(ctx, "taking the send lock failed; trying again", "error", err)
					sleep(ctx, claimRetry)
				}
				continue
			}
			conn = c
		}
		var held bool
		if err := conn.QueryRow(ctx, takeLockSQL, LockKey).Scan(&held); err != nil {
			s.closeLock(ctx, conn)
			conn = nil
			if ctx.Err() == nil {
				s.Logger.WarnContext(ctx, "taking the send lock failed; trying again", "error", err)
				sleep(ctx, claimRetry)
			}
			continue
		}
		if held {
			s.Logger.InfoContext(ctx, "took the send lock; sending")
			return conn
		}
		if !standing {
			s.Logger.InfoContext(ctx, "another worker holds the send lock; standing by")
			standing = true
		}
		sleep(ctx, lockEvery)
	}
	if conn != nil {
		s.closeLock(ctx, conn)
	}
	return nil
}

// holdLock checks the lock connection every lockEvery while the sender sends. When the
// connection is gone (the database restarted, or the session was ended), the lock went
// with it and another worker may take it: lost stops this sender, which then tries to
// take the lock again. Until the check notices, both may send for up to about lockEvery;
// the leases and the idempotency keys still keep a message from going twice.
func (s *Sender) holdLock(ctx context.Context, lost context.CancelFunc, conn *pgx.Conn) {
	for {
		sleep(ctx, lockEvery)
		if ctx.Err() != nil {
			return
		}
		// A stop must not cut the check short: pgx closes a connection whose query is
		// cancelled, and that would free the lock while the calls in flight are still
		// being recorded (the slice-reviewer's m2).
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lockCheckTimeout)
		_, err := conn.Exec(cctx, checkLockSQL)
		cancel()
		if err != nil && ctx.Err() == nil {
			s.Logger.WarnContext(ctx, "lost the send lock; stopping, then taking it again", "error", err)
			lost()
			return
		}
	}
}

// dropLock lets the lock go once the sender has stopped and its calls in flight are
// recorded, so a standby takes over only then.
func (s *Sender) dropLock(ctx context.Context, conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lockCheckTimeout)
	defer cancel()
	if !conn.IsClosed() {
		// Ending the session releases the lock too; the unlock only makes it immediate.
		_, _ = conn.Exec(ctx, dropLockSQL, LockKey)
	}
	s.closeLock(ctx, conn)
}

func (s *Sender) closeLock(ctx context.Context, conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lockCheckTimeout)
	defer cancel()
	_ = conn.Close(ctx)
}
