package seed

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Result says what Load did.
type Result struct {
	Loaded bool          // true on the first load, false when it only re-anchored
	Users  int           // the users in the seed
	Shift  time.Duration // how far the events moved; zero on the first load
}

// lockKey is the advisory lock key of the seed ("scc-seed" in ASCII, as an int64).
const lockKey int64 = 0x7363632d73656564

// Load loads the dataset for rngSeed on the first run. On every later run it only shifts
// the event times by (now - anchor) and moves the anchor (FR-SEED-01): it never writes
// users again, so a consent that changed since the first run stays changed. It runs in
// one transaction under an advisory lock, so concurrent starts load once (NFR-REL-04).
func Load(ctx context.Context, pool *pgxpool.Pool, rngSeed uint64, now time.Time) (Result, error) {
	now = now.UTC().Truncate(time.Microsecond)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("starting the seed transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", lockKey); err != nil {
		return Result{}, fmt.Errorf("taking the seed lock: %w", err)
	}

	var anchor time.Time
	var users int
	var res Result
	switch err := tx.QueryRow(ctx, "SELECT anchor, user_count FROM seed_state").Scan(&anchor, &users); {
	case errors.Is(err, pgx.ErrNoRows):
		d := Generate(rngSeed, now)
		if err := insert(ctx, tx, d); err != nil {
			return Result{}, err
		}
		stored := int64(rngSeed) //nolint:gosec // G115: bigint keeps the bits; it is only recorded
		if _, err := tx.Exec(ctx, "INSERT INTO seed_state (rng_seed, user_count, anchor) VALUES ($1, $2, $3)",
			stored, len(d.Users), now); err != nil {
			return Result{}, fmt.Errorf("recording the seed: %w", err)
		}
		res = Result{Loaded: true, Users: len(d.Users)}
	case err != nil:
		return Result{}, fmt.Errorf("reading the seed state: %w", err)
	default:
		// The shift goes in as a Go duration, which pgx sends as an interval of microseconds
		// only: an interval with a days part would be added in the session time zone.
		if _, err := tx.Exec(ctx, "UPDATE user_events SET occurred_at = occurred_at + $1::interval",
			now.Sub(anchor)); err != nil {
			return Result{}, fmt.Errorf("shifting the event times: %w", err)
		}
		if _, err := tx.Exec(ctx, "UPDATE seed_state SET anchor = $1", now); err != nil {
			return Result{}, fmt.Errorf("moving the anchor: %w", err)
		}
		res = Result{Users: users, Shift: now.Sub(anchor)}
	}
	if err := tx.Commit(ctx); err != nil {
		return Result{}, fmt.Errorf("committing the seed: %w", err)
	}
	return res, nil
}

func insert(ctx context.Context, tx pgx.Tx, d Dataset) error {
	cities := make([][]any, len(d.Cities))
	for i, c := range d.Cities {
		cities[i] = []any{c}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"cities"}, []string{"name"}, pgx.CopyFromRows(cities)); err != nil {
		return fmt.Errorf("loading the cities: %w", err)
	}

	users := make([][]any, len(d.Users))
	for i, u := range d.Users {
		users[i] = []any{u.ID, u.FirstName, nullable(u.Phone), nullable(u.Email), u.City, u.BirthDate, u.SMSConsent, u.EmailConsent}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"users"},
		[]string{"id", "first_name", "phone", "email", "city", "birth_date", "sms_consent", "email_consent"},
		pgx.CopyFromRows(users)); err != nil {
		return fmt.Errorf("loading the users: %w", err)
	}

	events := make([][]any, len(d.Events))
	for i, e := range d.Events {
		events[i] = []any{e.UserID, e.Kind, e.OccurredAt}
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"user_events"}, []string{"user_id", "kind", "occurred_at"},
		pgx.CopyFromRows(events)); err != nil {
		return fmt.Errorf("loading the events: %w", err)
	}
	return nil
}

// nullable stores a missing contact as NULL, never as an empty string.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// CountUsers returns the number of users in the database, for the status page.
func CountUsers(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
		return 0, fmt.Errorf("counting the users: %w", err)
	}
	return n, nil
}
