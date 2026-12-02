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

func exchange(method, target, reqBody string, reqHeader map[string]string, status int, contentType, body string) openapitest.Exchange {
	req := httptest.NewRequestWithContext(context.Background(), method, target, nil)
	for k, v := range reqHeader {
		req.Header.Set(k, v)
	}
	h := http.Header{}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	if strings.HasPrefix(contentType, "text/event-stream") {
		h.Set("Cache-Control", "no-store")
	}
	return openapitest.Exchange{Request: req, RequestBody: []byte(reqBody), Status: status, Header: h, Body: []byte(body)}
}

// Covers: NFR-OPS-06
// The check fails each kind of drift between the code and the document, and passes the
// same exchanges when they match, so a passing test run means the answers matched.
func TestOpenAPI_RejectsAnswersTheDocumentDoesNotAllow(t *testing.T) {
	created := map[string]string{"Content-Type": "application/json", "Idempotency-Key": "key-1"}
	stream := "retry: 2000\n\n: keepalive\n\nevent: superseded\ndata: {}\n\n"
	accepts := []struct {
		name string
		ex   openapitest.Exchange
	}{
		{"a campaign as documented", exchange("GET", "/api/campaigns/"+campaignID, "", nil, 200, "application/json", campaignJSON(""))},
		{"an error code the status lists", exchange("GET", "/api/campaigns/"+campaignID, "", nil, 404, "application/json",
			`{"code":"not_found","message":"m","details":{}}`)},
		{"a created campaign for a documented request", exchange("POST", "/api/campaigns", `{"brief":"b"}`, created, 201, "application/json", campaignJSON(""))},
		{"a stream with a documented event", exchange("POST", "/api/campaigns/"+campaignID+"/content/generate", "", nil, 200, "text/event-stream", stream)},
		{"the router's 404 for an unknown route", exchange("GET", "/api/nope", "", nil, 404, "application/json",
			`{"code":"not_found","message":"m","details":{}}`)},
		{"a page for the recipient", exchange("GET", "/api/unsubscribe/abcdefghijklmnopqrstuv", "", nil, 200, "text/html; charset=utf-8", "<p>x</p>")},
	}
	for _, c := range accepts {
		c.ex.Header.Set("Cache-Control", "no-store")
		if err := openapitest.Check(c.ex); err != nil {
			t.Errorf("%s: rejected: %v", c.name, err)
		}
	}

	rejects := []struct {
		name string
		ex   openapitest.Exchange
	}{
		{"a field the document does not list", exchange("GET", "/api/campaigns/"+campaignID, "", nil, 200, "application/json", campaignJSON(`,"secret":"x"`))},
		{"a missing required field", exchange("GET", "/api/campaigns/"+campaignID, "", nil, 200, "application/json",
			strings.Replace(campaignJSON(""), `"brief":"b",`, "", 1))},
		{"a field of the wrong type", exchange("GET", "/api/campaigns/"+campaignID, "", nil, 200, "application/json",
			strings.Replace(campaignJSON(""), `"brief_revision":0`, `"brief_revision":"0"`, 1))},
		{"a status the operation does not list", exchange("GET", "/api/campaigns/"+campaignID, "", nil, 418, "application/json",
			`{"code":"teapot","message":"m","details":{}}`)},
		{"an error code the status does not list", exchange("GET", "/api/campaigns/"+campaignID, "", nil, 404, "application/json",
			`{"code":"no_approval","message":"m","details":{}}`)},
		{"a content type the answer does not have", exchange("GET", "/api/campaigns/"+campaignID, "", nil, 200, "text/plain", "x")},
		{"a success for a request the document does not allow", exchange("POST", "/api/campaigns", `{"brief":"b"}`,
			map[string]string{"Content-Type": "application/json"}, 201, "application/json", campaignJSON(""))},
		{"a route the document does not have", exchange("GET", "/api/nope", "", nil, 200, "application/json", `{}`)},
		{"an event the stream does not list", exchange("POST", "/api/campaigns/"+campaignID+"/content/generate", "", nil, 200, "text/event-stream",
			"event: surprise\ndata: {}\n\n")},
		{"an event whose data breaks its schema", exchange("POST", "/api/campaigns/"+campaignID+"/content/generate", "", nil, 200, "text/event-stream",
			"event: delta\ndata: {\"field\":\"sms.body\"}\n\n")},
	}
	for _, c := range rejects {
		c.ex.Header.Set("Cache-Control", "no-store")
		err := openapitest.Check(c.ex)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		t.Logf("%s: %v", c.name, err)
	}
}
