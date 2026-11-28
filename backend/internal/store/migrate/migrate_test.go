package migrate_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/migrate"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

func load(t *testing.T, files map[string]string) []migrate.Migration {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, body := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(body)}
	}
	ms, err := migrate.Load(fsys)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return ms
}

var twoFiles = map[string]string{
	"0001_first.sql":  "CREATE TABLE first (id int PRIMARY KEY);",
	"0002_second.sql": "CREATE TABLE second (id int PRIMARY KEY); INSERT INTO second VALUES (1);",
}

func tableExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()
	var ok bool
	if err := pool.QueryRow(t.Context(), "SELECT to_regclass($1) IS NOT NULL", name).Scan(&ok); err != nil {
		t.Fatalf("checking table %s: %v", name, err)
	}
	return ok
}

func appliedVersions(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		t.Fatalf("reading schema_migrations: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("scanning: %v", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading schema_migrations: %v", err)
	}
	return out
}

// Covers: NFR-REL-04
func TestMigrations_EmbeddedFilesAreValid(t *testing.T) {
	ms, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	if len(ms) == 0 || ms[0].Version != "0001_baseline" {
		t.Fatalf("embedded migrations = %v, want 0001_baseline first", ms)
	}
	for _, bad := range []map[string]string{
		{"1_short.sql": "SELECT 1;"},
		{"0001_Upper.sql": "SELECT 1;"},
		{"0001_a.sql": "SELECT 1;", "0001_b.sql": "SELECT 1;"},
	} {
		fsys := fstest.MapFS{}
		for name, body := range bad {
			fsys[name] = &fstest.MapFile{Data: []byte(body)}
		}
		if _, err := migrate.Load(fsys); err == nil {
			t.Errorf("Load accepted %v", bad)
		}
	}
}

// Covers: NFR-REL-04
func TestMigrations_ApplyTwiceIsNoop(t *testing.T) {
	pool, _ := pgtest.NewEmptyDatabase(t)
	ms := load(t, twoFiles)

	n, err := migrate.Apply(t.Context(), pool, ms)
	if err != nil || n != 2 {
		t.Fatalf("first Apply = %d, %v; want 2, nil", n, err)
	}
	n, err = migrate.Apply(t.Context(), pool, ms)
	if err != nil || n != 0 {
		t.Fatalf("second Apply = %d, %v; want 0, nil", n, err)
	}
	var rows int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM second").Scan(&rows); err != nil || rows != 1 {
		t.Errorf("rows in second = %d, %v; want 1 (the insert ran once)", rows, err)
	}
	if err := migrate.Check(t.Context(), pool, ms); err != nil {
		t.Errorf("Check after Apply: %v", err)
	}

	// The real, embedded set applies twice too.
	embedded, err := migrate.Embedded()
	if err != nil {
		t.Fatalf("Embedded: %v", err)
	}
	fresh, _ := pgtest.NewEmptyDatabase(t)
	for i := range 2 {
		if _, err := migrate.Apply(t.Context(), fresh, embedded); err != nil {
			t.Fatalf("Apply of the embedded migrations, run %d: %v", i+1, err)
		}
	}
}

// Covers: NFR-REL-04
func TestMigrations_FailedMigrationLeavesNoChanges(t *testing.T) {
	pool, _ := pgtest.NewEmptyDatabase(t)
	broken := map[string]string{
		"0001_first.sql":  twoFiles["0001_first.sql"],
		"0002_second.sql": "CREATE TABLE second (id int); INSERT INTO second VALUES (1); SELECT * FROM no_such_table;",
	}

	n, err := migrate.Apply(t.Context(), pool, load(t, broken))
	if err == nil {
		t.Fatal("Apply succeeded with a broken migration")
	}
	if n != 1 {
		t.Errorf("Apply reported %d applied, want 1", n)
	}
	if tableExists(t, pool, "second") {
		t.Error("the failed migration left its table behind")
	}
	if got := appliedVersions(t, pool); len(got) != 1 || got[0] != "0001_first" {
		t.Errorf("schema_migrations = %v, want only 0001_first", got)
	}
	if err := migrate.Check(t.Context(), pool, load(t, broken)); !errors.Is(err, migrate.ErrPending) {
		t.Errorf("Check after the failure = %v, want ErrPending", err)
	}

	// A fixed file then applies.
	if n, err := migrate.Apply(t.Context(), pool, load(t, twoFiles)); err != nil || n != 1 {
		t.Errorf("Apply after the fix = %d, %v; want 1, nil", n, err)
	}
}

// Covers: NFR-REL-04
func TestMigrations_ChangedAppliedFileFailsStartup(t *testing.T) {
	pool, _ := pgtest.NewEmptyDatabase(t)
	if _, err := migrate.Apply(t.Context(), pool, load(t, map[string]string{
		"0001_first.sql": twoFiles["0001_first.sql"],
	})); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	changed := map[string]string{
		"0001_first.sql":  "CREATE TABLE first (id bigint PRIMARY KEY);",
		"0002_second.sql": twoFiles["0002_second.sql"],
	}
	_, err := migrate.Apply(t.Context(), pool, load(t, changed))
	if !errors.Is(err, migrate.ErrChecksumMismatch) {
		t.Fatalf("Apply with a changed applied file = %v, want ErrChecksumMismatch", err)
	}
	if tableExists(t, pool, "second") {
		t.Error("Apply went on to the next file after a checksum mismatch")
	}
	if err := migrate.Check(t.Context(), pool, load(t, changed)); !errors.Is(err, migrate.ErrChecksumMismatch) {
		t.Errorf("Check = %v, want ErrChecksumMismatch", err)
	}
}

// Covers: NFR-REL-04
func TestMigrations_UnknownAppliedVersionFailsStartup(t *testing.T) {
	pool, _ := pgtest.NewEmptyDatabase(t)
	if _, err := migrate.Apply(t.Context(), pool, load(t, twoFiles)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// An older build that knows only the first file must not run against this database.
	older := load(t, map[string]string{"0001_first.sql": twoFiles["0001_first.sql"]})
	if _, err := migrate.Apply(t.Context(), pool, older); !errors.Is(err, migrate.ErrUnknownVersion) {
		t.Fatalf("Apply by an older build = %v, want ErrUnknownVersion", err)
	}
}

// Covers: NFR-REL-04
func TestMigrations_ConcurrentStartsApplyOnce(t *testing.T) {
	pool, _ := pgtest.NewEmptyDatabase(t)
	ms := load(t, twoFiles)

	const starts = 6
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		total int
		errs  []error
	)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for range starts {
		wg.Go(func() {
			n, err := migrate.Apply(ctx, pool, ms)
			mu.Lock()
			defer mu.Unlock()
			total += n
			if err != nil {
				errs = append(errs, err)
			}
		})
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent Apply errors: %v", errs)
	}
	if total != len(ms) {
		t.Errorf("files applied across %d starts = %d, want %d", starts, total, len(ms))
	}
	if got := appliedVersions(t, pool); len(got) != len(ms) {
		t.Errorf("schema_migrations = %v, want %d rows", got, len(ms))
	}
}
