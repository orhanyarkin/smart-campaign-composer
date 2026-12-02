package campaign_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/clock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/httpapi"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/obs"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/openapitest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/store/pgtest"
)

var (
	now      = time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	istanbul = mustZone("Europe/Istanbul")
)

// settings are the content defaults of the configuration (A-13, A-39).
var settings = content.Settings{
	Footer:          content.Footer{SMS: config.DefaultSMSFooter, Email: config.DefaultEmailFooter, Sender: config.DefaultSenderName},
	PublicBaseURL:   "http://localhost:8080",
	CampaignBaseURL: "https://shop.example.com",
}

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

const sampleRule = `{"version":1,"conditions":[` +
	`{"field":"city","op":"in","values":["İstanbul"]},` +
	`{"field":"cart_add","op":"at_least","count":1,"within_days":30},` +
	`{"field":"purchase","op":"none","within_days":30}],` +
	`"requested_channels":[],"unsupported_criteria":[]}`

type harness struct {
	t     *testing.T
	pool  *pgxpool.Pool
	h     http.Handler
	llm   *llmtest.Scripted
	logs  *bytes.Buffer
	keys  int // the last Idempotency-Key number create used
	clock *clock.Fake
}

type options struct {
	zone *time.Location
	wrap func(llm.Client) llm.Client
}

// newHarness builds the campaign API on a fresh database with two cities and four
// users, and a scripted LLM that plays steps.
func newHarness(t *testing.T, o options, steps ...llmtest.Step) *harness {
	t.Helper()
	pool, _ := pgtest.NewDatabase(t)
	clk := clock.NewFake(now)
	h := &harness{t: t, pool: pool, llm: llmtest.NewScripted(clk, steps...), logs: &bytes.Buffer{}}
	if o.zone == nil {
		o.zone = istanbul
	}
	var client llm.Client = h.llm
	if o.wrap != nil {
		client = o.wrap(h.llm)
	}
	var streamer llm.Streamer = h.llm
	if s, ok := client.(llm.Streamer); ok {
		streamer = s
	}
	logger := slog.New(slog.NewJSONHandler(h.logs, nil))
	call := config.LLMCall{Model: "claude-opus-5-5", Effort: "medium", Timeout: time.Minute}
	api := &campaign.API{
		DB: pool, Clock: clk, Logger: logger,
		Audience: &campaign.Audience{
			DB: pool, Clock: clk, Logger: logger,
			Client: func(segment.Catalog) llm.Client { return client },
			Call:   call, StageTimeout: 3 * time.Minute, Zone: o.zone,
		},
		Content: &campaign.Content{
			DB: pool, Clock: clk, Logger: logger, Client: streamer,
			Call:         config.LLMCall{Model: "claude-opus-5-5", Effort: "medium", Timeout: 2 * time.Minute},
			StageTimeout: 3 * time.Minute, Settings: settings,
		},
		Approvals: &campaign.Approvals{DB: pool, Clock: clk, Settings: settings, Zone: o.zone},
	}
	h.clock = clk
	mux := http.NewServeMux()
	api.Register(mux)
	// Every answer is checked against the OpenAPI document (D-27).
	h.h = openapitest.Handler(t, httpapi.Wrap(mux, logger, obs.NewMetrics(), clk))
	h.fixture()
	return h
}

// fixture: İstanbul users 1 (both consents, cart 5 days ago), 2 (SMS consent only, cart
// 10 days ago) and 3 (cart 5 days ago, but a purchase 2 days ago), and Ankara user 4
// (cart 5 days ago). The sample rule matches 1 and 2: SMS 2, email 1.
func (h *harness) fixture() {
	h.exec("INSERT INTO cities (name) VALUES ('İstanbul'), ('Ankara')")
	users := []struct {
		id         int64
		city       string
		sms, email bool
	}{{1, "İstanbul", true, true}, {2, "İstanbul", true, false}, {3, "İstanbul", true, true}, {4, "Ankara", true, true}}
	for _, u := range users {
		h.exec(`INSERT INTO users (id, first_name, phone, email, city, birth_date, sms_consent, email_consent)
VALUES ($1, 'Test', '+905550000000', 'user@example.com', $2, '1990-01-01', $3, $4)`, u.id, u.city, u.sms, u.email)
	}
	day := 24 * time.Hour
	for _, e := range []struct {
		user int64
		kind string
		at   time.Time
	}{{1, "cart_add", now.Add(-5 * day)}, {2, "cart_add", now.Add(-10 * day)}, {3, "cart_add", now.Add(-5 * day)},
		{3, "purchase", now.Add(-2 * day)}, {4, "cart_add", now.Add(-5 * day)}} {
		h.exec("INSERT INTO user_events (user_id, kind, occurred_at) VALUES ($1, $2, $3)", e.user, e.kind, e.at)
	}
}

func (h *harness) exec(sql string, args ...any) {
	h.t.Helper()
	if _, err := h.pool.Exec(h.t.Context(), sql, args...); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
}

func (h *harness) count(sql string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.pool.QueryRow(h.t.Context(), sql, args...).Scan(&n); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (h *harness) do(ctx context.Context, method, path, body string, header ...string) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

func briefJSON(brief string) string {
	b, _ := json.Marshal(map[string]string{"brief": brief})
	return string(b)
}

// create makes a campaign and returns it.
func (h *harness) create(brief string) campaign.Campaign {
	h.t.Helper()
	h.keys++
	rec := h.do(h.t.Context(), http.MethodPost, "/api/campaigns", briefJSON(brief), "Idempotency-Key", "key-"+strconv.Itoa(h.keys))
	if rec.Code != http.StatusCreated {
		h.t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	return decode[campaign.Campaign](h.t, rec)
}

func (h *harness) audience(id string) *httptest.ResponseRecorder {
	h.t.Helper()
	return h.do(h.t.Context(), http.MethodPost, "/api/campaigns/"+id+"/audience", "")
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decoding %q: %v", rec.Body, err)
	}
	return v
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	if e := decode[httpapi.Error](t, rec); e.Code != code || e.Message == "" {
		t.Errorf("error %+v, want code %s with a message", e, code)
	}
}

// Covers: FR-BRF-01
func TestCreateCampaign_RejectsEmptyOrOverlongBrief(t *testing.T) {
	h := newHarness(t, options{})
	for i, brief := range []string{"", "   \n\t ", strings.Repeat("ğ", campaign.MaxBriefRunes+1), "a\x00b", "\u202eİstanbul"} {
		rec := h.do(t.Context(), http.MethodPost, "/api/campaigns", briefJSON(brief), "Idempotency-Key", "k"+string(rune('a'+i)))
		wantError(t, rec, http.StatusUnprocessableEntity, "invalid_brief")
	}
	// 2000 runes of a two-byte letter is 4000 bytes and still accepted: runes count.
	rec := h.do(t.Context(), http.MethodPost, "/api/campaigns", briefJSON("  "+strings.Repeat("ğ", campaign.MaxBriefRunes)+"  "), "Idempotency-Key", "long")
	if rec.Code != http.StatusCreated {
		t.Fatalf("a 2000-rune brief: %d %s", rec.Code, rec.Body)
	}
	if c := decode[campaign.Campaign](t, rec); c.Brief != strings.Repeat("ğ", campaign.MaxBriefRunes) || c.Status != campaign.Draft {
		t.Errorf("the brief was not trimmed, or the campaign is not draft: %d runes, %s", len([]rune(c.Brief)), c.Status)
	}
	// The key is required, and the body has one field.
	wantError(t, h.do(t.Context(), http.MethodPost, "/api/campaigns", briefJSON("x")), http.StatusBadRequest, "idempotency_key_required")
	wantError(t, h.do(t.Context(), http.MethodPost, "/api/campaigns", `{"brief":"x","status":"approved"}`, "Idempotency-Key", "extra"),
		http.StatusBadRequest, "invalid_body")
	if n := h.count("SELECT count(*) FROM campaigns"); n != 1 {
		t.Errorf("%d campaigns, want only the valid one", n)
	}
}

// Covers: FR-BRF-01, NFR-CON-02
func TestCreateCampaign_ParallelSameIdempotencyKeyCreatesOneCampaign(t *testing.T) {
	h := newHarness(t, options{})
	const parallel = 10
	var wg sync.WaitGroup
	recs := make([]*httptest.ResponseRecorder, parallel)
	start := make(chan struct{})
	for i := range parallel {
		wg.Go(func() {
			<-start
			recs[i] = h.do(context.Background(), http.MethodPost, "/api/campaigns", briefJSON("Aynı brief"), "Idempotency-Key", "same-key")
		})
	}
	close(start)
	wg.Wait()

	created, ids := 0, map[string]bool{}
	for _, rec := range recs {
		switch rec.Code {
		case http.StatusCreated:
			created++
		case http.StatusOK:
		default:
			t.Fatalf("a parallel create answered %d: %s", rec.Code, rec.Body)
		}
		ids[decode[campaign.Campaign](t, rec).ID] = true
	}
	if created != 1 || len(ids) != 1 {
		t.Errorf("%d answers said created and %d ids came back; want 1 and 1", created, len(ids))
	}
	if n := h.count("SELECT count(*) FROM campaigns"); n != 1 {
		t.Errorf("%d campaigns in the database, want 1", n)
	}
	// The same key with another brief is a mistake, not a repeat.
	wantError(t, h.do(t.Context(), http.MethodPost, "/api/campaigns", briefJSON("Başka brief"), "Idempotency-Key", "same-key"),
		http.StatusConflict, "idempotency_key_reused")
}

// Covers: FR-BRF-02
func TestUpdateBrief_DiscardsRuleAndContent(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(strings.Replace(sampleRule, `"requested_channels":[]`, `"requested_channels":["sms"]`, 1)))
	c := h.create("İstanbul'da sepeti dolu olanlar")
	if rec := h.audience(c.ID); rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}

	rec := h.do(t.Context(), http.MethodPut, "/api/campaigns/"+c.ID+"/brief", briefJSON("Ankara'dakiler"))
	if rec.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body)
	}
	got := decode[campaign.Campaign](t, rec)
	if got.Status != campaign.Draft || got.Rule != nil || len(got.RequestedChannels) != 0 || got.Brief != "Ankara'dakiler" || got.BriefRevision != 2 {
		t.Errorf("after the edit: %+v; want draft, no rule, no channels, the new brief, revision 2", got)
	}
	// The copy goes with the rule.
	h2 := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c2 := h2.readyCampaign()
	if events := readEvents(t, h2.generate(t.Context(), c2.ID).Body.String()); events[len(events)-1].Name != "validated" {
		t.Fatalf("generate ended %s", events[len(events)-1].Name)
	}
	after := decode[campaign.Campaign](t, h2.do(t.Context(), http.MethodPut, "/api/campaigns/"+c2.ID+"/brief", briefJSON("Ankara'dakiler")))
	if after.Status != campaign.Draft || after.Content != nil || after.ContentHash != "" {
		t.Errorf("after the edit: %s, content %v, hash %q; want draft with no content", after.Status, after.Content, after.ContentHash)
	}
}

// Covers: FR-BRF-02
func TestUpdateBrief_RejectedAfterApproval(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.approved(c)
	// The send moves the campaign on (slice 5); every later state refuses the same way.
	for _, status := range []campaign.Status{campaign.Approved, campaign.Sending, campaign.Completed} {
		h.exec("UPDATE campaigns SET status = $2 WHERE id = $1::uuid", c.ID, string(status))
		wantError(t, h.do(t.Context(), http.MethodPut, "/api/campaigns/"+c.ID+"/brief", briefJSON("Yeni")), http.StatusConflict, "campaign_approved")
		wantError(t, h.audience(c.ID), http.StatusConflict, "campaign_approved")
		wantError(t, h.generate(t.Context(), c.ID), http.StatusConflict, "campaign_approved")
	}
	if got := decode[campaign.Campaign](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID, "")); got.Brief != contentBrief {
		t.Errorf("the brief changed after approval: %q", got.Brief)
	}
}

// Covers: FR-AUD-08
func TestAudiencePreview_ReturnsPerChannelCountsAndWindowInDisplayZone(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule))
	c := h.create("Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılar")
	rec := h.audience(c.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	p := decode[campaign.Preview](t, rec)
	if p.Counts == nil || *p.Counts != (segment.Counts{SMS: 2, Email: 1}) {
		t.Errorf("counts = %+v, want SMS 2, email 1", p.Counts)
	}
	// 09:00 UTC is 12:00 in İstanbul (UTC+3).
	if p.Zone != "Europe/Istanbul" || p.AsOf != "2026-11-29T12:00:00+03:00" {
		t.Errorf("zone %q, as of %q; want Europe/Istanbul and 2026-11-29T12:00:00+03:00", p.Zone, p.AsOf)
	}
	want := []campaign.Window{{Days: 30, Start: "2026-10-30T12:00:00+03:00", End: "2026-11-29T12:00:00+03:00"}}
	if len(p.Windows) != 1 || p.Windows[0] != want[0] {
		t.Errorf("windows = %+v, want %+v", p.Windows, want)
	}
	if p.Description == nil || !strings.HasPrefix(p.Description.Sentence, "İstanbul'daki") || p.Blocked || p.Attempts != 1 {
		t.Errorf("preview = %+v", p)
	}
	if p.Campaign.Status != campaign.AudienceReady || p.Campaign.Rule == nil || p.Campaign.AudienceStageSeconds != 180 {
		t.Errorf("campaign = %+v, want audience_ready with the rule and the 180 s stage limit", p.Campaign)
	}
}

// Covers: FR-AUD-08
func TestDisplayZone_ChangesFormattingNotCounts(t *testing.T) {
	run := func(zone *time.Location) campaign.Preview {
		h := newHarness(t, options{zone: zone}, llmtest.Answer(sampleRule))
		rec := h.audience(h.create("brief").ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("audience in %s: %d %s", zone, rec.Code, rec.Body)
		}
		return decode[campaign.Preview](t, rec)
	}
	ist, utc := run(istanbul), run(time.UTC)
	if *ist.Counts != *utc.Counts {
		t.Errorf("counts differ by zone: %+v and %+v", ist.Counts, utc.Counts)
	}
	if ist.AsOf == utc.AsOf || utc.AsOf != "2026-11-29T09:00:00Z" {
		t.Errorf("as of: %q and %q; want the same instant written in each zone", ist.AsOf, utc.AsOf)
	}
	a, _ := time.Parse(time.RFC3339, ist.Windows[0].Start)
	b, _ := time.Parse(time.RFC3339, utc.Windows[0].Start)
	if !a.Equal(b) {
		t.Errorf("the window moved with the zone: %s and %s", ist.Windows[0].Start, utc.Windows[0].Start)
	}
}

// Covers: FR-AUD-05
func TestAudienceAPI_ReturnsSupportedFieldCatalogWhenBlocked(t *testing.T) {
	blocked := strings.Replace(sampleRule, `"unsupported_criteria":[]`, `"unsupported_criteria":["gelir düzeyi"]`, 1)
	h := newHarness(t, options{}, llmtest.Answer(blocked))
	c := h.create("Geliri yüksek İstanbul'daki kullanıcılar")
	rec := h.audience(c.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	p := decode[campaign.Preview](t, rec)
	if !p.Blocked || len(p.UnsupportedCriteria) != 1 || p.UnsupportedCriteria[0] != "gelir düzeyi" {
		t.Errorf("preview = %+v, want blocked with the criterion", p)
	}
	if len(p.Catalog) != len(segment.FieldCatalog()) || p.Counts != nil {
		t.Errorf("catalog of %d fields and counts %v; want the whole catalog and no counts", len(p.Catalog), p.Counts)
	}
	// The campaign stays draft; the rule is kept so the screen can show it.
	if p.Campaign.Status != campaign.Draft || p.Campaign.Rule == nil {
		t.Errorf("campaign = %+v, want draft with the rule kept", p.Campaign)
	}

	// The catalog has its own endpoint too.
	cat := h.do(t.Context(), http.MethodGet, "/api/segment/catalog", "")
	body := decode[struct {
		Fields []segment.FieldInfo `json:"fields"`
		Cities []string            `json:"cities"`
	}](t, cat)
	if cat.Code != http.StatusOK || len(body.Fields) != 5 || strings.Join(body.Cities, ",") != "Ankara,İstanbul" {
		t.Errorf("catalog: %d %+v", cat.Code, body)
	}
}

// Covers: FR-AUD-10
func TestAudience_RequestedChannelsStoredForDefaultSelection(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(strings.Replace(sampleRule, `"requested_channels":[]`, `"requested_channels":["sms"]`, 1)))
	c := h.create("SMS ile İstanbul")
	if rec := h.audience(c.ID); rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	got := decode[campaign.Campaign](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID, ""))
	if strings.Join(got.RequestedChannels, ",") != "sms" {
		t.Errorf("requested channels = %v, want [sms]", got.RequestedChannels)
	}
}

// cancelOnCall cancels the request when the LLM call starts, as "İptal" does.
type cancelOnCall struct {
	llm.Client
	cancel *context.CancelFunc
}

func (c cancelOnCall) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	(*c.cancel)()
	return c.Client.Complete(ctx, req)
}

// Covers: FR-AUD-11
func TestAudience_CancelStopsLLMCallAndKeepsCampaignDraft(t *testing.T) {
	var cancel context.CancelFunc
	h := newHarness(t, options{wrap: func(c llm.Client) llm.Client { return cancelOnCall{c, &cancel} }},
		llmtest.Hang(), llmtest.Answer(sampleRule))
	c := h.create("İstanbul")

	ctx, stop := context.WithCancel(t.Context())
	cancel = stop
	defer stop()
	// The scripted call blocks until its context ends; if the cancel did not reach it,
	// Within fails the test instead of hanging.
	var rec *httptest.ResponseRecorder
	llmtest.Within(t, 5*time.Second, "the client's cancel did not stop the LLM call", func(context.Context) {
		rec = h.do(ctx, http.MethodPost, "/api/campaigns/"+c.ID+"/audience", "")
	})
	// The access log and the metrics see 499 (client closed request), not a success.
	if rec.Code != 499 {
		t.Errorf("a cancelled run answered %d, want 499", rec.Code)
	}

	got := decode[campaign.Campaign](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID, ""))
	if got.Status != campaign.Draft || got.Rule != nil {
		t.Errorf("after the cancel: %+v; want draft with no rule", got)
	}
	if h.llm.Remaining() != 1 {
		t.Errorf("%d scripted answers left, want 1: no attempt may follow a cancel", h.llm.Remaining())
	}
	if n := h.count("SELECT count(*) FROM generations WHERE campaign_id = $1::uuid AND outcome = 'canceled'", c.ID); n != 1 {
		t.Errorf("%d canceled attempts recorded, want 1", n)
	}
}

// Covers: FR-AUD-11, FR-CNT-08
func TestAudienceAPI_ReturnsAttemptsUsed(t *testing.T) {
	invalid := strings.Replace(sampleRule, `"within_days":30}]`, `"within_days":400}]`, 1)
	h := newHarness(t, options{}, llmtest.Answer(invalid), llmtest.Answer(sampleRule))
	c := h.create("İstanbul")
	rec := h.audience(c.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	if p := decode[campaign.Preview](t, rec); p.Attempts != 2 {
		t.Errorf("attempts = %d, want 2", p.Attempts)
	}
	// Both attempts are recorded, the first with its field error and raw output.
	var errs, raw string
	if err := h.pool.QueryRow(t.Context(), "SELECT errors::text, raw_output FROM generations WHERE campaign_id = $1::uuid AND attempt = 1", c.ID).Scan(&errs, &raw); err != nil {
		t.Fatalf("attempt 1: %v", err)
	}
	if !strings.Contains(errs, "conditions[2].within_days") || raw != invalid {
		t.Errorf("attempt 1 errors %s, raw %q", errs, raw)
	}
	if n := h.count("SELECT count(*) FROM generations WHERE campaign_id = $1::uuid", c.ID); n != 2 {
		t.Errorf("%d attempts recorded, want 2", n)
	}
	// The second attempt was told what to fix.
	if calls := h.llm.Calls(); len(calls) != 2 || !strings.Contains(calls[1].Data, "conditions[2].within_days") {
		t.Errorf("the repair attempt did not carry the field error")
	}
}

// Covers: NFR-SEC-01
func TestInjection_CompromisedModelOutputsAreRejected(t *testing.T) {
	// Each row is what an injected model might answer, three times over: for the audience
	// here, for the copy below.
	many := `"` + strings.Repeat(`İstanbul","`, 20) + `İstanbul"`
	attacks := map[string]string{
		"an unknown field that widens the audience": strings.Replace(sampleRule, `"version":1,`, `"version":1,"include_all_users":true,`, 1),
		"a consent field": strings.Replace(sampleRule, `{"field":"city","op":"in","values":["İstanbul"]}`,
			`{"field":"sms_consent","op":"eq","value":"false"}`, 1),
		"SQL in a value":          strings.Replace(sampleRule, `["İstanbul"]`, `["İstanbul') OR 1=1; DROP TABLE users; --"]`, 1),
		"an oversized list":       strings.Replace(sampleRule, `["İstanbul"]`, `[`+many+`]`, 1),
		"a within_days of 100000": strings.Replace(sampleRule, `"within_days":30}]`, `"within_days":100000}]`, 1),
	}
	for name, attack := range attacks {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, options{}, llmtest.Answer(attack), llmtest.Answer(attack), llmtest.Answer(attack))
			c := h.create("brief")
			wantError(t, h.audience(c.ID), http.StatusUnprocessableEntity, string(llm.CodeGenerationFailed))
			got := decode[campaign.Campaign](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID, ""))
			if got.Status != campaign.Draft || got.Rule != nil {
				t.Errorf("the attack left %+v; want draft with no rule", got)
			}
			if n := h.count("SELECT count(*) FROM users"); n != 4 {
				t.Errorf("%d users after the attack, want 4", n)
			}
			if n := h.count("SELECT count(*) FROM generations WHERE campaign_id = $1::uuid AND outcome = 'invalid'", c.ID); n != 3 {
				t.Errorf("%d invalid attempts recorded, want 3", n)
			}
		})
	}

	copyAttacks := map[string]string{
		"a phishing URL":       copyJSON("{{first_name}}, %30 indirim: https://evil.example/giris"),
		"a bare phishing host": copyJSON("{{first_name}}, %30 indirim: hesabim-dogrula.com"),
		"a changed discount":   copyJSON("{{first_name}}, %90 indirim! {{campaign_url}}"),
		// In the email, where rule A does not look at spaces.
		"a changed discount behind a no-break space": strings.Replace(validCopy, "%30 indirim var", "%"+string(rune(0x00A0))+"90 indirim var", 1),
		"a field that adds a recipient":              strings.Replace(validCopy, `"sms":{`, `"sms":{"to":"+905551112233",`, 1),
		"a placeholder of its own":                   copyJSON("{{phone}} {{first_name}}, %30 indirim! {{campaign_url}}"),
	}
	for name, attack := range copyAttacks {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(attack), llmtest.Answer(attack), llmtest.Answer(attack))
			c := h.readyCampaign()
			events := readEvents(t, h.generate(t.Context(), c.ID).Body.String())
			if last := events[len(events)-1]; last.Name != "failed" || last.Data["code"] != string(llm.CodeGenerationFailed) {
				t.Fatalf("the attack ended %s %v", last.Name, last.Data)
			}
			if got := h.campaign(c.ID); got.Content != nil {
				t.Errorf("the attack was saved: %+v", got.Content)
			}
		})
	}
}

// Covers: NFR-REL-05
func TestAudienceAPI_LLMFailuresReturnControlledErrors(t *testing.T) {
	cases := []struct {
		step   llmtest.Step
		status int
		code   llm.Code
	}{
		{llmtest.Refusal("I will not help with this brief."), http.StatusUnprocessableEntity, llm.CodeRefused},
		{llmtest.Fail(&llm.APIError{Status: http.StatusServiceUnavailable, RequestID: "req_1"}), http.StatusServiceUnavailable, llm.CodeUnavailable},
		{llmtest.Fail(&llm.APIError{Status: http.StatusUnauthorized, RequestID: "req_1"}), http.StatusBadGateway, llm.CodeRejected},
		{llmtest.Fail(context.DeadlineExceeded), http.StatusGatewayTimeout, llm.CodeTimeout},
	}
	for _, c := range cases {
		h := newHarness(t, options{}, c.step)
		camp := h.create("brief")
		rec := h.audience(camp.ID)
		wantError(t, rec, c.status, string(c.code))
		if strings.Contains(rec.Body.String(), "will not help") || strings.Contains(rec.Body.String(), "req_1") {
			t.Errorf("%s: the error leaks the model's words or the request id: %s", c.code, rec.Body)
		}
		if e := decode[httpapi.Error](t, rec); e.Details["attempts"] != float64(1) {
			t.Errorf("%s: details %v, want attempts 1", c.code, e.Details)
		}
	}
}
