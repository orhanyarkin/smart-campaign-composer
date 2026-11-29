package segment_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// sampleBriefRule is the rule for the CASE sample brief: "Son 30 günde sepetine ürün
// ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara ..." (§4.4).
const sampleBriefRule = `{
  "version": 1,
  "conditions": [
    {"field": "city", "op": "in", "values": ["İstanbul"]},
    {"field": "cart_add", "op": "at_least", "count": 1, "within_days": 30},
    {"field": "purchase", "op": "none", "within_days": 30}
  ],
  "requested_channels": [],
  "unsupported_criteria": []
}`

var catalog = segment.Catalog{Cities: []string{"İstanbul", "Ankara", "İzmir", "Gaziantep"}}

func intp(n int) *int       { return &n }
func strp(s string) *string { return &s }

func wantDecodeError(t *testing.T, json, contains string) {
	t.Helper()
	_, err := segment.Decode([]byte(json))
	if !errors.Is(err, segment.ErrDecode) {
		t.Fatalf("Decode(%s) = %v, want ErrDecode", json, err)
	}
	if !strings.Contains(err.Error(), contains) {
		t.Errorf("Decode(%s) error %q does not mention %q", json, err, contains)
	}
}

// Covers: FR-AUD-01
func TestRuleDecode_AcceptsSampleBriefRule(t *testing.T) {
	r, err := segment.Decode([]byte(sampleBriefRule))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(r.Conditions) != 3 || r.Conditions[0].Values[0] != "İstanbul" ||
		*r.Conditions[1].Count != 1 || *r.Conditions[2].WithinDays != 30 || r.Conditions[2].Count != nil {
		t.Errorf("decoded %+v", r)
	}
	if errs := segment.Validate(r, catalog); errs != nil {
		t.Errorf("Validate: %v", errs)
	}
}

// Covers: FR-AUD-01
func TestRuleDecode_RejectsUnknownField(t *testing.T) {
	cases := map[string]string{
		"top level":           strings.Replace(sampleBriefRule, `"version": 1,`, `"version": 1, "include_all": true,`, 1),
		"in a condition":      strings.Replace(sampleBriefRule, `"op": "in",`, `"op": "in", "or": true,`, 1),
		"key with other case": strings.Replace(sampleBriefRule, `"field": "city"`, `"Field": "city"`, 1),
		"missing key":         strings.Replace(sampleBriefRule, `"unsupported_criteria": []`, `"requested_channels": []`, 1),
	}
	for name, json := range cases {
		t.Run(name, func(t *testing.T) { wantDecodeError(t, json, "key") })
	}
}

// Covers: FR-AUD-01
func TestRuleDecode_RejectsUnsupportedVersion(t *testing.T) {
	for _, v := range []string{`0`, `2`, `null`} {
		wantDecodeError(t, strings.Replace(sampleBriefRule, `"version": 1`, `"version": `+v, 1), "version")
	}
}

// Covers: FR-AUD-01
func TestRuleDecode_RejectsUnknownEnum(t *testing.T) {
	cases := map[string][2]string{
		"field":   {`"field": "cart_add"`, `"field": "cart_abandon"`},
		"op":      {`"op": "none"`, `"op": "not"`},
		"channel": {`"requested_channels": []`, `"requested_channels": ["push"]`},
		"case":    {`"op": "in"`, `"op": "IN"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			wantDecodeError(t, strings.Replace(sampleBriefRule, c[0], c[1], 1), "is not one of")
		})
	}
}

// Covers: FR-AUD-01
func TestRuleDecode_RejectsStringForInteger(t *testing.T) {
	cases := []string{
		strings.Replace(sampleBriefRule, `"count": 1`, `"count": "1"`, 1),
		strings.Replace(sampleBriefRule, `"within_days": 30}`, `"within_days": "30"}`, 1),
		strings.Replace(sampleBriefRule, `"version": 1`, `"version": "1"`, 1),
		strings.Replace(sampleBriefRule, `"count": 1`, `"count": 1.5`, 1),
		strings.Replace(sampleBriefRule, `["İstanbul"]`, `"İstanbul"`, 1),
	}
	for _, json := range cases {
		wantDecodeError(t, json, "")
	}
}

// Covers: FR-AUD-01
func TestRuleDecode_RejectsTruncatedJSON(t *testing.T) {
	for _, json := range []string{
		sampleBriefRule[:len(sampleBriefRule)/2],
		sampleBriefRule[:len(sampleBriefRule)-1],
		``,
		`null`,
		sampleBriefRule + `{}`,
		"```json\n" + sampleBriefRule + "\n```",
	} {
		wantDecodeError(t, json, "")
	}
}

func cityIn(values ...string) segment.Condition {
	return segment.Condition{Field: segment.FieldCity, Op: segment.OpIn, Values: values}
}

func rule(conds ...segment.Condition) segment.Rule {
	return segment.Rule{Version: 1, Conditions: conds}
}

// wantInvalid checks that Validate rejects r with an error at path.
func wantInvalid(t *testing.T, r segment.Rule, path string) {
	t.Helper()
	errs := segment.Validate(r, catalog)
	for _, e := range errs {
		if e.Path == path {
			return
		}
	}
	t.Errorf("Validate(%+v) = %v, want an error at %s", r, errs, path)
}

// Covers: FR-AUD-02
func TestSegmentRule_RejectsFieldOutsideWhitelist(t *testing.T) {
	for _, f := range []segment.Field{"income", "email", "user_id", "city OR 1=1"} {
		wantInvalid(t, rule(segment.Condition{Field: f, Op: segment.OpEq, Value: strp("x")}), "conditions[0].field")
	}
}

// Covers: FR-AUD-02
func TestSegmentRule_RejectsOperatorNotAllowedForField(t *testing.T) {
	cases := []segment.Condition{
		{Field: segment.FieldCity, Op: segment.OpGte, Min: intp(30)},
		{Field: segment.FieldAge, Op: segment.OpIn, Values: []string{"30"}},
		{Field: segment.FieldAge, Op: segment.OpEq, Value: strp("30")},
		{Field: segment.FieldPurchase, Op: segment.OpEq, Value: strp("1")},
		{Field: segment.FieldCartAdd, Op: segment.OpBetween, Min: intp(1), Max: intp(2)},
	}
	for _, c := range cases {
		wantInvalid(t, rule(c), "conditions[0].op")
	}
	// A parameter the pair does not take is rejected too, so the rule means exactly what
	// its description says.
	wantInvalid(t, rule(segment.Condition{Field: segment.FieldPurchase, Op: segment.OpNone, WithinDays: intp(30), Count: intp(1)}), "conditions[0].count")
	wantInvalid(t, rule(segment.Condition{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(30), Max: intp(40)}), "conditions[0].max")
	wantInvalid(t, rule(segment.Condition{Field: segment.FieldCartAdd, Op: segment.OpAtLeast, Count: intp(1)}), "conditions[0].within_days")
}

// Covers: FR-AUD-02, NFR-SEC-01
func TestSegmentRule_RejectsWithinDaysOutOfRange(t *testing.T) {
	for _, days := range []int{0, -1, 366, 100000} {
		wantInvalid(t, rule(segment.Condition{Field: segment.FieldPurchase, Op: segment.OpNone, WithinDays: intp(days)}), "conditions[0].within_days")
	}
	for _, n := range []int{0, 101} {
		wantInvalid(t, rule(segment.Condition{Field: segment.FieldCartAdd, Op: segment.OpAtLeast, Count: intp(n), WithinDays: intp(30)}), "conditions[0].count")
	}
	wantInvalid(t, rule(segment.Condition{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(17)}), "conditions[0].min")
	wantInvalid(t, rule(segment.Condition{Field: segment.FieldAge, Op: segment.OpLte, Max: intp(101)}), "conditions[0].max")
	wantInvalid(t, rule(segment.Condition{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(40), Max: intp(30)}), "conditions[0]")
}

// Covers: FR-AUD-02
func TestSegmentRule_RejectsUnknownCity(t *testing.T) {
	// Exact names only (A-10): no case folding, no ASCII spelling, no surrounding space.
	for _, name := range []string{"istanbul", "Istanbul", "ISTANBUL", " İstanbul", "Paris", ""} {
		wantInvalid(t, rule(cityIn(name)), "conditions[0].values[0]")
		wantInvalid(t, rule(segment.Condition{Field: segment.FieldCity, Op: segment.OpEq, Value: strp(name)}), "conditions[0].value")
	}
}

// Covers: FR-AUD-02, NFR-SEC-01
func TestSegmentRule_RejectsTooManyConditionsOrValues(t *testing.T) {
	wantInvalid(t, rule(), "conditions")
	var eleven []segment.Condition
	for range 11 {
		eleven = append(eleven, segment.Condition{Field: segment.FieldPurchase, Op: segment.OpNone, WithinDays: intp(30)})
	}
	wantInvalid(t, rule(eleven...), "conditions")

	cities := make([]string, 21)
	for i := range cities {
		cities[i] = "İstanbul"
	}
	wantInvalid(t, rule(cityIn(cities...)), "conditions[0].values")
	wantInvalid(t, rule(cityIn()), "conditions[0].values")
	wantInvalid(t, rule(cityIn("İstanbul", "İstanbul")), "conditions[0].values[1]")
	wantInvalid(t, rule(cityIn("İstanbul"), cityIn("Ankara")), "conditions[1].field")

	r := rule(cityIn("İstanbul"))
	r.RequestedChannels = []segment.Channel{segment.ChannelSMS, segment.ChannelSMS}
	wantInvalid(t, r, "requested_channels[1]")
	r = rule(cityIn("İstanbul"))
	r.UnsupportedCriteria = make([]string, 11)
	for i := range r.UnsupportedCriteria {
		r.UnsupportedCriteria[i] = "gelir"
	}
	wantInvalid(t, r, "unsupported_criteria")
	// A NUL cannot be stored, and a bidirectional override would show other text than it
	// holds; both are rejected.
	for _, s := range []string{"gelir\x00", "\u202egelir", "satır\nsonu"} {
		r = rule(cityIn("İstanbul"))
		r.UnsupportedCriteria = []string{s}
		wantInvalid(t, r, "unsupported_criteria[0]")
	}
}

// Covers: FR-AUD-02
func TestSegmentRule_AcceptsEveryWhitelistedFieldOperatorPair(t *testing.T) {
	ok := []segment.Condition{
		{Field: segment.FieldCity, Op: segment.OpEq, Value: strp("İzmir")},
		cityIn("İstanbul", "Ankara", "Gaziantep"),
		{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(18)},
		{Field: segment.FieldAge, Op: segment.OpLte, Max: intp(100)},
		{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(25), Max: intp(25)},
	}
	for _, f := range []segment.Field{segment.FieldCartAdd, segment.FieldPurchase, segment.FieldProductView} {
		ok = append(ok,
			segment.Condition{Field: f, Op: segment.OpAtLeast, Count: intp(100), WithinDays: intp(365)},
			segment.Condition{Field: f, Op: segment.OpNone, WithinDays: intp(1)})
	}
	for _, c := range ok {
		if errs := segment.Validate(rule(c), catalog); errs != nil {
			t.Errorf("Validate(%s %s) = %v, want valid", c.Field, c.Op, errs)
		}
	}
	// A rule that lists unsupported criteria may have no condition at all (FR-AUD-05).
	r := rule()
	r.UnsupportedCriteria = []string{"geliri yüksek olanlar"}
	r.RequestedChannels = []segment.Channel{segment.ChannelSMS, segment.ChannelEmail}
	if errs := segment.Validate(r, catalog); errs != nil {
		t.Errorf("Validate(only unsupported criteria) = %v, want valid", errs)
	}
}

// Covers: FR-AUD-04, NFR-SEC-01
func TestSegmentRule_RejectsConsentField(t *testing.T) {
	// The schema has no consent key and no consent field, so the decoder rejects both.
	wantDecodeError(t, strings.Replace(sampleBriefRule, `"version": 1,`, `"version": 1, "ignore_consent": true,`, 1), "key")
	wantDecodeError(t, strings.Replace(sampleBriefRule, `"field": "city", "op": "in", "values": ["İstanbul"]`, `"field": "sms_consent", "op": "eq", "value": "false"`, 1), "is not one of")
	// A rule built in code with a consent-like field is rejected with a clear reason.
	for _, f := range []segment.Field{"sms_consent", "email_consent", "consent"} {
		wantInvalid(t, rule(segment.Condition{Field: f, Op: segment.OpEq, Value: strp("false")}), "conditions[0].field")
	}
	errs := segment.Validate(rule(segment.Condition{Field: "sms_consent", Op: segment.OpEq, Value: strp("false")}), catalog)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "code adds it") {
		t.Errorf("Validate(consent field) = %v, want the consent reason", errs)
	}
}
