package openapitest_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/openapitest"
)

const campaignID = "0b6f4a52-4f9e-4d6b-9a39-0d4c2f1e7a10"

// campaignJSON is a campaign as the api answers it, with extra fields spliced in.
func campaignJSON(extra string) string {
	return `{"id":"` + campaignID + `","brief":"b","status":"draft","brief_revision":0,"rule":null,` +
		`"requested_channels":[],"content":null,"content_edited":false,"created_at":"2026-12-02T10:00:00Z",` +
		`"updated_at":"2026-12-02T10:00:00Z","audience_stage_seconds":180` + extra + `}`
}

// exchange builds one exchange. A stream and a page carry Cache-Control: no-store, as
// the api sends them, unless header says otherwise ("" leaves it out).
func exchange(method, target, reqBody string, reqHeader map[string]string, status int, contentType, body string, header ...string) openapitest.Exchange {
	req := httptest.NewRequestWithContext(context.Background(), method, target, nil)
	for k, v := range reqHeader {
		req.Header.Set(k, v)
	}
	h := http.Header{}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	if strings.HasPrefix(contentType, "text/event-stream") || strings.HasPrefix(contentType, "text/html") {
		h.Set("Cache-Control", "no-store")
	}
	for i := 0; i+1 < len(header); i += 2 {
		if header[i+1] == "" {
			h.Del(header[i])
			continue
		}
		h.Set(header[i], header[i+1])
	}
	return openapitest.Exchange{Request: req, RequestBody: []byte(reqBody), Status: status, Header: h, Body: []byte(body)}
}

// Covers: NFR-OPS-06
// The check fails each kind of drift between the code and the document, each for its
// own reason, and passes the same exchanges when they match, so a passing test run
// means the answers matched.
func TestOpenAPI_RejectsAnswersTheDocumentDoesNotAllow(t *testing.T) {
	const (
		jsonType = "application/json"
		stream   = "text/event-stream"
		page     = "text/html; charset=utf-8"
		campaign = "/api/campaigns/" + campaignID
		generate = campaign + "/content/generate"
		token    = "/api/unsubscribe/abcdefghijklmnopqrstuv"
	)
	created := map[string]string{"Content-Type": jsonType, "Idempotency-Key": "key-1"}
	accepts := []struct {
		name string
		ex   openapitest.Exchange
	}{
		{"a campaign as documented", exchange("GET", campaign, "", nil, 200, jsonType, campaignJSON(""))},
		{"an error code the status lists", exchange("GET", campaign, "", nil, 404, jsonType, `{"code":"not_found","message":"m","details":{}}`)},
		{"a created campaign for a documented request", exchange("POST", "/api/campaigns", `{"brief":"b"}`, created, 201, jsonType, campaignJSON(""))},
		{"a stream with a documented event", exchange("POST", generate, "", nil, 200, stream, "retry: 2000\n\n: keepalive\n\nevent: superseded\ndata: {}\n\n")},
		{"the router's 404 for an unknown route", exchange("GET", "/api/nope", "", nil, 404, jsonType, `{"code":"not_found","message":"m","details":{}}`)},
		{"a page for the recipient", exchange("GET", token, "", nil, 200, page, "<p>x</p>")},
		{"a redirect to an absolute link", exchange("GET", "/r/Ab3dEf7h", "", nil, 302, "", "", "Location", "https://shop.example.com/c/Ab3dEf7h")},
	}
	for _, c := range accepts {
		if err := openapitest.Check(c.ex); err != nil {
			t.Errorf("%s: rejected: %v", c.name, err)
		}
	}

	rejects := []struct {
		name, want string
		ex         openapitest.Exchange
	}{
		{"a field the document does not list", "additional properties 'secret' not allowed",
			exchange("GET", campaign, "", nil, 200, jsonType, campaignJSON(`,"secret":"x"`))},
		{"a missing required field", "missing property 'brief'",
			exchange("GET", campaign, "", nil, 200, jsonType, strings.Replace(campaignJSON(""), `"brief":"b",`, "", 1))},
		{"a field of the wrong type", "/brief_revision",
			exchange("GET", campaign, "", nil, 200, jsonType, strings.Replace(campaignJSON(""), `"brief_revision":0`, `"brief_revision":"0"`, 1))},
		{"a value outside its format", "/id",
			exchange("GET", campaign, "", nil, 200, jsonType, strings.Replace(campaignJSON(""), campaignID, "not-a-uuid", 1))},
		{"a status the operation does not list", "status is not supported",
			exchange("GET", campaign, "", nil, 418, jsonType, `{"code":"teapot","message":"m","details":{}}`)},
		{"an error code the status does not list", "/code",
			exchange("GET", campaign, "", nil, 404, jsonType, `{"code":"no_approval","message":"m","details":{}}`)},
		{"a content type the answer does not have", "Content-Type",
			exchange("GET", campaign, "", nil, 200, "text/plain", "x")},
		{"a stream without its Cache-Control", "Cache-Control",
			exchange("POST", generate, "", nil, 200, stream, "event: superseded\ndata: {}\n\n", "Cache-Control", "")},
		{"a page cached for a minute", "Cache-Control",
			exchange("GET", token, "", nil, 200, page, "<p>x</p>", "Cache-Control", "max-age=60")},
		{"a redirect to a relative link", "Location",
			exchange("GET", "/r/Ab3dEf7h", "", nil, 302, "", "", "Location", "/c/Ab3dEf7h")},
		{"a success for a request the document does not allow", "Idempotency-Key",
			exchange("POST", "/api/campaigns", `{"brief":"b"}`, map[string]string{"Content-Type": jsonType}, 201, jsonType, campaignJSON(""))},
		{"a route the document does not have", "matches no operation",
			exchange("GET", "/api/nope", "", nil, 200, jsonType, `{}`)},
		{"an event the stream does not list", `"surprise" is not an event the document lists`,
			exchange("POST", generate, "", nil, 200, stream, "event: surprise\ndata: {}\n\n")},
		{"an event whose data breaks its schema", "does not match ContentDeltaEvent",
			exchange("POST", generate, "", nil, 200, stream, "event: delta\ndata: {\"field\":\"sms.body\"}\n\n")},
	}
	for _, c := range rejects {
		err := openapitest.Check(c.ex)
		switch {
		case err == nil:
			t.Errorf("%s: accepted", c.name)
		case !strings.Contains(err.Error(), c.want):
			t.Errorf("%s: rejected, but not for %q: %v", c.name, c.want, err)
		}
	}
}
