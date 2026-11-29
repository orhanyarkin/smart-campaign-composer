// Package segment holds the audience rule (D-02): a flat, versioned AND list of
// conditions over whitelisted fields. The LLM writes the rule as JSON; this package
// decodes it strictly (FR-AUD-01), validates it against the whitelist (FR-AUD-02),
// describes it in plain Turkish (FR-AUD-09) and compiles it to SQL whose values are all
// bound (FR-AUD-03). The rule has no consent field: code adds consent to every query
// (FR-AUD-04).
package segment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

// Version is the only rule version this build understands.
const Version = 1

// Field is a whitelisted field (A-35).
type Field string

// The fields of whitelist v1 (FR-AUD-02).
const (
	FieldCity        Field = "city"
	FieldAge         Field = "age"
	FieldCartAdd     Field = "cart_add"
	FieldPurchase    Field = "purchase"
	FieldProductView Field = "product_view"
)

// Fields lists every whitelisted field, in catalog order.
var Fields = []Field{FieldCity, FieldAge, FieldCartAdd, FieldPurchase, FieldProductView}

// IsEvent reports whether f is an event kind (stored in user_events.kind).
func (f Field) IsEvent() bool {
	return f == FieldCartAdd || f == FieldPurchase || f == FieldProductView
}

// Op is a condition operator.
type Op string

// The operators of whitelist v1.
const (
	OpEq      Op = "eq"
	OpIn      Op = "in"
	OpGte     Op = "gte"
	OpLte     Op = "lte"
	OpBetween Op = "between"
	OpAtLeast Op = "at_least"
	OpNone    Op = "none"
)

// Ops lists every operator.
var Ops = []Op{OpEq, OpIn, OpGte, OpLte, OpBetween, OpAtLeast, OpNone}

// Channel is a send channel.
type Channel string

// The channels.
const (
	ChannelSMS   Channel = "sms"
	ChannelEmail Channel = "email"
)

// Channels lists both channels.
var Channels = []Channel{ChannelSMS, ChannelEmail}

// Condition is one AND term. Which parameters it takes depends on the field and the
// operator (see the whitelist in validate.go); every other parameter must be absent.
//
//	city eq:            value
//	city in:            values
//	age gte / lte:      min / max
//	age between:        min and max
//	event at_least:     count and within_days
//	event none:         within_days
type Condition struct {
	Field      Field    `json:"field"`
	Op         Op       `json:"op"`
	Value      *string  `json:"value,omitempty"`
	Values     []string `json:"values,omitempty"`
	Min        *int     `json:"min,omitempty"`
	Max        *int     `json:"max,omitempty"`
	Count      *int     `json:"count,omitempty"`
	WithinDays *int     `json:"within_days,omitempty"`
}

// Rule is the audience rule as the LLM returns it.
type Rule struct {
	Version             int         `json:"version"`
	Conditions          []Condition `json:"conditions"`
	RequestedChannels   []Channel   `json:"requested_channels"`
	UnsupportedCriteria []string    `json:"unsupported_criteria"`
}

var (
	ruleKeys      = []string{"version", "conditions", "requested_channels", "unsupported_criteria"}
	conditionKeys = []string{"field", "op", "value", "values", "min", "max", "count", "within_days"}
)

// ErrDecode marks every error Decode returns.
var ErrDecode = errors.New("the audience rule is not valid JSON of the expected shape")

// Decode parses the LLM's JSON into a Rule, with no coercion (FR-AUD-01). It rejects
// invalid or truncated JSON, trailing data, a key that is not in the schema (matched
// exactly, so "Field" is not "field"), a missing required key, a value of the wrong JSON
// type, a version other than 1, and a field, operator or channel outside the enums. A
// null optional parameter counts as absent. Decode checks shape only; Validate checks
// the whitelist and the bounds.
func Decode(data []byte) (Rule, error) {
	var r Rule
	if err := strictUnmarshal(data, &r); err != nil {
		return Rule{}, fmt.Errorf("%w: %w", ErrDecode, err)
	}
	if r.Version != Version {
		return Rule{}, fmt.Errorf("%w: version is %d; only version %d is supported", ErrDecode, r.Version, Version)
	}
	return r, nil
}

// UnmarshalJSON decodes a rule object with exact keys, all four of them required.
func (r *Rule) UnmarshalJSON(data []byte) error {
	type plain Rule
	if err := exactKeys(data, ruleKeys, ruleKeys); err != nil {
		return err
	}
	return strictUnmarshal(data, (*plain)(r))
}

// UnmarshalJSON decodes a condition object with exact keys; field and op are required.
func (c *Condition) UnmarshalJSON(data []byte) error {
	type plain Condition
	if err := exactKeys(data, conditionKeys, []string{"field", "op"}); err != nil {
		return err
	}
	return strictUnmarshal(data, (*plain)(c))
}

// UnmarshalJSON accepts only a whitelisted field name.
func (f *Field) UnmarshalJSON(data []byte) error { return enum(data, Fields, f, "field") }

// UnmarshalJSON accepts only a known operator.
func (o *Op) UnmarshalJSON(data []byte) error { return enum(data, Ops, o, "op") }

// UnmarshalJSON accepts only sms or email.
func (c *Channel) UnmarshalJSON(data []byte) error { return enum(data, Channels, c, "channel") }

func enum[T ~string](data []byte, allowed []T, out *T, what string) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("%s must be a string", what)
	}
	if !slices.Contains(allowed, T(s)) {
		return fmt.Errorf("%s %q is not one of %v", what, s, allowed)
	}
	*out = T(s)
	return nil
}

// strictUnmarshal decodes one JSON value into v, rejecting unknown keys and trailing data.
func strictUnmarshal(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after the JSON value")
	}
	return nil
}

// exactKeys checks an object's keys byte for byte: encoding/json matches keys without
// regard to case, which would let "Field" or "CONDITIONS" through.
func exactKeys(data []byte, allowed, required []string) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	for k := range obj {
		if !slices.Contains(allowed, k) {
			return fmt.Errorf("unknown key %q", k)
		}
	}
	for _, k := range required {
		if _, ok := obj[k]; !ok {
			return fmt.Errorf("missing key %q", k)
		}
	}
	return nil
}
