package segment

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

// Covers: FR-AUD-01
func TestRuleSchema_MatchesTheDecoder(t *testing.T) {
	cat := Catalog{Cities: []string{"İstanbul", "Ankara"}}
	s := Schema(cat)
	// The schema goes to the API as JSON, so it must marshal.
	if _, err := json.Marshal(s); err != nil {
		t.Fatalf("the schema does not marshal: %v", err)
	}

	props := func(obj map[string]any) []string {
		return slices.Sorted(maps.Keys(obj["properties"].(map[string]any)))
	}
	strs := func(v any) []string {
		var out []string
		for _, x := range v.([]any) {
			out = append(out, x.(string))
		}
		return out
	}

	// The keys the schema allows are exactly the keys the decoder accepts, all required
	// at the top and field and op required in a condition.
	if got, want := props(s), slices.Sorted(slices.Values(ruleKeys)); !slices.Equal(got, want) {
		t.Errorf("rule keys = %v, want %v", got, want)
	}
	if got := strs(s["required"]); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(ruleKeys))) {
		t.Errorf("required rule keys = %v, want all of %v", got, ruleKeys)
	}
	cond := s["properties"].(map[string]any)["conditions"].(map[string]any)["items"].(map[string]any)
	if got, want := props(cond), slices.Sorted(slices.Values(conditionKeys)); !slices.Equal(got, want) {
		t.Errorf("condition keys = %v, want %v", got, want)
	}
	if got := strs(cond["required"]); !slices.Equal(got, []string{"field", "op"}) {
		t.Errorf("required condition keys = %v, want field and op", got)
	}

	// Every object is closed, and no keyword the API rejects is used anywhere.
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

	// The enums are the decoder's enums, and the cities are the catalog's.
	cp := cond["properties"].(map[string]any)
	check := func(name string, got any, want []string) {
		if g := strs(got); !slices.Equal(g, want) {
			t.Errorf("%s enum = %v, want %v", name, g, want)
		}
	}
	check("field", cp["field"].(map[string]any)["enum"], toStrings(Fields))
	check("op", cp["op"].(map[string]any)["enum"], toStrings(Ops))
	check("value", cp["value"].(map[string]any)["enum"], cat.Cities)
	check("values", cp["values"].(map[string]any)["items"].(map[string]any)["enum"], cat.Cities)
	ch := s["properties"].(map[string]any)["requested_channels"].(map[string]any)["items"].(map[string]any)["enum"]
	check("requested_channels", ch, toStrings(Channels))
}
