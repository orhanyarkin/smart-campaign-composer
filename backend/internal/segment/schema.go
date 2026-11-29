package segment

// Schema is the JSON schema of the rule for structured outputs (output_config.format).
// It follows the limits of the structured outputs page of the Claude docs
// (https://platform.claude.com/docs/en/build-with-claude/structured-outputs, checked
// 2026-11-29): every object has additionalProperties false; there are no minimum,
// maximum, minLength or maxLength keywords, since the API rejects them, so Validate
// carries every bound; and the condition object has six optional parameters, well
// under the limit of 24.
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
	integer := map[string]any{"type": "integer"}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             toAny(ruleKeys),
		"properties": map[string]any{
			"version": map[string]any{"type": "integer", "enum": []any{Version}},
			"conditions": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []any{"field", "op"},
					"properties": map[string]any{
						"field":       map[string]any{"type": "string", "enum": toAny(Fields)},
						"op":          map[string]any{"type": "string", "enum": toAny(Ops)},
						"value":       city,
						"values":      map[string]any{"type": "array", "items": city},
						"min":         integer,
						"max":         integer,
						"count":       integer,
						"within_days": integer,
					},
				},
			},
			"requested_channels": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string", "enum": toAny(Channels)},
			},
			"unsupported_criteria": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string"},
			},
		},
	}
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
