package segment_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

// The integration tests build a few users by hand, so each count has one reason.

var queryNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

type user struct {
	id           int64
	city         string
	born         time.Time
	sms, email   bool // consents
	noPhone      bool
	noEmail      bool
	events       []event
	birthdaySet  bool
	consentsZero bool // both consents false
}

type event struct {
	kind string
	at   time.Time
}

func audienceDB(t *testing.T, cities ...string) *pgxpool.Pool {
	t.Helper()
	pool, _ := pgtest.NewDatabase(t)
	for _, c := range append([]string{"İstanbul", "Ankara"}, cities...) {
		if _, err := pool.Exec(t.Context(), "INSERT INTO cities (name) VALUES ($1)", c); err != nil {
			t.Fatalf("city %q: %v", c, err)
		}
	}
	return pool
}

// add inserts u. Unless set, a user lives in İstanbul, was born in 1990, has both
// consents and both contacts.
func add(t *testing.T, pool *pgxpool.Pool, u user) {
	t.Helper()
	if u.city == "" {
		u.city = "İstanbul"
	}
	if !u.birthdaySet {
		u.born = time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if !u.consentsZero && !u.sms && !u.email {
		u.sms, u.email = true, true
	}
	var phone, email *string
	if !u.noPhone {
		p := "+905550000000"
		phone = &p
	}
	if !u.noEmail {
		e := "user@example.com"
		email = &e
	}
	if _, err := pool.Exec(t.Context(), `
INSERT INTO users (id, first_name, phone, email, city, birth_date, sms_consent, email_consent)
VALUES ($1, 'Test', $2, $3, $4, $5, $6, $7)`, u.id, phone, email, u.city, u.born, u.sms, u.email); err != nil {
		t.Fatalf("user %d: %v", u.id, err)
	}
	for _, e := range u.events {
		if _, err := pool.Exec(t.Context(), "INSERT INTO user_events (user_id, kind, occurred_at) VALUES ($1, $2, $3)", u.id, e.kind, e.at); err != nil {
			t.Fatalf("event of user %d: %v", u.id, err)
		}
	}
}

// count returns the counts only; TestAudienceCount_FindsLongestNamePerChannel checks the
// names.
func count(t *testing.T, pool *pgxpool.Pool, r segment.Rule, now time.Time) segment.Counts {
	t.Helper()
	c, err := segment.CountAudience(t.Context(), pool, r, now)
	if err != nil {
		t.Fatalf("CountAudience: %v", err)
	}
	c.Longest = segment.Names{}
	return c
}

// Covers: FR-CNT-03
func TestAudienceCount_FindsLongestNamePerChannel(t *testing.T) {
	pool := audienceDB(t)
	add(t, pool, user{id: 1})
	add(t, pool, user{id: 2, sms: true, noEmail: true})
	add(t, pool, user{id: 3, email: true, noPhone: true})
	add(t, pool, user{id: 4, city: "Ankara"}) // outside the rule
	for id, name := range map[int]string{1: "Ali", 2: "  Ayşe Nur  ", 3: "Muhammed Emin", 4: "Outside The Rule Longest"} {
		if _, err := pool.Exec(t.Context(), "UPDATE users SET first_name = $1 WHERE id = $2", name, id); err != nil {
			t.Fatal(err)
		}
	}
	r := rule(segment.Condition{Field: segment.FieldCity, Op: segment.OpEq, Value: strp("İstanbul")})
	got, err := segment.CountAudience(t.Context(), pool, r, queryNow)
	if err != nil {
		t.Fatal(err)
	}
	// The spaces around "Ayşe Nur" do not count; the email audience has Muhammed Emin.
	if want := (segment.Names{SMS: "  Ayşe Nur  ", Email: "Muhammed Emin"}); got.Longest != want {
		t.Fatalf("longest = %+v, want %+v", got.Longest, want)
	}
	empty, err := segment.CountAudience(t.Context(), pool, rule(segment.Condition{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(99)}), queryNow)
	if err != nil || empty.Longest != (segment.Names{}) {
		t.Fatalf("an empty audience: %+v, %v", empty.Longest, err)
	}
}

func both(n int) segment.Counts { return segment.Counts{SMS: n, Email: n} }

func daysAgo(d float64) time.Time { return queryNow.Add(-time.Duration(d * float64(day))) }

// Covers: FR-AUD-03, NFR-SEC-01
func TestAudienceQuery_HostileValueIsBoundNotExecuted(t *testing.T) {
	hostile := []string{
		"İstanbul'; DROP TABLE users; --",
		"x' OR '1'='1",
		"$1) OR (TRUE",
	}
	pool := audienceDB(t, hostile...)
	for i, h := range hostile {
		add(t, pool, user{id: int64(10 + i), city: h})
	}
	add(t, pool, user{id: 1}) // in İstanbul

	// Each hostile name is data: it matches the one user who lives in that "city".
	for _, h := range hostile {
		if got := count(t, pool, rule(segment.Condition{Field: segment.FieldCity, Op: segment.OpEq, Value: strp(h)}), queryNow); got != both(1) {
			t.Errorf("city eq %q = %+v, want 1 per channel", h, got)
		}
	}
	if got := count(t, pool, rule(cityIn(hostile...)), queryNow); got != both(3) {
		t.Errorf("city in the hostile names = %+v, want 3 per channel", got)
	}
	var users int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM users").Scan(&users); err != nil || users != 4 {
		t.Errorf("users after the queries: %d (%v), want 4: a value was executed", users, err)
	}
}

// Covers: FR-AUD-04
func TestAudienceCount_ExcludesUsersWithoutChannelConsent(t *testing.T) {
	pool := audienceDB(t)
	add(t, pool, user{id: 1})                                         // both
	add(t, pool, user{id: 2, email: true})                            // no SMS consent
	add(t, pool, user{id: 3, sms: true})                              // no email consent
	add(t, pool, user{id: 4, sms: true})                              // no email consent
	add(t, pool, user{id: 5, noPhone: true})                          // SMS consent, no phone
	add(t, pool, user{id: 6, noEmail: true})                          // email consent, no email
	add(t, pool, user{id: 7, consentsZero: true})                     // no consent at all
	add(t, pool, user{id: 8, city: "Ankara"})                         // outside the rule
	add(t, pool, user{id: 9, noPhone: true, noEmail: true})           // no contact
	add(t, pool, user{id: 10, sms: true, noEmail: true})              // SMS only
	add(t, pool, user{id: 11, email: true, noPhone: true})            // email only
	add(t, pool, user{id: 12, sms: true, email: true, noPhone: true}) // email only

	// SMS: 1, 3, 4, 6, 10. Email: 1, 2, 5, 11, 12.
	got := count(t, pool, rule(segment.Condition{Field: segment.FieldCity, Op: segment.OpEq, Value: strp("İstanbul")}), queryNow)
	if want := (segment.Counts{SMS: 5, Email: 5}); got != want {
		t.Errorf("counts = %+v, want %+v", got, want)
	}
	// One more SMS-only user moves only the SMS count, so the two are not swapped.
	add(t, pool, user{id: 13, sms: true, noEmail: true})
	got = count(t, pool, rule(segment.Condition{Field: segment.FieldCity, Op: segment.OpEq, Value: strp("İstanbul")}), queryNow)
	if want := (segment.Counts{SMS: 6, Email: 5}); got != want {
		t.Errorf("counts = %+v, want %+v", got, want)
	}
}

func purchasedWithin30() segment.Rule {
	return rule(segment.Condition{Field: segment.FieldPurchase, Op: segment.OpAtLeast, Count: intp(1), WithinDays: intp(30)})
}

// Covers: FR-AUD-06
func TestAudience_EventAtWindowStartIsIncluded(t *testing.T) {
	pool := audienceDB(t)
	add(t, pool, user{id: 1, events: []event{{"purchase", queryNow.Add(-30 * day)}}})
	add(t, pool, user{id: 2, events: []event{{"purchase", queryNow}}}) // the end is included too
	if got := count(t, pool, purchasedWithin30(), queryNow); got != both(2) {
		t.Errorf("purchases at now-30*24h and at now: %+v, want 2 per channel", got)
	}
}

// Covers: FR-AUD-06
func TestAudience_EventJustBeforeWindowIsExcluded(t *testing.T) {
	pool := audienceDB(t)
	add(t, pool, user{id: 1, events: []event{{"purchase", queryNow.Add(-30*day - time.Microsecond)}}})
	add(t, pool, user{id: 2, events: []event{{"purchase", queryNow.Add(time.Microsecond)}}}) // after now
	add(t, pool, user{id: 3, events: []event{{"cart_add", queryNow.Add(-day)}}})             // another kind
	if got := count(t, pool, purchasedWithin30(), queryNow); got != both(0) {
		t.Errorf("purchases just outside the window: %+v, want 0", got)
	}
	// The window follows the injected clock: one microsecond earlier, user 1 is inside.
	if got := count(t, pool, purchasedWithin30(), queryNow.Add(-time.Microsecond)); got != both(1) {
		t.Errorf("at now-1µs: %+v, want 1 per channel", got)
	}
}

// sampleRule is the rule of the sample brief (§4.4).
func sampleRule(t *testing.T) segment.Rule {
	t.Helper()
	r, err := segment.Decode([]byte(sampleBriefRule))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	return r
}

// Covers: FR-AUD-07
func TestAudience_SampleBrief_ExcludesUserWithPurchaseInWindow(t *testing.T) {
	pool := audienceDB(t)
	// A: cart 25, purchase 20, cart 5. D: cart 3, purchase 1. Both bought in the window.
	add(t, pool, user{id: 1, events: []event{{"cart_add", daysAgo(25)}, {"purchase", daysAgo(20)}, {"cart_add", daysAgo(5)}}})
	add(t, pool, user{id: 4, events: []event{{"cart_add", daysAgo(3)}, {"purchase", daysAgo(1)}}})
	if got := count(t, pool, sampleRule(t), queryNow); got != both(0) {
		t.Errorf("users A and D: %+v, want 0 (a purchase in the window excludes them)", got)
	}
}

// Covers: FR-AUD-07
func TestAudience_SampleBrief_IncludesUserWhosePurchaseIsBeforeWindow(t *testing.T) {
	pool := audienceDB(t)
	// B: cart 10, purchase 40.
	add(t, pool, user{id: 2, events: []event{{"cart_add", daysAgo(10)}, {"purchase", daysAgo(40)}}})
	if got := count(t, pool, sampleRule(t), queryNow); got != both(1) {
		t.Errorf("user B: %+v, want 1 per channel", got)
	}
	// The same user in Ankara is outside the rule.
	add(t, pool, user{id: 5, city: "Ankara", events: []event{{"cart_add", daysAgo(10)}, {"purchase", daysAgo(40)}}})
	if got := count(t, pool, sampleRule(t), queryNow); got != both(1) {
		t.Errorf("with B in Ankara: %+v, want 1 per channel", got)
	}
}

// Covers: FR-AUD-07
func TestAudience_SampleBrief_ExcludesCartAddBeforeWindow(t *testing.T) {
	pool := audienceDB(t)
	// C: cart 40 only.
	add(t, pool, user{id: 3, events: []event{{"cart_add", daysAgo(40)}}})
	if got := count(t, pool, sampleRule(t), queryNow); got != both(0) {
		t.Errorf("user C: %+v, want 0", got)
	}
}

// Covers: FR-AUD-03
func TestAudience_AgeConditionsCountWholeYears(t *testing.T) {
	pool := audienceDB(t)
	// queryNow is 2026-11-29: user 1 turns 30 today, user 2 turns 30 tomorrow.
	add(t, pool, user{id: 1, birthdaySet: true, born: time.Date(1996, 11, 29, 0, 0, 0, 0, time.UTC)})
	add(t, pool, user{id: 2, birthdaySet: true, born: time.Date(1996, 11, 30, 0, 0, 0, 0, time.UTC)})
	cases := []struct {
		cond segment.Condition
		want int
	}{
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(30)}, 1},
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(29)}, 2},
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpLte, Max: intp(29)}, 1},
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpLte, Max: intp(30)}, 2},
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(30), Max: intp(30)}, 1},
		{segment.Condition{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(18), Max: intp(28)}, 0},
	}
	for _, c := range cases {
		if got := count(t, pool, rule(c.cond), queryNow); got != both(c.want) {
			t.Errorf("age %s min %v max %v: %+v, want %d", c.cond.Op, deref(c.cond.Min), deref(c.cond.Max), got, c.want)
		}
	}
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// Covers: FR-AUD-03
func TestAudience_AgeOnLeapDayCountsWholeYears(t *testing.T) {
	// On 29 February 2028 a year back is 28 February: user 3, born 28 February 1998, is
	// 30; user 4, born 1 March 1998, is still 29. time.AddDate would land on 1 March and
	// count user 4 as 30 a day early.
	leapDay := time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC)
	pool := audienceDB(t)
	add(t, pool, user{id: 3, birthdaySet: true, born: time.Date(1998, 2, 28, 0, 0, 0, 0, time.UTC)})
	add(t, pool, user{id: 4, birthdaySet: true, born: time.Date(1998, 3, 1, 0, 0, 0, 0, time.UTC)})
	if got := count(t, pool, rule(segment.Condition{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(30)}), leapDay); got != both(1) {
		t.Errorf("age gte 30 on 2028-02-29: %+v, want only the user born 1998-02-28", got)
	}
	if got := count(t, pool, rule(segment.Condition{Field: segment.FieldAge, Op: segment.OpLte, Max: intp(29)}), leapDay); got != both(1) {
		t.Errorf("age lte 29 on 2028-02-29: %+v, want only the user born 1998-03-01", got)
	}
}
