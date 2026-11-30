package campaign_test

import (
	"bytes"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
)

// approvedWithCode approves a content-ready campaign and returns its code.
func (h *harness) approvedWithCode() (id, code string) {
	h.t.Helper()
	c := h.contentReady()
	h.approved(c)
	if err := h.pool.QueryRow(h.t.Context(), "SELECT short_code FROM campaigns WHERE id = $1::uuid", c.ID).Scan(&code); err != nil {
		h.t.Fatal(err)
	}
	return c.ID, code
}

func (h *harness) raw(req *http.Request) *httptest.ResponseRecorder {
	h.t.Helper()
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

// Covers: FR-CNT-16
func TestShortLink_RedirectsToFullUTMURLForSMS(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	_, code := h.approvedWithCode()
	rec := h.raw(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/r/"+code, nil))
	want := "https://shop.example.com/c/" + code + "?utm_source=scc&utm_medium=sms&utm_campaign=" + code
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != want {
		t.Fatalf("%d, Location %q, want 302 to %q", rec.Code, rec.Header().Get("Location"), want)
	}
	// The SMS renders the same code into the short link the validator counted.
	if got := content.ShortLink(settings.PublicBaseURL, code); len([]rune(got)) != len([]rune(content.ShortLink(settings.PublicBaseURL, content.SampleCode))) {
		t.Errorf("the real link %q is not as long as the sample the limits counted", got)
	}
}

// Covers: FR-CNT-16
func TestShortLink_UnknownCodeReturns404(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	_, code := h.approvedWithCode()
	other := "Z" + code[1:]
	if other == code {
		other = "Y" + code[1:]
	}
	for _, path := range []string{"/r/" + other, "/r/short", "/r/" + code + "x", "/r/%27%3B--aa"} {
		rec := h.raw(httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound || rec.Header().Get("Location") != "" || !strings.Contains(rec.Body.String(), "Bu bağlantı geçerli değil") {
			t.Errorf("%s: %d, Location %q", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// Covers: FR-CNT-16, NFR-SEC-05
// Nothing in the request takes part in the target: a query parameter, a header or the
// host the client names.
func TestShortLink_IgnoresTargetInQueryOrHeaders(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	_, code := h.approvedWithCode()
	want := content.CampaignURL(settings.CampaignBaseURL, code, "sms")
	for _, query := range []string{"?url=https://evil.com", "?next=https://evil.com", "?redirect=//evil.com&to=evil.com", ""} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/r/"+code+query, nil)
		req.Header.Set("Referer", "https://evil.com/")
		req.Header.Set("X-Forwarded-Host", "evil.com")
		req.Host = "evil.com"
		if rec := h.raw(req); rec.Code != http.StatusFound || rec.Header().Get("Location") != want {
			t.Errorf("%q: %d to %q, want %q", query, rec.Code, rec.Header().Get("Location"), want)
		}
	}
}

// Covers: FR-CNT-16, NFR-SEC-05
// The target is built from CAMPAIGN_BASE_URL at approval, whatever the brief says.
func TestShortLink_TargetHostIsAlwaysCampaignBaseURL(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.create("İstanbul'da sepeti dolu olanlara https://evil.com/kampanya adresinden %30 indirim duyur. 5 Aralık'a kadar, 100 TL üzeri.")
	if rec := h.audience(c.ID); rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	if events := readEvents(t, h.generate(t.Context(), c.ID).Body.String()); events[len(events)-1].Name != "validated" {
		t.Fatalf("generate ended %s", events[len(events)-1].Name)
	}
	h.approved(h.campaign(c.ID))
	var target string
	if err := h.pool.QueryRow(t.Context(), "SELECT sms_target_url FROM campaigns WHERE id = $1::uuid", c.ID).Scan(&target); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(target)
	base, _ := url.Parse(settings.CampaignBaseURL)
	if err != nil || u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil {
		t.Errorf("target %q is not on %s", target, settings.CampaignBaseURL)
	}
}

// emailToken returns the unsubscribe token of user 1's email delivery.
func (h *harness) emailToken(id string) string {
	h.t.Helper()
	var token string
	if err := h.pool.QueryRow(h.t.Context(), "SELECT unsubscribe_token FROM deliveries WHERE campaign_id = $1::uuid AND user_id = 1 AND channel = 'email'", id).Scan(&token); err != nil {
		h.t.Fatal(err)
	}
	return token
}

func (h *harness) consent(user int) (sms, email bool) {
	h.t.Helper()
	if err := h.pool.QueryRow(h.t.Context(), "SELECT sms_consent, email_consent FROM users WHERE id = $1", user).Scan(&sms, &email); err != nil {
		h.t.Fatal(err)
	}
	return sms, email
}

func formPost(t *testing.T, path, contentType string, body []byte) *http.Request {
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req
}

// Covers: FR-CNT-15
// Mail software and link scanners open links on their own, so a GET only asks.
func TestUnsubscribe_GetShowsConfirmationWithoutRevoking(t *testing.T) {
	// The page keeps "MERSİS" on one line with its number: a no-break space joins them.
	legalLine := strings.Replace(settings.Footer.Email, "MERSİS 0", "MERSİS"+string(rune(0xA0))+"0", 1)
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	id, _ := h.approvedWithCode()
	token := h.emailToken(id)
	for range 2 {
		rec := h.raw(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/unsubscribe/"+token, nil))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") ||
			rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(body, `method="post"`) ||
			!strings.Contains(body, "Listeden çık") || !strings.Contains(body, `<html lang="tr">`) ||
			!strings.Contains(body, legalLine) || !strings.Contains(body, "u***@example.com") ||
			!strings.Contains(body, `href="/assets/recipient.css"`) || strings.Contains(body, "user@example.com") {
			t.Fatalf("GET: %d %v\n%s", rec.Code, rec.Header(), body)
		}
		// The sender's name opens the page, before the question; its legal identity
		// closes it; and the page speaks the customer's words, not "kampanya".
		sender, question, legal := strings.Index(body, settings.Footer.Sender), strings.Index(body, "<h1"), strings.Index(body, legalLine)
		if sender < 0 || question < sender || legal < question || strings.Contains(body, "kampanya") {
			t.Fatalf("GET: sender at %d, question at %d, legal line at %d\n%s", sender, question, legal, body)
		}
	}
	if _, email := h.consent(1); !email {
		t.Fatal("a GET revoked the consent")
	}
}

// Covers: FR-CNT-15
func TestUnsubscribe_PostRevokesEmailConsentIdempotently(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	id, _ := h.approvedWithCode()
	token := h.emailToken(id)
	for range 2 {
		// The page's form: urlencoded, with nothing in it.
		rec := h.raw(formPost(t, "/api/unsubscribe/"+token, "application/x-www-form-urlencoded", nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "E-posta listesinden çıktınız") {
			t.Fatalf("POST: %d %s", rec.Code, rec.Body)
		}
	}
	if sms, email := h.consent(1); email || !sms {
		t.Fatalf("consent sms %v email %v, want only email revoked", sms, email)
	}
	// The link now says so, and asks nothing.
	rec := h.raw(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/unsubscribe/"+token, nil))
	if !strings.Contains(rec.Body.String(), "E-posta listesinden çıktınız") || strings.Contains(rec.Body.String(), "<form") {
		t.Errorf("GET after: %s", rec.Body)
	}
}

// Covers: FR-CNT-15
// A mailbox's one-click request (RFC 8058 §3.2): the key/value pair as multipart or
// urlencoded, no cookie, and an answer that is not a redirect (§3.1).
func TestUnsubscribe_OneClickPostRevokesWithoutRedirect(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	id, _ := h.approvedWithCode()
	token := h.emailToken(id)

	var multi bytes.Buffer
	w := multipart.NewWriter(&multi)
	_ = w.WriteField("List-Unsubscribe", "One-Click")
	_ = w.Close()
	for _, req := range []*http.Request{
		formPost(t, "/api/unsubscribe/"+token, w.FormDataContentType(), multi.Bytes()),
		formPost(t, "/api/unsubscribe/"+token, "application/x-www-form-urlencoded", []byte(content.OneClickBody)),
	} {
		h.exec("UPDATE users SET email_consent = true WHERE id = 1")
		rec := h.raw(req)
		if rec.Code != http.StatusOK || rec.Header().Get("Location") != "" || rec.Header().Get("Set-Cookie") != "" {
			t.Fatalf("one-click POST: %d %v", rec.Code, rec.Header())
		}
		if _, email := h.consent(1); email {
			t.Fatalf("%s: the consent is still on", req.Header.Get("Content-Type"))
		}
	}
}

// Covers: FR-CNT-15
// An unknown or malformed token gets the same plain page, so it tells nothing.
func TestUnsubscribe_UnknownTokenReturns404(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	id, _ := h.approvedWithCode()
	known := h.emailToken(id)
	var bodies []string
	for _, token := range []string{strings.Repeat("A", 22), "short", known + "x", "%27%3B--"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			rec := h.raw(httptest.NewRequestWithContext(t.Context(), method, "/api/unsubscribe/"+token, nil))
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d", method, token, rec.Code)
			}
			bodies = append(bodies, rec.Body.String())
		}
	}
	for _, b := range bodies[1:] {
		if b != bodies[0] {
			t.Fatalf("two not-found pages differ:\n%s\n%s", bodies[0], b)
		}
	}
	if _, email := h.consent(1); !email {
		t.Fatal("an unknown token revoked a consent")
	}
}

// routePattern is one route the campaign API registers.
var routePattern = regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) ([^"]+)"`)

// Covers: FR-APR-04
// Deliveries are written by the approval transaction only: no other route of the API
// enqueues anything, the only SQL that inserts deliveries is the freeze, and the only
// caller of the freeze is the approval.
func TestRoutes_NoEndpointEnqueuesWithoutApproval(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	src, err := os.ReadFile("http.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := routePattern.FindAllStringSubmatch(string(src), -1)
	if len(routes) < 10 {
		t.Fatalf("found %d routes in http.go", len(routes))
	}
	fill := strings.NewReplacer("{id}", c.ID, "{code}", "AAAAAAAA", "{token}", strings.Repeat("A", 22))
	for _, r := range routes {
		method, path := r[1], fill.Replace(r[2])
		if strings.HasSuffix(path, "/approve") {
			continue
		}
		h.raw(httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(`{}`)))
		if n := h.count("SELECT count(*) FROM deliveries"); n != 0 {
			t.Fatalf("%s %s enqueued %d deliveries without an approval", method, r[2], n)
		}
	}

	// The backend module, read through an fs.FS rooted at it.
	module := os.DirFS(filepath.Join("..", ".."))
	insert := regexp.MustCompile(`(?i)insert\s+into\s+deliveries`)
	err = fs.WalkDir(module, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := fs.ReadFile(module, path)
		if err != nil {
			return err
		}
		text := string(b)
		if insert.MatchString(text) && path != "internal/segment/compile.go" {
			t.Errorf("%s inserts deliveries; only the freeze may", path)
		}
		if strings.Contains(text, "FreezeAudience(") && path != "internal/segment/compile.go" && path != "internal/campaign/approve.go" {
			t.Errorf("%s calls the freeze; only the approval may", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
