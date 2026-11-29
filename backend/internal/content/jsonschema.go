package content

import (
	"bytes"
	"encoding/json"
)

// Schema is the JSON schema of the content answer, sent as the structured output format
// (FR-CNT-01). Its properties are in stream order: structured outputs keep the schema's
// property order (FR-CNT-09), and a Go map would sort the keys, which would put the
// email body before its subject and the email before the SMS.
func Schema() map[string]any {
	str := map[string]any{"type": "string"}
	return object(
		member{"sms", object(member{"body", str})},
		member{"email", object(member{"subject", str}, member{"body", str})},
	)
}

func object(members ...member) map[string]any {
	keys := make([]any, len(members))
	for i, m := range members {
		keys[i] = m.key
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             keys,
		"properties":           ordered(members),
	}
}

type member struct {
	key   string
	value any
}

// ordered is a JSON object whose members marshal in the given order.
type ordered []member

// MarshalJSON writes the members in order.
func (o ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(m.key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(m.value)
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
