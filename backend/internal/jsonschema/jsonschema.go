// Package jsonschema builds the JSON schemas the LLM calls send as structured outputs
// (output_config.format), with their properties in a set order. Structured outputs
// write the required properties in the schema's order (the structured outputs page of
// the Claude docs, "Property ordering", checked 2026-11-30), and a Go map would sort
// them by name.
package jsonschema

import (
	"bytes"
	"encoding/json"
)

// Member is one property of an object, in the order it is written.
type Member struct {
	Key   string
	Value any
}

// M is shorthand for a Member.
func M(key string, value any) Member { return Member{Key: key, Value: value} }

// Object is a closed object (additionalProperties false) whose members are all
// required, in the given order. Every property being required also keeps the schema
// clear of the API's limit on optional parameters.
func Object(members ...Member) map[string]any {
	keys := make([]any, len(members))
	for i, m := range members {
		keys[i] = m.Key
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             keys,
		"properties":           Ordered(members),
	}
}

// Ordered is a JSON object whose members marshal in the given order.
type Ordered []Member

// MarshalJSON writes the members in order.
func (o Ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(m.Key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(m.Value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}
