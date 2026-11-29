package seed_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

var testNow = time.Date(2026, 11, 29, 9, 30, 15, 123456789, time.UTC)

func load(t *testing.T, pool *pgxpool.Pool, now time.Time) seed.Result {
	t.Helper()
	res, err := seed.Load(t.Context(), pool, seed.DefaultRNGSeed, now)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return res
}

// digest is a hash of every seeded row, so two databases can be compared whole.
func digest(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var d string
	err := pool.QueryRow(t.Context(), `
SELECT md5(
  (SELECT string_agg(name, ',' ORDER BY name) FROM cities) || '|' ||
  (SELECT string_agg(concat_ws(',', id, first_name, phone, email, city, birth_date, sms_consent, email_consent), ';' ORDER BY id) FROM users) || '|' ||
  (SELECT string_agg(concat_ws(',', user_id, kind, occurred_at), ';' ORDER BY user_id, kind, occurred_at) FROM user_events))`).Scan(&d)
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	return d
}

// Covers: FR-SEED-01
func TestSeed_IsDeterministicForSameSeedAndNow(t *testing.T) {
	a, b := seed.Generate(seed.DefaultRNGSeed, testNow), seed.Generate(seed.DefaultRNGSeed, testNow)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("Generate gave two different datasets for the same seed and now")
	}
	if len(a.Users) != seed.UserCount {
		t.Errorf("users = %d, want %d", len(a.Users), seed.UserCount)
	}
	if other := seed.Generate(seed.DefaultRNGSeed+1, testNow); reflect.DeepEqual(a.Users, other.Users) {
		t.Error("another seed gave the same users; the seed has no effect")
	}

	// The same seed and now give the same rows in two databases.
	first, _ := pgtest.NewDatabase(t)
	second, _ := pgtest.NewDatabase(t)
	load(t, first, testNow)
	load(t, second, testNow)
	if x, y := digest(t, first), digest(t, second); x != y {
		t.Errorf("two loads with the same seed and now differ: %s vs %s", x, y)
	}
}

type event struct {
	kind    string
	daysAgo float64
}

// Covers: FR-SEED-01
func TestSeed_IncludesEdgeCaseUsers(t *testing.T) {
	pool, _ := pgtest.NewDatabase(t)
	load(t, pool, testNow)
	ctx := t.Context()

	// Users A-D of §4.4: in İstanbul, both consents, exactly these events, oldest first.
	want := map[int64][]event{
		seed.UserA: {{seed.CartAdd, 25}, {seed.Purchase, 20}, {seed.CartAdd, 5}},
		seed.UserB: {{seed.Purchase, 40}, {seed.CartAdd, 10}},
		seed.UserC: {{seed.CartAdd, 40}},
		seed.UserD: {{seed.CartAdd, 3}, {seed.Purchase, 1}},
	}
	for id, events := range want {
		var city string
		var sms, email bool
		if err := pool.QueryRow(ctx, "SELECT city, sms_consent, email_consent FROM users WHERE id = $1", id).Scan(&city, &sms, &email); err != nil {
			t.Fatalf("user %d: %v", id, err)
		}
		if city != seed.Istanbul || !sms || !email {
			t.Errorf("user %d: city %q, sms %v, email %v; want İstanbul with both consents", id, city, sms, email)
		}
		rows, err := pool.Query(ctx, "SELECT kind, $2::timestamptz - occurred_at FROM user_events WHERE user_id = $1 ORDER BY occurred_at", id, testNow)
		if err != nil {
			t.Fatalf("events of user %d: %v", id, err)
		}
		var got []event
		for rows.Next() {
			var kind string
			var ago time.Duration
			if err := rows.Scan(&kind, &ago); err != nil {
				t.Fatalf("scanning: %v", err)
			}
			got = append(got, event{kind, ago.Hours() / 24})
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("events of user %d: %v", id, err)
		}
		if !reflect.DeepEqual(got, events) {
			t.Errorf("user %d events = %v, want %v", id, got, events)
		}
	}

	names := map[int64]string{
		seed.UserEmptyName:      "",
		seed.UserWhitespaceName: "   ",
		seed.UserLongestName:    seed.LongestName,
		seed.UserLowercaseName:  "ılgın",
		seed.UserUppercaseName:  "İSMAİL",
	}
	for id, name := range names {
		var got string
		if err := pool.QueryRow(ctx, "SELECT first_name FROM users WHERE id = $1", id).Scan(&got); err != nil {
			t.Fatalf("user %d: %v", id, err)
		}
		if got != name {
			t.Errorf("user %d first_name = %q, want %q", id, got, name)
		}
	}

	// Exactly one 30-rune name, and it is the longest in the seed (§4.5).
	var longest, atLongest int
	if err := pool.QueryRow(ctx, `
SELECT max(char_length(first_name)), count(*) FILTER (WHERE char_length(first_name) = 30)
FROM users`).Scan(&longest, &atLongest); err != nil {
		t.Fatalf("longest name: %v", err)
	}
	if longest != 30 || atLongest != 1 {
		t.Errorf("longest name = %d runes, %d users at 30; want 30 and exactly one", longest, atLongest)
	}

	contacts := map[int64][2]bool{ // has phone, has email
		seed.UserNoPhone:   {false, true},
		seed.UserNoEmail:   {true, false},
		seed.UserNoContact: {false, false},
		seed.UserA:         {true, true},
	}
	for id, w := range contacts {
		var phone, email bool
		if err := pool.QueryRow(ctx, "SELECT phone IS NOT NULL, email IS NOT NULL FROM users WHERE id = $1", id).Scan(&phone, &email); err != nil {
			t.Fatalf("user %d: %v", id, err)
		}
		if [2]bool{phone, email} != w {
			t.Errorf("user %d has phone %v, email %v; want %v", id, phone, email, w)
		}
	}
}

// Covers: FR-SEED-01, NFR-REL-04
func TestSeed_RerunDoesNotDuplicate(t *testing.T) {
	pool, _ := pgtest.NewDatabase(t)
	ctx := t.Context()
	if res := load(t, pool, testNow); !res.Loaded || res.Users != seed.UserCount {
		t.Fatalf("first Load = %+v, want a load of %d users", res, seed.UserCount)
	}

	counts := func() (users, events, cities int, oldest, newest time.Time) {
		t.Helper()
		if err := pool.QueryRow(ctx, `
SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM user_events), (SELECT count(*) FROM cities),
       (SELECT min(occurred_at) FROM user_events), (SELECT max(occurred_at) FROM user_events)`).
			Scan(&users, &events, &cities, &oldest, &newest); err != nil {
			t.Fatalf("counts: %v", err)
		}
		return
	}
	users, events, cities, oldest, newest := counts()

	// A consent revoked while the app ran must survive the next start.
	if _, err := pool.Exec(ctx, "UPDATE users SET email_consent = false WHERE id = $1", seed.UserA); err != nil {
		t.Fatalf("revoking consent: %v", err)
	}

	later := testNow.Add(36 * time.Hour)
	res := load(t, pool, later)
	if res.Loaded || res.Users != seed.UserCount || res.Shift != 36*time.Hour {
		t.Errorf("second Load = %+v, want a re-anchor of %d users by 36h", res, seed.UserCount)
	}
	users2, events2, cities2, oldest2, newest2 := counts()
	if users2 != users || events2 != events || cities2 != cities {
		t.Errorf("after a re-run: %d users, %d events, %d cities; want %d, %d, %d", users2, events2, cities2, users, events, cities)
	}
	if oldest2.Sub(oldest) != 36*time.Hour || newest2.Sub(newest) != 36*time.Hour {
		t.Errorf("events moved by %v and %v, want 36h", oldest2.Sub(oldest), newest2.Sub(newest))
	}
	var anchor time.Time
	var consent bool
	if err := pool.QueryRow(ctx, "SELECT anchor, (SELECT email_consent FROM users WHERE id = $1) FROM seed_state", seed.UserA).Scan(&anchor, &consent); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	if !anchor.Equal(later.Truncate(time.Microsecond)) {
		t.Errorf("anchor = %v, want %v", anchor, later)
	}
	if consent {
		t.Error("the re-run restored a revoked email consent")
	}
}
