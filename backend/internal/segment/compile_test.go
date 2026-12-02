package segment_test

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

var compileNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// everyPair returns one valid condition per whitelisted (field, op) pair.
func everyPair() []segment.Condition {
	conds := []segment.Condition{
		{Field: segment.FieldCity, Op: segment.OpEq, Value: strp("İzmir")},
		cityIn("İstanbul", "Ankara"),
		{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(30)},
		{Field: segment.FieldAge, Op: segment.OpLte, Max: intp(45)},
		{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(25), Max: intp(40)},
	}
	for _, f := range []segment.Field{segment.FieldCartAdd, segment.FieldPurchase, segment.FieldProductView} {
		conds = append(conds,
			segment.Condition{Field: f, Op: segment.OpAtLeast, Count: intp(2), WithinDays: intp(30)},
			segment.Condition{Field: f, Op: segment.OpNone, WithinDays: intp(30)})
	}
	return conds
}

func countQuery(t *testing.T, r segment.Rule) segment.Query {
	t.Helper()
	q, err := segment.CountQuery(r, compileNow)
	if err != nil {
		t.Fatalf("CountQuery(%+v): %v", r, err)
	}
	return q
}

// The words a compiled query may contain: SQL keywords and the identifiers of the code
// map. Anything else in the text could only have come from a value.
var allowedWords = map[string]bool{
	"select": true, "count": true, "filter": true, "where": true, "from": true, "and": true,
	"not": true, "exists": true, "any": true, "is": true, "null": true, "text": true, "date": true,
	"users": true, "u": true, "user_events": true, "e": true, "id": true, "user_id": true,
	"city": true, "birth_date": true, "kind": true, "occurred_at": true,
	"sms_consent": true, "email_consent": true, "phone": true, "email": true,
	// The longest-name aggregate of the count query (FR-CNT-03).
	"array_agg": true, "order": true, "by": true, "desc": true, "char_length": true, "btrim": true, "first_name": true,
}

var word = regexp.MustCompile(`[A-Za-z_]+`)

// Covers: FR-AUD-03
func TestCompileRule_UsesOnlyWhitelistedIdentifiers(t *testing.T) {
	hostile := "İstanbul'; DROP TABLE users; --"
	conds := append(everyPair(), cityIn(hostile, "x' OR '1'='1"))
	for _, c := range conds {
		q := countQuery(t, rule(c))
		for _, w := range word.FindAllString(q.SQL, -1) {
			if !allowedWords[strings.ToLower(w)] {
				t.Errorf("%s %s: SQL has %q, which is not in the code map: %s", c.Field, c.Op, w, q.SQL)
			}
		}
		if strings.Contains(q.SQL, "'") || strings.Contains(q.SQL, ";") || strings.Contains(q.SQL, "--") {
			t.Errorf("%s %s: SQL contains a quote, a semicolon or a comment: %s", c.Field, c.Op, q.SQL)
		}
		// Every placeholder has an argument, numbered from $1 without gaps.
		if n := strings.Count(q.SQL, "$"); n != len(q.Args) || !strings.Contains(q.SQL, "$"+strconv.Itoa(n)) {
			t.Errorf("%s %s: %d placeholders, %d arguments: %s", c.Field, c.Op, n, len(q.Args), q.SQL)
		}
	}

	// A pair outside the code map does not compile, whatever Validate said.
	for _, c := range []segment.Condition{
		{Field: "income", Op: segment.OpEq, Value: strp("1")},
		{Field: segment.FieldCity, Op: segment.OpGte, Min: intp(1)},
		{Field: segment.FieldPurchase, Op: segment.OpNone, WithinDays: intp(100000)},
		{Field: segment.FieldCartAdd, Op: segment.OpAtLeast, WithinDays: intp(30)},
	} {
		if _, err := segment.CountQuery(rule(c), compileNow); !errors.Is(err, segment.ErrNotCompilable) {
			t.Errorf("CountQuery(%s %s) = %v, want ErrNotCompilable", c.Field, c.Op, err)
		}
	}
	if _, err := segment.CountQuery(rule(), compileNow); !errors.Is(err, segment.ErrNotCompilable) {
		t.Errorf("CountQuery(no condition) = %v, want ErrNotCompilable", err)
	}
}

var placeholder = regexp.MustCompile(`\$(\d+)`)

// Covers: FR-APR-02, FR-AUD-03, FR-AUD-04
// The freeze runs exactly the count's conditions, numbered after its own four
// arguments, with every value bound, and code adds both channel filters.
func TestFreezeQuery_RunsTheCountsConditionsWithEveryValueBound(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	both := []segment.Channel{segment.ChannelSMS, segment.ChannelEmail}
	hostile := "İstanbul'; DROP TABLE users; --"
	for _, c := range append(everyPair(), cityIn(hostile)) {
		count := countQuery(t, rule(c))
		freeze, err := segment.FreezeQuery(rule(c), id, both, compileNow, compileNow)
		if err != nil {
			t.Fatalf("FreezeQuery(%s %s): %v", c.Field, c.Op, err)
		}
		where := count.SQL[strings.Index(count.SQL, " FROM users u WHERE ")+len(" FROM users u WHERE "):]
		shifted := placeholder.ReplaceAllStringFunc(where, func(p string) string {
			n, _ := strconv.Atoi(p[1:])
			return "$" + strconv.Itoa(n+4)
		})
		if !strings.Contains(freeze.SQL, ") AND "+shifted+" RETURNING ") {
			t.Errorf("%s %s: the freeze does not run the count's conditions %q: %s", c.Field, c.Op, shifted, freeze.SQL)
		}
		if len(freeze.Args) != len(count.Args)+4 || freeze.Args[0] != id {
			t.Errorf("%s %s: %d arguments, want the count's %d after 4", c.Field, c.Op, len(freeze.Args), len(count.Args))
		}
		for _, f := range []string{segment.SMSFilter, segment.EmailFilter} {
			if !strings.Contains(freeze.SQL, f) {
				t.Errorf("%s %s: the freeze lacks the channel filter %q", c.Field, c.Op, f)
			}
		}
		if strings.Contains(freeze.SQL, "DROP") {
			t.Errorf("a value reached the SQL text: %s", freeze.SQL)
		}
	}
	for _, channels := range [][]segment.Channel{nil, {"push"}} {
		if _, err := segment.FreezeQuery(rule(cityIn("İstanbul")), id, channels, compileNow, compileNow); !errors.Is(err, segment.ErrNotCompilable) {
			t.Errorf("channels %v: %v, want ErrNotCompilable", channels, err)
		}
	}
}

// Covers: FR-AUD-03
func TestCompileRule_SQLTextIndependentOfValues(t *testing.T) {
	a := rule(
		cityIn("İstanbul"),
		segment.Condition{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(25), Max: intp(40)},
		segment.Condition{Field: segment.FieldCartAdd, Op: segment.OpAtLeast, Count: intp(1), WithinDays: intp(30)},
		segment.Condition{Field: segment.FieldPurchase, Op: segment.OpNone, WithinDays: intp(30)},
	)
	b := rule(
		cityIn("Ankara", "İzmir", "x'; DROP TABLE users; --"),
		segment.Condition{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(60), Max: intp(99)},
		segment.Condition{Field: segment.FieldCartAdd, Op: segment.OpAtLeast, Count: intp(7), WithinDays: intp(365)},
		segment.Condition{Field: segment.FieldPurchase, Op: segment.OpNone, WithinDays: intp(1)},
	)
	qa, qb := countQuery(t, a), countQuery(t, b)
	if qa.SQL != qb.SQL {
		t.Errorf("rules that differ only in values compile to different SQL:\n%s\n%s", qa.SQL, qb.SQL)
	}
	if len(qa.Args) != len(qb.Args) {
		t.Errorf("argument counts differ: %d and %d", len(qa.Args), len(qb.Args))
	}
	// Another clock moves only the arguments too.
	later, err := segment.CountQuery(a, compileNow.Add(90*24*time.Hour))
	if err != nil || later.SQL != qa.SQL {
		t.Errorf("another now changed the SQL text (%v)", err)
	}
}

// Covers: FR-AUD-04
func TestAudienceQuery_AlwaysAppliesChannelConsent(t *testing.T) {
	sms := "count(*) FILTER (WHERE " + segment.SMSFilter + ")"
	email := "count(*) FILTER (WHERE " + segment.EmailFilter + ")"
	for _, c := range everyPair() {
		q := countQuery(t, rule(c))
		if !strings.HasPrefix(q.SQL, "SELECT "+sms+", "+email+", ") {
			t.Errorf("%s %s: the query does not start with both channel filters: %s", c.Field, c.Op, q.SQL)
		}
		// The rule's conditions come after WHERE and cannot reach into the filters, which
		// appear twice each: in the counts and in the longest-name aggregates.
		selectPart, _, _ := strings.Cut(q.SQL, " FROM users u WHERE ")
		if strings.Count(selectPart, segment.SMSFilter) != 2 || strings.Count(selectPart, segment.EmailFilter) != 2 || strings.Count(q.SQL, "consent") != 4 {
			t.Errorf("%s %s: consent appears outside the two filters: %s", c.Field, c.Op, q.SQL)
		}
	}
	if !strings.Contains(segment.SMSFilter, "u.phone IS NOT NULL") || !strings.Contains(segment.EmailFilter, "u.email IS NOT NULL") {
		t.Error("a channel filter does not require a contact")
	}
}
