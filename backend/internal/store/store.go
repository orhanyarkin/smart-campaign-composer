// Package store owns the Postgres connection pool. SQL is hand-written with bound
// values; nothing here formats SQL from data (NFR-SEC-02, enforced by lint).
package store

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
)

// idleInTransactionTimeout ends a session that leaves a transaction open.
const idleInTransactionTimeout = time.Minute

// pingTimeout bounds one readiness ping.
const pingTimeout = time.Second

// Open returns a pool for the configured database. It does not connect yet, so a
// process can start while the database is down; /readyz reports it. Every session gets
// the configured statement_timeout, so no query runs unbounded (NFR-REL-01).
func Open(ctx context.Context, p config.Postgres, application string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(connString(p))
	if err != nil {
		// The parse error can quote the connection string, so it is not wrapped.
		return nil, errors.New("the Postgres settings do not form a valid connection string")
	}
	cfg.MaxConns = int32(p.MaxConns) //nolint:gosec // G115: config caps MaxConns at 100
	cfg.ConnConfig.ConnectTimeout = p.ConnectTimeout
	cfg.ConnConfig.RuntimeParams["application_name"] = application
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(p.StatementTimeout.Milliseconds(), 10)
	cfg.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] =
		strconv.FormatInt(idleInTransactionTimeout.Milliseconds(), 10)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("creating the Postgres pool: %w", err)
	}
	return pool, nil
}

// connString builds the URL. It holds the password, so it only ever goes to pgx.
func connString(p config.Postgres) string {
	q := url.Values{}
	q.Set("sslmode", p.SSLMode)
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(p.User, p.Password.Reveal()),
		Host:     net.JoinHostPort(p.Host, strconv.Itoa(p.Port)),
		Path:     "/" + p.Database,
		RawQuery: q.Encode(),
	}
	return u.String()
}

// ReadinessChecks are the /readyz checks of a process that uses the database: it is
// reachable, and its migrations are current (FR-OBS-03).
func ReadinessChecks(pool *pgxpool.Pool, migrations []migrate.Migration) []obs.Check {
	return []obs.Check{
		{Name: "database", Run: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, pingTimeout)
			defer cancel()
			return pool.Ping(ctx)
		}},
		{Name: "migrations", Run: func(ctx context.Context) error {
			return migrate.Check(ctx, pool, migrations)
		}},
	}
}
