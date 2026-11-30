package content

import (
	js "github.com/orhanyarkin/smart-campaign-composer/backend/internal/jsonschema"
)

// Schema is the JSON schema of the content answer, sent as the structured output format
// (FR-CNT-01). Its properties are in stream order: structured outputs keep the schema's
// property order (FR-CNT-09), and a Go map would sort the keys, which would put the
// email body before its subject and the email before the SMS.
func Schema() map[string]any {
	str := map[string]any{"type": "string"}
	return js.Object(
		js.M("sms", js.Object(js.M("body", str))),
		js.M("email", js.Object(js.M("subject", str), js.M("body", str))),
	)
}
