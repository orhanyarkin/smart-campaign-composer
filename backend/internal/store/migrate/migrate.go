// Package migrate is our own small migration runner (D-11, NFR-REL-04):
//   - the SQL files are embedded and applied in file-name order;
//   - each file runs in its own transaction, so a failed one leaves nothing behind;
//   - schema_migrations records every applied file with its SHA-256, and an applied
//     file that changed later fails startup;
//   - a Postgres advisory lock keeps two starts from racing;
//   - forward only: there are no down migrations, and a fix is a new file.
package migrate

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed sql/*.sql
var embedded embed.FS

// Migration is one SQL file.
type Migration struct {
	Version  string // the file name without .sql, for example "0001_baseline"
	SQL      string
	Checksum string // hex SHA-256 of the file
}

// Errors that stop startup.
var (
	ErrChecksumMismatch = errors.New("an applied migration has changed since it was applied")
	ErrUnknownVersion   = errors.New("the database has a migration this build does not know")
)

// lockKey is the advisory lock key for migrations ("scc-migrate" in ASCII, as an int64).
const lockKey int64 = 0x7363632d6d696772

var fileName = regexp.MustCompile(`^[0-9]{4}_[a-z0-9_]+\.sql$`)

// Embedded returns the migrations built into this binary.
func Embedded() ([]Migration, error) {
	sub, err := fs.Sub(embedded, "sql")
	if err != nil {
		return nil, fmt.Errorf("opening the embedded migrations: %w", err)
	}
	return Load(sub)
}

// Load reads every *.sql file at the root of fsys, sorted by name.
func Load(fsys fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("reading migrations: %w", err)
	}
	var out []Migration
	numbers := map[string]string{}
	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".sql" {
			continue
		}
		if !fileName.MatchString(e.Name()) {
			return nil, fmt.Errorf("migration file %q must be named NNNN_name.sql", e.Name())
		}
		if prev, dup := numbers[e.Name()[:4]]; dup {
			return nil, fmt.Errorf("migrations %q and %q share the number %s", prev, e.Name(), e.Name()[:4])
		}
		numbers[e.Name()[:4]] = e.Name()
		body, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, fmt.Errorf("reading migration %s: %w", e.Name(), err)
		}
		sum := sha256.Sum256(body)
		out = append(out, Migration{
			Version:  strings.TrimSuffix(e.Name(), ".sql"),
			SQL:      string(body),
			Checksum: hex.EncodeToString(sum[:]),
		})
	}
	slices.SortFunc(out, func(a, b Migration) int { return strings.Compare(a.Version, b.Version) })
	return out, nil
}

const createTable = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version    text PRIMARY KEY,
	checksum   text NOT NULL,
	applied_at timestamptz NOT NULL DEFAULT now()
)`

// Apply brings the database up to date and returns how many files it applied. It holds
// the advisory lock for the whole run, so concurrent starts apply each file once.
// Every statement runs under the pool's statement timeout.
func Apply(ctx context.Context, pool *pgxpool.Pool, migrations []Migration) (int, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return 0, fmt.Errorf("connecting for migrations: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", lockKey); err != nil {
		return 0, fmt.Errorf("taking the migration lock: %w", err)
	}
	defer func() {
		// A fresh context: the unlock must run even when ctx is already cancelled.
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", lockKey)
	}()

	if _, err := conn.Exec(ctx, createTable); err != nil {
		return 0, fmt.Errorf("creating schema_migrations: %w", err)
	}
	pending, err := plan(ctx, conn.Conn(), migrations)
	if err != nil {
		return 0, err
	}
	for i, m := range pending {
		if err := applyOne(ctx, conn.Conn(), m); err != nil {
			return i, err
		}
	}
	return len(pending), nil
}

func applyOne(ctx context.Context, conn *pgx.Conn, m Migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("migration %s: starting the transaction: %w", m.Version, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	// The one non-constant SQL text in this package: a migration file embedded in the
	// binary (Embedded). NFR-SEC-06 and D-13 list applyOne by name as an exception.
	if _, err := tx.Exec(ctx, m.SQL); err != nil {
		return fmt.Errorf("migration %s: %w", m.Version, err)
	}
	if _, err := tx.Exec(ctx,
		"INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)", m.Version, m.Checksum); err != nil {
		return fmt.Errorf("migration %s: recording it: %w", m.Version, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("migration %s: committing: %w", m.Version, err)
	}
	return nil
}

// plan compares the files with schema_migrations and returns the files still to apply.
// A changed or unknown applied version is an error.
func plan(ctx context.Context, conn *pgx.Conn, migrations []Migration) ([]Migration, error) {
	applied, err := appliedVersions(ctx, conn)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(migrations))
	var pending []Migration
	for _, m := range migrations {
		known[m.Version] = true
		sum, ok := applied[m.Version]
		switch {
		case !ok:
			pending = append(pending, m)
		case sum != m.Checksum:
			return nil, fmt.Errorf("%w: %s", ErrChecksumMismatch, m.Version)
		}
	}
	for _, v := range slices.Sorted(maps.Keys(applied)) {
		if !known[v] {
			return nil, fmt.Errorf("%w: %s", ErrUnknownVersion, v)
		}
	}
	return pending, nil
}

func appliedVersions(ctx context.Context, conn *pgx.Conn) (map[string]string, error) {
	rows, err := conn.Query(ctx, "SELECT version, checksum FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("reading schema_migrations: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var v, sum string
		if err := rows.Scan(&v, &sum); err != nil {
			return nil, fmt.Errorf("reading schema_migrations: %w", err)
		}
		out[v] = sum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading schema_migrations: %w", err)
	}
	return out, nil
}

// ErrPending means some migrations are not applied yet.
var ErrPending = errors.New("migrations are pending")

// Check returns nil when every migration is applied unchanged and the database knows
// no other version. It changes nothing, so /readyz can call it (FR-OBS-03).
func Check(ctx context.Context, pool *pgxpool.Pool, migrations []Migration) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("connecting: %w", err)
	}
	defer conn.Release()

	var exists bool
	if err := conn.QueryRow(ctx, "SELECT to_regclass('schema_migrations') IS NOT NULL").Scan(&exists); err != nil {
		return fmt.Errorf("looking for schema_migrations: %w", err)
	}
	if !exists {
		if len(migrations) == 0 {
			return nil
		}
		return ErrPending
	}
	pending, err := plan(ctx, conn.Conn(), migrations)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return fmt.Errorf("%w: %d not applied", ErrPending, len(pending))
	}
	return nil
}
