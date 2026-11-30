package segment

import (
	"slices"

	js "github.com/orhanyarkin/smart-campaign-composer/backend/internal/jsonschema"
)

// Schema is the JSON schema of the rule for structured outputs (output_config.format).
// It follows the limits of the structured outputs page of the Claude docs
// (https://platform.claude.com/docs/en/build-with-claude/structured-outputs, checked
// 2026-11-30): every object has additionalProperties false; there are no minimum,
// maximum, minLength or maxLength keywords, since the API rejects them, so Validate
// carries every bound; and an anyOf stands alone, never beside type or properties.
//
// A condition is one of the whitelist's shapes (anyOf), each with exactly its
// operator's parameters, all required, in the order field, op, then the parameters. So
// the grammar itself rules out a missing count or an age written as a city, which the
// eval's sample run found Haiku 5.5 writing under one shape with every parameter
// optional (eval/results/2026-11-30-sample-haiku.md). The shapes come from the
// whitelist table, so the schema and Validate cannot drift apart; Validate still checks
// the bounds and the rest.
//
// The city names are an enum, so the model cannot return a city outside the catalog
// (A-10): a city it cannot match must go to unsupported_criteria. The schema changes
// only when the cities change, which also keeps the compiled grammar cached.
func Schema(cat Catalog) map[string]any {
	cities := make([]any, len(cat.Cities))
	for i, c := range cat.Cities {
		cities[i] = c
	}
	city := map[string]any{"type": "string", "enum": cities}
	return js.Object(
		js.M("version", map[string]any{"type": "integer", "enum": []any{Version}}),
		js.M("conditions", map[string]any{
			"type":  "array",
			"items": map[string]any{"anyOf": conditionShapes(city)},
		}),
		js.M("requested_channels", map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string", "enum": toAny(Channels)},
		}),
		js.M("unsupported_criteria", map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string"},
		}),
	)
}

// shape is one condition shape: the fields that share an operator with the same
// parameters, such as the three events with at_least.
type shape struct {
	fields []Field
	op     Op
	params params
}

// shapes walks the whitelist in Fields and Ops order and puts the fields that take an
// operator with the same parameters into one shape.
func shapes() []shape {
	var out []shape
	for _, f := range Fields {
		for _, op := range Ops {
			p, ok := whitelist[f][op]
			if !ok {
				continue
			}
			i := slices.IndexFunc(out, func(s shape) bool { return s.op == op && s.params == p })
			if i < 0 {
				out = append(out, shape{op: op, params: p})
				i = len(out) - 1
			}
			out[i].fields = append(out[i].fields, f)
		}
	}
	return out
}

func conditionShapes(city map[string]any) []any {
	integer := map[string]any{"type": "integer"}
	var out []any
	for _, s := range shapes() {
		members := []js.Member{
			js.M("field", map[string]any{"type": "string", "enum": toAny(s.fields)}),
			js.M("op", map[string]any{"type": "string", "enum": []any{string(s.op)}}),
		}
		for _, p := range []struct {
			on   bool
			name string
			v    any
		}{
			{s.params.value, "value", city},
			{s.params.values, "values", map[string]any{"type": "array", "items": city}},
			{s.params.min, "min", integer},
			{s.params.max, "max", integer},
			{s.params.count, "count", integer},
			{s.params.withinDays, "within_days", integer},
		} {
			if p.on {
				members = append(members, js.M(p.name, p.v))
			}
		}
		out = append(out, js.Object(members...))
	}
	return out
}

func toAny[T ~string](values []T) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

func toStrings[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}
