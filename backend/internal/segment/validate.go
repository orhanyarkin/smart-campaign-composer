package segment

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The bounds of A-38 and FR-AUD-02.
const (
	MinConditions         = 1
	MaxConditions         = 10
	MaxCities             = 20
	MinAge, MaxAge        = 18, 100
	MinCount, MaxCount    = 1, 100
	MinWithinDays         = 1
	MaxWithinDays         = 365
	MaxUnsupported        = 10
	MaxUnsupportedRunes   = 200
	maxRequestedChannels  = 2
	consentLikeFieldNames = "consent"
)

// params says which parameters a (field, op) pair takes. Every other parameter must be
// absent. The table is the whitelist: a pair that is not in it is rejected.
type params struct {
	value, values, min, max, count, withinDays bool
}

var whitelist = map[Field]map[Op]params{
	FieldCity: {
		OpEq: {value: true},
		OpIn: {values: true},
	},
	FieldAge: {
		OpGte:     {min: true},
		OpLte:     {max: true},
		OpBetween: {min: true, max: true},
	},
	FieldCartAdd:     eventOps,
	FieldPurchase:    eventOps,
	FieldProductView: eventOps,
}

var eventOps = map[Op]params{
	OpAtLeast: {count: true, withinDays: true},
	OpNone:    {withinDays: true},
}

// Catalog is what a rule may refer to beyond the fixed whitelist: the canonical city
// names from the cities table (A-10).
type Catalog struct {
	Cities []string
}

// FieldError is one problem with a rule, at a JSON path such as
// "conditions[1].within_days". The repair loop sends these back to the LLM (FR-CNT-08).
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (e FieldError) String() string { return e.Path + ": " + e.Message }

// Validate checks a decoded rule against the whitelist, the bounds and the catalog
// (FR-AUD-02). It returns every problem it finds, not only the first, and nil when the
// rule is valid. Nothing may run a rule that has errors.
func Validate(r Rule, cat Catalog) []FieldError {
	var errs []FieldError
	add := func(path, msg string) {
		errs = append(errs, FieldError{Path: path, Message: msg})
	}

	if r.Version != Version {
		add("version", "must be "+strconv.Itoa(Version))
	}

	// A rule the whitelist cannot fully express lists what it left out and blocks the
	// flow (FR-AUD-05); it may then have no condition at all.
	minConditions := MinConditions
	if len(r.UnsupportedCriteria) > 0 {
		minConditions = 0
	}
	if n := len(r.Conditions); n < minConditions || n > MaxConditions {
		add("conditions", "must have "+strconv.Itoa(minConditions)+" to "+strconv.Itoa(MaxConditions)+" conditions, has "+strconv.Itoa(n))
	}

	seen := map[Field]bool{}
	for i, c := range r.Conditions {
		path := "conditions[" + strconv.Itoa(i) + "]"
		ops, ok := whitelist[c.Field]
		if !ok {
			if strings.Contains(strings.ToLower(string(c.Field)), consentLikeFieldNames) {
				add(path+".field", "consent is not part of a rule; code adds it to every query")
			} else {
				add(path+".field", "is not a supported field; supported: "+strings.Join(toStrings(Fields), ", "))
			}
			continue
		}
		p, ok := ops[c.Op]
		if !ok {
			add(path+".op", "this operator is not allowed for "+string(c.Field)+"; allowed: "+opList(ops))
			continue
		}
		if !c.Field.IsEvent() {
			if seen[c.Field] {
				hint := "; use between for an age range"
				if c.Field == FieldCity {
					hint = "; use in for several cities"
				}
				add(path+".field", "only one "+string(c.Field)+" condition is allowed"+hint)
			}
			seen[c.Field] = true
		}
		validateParams(path, c, p, cat, add)
	}

	seenChannel := map[Channel]bool{}
	if len(r.RequestedChannels) > maxRequestedChannels {
		add("requested_channels", "must list each channel at most once")
	}
	for i, ch := range r.RequestedChannels {
		if !slices.Contains(Channels, ch) {
			add("requested_channels["+strconv.Itoa(i)+"]", "is not a channel; use sms or email")
		}
		if seenChannel[ch] {
			add("requested_channels["+strconv.Itoa(i)+"]", "this channel is listed twice")
		}
		seenChannel[ch] = true
	}

	if len(r.UnsupportedCriteria) > MaxUnsupported {
		add("unsupported_criteria", "must list at most "+strconv.Itoa(MaxUnsupported)+" criteria")
	}
	for i, s := range r.UnsupportedCriteria {
		if n := utf8.RuneCountInString(strings.TrimSpace(s)); n == 0 || n > MaxUnsupportedRunes || !plainText(s) {
			add("unsupported_criteria["+strconv.Itoa(i)+"]", "must be 1 to "+strconv.Itoa(MaxUnsupportedRunes)+" characters of plain text")
		}
	}
	return errs
}

func validateParams(path string, c Condition, p params, cat Catalog, add func(path, msg string)) {
	// A parameter the pair does not take must be absent, so the rule means exactly what
	// its description says.
	present := params{
		value: c.Value != nil, values: c.Values != nil, min: c.Min != nil,
		max: c.Max != nil, count: c.Count != nil, withinDays: c.WithinDays != nil,
	}
	check := func(name string, want, got bool) bool {
		switch {
		case want && !got:
			add(path+"."+name, "is required for "+string(c.Field)+" "+string(c.Op))
		case !want && got:
			add(path+"."+name, "is not allowed for "+string(c.Field)+" "+string(c.Op))
		}
		return want && got
	}

	if check("value", p.value, present.value) {
		checkCity(path+".value", *c.Value, cat, add)
	}
	if check("values", p.values, present.values) {
		if n := len(c.Values); n < 1 || n > MaxCities {
			add(path+".values", "must list 1 to "+strconv.Itoa(MaxCities)+" cities, lists "+strconv.Itoa(n))
		}
		for i, v := range c.Values {
			checkCity(path+".values["+strconv.Itoa(i)+"]", v, cat, add)
			if slices.Index(c.Values, v) < i {
				add(path+".values["+strconv.Itoa(i)+"]", "this city is listed twice")
			}
		}
	}
	minOK := check("min", p.min, present.min) && inRange(path+".min", *c.Min, MinAge, MaxAge, add)
	maxOK := check("max", p.max, present.max) && inRange(path+".max", *c.Max, MinAge, MaxAge, add)
	if minOK && maxOK && *c.Min > *c.Max {
		add(path, "min ("+strconv.Itoa(*c.Min)+") must not be greater than max ("+strconv.Itoa(*c.Max)+")")
	}
	if check("count", p.count, present.count) {
		inRange(path+".count", *c.Count, MinCount, MaxCount, add)
	}
	if check("within_days", p.withinDays, present.withinDays) {
		inRange(path+".within_days", *c.WithinDays, MinWithinDays, MaxWithinDays, add)
	}
}

func checkCity(path, name string, cat Catalog, add func(path, msg string)) {
	if !slices.Contains(cat.Cities, name) {
		add(path, "is not a known city; use the exact name from the list")
	}
}

func inRange(path string, v, lo, hi int, add func(path, msg string)) bool {
	if v < lo || v > hi {
		add(path, "must be between "+strconv.Itoa(lo)+" and "+strconv.Itoa(hi)+", is "+strconv.Itoa(v))
		return false
	}
	return true
}

func opNames(ops map[Op]params) []Op {
	var out []Op
	for _, op := range Ops {
		if _, ok := ops[op]; ok {
			out = append(out, op)
		}
	}
	return out
}

// opList is opNames as text, for an error message: "at_least, none".
func opList(ops map[Op]params) string {
	return strings.Join(toStrings(opNames(ops)), ", ")
}

// plainText reports whether s holds no control or format character, such as NUL or a
// bidirectional override: such text cannot go into Postgres text or jsonb (NUL), or
// would show differently from what it says.
func plainText(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}
