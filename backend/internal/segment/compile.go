package segment

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The compiler turns a validated rule into SQL (FR-AUD-03, D-02). The SQL text is built
// only from the constant fragments in this file: a (field, operator) pair picks its
// fragment, and every value the rule carries, the event kind and the window bounds
// included, goes in as a bound argument. A city list is one text[] argument, so two
// rules that differ only in their values compile to the same SQL text.
//
// Each fragment marks its arguments with "?", which compile renumbers to $1, $2, ... in
// order. No fragment uses "?" for anything else.

// fragments maps each whitelisted pair to its condition on the users row u.
var fragments = map[Field]map[Op]string{
	FieldCity: {
		OpEq: "u.city = ?",
		OpIn: "u.city = ANY(?::text[])",
	},
	// Ages are compared through the birth date, against UTC dates computed in Go from
	// the injected clock: age >= N is born on or before today minus N years, and
	// age <= N is born after today minus N+1 years.
	FieldAge: {
		OpGte:     "u.birth_date <= ?::date",
		OpLte:     "u.birth_date > ?::date",
		OpBetween: "(u.birth_date <= ?::date AND u.birth_date > ?::date)",
	},
	FieldCartAdd:     eventFragments,
	FieldPurchase:    eventFragments,
	FieldProductView: eventFragments,
}

// The rolling window is [now - N*24h, now], both ends included (FR-AUD-06).
var eventFragments = map[Op]string{
	OpAtLeast: "(SELECT count(*) FROM user_events e WHERE e.user_id = u.id AND e.kind = ? AND e.occurred_at >= ? AND e.occurred_at <= ?) >= ?",
	OpNone:    "NOT EXISTS (SELECT 1 FROM user_events e WHERE e.user_id = u.id AND e.kind = ? AND e.occurred_at >= ? AND e.occurred_at <= ?)",
}

// The channel filters: consent and a contact to send to. Code adds them to every
// audience query (FR-AUD-04); the rule has no way to name, remove or change them.
const (
	SMSFilter   = "u.sms_consent AND u.phone IS NOT NULL"
	EmailFilter = "u.email_consent AND u.email IS NOT NULL"
)

// countPrefix counts the rule's users per channel in one pass, and finds each channel's
// longest first name by its trimmed length, for the worst-case render of the copy
// (FR-CNT-03). Ties go to the first name in sort order, so the answer is stable.
// The aggregate sorts the audience's names; at the seed's size that is nothing, and a
// much larger audience would want a top-1 query instead.
const countPrefix = "SELECT count(*) FILTER (WHERE " + SMSFilter + "), count(*) FILTER (WHERE " + EmailFilter + "), " +
	longestSMSName + ", " + longestEmailName + " FROM users u WHERE "

// byNameLength ranks first names for the worst-case render (FR-CNT-03): the longest
// trimmed name first, ties by the name, so the answer is stable. The count and the
// freeze share it; the campaign package's frozen-audience query writes the same rule.
const byNameLength = "ORDER BY char_length(btrim(u.first_name)) DESC, u.first_name"

const (
	// NULL for an empty audience; the scan makes that "".
	longestSMSName   = "(array_agg(u.first_name " + byNameLength + ") FILTER (WHERE " + SMSFilter + "))[1]"
	longestEmailName = "(array_agg(u.first_name " + byNameLength + ") FILTER (WHERE " + EmailFilter + "))[1]"
)

// Query is a compiled rule: SQL text from the fragments above and its bound arguments.
type Query struct {
	SQL  string
	Args []any
}

// ErrNotCompilable marks a rule the compiler refuses: it has no condition, or a pair or
// a parameter Validate would have rejected. Callers validate first; this is the guard
// that keeps an unvalidated rule from running.
var ErrNotCompilable = errors.New("the rule cannot be compiled")

// CountQuery compiles the preview count of r at now: one count per channel.
func CountQuery(r Rule, now time.Time) (Query, error) {
	where, args, err := compile(r, now, 0)
	if err != nil {
		return Query{}, err
	}
	return Query{SQL: countPrefix + where, Args: args}, nil
}

// The freeze (FR-APR-02, D-07) writes the rule's audience for the selected channels into
// the deliveries, and answers like the count: how many per channel, and each channel's
// longest first name, now of the frozen rows (FR-CNT-03). $1 is the campaign id, $2 the
// approval time, $3 the channels, $4 when the send is due (the approval time, or the
// scheduled time of B-1); the rule's conditions follow from $5. The users and
// the channel filters are the count's, so the freeze cannot reach anyone the count
// would not (FR-AUD-04). The key is sha256(campaign_id|user_id|channel) (D-05), and
// each email gets 128 random bits as its unsubscribe token, base64url (A-40).
const (
	freezePrefix = "WITH frozen AS (INSERT INTO deliveries " +
		"(campaign_id, user_id, channel, idempotency_key, unsubscribe_token, next_attempt_at, created_at) " +
		"SELECT $1::uuid, u.id, ch.channel, " +
		"encode(sha256(convert_to($1::uuid::text || '|' || u.id::text || '|' || ch.channel, 'UTF8')), 'hex'), " +
		"CASE WHEN ch.channel = 'email' THEN rtrim(translate(encode(gen_random_bytes(16), 'base64'), '+/', '-_'), '=') END, " +
		"$4, $2 FROM users u CROSS JOIN unnest($3::text[]) AS ch (channel) " +
		"WHERE ((ch.channel = 'sms' AND " + SMSFilter + ") OR (ch.channel = 'email' AND " + EmailFilter + ")) AND "
	freezeSuffix = " RETURNING user_id, channel) " +
		"SELECT count(*) FILTER (WHERE f.channel = 'sms'), count(*) FILTER (WHERE f.channel = 'email'), " +
		"(array_agg(u.first_name " + byNameLength + ") FILTER (WHERE f.channel = 'sms'))[1], " +
		"(array_agg(u.first_name " + byNameLength + ") FILTER (WHERE f.channel = 'email'))[1] " +
		"FROM frozen f JOIN users u ON u.id = f.user_id"
	// freezeArgs is how many arguments come before the rule's.
	freezeArgs = 4
)

// FreezeQuery compiles the freeze of r at now for campaign id and channels, with each
// delivery due at due: now for a send on approval, the scheduled time otherwise (B-1).
func FreezeQuery(r Rule, campaignID string, channels []Channel, now, due time.Time) (Query, error) {
	where, args, err := compile(r, now, freezeArgs)
	if err != nil {
		return Query{}, err
	}
	names := make([]string, 0, len(channels))
	for _, ch := range channels {
		if ch != ChannelSMS && ch != ChannelEmail {
			return Query{}, fmt.Errorf("%w: unknown channel %q", ErrNotCompilable, ch)
		}
		names = append(names, string(ch))
	}
	if len(names) == 0 {
		return Query{}, fmt.Errorf("%w: no channel", ErrNotCompilable)
	}
	now = now.UTC().Truncate(time.Microsecond)
	due = due.UTC().Truncate(time.Microsecond)
	if due.Before(now) {
		return Query{}, fmt.Errorf("%w: the send would be due before the approval", ErrNotCompilable)
	}
	return Query{SQL: freezePrefix + where + freezeSuffix, Args: append([]any{campaignID, now, names, due}, args...)}, nil
}

// compile returns the rule's conditions joined with AND, numbered from $lead+1, and
// their arguments.
func compile(r Rule, now time.Time, lead int) (string, []any, error) {
	if len(r.Conditions) == 0 {
		return "", nil, fmt.Errorf("%w: it has no condition", ErrNotCompilable)
	}
	now = now.UTC().Truncate(time.Microsecond)
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)

	var sql strings.Builder
	var args []any
	for i, c := range r.Conditions {
		fragment, ok := fragments[c.Field][c.Op]
		if !ok {
			return "", nil, fmt.Errorf("%w: %s %s is not whitelisted", ErrNotCompilable, c.Field, c.Op)
		}
		values, err := arguments(c, now, today)
		if err != nil {
			return "", nil, err
		}
		if i > 0 {
			sql.WriteString(" AND ")
		}
		for _, ch := range fragment {
			if ch != '?' {
				sql.WriteRune(ch)
				continue
			}
			if len(values) == 0 {
				return "", nil, fmt.Errorf("%w: %s %s has too few arguments", ErrNotCompilable, c.Field, c.Op)
			}
			args = append(args, values[0])
			values = values[1:]
			sql.WriteString("$" + strconv.Itoa(lead+len(args)))
		}
		if len(values) != 0 {
			return "", nil, fmt.Errorf("%w: %s %s has too many arguments", ErrNotCompilable, c.Field, c.Op)
		}
	}
	return sql.String(), args, nil
}

// arguments returns a condition's bound values in the order its fragment uses them.
func arguments(c Condition, now, today time.Time) ([]any, error) {
	missing := fmt.Errorf("%w: %s %s lacks a parameter", ErrNotCompilable, c.Field, c.Op)
	bornBy := func(years int) time.Time { return yearsBefore(today, years) }
	switch {
	case c.Field == FieldCity && c.Op == OpEq:
		if c.Value == nil {
			return nil, missing
		}
		return []any{*c.Value}, nil
	case c.Field == FieldCity && c.Op == OpIn:
		if len(c.Values) == 0 {
			return nil, missing
		}
		return []any{c.Values}, nil
	case c.Field == FieldAge && c.Op == OpGte:
		if c.Min == nil {
			return nil, missing
		}
		return []any{bornBy(*c.Min)}, nil
	case c.Field == FieldAge && c.Op == OpLte:
		if c.Max == nil {
			return nil, missing
		}
		return []any{bornBy(*c.Max + 1)}, nil
	case c.Field == FieldAge && c.Op == OpBetween:
		if c.Min == nil || c.Max == nil {
			return nil, missing
		}
		return []any{bornBy(*c.Min), bornBy(*c.Max + 1)}, nil
	case c.Field.IsEvent():
		if c.WithinDays == nil || (c.Op == OpAtLeast && c.Count == nil) {
			return nil, missing
		}
		// Validate enforces the bounds; this keeps a rule that skipped it from building a
		// window that overflows time.Duration.
		if *c.WithinDays < MinWithinDays || *c.WithinDays > MaxWithinDays {
			return nil, fmt.Errorf("%w: within_days %d is out of range", ErrNotCompilable, *c.WithinDays)
		}
		from, _ := Window(now, *c.WithinDays)
		values := []any{string(c.Field), from, now}
		if c.Op == OpAtLeast {
			values = append(values, *c.Count)
		}
		return values, nil
	}
	return nil, missing
}

// Counts is the size of a rule's audience per channel: users who match the rule, have
// consented to the channel and have a contact for it.
type Counts struct {
	SMS   int `json:"sms"`
	Email int `json:"email"`
	// Longest is the longest first name per channel, as stored, for the worst-case render
	// of the copy (FR-CNT-03). It is user data: it never goes to the LLM (FR-LLM-02), and
	// the API answer leaves it out.
	Longest Names `json:"-"`
}

// Names holds one first name per channel; "" when the channel's audience is empty.
type Names struct {
	SMS, Email string
}

// Querier is a pool, a connection or a transaction.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// CountAudience counts r's audience per channel at now. It is one of the three
// functions that may hand pgx SQL which is not a constant (NFR-SEC-06, D-13): the
// compiled rule, built only from the fragments in this file, with every value bound.
func CountAudience(ctx context.Context, db Querier, r Rule, now time.Time) (Counts, error) {
	q, err := CountQuery(r, now)
	if err != nil {
		return Counts{}, err
	}
	var c Counts
	var sms, email *string
	if err := db.QueryRow(ctx, q.SQL, q.Args...).Scan(&c.SMS, &c.Email, &sms, &email); err != nil {
		return Counts{}, fmt.Errorf("counting the audience: %w", err)
	}
	if sms != nil {
		c.Longest.SMS = *sms
	}
	if email != nil {
		c.Longest.Email = *email
	}
	return c, nil
}

// FreezeAudience writes r's audience at now, for channels, into the deliveries of
// campaign id, each due at due, and returns the frozen counts per channel with each
// channel's longest first name among the frozen rows (FR-APR-02, FR-CNT-03, B-1). It
// runs inside the approval transaction tx, so a failure later in the approval leaves no
// delivery behind. Like CountAudience it hands pgx SQL which is not a constant
// (NFR-SEC-06, D-13): the compiled rule inside a constant insert, every value bound.
func FreezeAudience(ctx context.Context, tx Querier, campaignID string, r Rule, channels []Channel, now, due time.Time) (Counts, error) {
	q, err := FreezeQuery(r, campaignID, channels, now, due)
	if err != nil {
		return Counts{}, err
	}
	var c Counts
	var sms, email *string
	if err := tx.QueryRow(ctx, q.SQL, q.Args...).Scan(&c.SMS, &c.Email, &sms, &email); err != nil {
		return Counts{}, fmt.Errorf("freezing the audience: %w", err)
	}
	if sms != nil {
		c.Longest.SMS = *sms
	}
	if email != nil {
		c.Longest.Email = *email
	}
	return c, nil
}

// Window is the rolling window of within_days days at now: [now - days*24h, now], both
// ends included (FR-AUD-06). The compiler counts with it and the preview shows it, so
// the two cannot drift apart.
func Window(now time.Time, days int) (start, end time.Time) {
	return now.Add(-time.Duration(days) * 24 * time.Hour), now
}

// yearsBefore is the same calendar day years earlier, at midnight UTC. On 29 February
// it gives 28 February of a year without that day, where time.AddDate would roll over
// to 1 March and count someone a day early.
func yearsBefore(day time.Time, years int) time.Time {
	y, m, d := day.Year()-years, day.Month(), day.Day()
	if last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day(); d > last {
		d = last
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
