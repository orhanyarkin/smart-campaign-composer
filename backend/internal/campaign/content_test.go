package campaign_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
)

// The sample brief states %30, 100 TL and 5 Aralık, so copy may use exactly those.
const contentBrief = "İstanbul'da son 30 günde sepetine ürün ekleyip alışveriş yapmayanlara 5 Aralık'a kadar 100 TL üzeri %30 indirim."

func copyJSON(sms string) string {
	c := content.Content{
		SMS:   content.SMS{Body: sms},
		Email: content.Email{Subject: "{{first_name}}, %30 indirim seni bekliyor", Body: "Merhaba {{first_name}},\n\nSepetindeki ürünlerde 100 TL üzeri %30 indirim var.\n\nSon gün 5 Aralık: {{campaign_url}}"},
	}
	b, _ := json.Marshal(c)
	return string(b)
}

var (
	validCopy = copyJSON("{{first_name}}, sepetin seni bekliyor: %30 indirim! {{campaign_url}}")
	// The discount differs from the brief's.
	inventedCopy = copyJSON("{{first_name}}, sepetin seni bekliyor: %35 indirim! {{campaign_url}}")
)

type event struct {
	Name string
	Data map[string]any
}

// readEvents parses a server-sent event stream.
func readEvents(t *testing.T, body string) []event {
	t.Helper()
	var out []event
	for block := range strings.SplitSeq(strings.TrimSpace(body), "\n\n") {
		var e event
		for line := range strings.SplitSeq(block, "\n") {
			switch {
			case strings.HasPrefix(line, "event: "):
				e.Name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &e.Data); err != nil {
					t.Fatalf("event data %q: %v", line, err)
				}
			}
		}
		out = append(out, e)
	}
	return out
}

func names(events []event) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.Name)
	}
	return out
}

// texts joins the delta text per field from the events of one attempt.
func texts(events []event) map[string]string {
	out := map[string]string{}
	for _, e := range events {
		if e.Name == "delta" {
			out[e.Data["field"].(string)] += e.Data["text"].(string)
		}
	}
	return out
}

// readyCampaign makes a campaign whose audience is ready.
func (h *harness) readyCampaign() campaign.Campaign {
	h.t.Helper()
	c := h.create(contentBrief)
	if rec := h.audience(c.ID); rec.Code != http.StatusOK {
		h.t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	return c
}

func (h *harness) generate(ctx context.Context, id string) *httptest.ResponseRecorder {
	h.t.Helper()
	return h.do(ctx, http.MethodPost, "/api/campaigns/"+id+"/content/generate", "")
}

func (h *harness) campaign(id string) campaign.Campaign {
	h.t.Helper()
	return decode[campaign.Campaign](h.t, h.do(h.t.Context(), http.MethodGet, "/api/campaigns/"+id, ""))
}

// Covers: FR-CNT-09, FR-CNT-01
func TestContentStream_EmitsFieldDeltasThenValidated(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.readyCampaign()
	rec := h.generate(t.Context(), c.ID)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("generate: %d %s %s", rec.Code, rec.Header(), rec.Body)
	}
	events := readEvents(t, rec.Body.String())
	if events[0].Name != "attempt" || events[len(events)-1].Name != "validated" {
		t.Fatalf("events %v: want attempt first and validated last", names(events))
	}
	// The attempt event comes before the first delta, with the counters' inputs.
	a := events[0].Data
	rc, _ := a["render_context"].(map[string]any)
	if a["n"] != 1.0 || a["of"] != 3.0 || a["stage_seconds"] != 180.0 || rc["sms_footer"] != "\n"+settings.Footer.SMS || rc["longest_name"] == nil || rc["fallback"] != nil {
		t.Fatalf("attempt event %v", a)
	}
	var want content.Content
	_ = json.Unmarshal([]byte(validCopy), &want)
	got := texts(events)
	if got[content.FieldSMSBody] != want.SMS.Body || got[content.FieldEmailSubject] != want.Email.Subject || got[content.FieldEmailBody] != want.Email.Body {
		t.Fatalf("the deltas make %v, want %+v", got, want)
	}
	deltas := 0
	for _, e := range events {
		if e.Name == "delta" {
			deltas++
		}
	}
	if deltas < 3 {
		t.Fatalf("%d deltas: the fields did not stream", deltas)
	}
	v := events[len(events)-1].Data
	if v["content_hash"] != content.Hash(want) || v["attempts"] != 1.0 {
		t.Fatalf("validated %v", v)
	}
	after := h.campaign(c.ID)
	if after.Status != campaign.ContentReady || after.Content == nil || *after.Content != want || after.ContentHash != content.Hash(want) {
		t.Fatalf("after: %+v", after)
	}
	// A reload gets the copy back with the same context.
	view := decode[campaign.View](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID+"/content", ""))
	if view.Content == nil || *view.Content != want || view.RenderContext.SMSFooter != "\n"+settings.Footer.SMS {
		t.Fatalf("view %+v", view)
	}
}

// Covers: EVAL-03, FR-CNT-03
func TestGeneration_SendsTheOnePartContentPromptTheEvalChose(t *testing.T) {
	// D-09: the user picked the one-part form from the eval's phase 1, so the content
	// call the app makes carries the one-part prefix and the single-part budget.
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.readyCampaign()
	if rec := h.generate(t.Context(), c.ID); rec.Code != http.StatusOK {
		t.Fatalf("generate: %d %s", rec.Code, rec.Body)
	}
	calls := h.llm.Calls()
	req := calls[len(calls)-1]
	if req.Stage != llm.StageContent {
		t.Fatalf("the last call is %s, want the content call", req.Stage)
	}
	if req.Prefix != prompts.ContentPrefixFor(prompts.FormOnePart) {
		t.Errorf("the content call's prefix is not the one-part form's:\n%s", req.Prefix)
	}
	if !strings.Contains(req.Data, "sms.body as one SMS: at most ") {
		t.Errorf("the content call's data lacks the single-part budget:\n%s", req.Data)
	}
}

// Covers: FR-CNT-09, FR-CNT-08, FR-CNT-07
func TestContentStream_EmitsInvalidThenNextAttempt(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(inventedCopy), llmtest.Answer(validCopy))
	c := h.readyCampaign()
	events := readEvents(t, h.generate(t.Context(), c.ID).Body.String())
	var order []string
	for _, e := range events {
		if e.Name != "delta" {
			order = append(order, e.Name)
		}
	}
	if strings.Join(order, ",") != "attempt,invalid,attempt,validated" {
		t.Fatalf("events %v", order)
	}
	for _, e := range events {
		if e.Name == "invalid" {
			errs, _ := e.Data["errors"].([]any)
			first, _ := errs[0].(map[string]any)
			if e.Data["n"] != 1.0 || first["field"] != content.FieldSMSBody || !strings.Contains(first["message"].(string), "%35") {
				t.Fatalf("invalid %v", e.Data)
			}
			// The screen words the problem from its code (D-21).
			if first["code"] != content.CodePercentNotInBrief {
				t.Fatalf("invalid problem code %v", first["code"])
			}
		}
	}
	// The second attempt carried the first one's errors back to the model.
	calls := h.llm.Calls()
	if last := calls[len(calls)-1]; !strings.Contains(last.Data, "<validation_errors>") || !strings.Contains(last.Data, "%35") {
		t.Fatalf("the repair attempt lacks the errors: %q", last.Data)
	}
	if got := h.campaign(c.ID); got.Status != campaign.ContentReady {
		t.Fatalf("status %s", got.Status)
	}
}

// Covers: FR-CNT-17
func TestGeneration_RejectsCircumflexThatManualEditValidationAccepts(t *testing.T) {
	var hala content.Content
	_ = json.Unmarshal([]byte(validCopy), &hala)
	hala.Email.Subject = "{{first_name}}, sepetin hâlâ seni bekliyor"
	raw, _ := json.Marshal(hala)
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(string(raw)), llmtest.Answer(validCopy))
	c := h.readyCampaign()
	events := readEvents(t, h.generate(t.Context(), c.ID).Body.String())
	var rc content.RenderContext
	invalid := 0
	for _, e := range events {
		switch e.Name {
		case "attempt":
			b, _ := json.Marshal(e.Data["render_context"])
			_ = json.Unmarshal(b, &rc)
		case "invalid":
			invalid++
			errs, _ := e.Data["errors"].([]any)
			first, _ := errs[0].(map[string]any)
			msg, _ := first["message"].(string)
			if len(errs) != 1 || first["field"] != content.FieldEmailSubject || first["code"] != content.CodeEmailCircumflexWord ||
				!strings.Contains(msg, "şapkalı") || strings.Contains(msg, "hâlâ") {
				t.Fatalf("invalid %v", e.Data)
			}
		}
	}
	if invalid != 1 || events[len(events)-1].Name != "validated" {
		t.Fatalf("events %v", names(events))
	}
	// The checks a manual edit runs (FR-CNT-11) accept the same copy: rule A binds
	// generation only.
	if p := content.Validate(hala, content.Check{Brief: content.ExtractFacts(contentBrief), Render: rc}); p != nil {
		t.Fatalf("manual validation rejects it: %v", p)
	}
}

// Covers: FR-CNT-09, FR-CNT-08
func TestContentStream_EmitsFailedWithItsCode(t *testing.T) {
	cases := []struct {
		name     string
		steps    []llmtest.Step
		code     string
		attempts float64
		errors   bool
	}{
		{"three invalid answers", []llmtest.Step{llmtest.Answer(inventedCopy), llmtest.Answer(inventedCopy), llmtest.Answer(inventedCopy)}, "generation_failed", 3, true},
		{"a refusal", []llmtest.Step{llmtest.Refusal("I will not write this.")}, "llm_refused", 1, false},
		{"a timeout", []llmtest.Step{llmtest.Fail(context.DeadlineExceeded)}, "llm_timeout", 1, false},
		{"the LLM down", []llmtest.Step{llmtest.Fail(&llm.APIError{Status: 529})}, "llm_unavailable", 1, false},
		{"a rejected request", []llmtest.Step{llmtest.Fail(&llm.APIError{Status: 400})}, "llm_rejected", 1, false},
		{"a stream that broke", []llmtest.Step{{Response: llm.Response{Text: validCopy}, Err: errors.New("stream: unexpected EOF"), BreakAfter: 3}}, "llm_unavailable", 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, options{}, append([]llmtest.Step{llmtest.Answer(sampleRule)}, tc.steps...)...)
			c := h.readyCampaign()
			events := readEvents(t, h.generate(t.Context(), c.ID).Body.String())
			last := events[len(events)-1]
			if last.Name != "failed" || last.Data["code"] != tc.code || last.Data["attempts"] != tc.attempts || last.Data["message"] == "" {
				t.Fatalf("last event %s %v, want failed %s after %v attempts", last.Name, last.Data, tc.code, tc.attempts)
			}
			errs, _ := last.Data["errors"].([]any)
			if (len(errs) > 0) != tc.errors {
				t.Fatalf("errors %v", errs)
			}
			for _, e := range errs {
				if code, _ := e.(map[string]any)["code"].(string); !slices.Contains(content.Codes, code) {
					t.Fatalf("a problem without a known code: %v", e)
				}
			}
			if strings.Contains(rawData(events), "I will not write this") {
				t.Fatal("the model's own words reached the client")
			}
			if got := h.campaign(c.ID); got.Status != campaign.AudienceReady || got.Content != nil {
				t.Fatalf("after a failure: %s, content %v", got.Status, got.Content)
			}
		})
	}
}

func rawData(events []event) string {
	b, _ := json.Marshal(events)
	return string(b)
}

// waitFor polls cond until it holds, and fails the test after ten seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	giveUp := time.After(10 * time.Second)
	for !cond() {
		select {
		case <-giveUp:
			t.Fatalf("timed out waiting until %s", what)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// Covers: FR-CNT-09, FR-CNT-12
// The real server, so the cancel comes from a client that closes the connection.
func TestContentStream_ClientDisconnectCancelsLLMCall(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Step{Response: llm.Response{Text: validCopy}, Block: true, BreakAfter: 4})
	c := h.readyCampaign()
	srv := httptest.NewServer(h.h)
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/campaigns/"+c.ID+"/content/generate", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() && sc.Text() != "event: delta" {
	}
	cancel() // the marketer pressed İptal, or closed the page
	_ = resp.Body.Close()

	// The blocked LLM call returns only when its context ends; then the attempt is
	// recorded as canceled.
	waitFor(t, "the LLM call was canceled", func() bool {
		return h.count("SELECT count(*) FROM generations WHERE campaign_id = $1::uuid AND stage = 'content' AND outcome = 'canceled'", c.ID) > 0
	})
	if got := h.campaign(c.ID); got.Status != campaign.AudienceReady || got.Content != nil {
		t.Fatalf("after the cancel: %s, content %v", got.Status, got.Content)
	}
}

// Covers: FR-CNT-09
// A-26: a new generation clears the copy, so a canceled one leaves none.
func TestGeneration_CancelLeavesCampaignWithoutContent(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy), llmtest.Hang())
	c := h.readyCampaign()
	if last := readEvents(t, h.generate(t.Context(), c.ID).Body.String()); last[len(last)-1].Name != "validated" {
		t.Fatal("the first generation did not validate")
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.generate(ctx, c.ID)
	}()
	waitFor(t, "the second generation reached the LLM", func() bool { return len(h.llm.Calls()) >= 3 })
	cancel()
	<-done
	if got := h.campaign(c.ID); got.Status != campaign.AudienceReady || got.Content != nil || got.ContentHash != "" {
		t.Fatalf("after the cancel: %s, content %v, hash %q", got.Status, got.Content, got.ContentHash)
	}
}

// Covers: FR-CNT-12
func TestGeneration_NewRequestCancelsPreviousAndDiscardsStaleResult(t *testing.T) {
	// In one process: the second request cancels the first, whose stream ends with
	// superseded.
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Step{Response: llm.Response{Text: inventedCopy}, Block: true, BreakAfter: 2}, llmtest.Answer(validCopy))
	c := h.readyCampaign()
	first := make(chan *httptest.ResponseRecorder)
	go func() { first <- h.generate(context.Background(), c.ID) }()
	waitFor(t, "the first generation reached the LLM", func() bool { return len(h.llm.Calls()) >= 2 })
	second := readEvents(t, h.generate(t.Context(), c.ID).Body.String())
	old := readEvents(t, (<-first).Body.String())
	if old[len(old)-1].Name != "superseded" || second[len(second)-1].Name != "validated" {
		t.Fatalf("first ended %s, second %s", old[len(old)-1].Name, second[len(second)-1].Name)
	}

	// Across processes there is no cancel to send, so the database decides: a run that
	// finishes after a newer one claimed the campaign saves nothing. Here a second
	// process (its own Content, the same database) claims the campaign while the first
	// run is writing, and the first run's valid answer is discarded.
	elsewhere := &claimElsewhere{}
	h2 := newHarness(t, options{wrap: func(c llm.Client) llm.Client { elsewhere.Streamer = c.(llm.Streamer); return elsewhere }},
		llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	elsewhere.other = &campaign.Content{
		DB: h2.pool, Clock: clock.NewFake(now), Logger: slog.New(slog.DiscardHandler), Client: h2.llm,
		Call: config.LLMCall{Model: "claude-opus-5-5", Effort: "medium", Timeout: time.Minute}, StageTimeout: time.Minute, Settings: settings,
	}
	c2 := h2.readyCampaign()
	elsewhere.id = c2.ID
	events := readEvents(t, h2.generate(t.Context(), c2.ID).Body.String())
	if events[len(events)-1].Name != "superseded" || !elsewhere.claimed {
		t.Fatalf("the stale run ended %s (claimed elsewhere: %v)", events[len(events)-1].Name, elsewhere.claimed)
	}
	if got := h2.campaign(c2.ID); got.Content != nil || got.Status != campaign.AudienceReady {
		t.Fatalf("the stale result was saved: %s %+v", got.Status, got.Content)
	}
}

// claimElsewhere plays a second api process: on the content call it claims the campaign
// through its own Content, then answers.
type claimElsewhere struct {
	llm.Streamer
	other   *campaign.Content
	id      string
	claimed bool
}

func (c *claimElsewhere) Stream(ctx context.Context, req llm.Request, onText func(string)) (llm.Response, error) {
	if req.Stage == llm.StageContent && !c.claimed {
		if _, err := c.other.Start(ctx, c.id); err != nil {
			return llm.Response{}, err
		}
		c.claimed = true
	}
	return c.Streamer.Stream(ctx, req, onText)
}

// cancelAfterAnswer cancels the request once the content answer is complete, the way an
// "İptal" that lands just after the last token does.
type cancelAfterAnswer struct {
	llm.Streamer
	cancel context.CancelFunc
}

func (c cancelAfterAnswer) Stream(ctx context.Context, req llm.Request, onText func(string)) (llm.Response, error) {
	resp, err := c.Streamer.Stream(ctx, req, onText)
	if req.Stage == llm.StageContent {
		c.cancel()
	}
	return resp, err
}

// Covers: FR-CNT-09
func TestGeneration_CancelAfterTheLastAnswerSavesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := newHarness(t, options{wrap: func(c llm.Client) llm.Client {
		return cancelAfterAnswer{Streamer: c.(llm.Streamer), cancel: cancel}
	}}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.readyCampaign()
	h.generate(ctx, c.ID)
	// The handler returns once the run has ended, so the campaign is final here.
	if got := h.campaign(c.ID); got.Status != campaign.AudienceReady || got.Content != nil {
		t.Fatalf("a canceled generation saved copy: %s %+v", got.Status, got.Content)
	}
}

// Covers: FR-CNT-12, NFR-CON-02
func TestGeneration_ParallelStartsLeaveExactlyOneCurrentContent(t *testing.T) {
	const parallel = 8
	steps := []llmtest.Step{llmtest.Answer(sampleRule)}
	// Each answer is a different copy, so the test can tell which run's copy stayed.
	for i := range parallel {
		steps = append(steps, llmtest.Answer(copyJSON("{{first_name}}, sepetin seni bekliyor ("+strconv.Itoa(i)+"): %30 indirim! {{campaign_url}}")))
	}
	h := newHarness(t, options{}, steps...)
	c := h.readyCampaign()
	var wg sync.WaitGroup
	ends := make([]string, parallel)
	hashes := make([]string, parallel)
	start := make(chan struct{})
	for i := range parallel {
		wg.Go(func() {
			<-start
			events := readEvents(t, h.generate(context.Background(), c.ID).Body.String())
			last := events[len(events)-1]
			ends[i] = last.Name
			if hash, ok := last.Data["content_hash"].(string); ok {
				hashes[i] = hash
			}
		})
	}
	close(start)
	wg.Wait()
	for _, e := range ends {
		if e != "validated" && e != "superseded" {
			t.Fatalf("a parallel start ended %s: %v", e, ends)
		}
	}
	got := h.campaign(c.ID)
	if got.Status != campaign.ContentReady || got.Content == nil || got.ContentHash != content.Hash(*got.Content) {
		t.Fatalf("after %d parallel starts: %+v", parallel, got)
	}
	// The copy that stayed is the valid answer of the run the campaign names as current,
	// and a request saw it validated.
	var raw string
	if err := h.pool.QueryRow(t.Context(), "SELECT g.raw_output FROM generations g JOIN campaigns c ON g.run_id = c.content_generation_id "+
		"WHERE c.id = $1::uuid AND g.outcome = 'valid'", c.ID).Scan(&raw); err != nil {
		t.Fatalf("the current run has no valid answer: %v", err)
	}
	winner, err := content.Decode([]byte(raw))
	if err != nil || winner != *got.Content {
		t.Fatalf("the stored copy %+v is not the current run's answer %+v (%v)", *got.Content, winner, err)
	}
	if !slices.Contains(hashes, got.ContentHash) {
		t.Fatalf("the stored hash %s is not one any request validated: %v", got.ContentHash, hashes)
	}
}

// Covers: FR-AUD-05
func TestAudience_UnsupportedCriteriaBlocksContentAndApproval(t *testing.T) {
	blocked := strings.Replace(sampleRule, `"unsupported_criteria":[]`, `"unsupported_criteria":["gelir düzeyi"]`, 1)
	h := newHarness(t, options{}, llmtest.Answer(blocked))
	c := h.create("Yüksek gelirli İstanbullular")
	if rec := h.audience(c.ID); rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	wantError(t, h.generate(t.Context(), c.ID), http.StatusConflict, "audience_blocked")
	if len(h.llm.Calls()) != 1 {
		t.Fatal("a blocked campaign reached the LLM for content")
	}
	wantError(t, h.approve(c.ID, approveBody("x", n(1), n(1))), http.StatusConflict, "audience_blocked")
	if n := h.count("SELECT count(*) FROM deliveries") + h.count("SELECT count(*) FROM approvals"); n != 0 {
		t.Fatalf("a blocked campaign wrote %d approval rows", n)
	}
	other := h.create("Henüz kitlesi yok")
	wantError(t, h.generate(t.Context(), other.ID), http.StatusConflict, "audience_required")
}

// Covers: FR-CNT-03
// An audience whose longest name leaves under 30 runes of SMS for the copy stops before
// the LLM: no tokens are spent, and the campaign keeps its state.
func TestGeneration_RejectsTooSmallSMSBudgetBeforeCallingLLM(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.readyCampaign()
	// 160 - 40 (footer and newline) - 95 (the name) leaves 25 without a link.
	h.exec("UPDATE users SET first_name = $1 WHERE id = 1", strings.Repeat("a", 95))
	rec := h.generate(t.Context(), c.ID)
	wantError(t, rec, http.StatusUnprocessableEntity, "sms_budget_too_small")
	var e struct {
		Details map[string]any `json:"details"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if e.Details["budget_without_link"] != 25.0 || e.Details["min"] != 30.0 {
		t.Errorf("details %v", e.Details)
	}
	if calls := len(h.llm.Calls()); calls != 1 {
		t.Fatalf("%d LLM calls, want only the audience one", calls)
	}
	if got := h.campaign(c.ID); got.Status != campaign.AudienceReady {
		t.Fatalf("status %s", got.Status)
	}
	// A name of 90 leaves exactly 30, which is enough.
	h.exec("UPDATE users SET first_name = $1 WHERE id = 1", strings.Repeat("a", 90))
	if rec := h.generate(t.Context(), c.ID); rec.Code != http.StatusOK {
		t.Fatalf("a budget of exactly 30: %d %s", rec.Code, rec.Body)
	}
}
