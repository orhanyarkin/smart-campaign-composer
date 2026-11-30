package segment

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

// schemaJSON is the schema as the API receives it: marshalled, then read back.
func schemaJSON(t *testing.T, cat Catalog) map[string]any {
	t.Helper()
	raw, err := json.Marshal(Schema(cat))
	if err != nil {
		t.Fatalf("the schema does not marshal: %v", err)
	}
	var s map[string]any
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("the schema is not JSON: %v", err)
	}
	return s
}

func strs(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func obj(v any, keys ...string) map[string]any {
	m := v.(map[string]any)
	for _, k := range keys {
		m = m[k].(map[string]any)
	}
	return m
}

// Covers: FR-AUD-01
func TestRuleSchema_MatchesTheDecoder(t *testing.T) {
	cat := Catalog{Cities: []string{"İstanbul", "Ankara"}}
	s := schemaJSON(t, cat)

	// The rule's keys are exactly the decoder's, all required, in its order.
	if got := slices.Sorted(maps.Keys(obj(s, "properties"))); !slices.Equal(got, slices.Sorted(slices.Values(ruleKeys))) {
		t.Errorf("rule keys = %v, want %v", got, ruleKeys)
	}
	if got := strs(s["required"]); !slices.Equal(got, ruleKeys) {
		t.Errorf("required rule keys = %v, want %v in that order", got, ruleKeys)
	}
	// Every condition key a shape uses is one the decoder accepts.
	for _, sh := range obj(s, "properties", "conditions", "items")["anyOf"].([]any) {
		for k := range obj(sh, "properties") {
			if !slices.Contains(conditionKeys, k) {
				t.Errorf("a condition shape has the key %q, which the decoder rejects", k)
			}
		}
	}

	// Every object is closed, and no keyword the API rejects is used anywhere; an anyOf
	// stands alone, never beside type or properties.
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			if x["type"] == "object" && x["additionalProperties"] != false {
				t.Errorf("%s: object without additionalProperties false", path)
			}
			for _, k := range []string{"minimum", "maximum", "minLength", "maxLength", "multipleOf", "oneOf", "not"} {
				if _, ok := x[k]; ok {
					t.Errorf("%s: uses %s, which structured outputs do not support", path, k)
				}
			}
			if _, ok := x["anyOf"]; ok && (x["type"] != nil || x["properties"] != nil) {
				t.Errorf("%s: anyOf beside type or properties, which structured outputs do not support", path)
			}
			for k, child := range x {
				walk(path+"."+k, child)
			}
		case []any:
			for _, child := range x {
				walk(path+"[]", child)
			}
		}
	}
	walk("schema", s)

	ch := obj(s, "properties", "requested_channels", "items")["enum"]
	if got := strs(ch); !slices.Equal(got, toStrings(Channels)) {
		t.Errorf("requested_channels enum = %v", got)
	}
}

// Covers: FR-AUD-01, FR-AUD-02
func TestRuleSchema_GivesEachOperatorOnlyItsOwnRequiredParameters(t *testing.T) {
	cat := Catalog{Cities: []string{"İstanbul", "Ankara"}}
	shapeList := obj(schemaJSON(t, cat), "properties", "conditions", "items")["anyOf"].([]any)

	// Each shape allows one operator for some fields, with every parameter required and
	// in the order field, op, then the parameters; together the shapes are the whitelist,
	// each (field, op) pair in exactly one.
	covered := map[Field]map[Op]bool{}
	optional := 0
	for i, raw := range shapeList {
		sh := raw.(map[string]any)
		props := obj(sh, "properties")
		required := strs(sh["required"])
		if len(required) != len(props) {
			optional += len(props) - len(required)
			t.Errorf("shape %d: %d properties, %d required; every parameter must be required", i, len(props), len(required))
		}
		if len(required) < 2 || required[0] != "field" || required[1] != "op" {
			t.Errorf("shape %d: required %v, want field and op first", i, required)
		}
		ops := strs(obj(props, "op")["enum"])
		if len(ops) != 1 {
			t.Fatalf("shape %d: ops %v, want one", i, ops)
		}
		op := Op(ops[0])
		for _, f := range strs(obj(props, "field")["enum"]) {
			field := Field(f)
			want, ok := whitelist[field][op]
			if !ok {
				t.Errorf("shape %d allows %s %s, which the whitelist does not", i, field, op)
				continue
			}
			if covered[field] == nil {
				covered[field] = map[Op]bool{}
			}
			if covered[field][op] {
				t.Errorf("%s %s is in more than one shape", field, op)
			}
			covered[field][op] = true
			got := params{
				value: props["value"] != nil, values: props["values"] != nil, min: props["min"] != nil,
				max: props["max"] != nil, count: props["count"] != nil, withinDays: props["within_days"] != nil,
			}
			if got != want {
				t.Errorf("%s %s: parameters %+v, want %+v", field, op, got, want)
			}
		}
		// A city parameter is the catalog's enum.
		if v, ok := props["value"]; ok && !slices.Equal(strs(obj(v)["enum"]), cat.Cities) {
			t.Errorf("shape %d: value enum is not the catalog", i)
		}
		if v, ok := props["values"]; ok && !slices.Equal(strs(obj(v, "items")["enum"]), cat.Cities) {
			t.Errorf("shape %d: values enum is not the catalog", i)
		}
	}
	for f, ops := range whitelist {
		for op := range ops {
			if !covered[f][op] {
				t.Errorf("%s %s is in the whitelist but in no shape", f, op)
			}
		}
	}
	// The events share their two shapes, so the anyOf stays small: 2 city, 3 age, 2
	// event shapes, and no optional parameter against the API's limit of 24.
	if len(shapeList) != 7 || optional != 0 {
		t.Errorf("%d shapes with %d optional parameters, want 7 with none", len(shapeList), optional)
	}

	// The shapes reject what the sample run saw Haiku write: an at_least without its
	// count, and an age written as a city. Both are valid JSON that only Validate caught
	// under the old schema; now no shape matches them.
	for _, bad := range []map[string]any{
		{"field": "cart_add", "op": "at_least", "within_days": 30},
		{"field": "age", "op": "lte", "value": "Ankara"},
		{"field": "age", "op": "between", "within_days": 0},
	} {
		if matchesAShape(shapeList, bad) {
			t.Errorf("%v matches a shape", bad)
		}
	}
	for _, good := range []map[string]any{
		{"field": "cart_add", "op": "at_least", "count": 1, "within_days": 30},
		{"field": "age", "op": "between", "min": 25, "max": 34},
		{"field": "city", "op": "eq", "value": "Ankara"},
	} {
		if !matchesAShape(shapeList, good) {
			t.Errorf("%v matches no shape", good)
		}
	}
}

// matchesAShape is the anyOf rule for these closed objects: the keys are exactly a
// shape's required keys, and field and op are in its enums.
func matchesAShape(shapes []any, c map[string]any) bool {
	for _, raw := range shapes {
		sh := raw.(map[string]any)
		props := obj(sh, "properties")
		required := strs(sh["required"])
		if !slices.Equal(slices.Sorted(maps.Keys(c)), slices.Sorted(slices.Values(required))) {
			continue
		}
		if slices.Contains(strs(obj(props, "field")["enum"]), c["field"].(string)) &&
			slices.Contains(strs(obj(props, "op")["enum"]), c["op"].(string)) {
			return true
		}
	}
	return false
}
