package campaign_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
)

// contentReady makes a campaign whose copy is validated: the sample rule (SMS 2, email 1
// in the fixture) and validCopy.
func (h *harness) contentReady() campaign.Campaign {
	h.t.Helper()
	c := h.readyCampaign()
	events := readEvents(h.t, h.generate(h.t.Context(), c.ID).Body.String())
	if last := events[len(events)-1]; last.Name != "validated" {
		h.t.Fatalf("generate ended %s: %v", last.Name, last.Data)
	}
	return h.campaign(c.ID)
}

// approveBody is an approve request for the given counts; a nil count leaves its
// channel out.
func approveBody(hash string, sms, email *int) string {
	req := map[string]any{"content_hash": hash}
	channels, counts := []string{}, map[string]int{}
	if sms != nil {
		channels, counts["sms"] = append(channels, "sms"), *sms
	}
	if email != nil {
		channels, counts["email"] = append(channels, "email"), *email
	}
	req["channels"], req["preview_counts"] = channels, counts
	b, _ := json.Marshal(req)
	return string(b)
}

func n(v int) *int { return &v }

func (h *harness) approve(id, body string) *httptest.ResponseRecorder {
	h.t.Helper()
	return h.do(h.t.Context(), http.MethodPost, "/api/campaigns/"+id+"/approve", body)
}

type approveAnswer struct {
	Approval struct {
		ID            string          `json:"id"`
		ApprovedAt    string          `json:"approved_at"`
		Channels      []string        `json:"channels"`
		PreviewCounts map[string]int  `json:"preview_counts"`
		FrozenCounts  map[string]int  `json:"frozen_counts"`
		ContentHash   string          `json:"content_hash"`
		RuleHash      string          `json:"rule_hash"`
		Content       content.Content `json:"content"`
	} `json:"approval"`
	Campaign campaign.Campaign `json:"campaign"`
}

// approved approves c on both channels with the fixture's counts and returns the answer.
func (h *harness) approved(c campaign.Campaign) approveAnswer {
	h.t.Helper()
	rec := h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1)))
	if rec.Code != http.StatusOK {
		h.t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	return decode[approveAnswer](h.t, rec)
}

func errorDetails(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var e struct {
		Details map[string]any `json:"details"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("decoding %q: %v", rec.Body, err)
	}
	return e.Details
}

// Covers: FR-APR-01
func TestApprove_RecordsHashesTimeChannelsAndCounts(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	got := h.approved(c)

	ruleJSON, _ := json.Marshal(*c.Rule)
	ruleHash := sha256.Sum256(ruleJSON)
	a := got.Approval
	if a.ID == "" || a.ContentHash != c.ContentHash || a.RuleHash != hex.EncodeToString(ruleHash[:]) ||
		strings.Join(a.Channels, ",") != "sms,email" || a.ApprovedAt != "2026-11-29T12:00:00+03:00" {
		t.Errorf("approval %+v", a)
	}
	if a.PreviewCounts["sms"] != 2 || a.PreviewCounts["email"] != 1 || a.FrozenCounts["sms"] != 2 || a.FrozenCounts["email"] != 1 {
		t.Errorf("counts: preview %v, frozen %v", a.PreviewCounts, a.FrozenCounts)
	}
	if content.Hash(a.Content) != c.ContentHash {
		t.Errorf("the approval's copy is not the copy its hash names")
	}
	if got.Campaign.Status != campaign.Approved {
		t.Errorf("status %s", got.Campaign.Status)
	}
	// The record keeps the copy and the rule themselves, as they were in the campaign row.
	if n := h.count(`SELECT count(*) FROM approvals a JOIN campaigns c ON c.id = a.campaign_id
WHERE a.content = c.content AND a.rule = c.audience_rule AND a.content_hash = c.content_hash AND a.approved_at = $1`, now); n != 1 {
		t.Errorf("%d approval rows keep the campaign's copy and rule at the approval time, want 1", n)
	}
	// The campaign's code and the SMS link's stored target (FR-CNT-16).
	var code, target string
	if err := h.pool.QueryRow(t.Context(), "SELECT short_code, sms_target_url FROM campaigns WHERE id = $1::uuid", c.ID).Scan(&code, &target); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9A-Za-z]{8}$`).MatchString(code) || target != content.CampaignURL(settings.CampaignBaseURL, code, "sms") {
		t.Errorf("code %q, target %q", code, target)
	}
}

// Covers: FR-APR-01, FR-CNT-11
func TestApprove_RejectsWithoutValidatedContent(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule))
	draft := h.create("Henüz kitlesi yok")
	rec := h.approve(draft.ID, approveBody("x", n(1), nil))
	wantError(t, rec, http.StatusConflict, "audience_required")
	// A wrong state answers with the campaign as it is now (FR-APR-03).
	if cur := errorDetails(t, rec)["campaign"].(map[string]any); cur["status"] != "draft" || cur["id"] != draft.ID {
		t.Errorf("409 details %v", cur)
	}
	c := h.readyCampaign()
	rec = h.approve(c.ID, approveBody("x", n(2), nil))
	wantError(t, rec, http.StatusConflict, "content_required")
	if cur := errorDetails(t, rec)["campaign"].(map[string]any); cur["status"] != "audience_ready" {
		t.Errorf("409 details %v", cur)
	}
	wantError(t, h.approve("00000000-0000-4000-8000-000000000000", approveBody("x", n(2), nil)), http.StatusNotFound, "not_found")
	if n := h.count("SELECT count(*) FROM deliveries"); n != 0 {
		t.Errorf("%d deliveries", n)
	}
}

// Covers: FR-APR-01
func TestApprove_RejectsEmptyChannelSelection(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	wantError(t, h.approve(c.ID, approveBody(c.ContentHash, nil, nil)), http.StatusUnprocessableEntity, "channels_required")
	// A channel without the count the marketer saw, an unknown channel or one twice is a
	// request the screen never sends.
	for _, body := range []string{
		`{"content_hash":"` + c.ContentHash + `","channels":["sms"],"preview_counts":{}}`,
		`{"content_hash":"` + c.ContentHash + `","channels":["push"],"preview_counts":{"sms":2}}`,
		`{"content_hash":"` + c.ContentHash + `","channels":["sms","sms"],"preview_counts":{"sms":2}}`,
		`{"content_hash":"` + c.ContentHash + `","channels":["sms"],"preview_counts":{"sms":-1}}`,
		`{"content_hash":"","channels":["sms"],"preview_counts":{"sms":2}}`,
	} {
		wantError(t, h.approve(c.ID, body), http.StatusBadRequest, "invalid_body")
	}
	if got := h.campaign(c.ID); got.Status != campaign.ContentReady {
		t.Errorf("status %s", got.Status)
	}
}

// Covers: FR-APR-01
func TestApprove_RejectsEmptyFrozenAudience(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	// The one email recipient unsubscribes before the approval.
	h.exec("UPDATE users SET email_consent = false WHERE id = 1")
	rec := h.approve(c.ID, approveBody(c.ContentHash, nil, n(1)))
	wantError(t, rec, http.StatusUnprocessableEntity, "empty_audience")
	if d := errorDetails(t, rec); d["frozen_counts"].(map[string]any)["email"] != 0.0 {
		t.Errorf("details %v", d)
	}
	if n := h.count("SELECT count(*) FROM deliveries") + h.count("SELECT count(*) FROM approvals"); n != 0 {
		t.Errorf("%d rows written for an empty audience", n)
	}
}

// Covers: FR-APR-01
// What was approved cannot change (the user's rule): behind the API's 409s, the
// database refuses it too.
func TestApprove_DatabaseRefusesChangesToAnApprovedCampaign(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.approved(c)
	// Whole statements, so no test builds SQL from parts (the security guidance).
	for _, stmt := range []string{
		"UPDATE campaigns SET brief = 'Başka brief' WHERE id = $1::uuid",
		"UPDATE campaigns SET content = '{}'::jsonb WHERE id = $1::uuid",
		"UPDATE campaigns SET content_hash = 'x' WHERE id = $1::uuid",
		"UPDATE campaigns SET audience_rule = NULL WHERE id = $1::uuid",
		"UPDATE campaigns SET status = 'content_ready' WHERE id = $1::uuid",
		"UPDATE campaigns SET short_code = 'AAAAAAAA' WHERE id = $1::uuid",
		"UPDATE campaigns SET sms_target_url = 'https://evil.example' WHERE id = $1::uuid",
		"UPDATE campaigns SET requested_channels = '{sms}' WHERE id = $1::uuid",
		"UPDATE campaigns SET content_edited = true WHERE id = $1::uuid",
		"UPDATE campaigns SET brief_revision = brief_revision + 1 WHERE id = $1::uuid",
	} {
		if _, err := h.pool.Exec(t.Context(), stmt, c.ID); err == nil || !strings.Contains(err.Error(), "cannot change") {
			t.Errorf("%s: %v", stmt, err)
		}
	}
	if _, err := h.pool.Exec(t.Context(), "UPDATE approvals SET frozen_sms = 5"); err == nil {
		t.Error("the approval record changed")
	}
	// Nor can the record go, alone or with its campaign.
	for _, stmt := range []string{"DELETE FROM approvals", "DELETE FROM campaigns WHERE id = $1::uuid"} {
		args := []any{}
		if strings.Contains(stmt, "$1") {
			args = append(args, c.ID)
		}
		if _, err := h.pool.Exec(t.Context(), stmt, args...); err == nil || !strings.Contains(err.Error(), "is final") {
			t.Errorf("%s: %v", stmt, err)
		}
	}
	// The send moves the campaign on (slice 5), which the guard allows.
	h.exec("UPDATE campaigns SET status = 'sending' WHERE id = $1::uuid", c.ID)
}

// Covers: FR-APR-01
// After approval nothing is counted live again: the audience shows the frozen counts and
// the copy's worst case uses the frozen audience's longest name and the real links.
func TestApprove_ViewsShowTheFrozenAudienceAfterApproval(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	got := h.approved(c)
	// A user who matches only now, with a long name: neither the counts nor the name may
	// move.
	h.exec(`INSERT INTO users (id, first_name, phone, email, city, birth_date, sms_consent, email_consent)
VALUES (5, $1, '+905550000005', 'u5@example.com', 'İstanbul', '1990-01-01', true, true)`, strings.Repeat("a", 40))
	h.exec("INSERT INTO user_events (user_id, kind, occurred_at) VALUES (5, 'cart_add', $1)", now)

	p := decode[campaign.Preview](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID+"/audience", ""))
	if p.Counts == nil || p.Counts.SMS != 2 || p.Counts.Email != 1 || p.Approval == nil || p.Approval.ID != got.Approval.ID ||
		p.AsOf != got.Approval.ApprovedAt {
		t.Errorf("audience after approval: counts %+v, as of %s, approval %+v", p.Counts, p.AsOf, p.Approval)
	}
	v := decode[campaign.View](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID+"/content", ""))
	var code string
	if err := h.pool.QueryRow(t.Context(), "SELECT short_code FROM campaigns WHERE id = $1::uuid", c.ID).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if v.RenderContext.LongestName != "Test" || v.RenderContext.SMSLink != content.ShortLink(settings.PublicBaseURL, code) ||
		v.RenderContext.EmailLink != content.CampaignURL(settings.CampaignBaseURL, code, "email") {
		t.Errorf("render context after approval %+v (code %s)", v.RenderContext, code)
	}
	ap := decode[campaign.Approval](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID+"/approval", ""))
	if ap.ID != got.Approval.ID {
		t.Errorf("GET approval %+v", ap)
	}
	other := h.create("Onaysız")
	wantError(t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+other.ID+"/approval", ""), http.StatusNotFound, "no_approval")
}

// Covers: FR-APR-02
// The rule runs again at the approval time: a cart that was in the 30-day window at the
// preview and is out of it two days later does not make it into the snapshot.
func TestApprove_FreezesAudienceAtApprovalTime(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	h.exec(`INSERT INTO users (id, first_name, phone, email, city, birth_date, sms_consent, email_consent)
VALUES (5, 'Beş', '+905550000005', 'u5@example.com', 'İstanbul', '1990-01-01', true, true)`)
	h.exec("INSERT INTO user_events (user_id, kind, occurred_at) VALUES (5, 'cart_add', $1)", now.Add(-29*24*time.Hour))
	c := h.contentReady()
	h.clock.Advance(2 * 24 * time.Hour)
	approvedAt := now.Add(2 * 24 * time.Hour)

	rec := h.approve(c.ID, approveBody(c.ContentHash, n(3), n(2)))
	if rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	rows, err := h.pool.Query(t.Context(), `SELECT user_id, channel, idempotency_key, coalesce(unsubscribe_token, ''), status, created_at, next_attempt_at
FROM deliveries WHERE campaign_id = $1::uuid ORDER BY channel DESC, user_id`, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var user int64
		var channel, key, token, status string
		var created, next time.Time
		if err := rows.Scan(&user, &channel, &key, &token, &status, &created, &next); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(c.ID + "|" + strconv.FormatInt(user, 10) + "|" + channel))
		if key != hex.EncodeToString(sum[:]) || status != "queued" || !created.Equal(approvedAt) || !next.Equal(approvedAt) {
			t.Errorf("delivery %d %s: key %s, status %s, at %s/%s", user, channel, key, status, created, next)
		}
		if (channel == "email") != regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`).MatchString(token) {
			t.Errorf("delivery %d %s: token %q", user, channel, token)
		}
		got = append(got, channel+":"+strconv.FormatInt(user, 10))
	}
	if strings.Join(got, " ") != "sms:1 sms:2 email:1" {
		t.Errorf("frozen %v, want users 1 and 2 by SMS and 1 by email, without user 5", got)
	}
}

// Covers: FR-APR-02
// If anything in the approval fails, nothing of it persists: no delivery, no code, no
// approval, and the campaign is still waiting for approval.
func TestApprove_SnapshotAndQueueAreAtomic(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.exec(`CREATE FUNCTION fail_approval() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`)
	h.exec("CREATE TRIGGER fail_approval BEFORE INSERT ON approvals FOR EACH ROW EXECUTE FUNCTION fail_approval()")

	if rec := h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1))); rec.Code != http.StatusInternalServerError {
		t.Fatalf("approve with the approval insert failing: %d %s", rec.Code, rec.Body)
	}
	if n := h.count("SELECT count(*) FROM deliveries") + h.count("SELECT count(*) FROM approvals") +
		h.count("SELECT count(*) FROM campaigns WHERE short_code IS NOT NULL OR status <> 'content_ready'"); n != 0 {
		t.Fatalf("%d rows of a failed approval persisted", n)
	}
	h.exec("DROP TRIGGER fail_approval ON approvals")
	if got := h.approved(c); got.Campaign.Status != campaign.Approved {
		t.Fatalf("status %s", got.Campaign.Status)
	}
	if n := h.count("SELECT count(*) FROM deliveries"); n != 3 {
		t.Errorf("%d deliveries, want 3", n)
	}
}

// Covers: FR-APR-03, NFR-CON-02
func TestApprove_ParallelRequestsWriteSnapshotOnceAndReturnSameApproval(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	const parallel = 20
	var wg sync.WaitGroup
	recs := make([]*httptest.ResponseRecorder, parallel)
	start := make(chan struct{})
	for i := range parallel {
		wg.Go(func() {
			<-start
			recs[i] = h.do(t.Context(), http.MethodPost, "/api/campaigns/"+c.ID+"/approve", approveBody(c.ContentHash, n(2), n(1)))
		})
	}
	close(start)
	wg.Wait()
	ids := map[string]bool{}
	for _, rec := range recs {
		if rec.Code != http.StatusOK {
			t.Fatalf("a parallel approval answered %d: %s", rec.Code, rec.Body)
		}
		ids[decode[approveAnswer](t, rec).Approval.ID] = true
	}
	if len(ids) != 1 {
		t.Errorf("%d approval ids, want 1", len(ids))
	}
	if a, d := h.count("SELECT count(*) FROM approvals"), h.count("SELECT count(*) FROM deliveries"); a != 1 || d != 3 {
		t.Errorf("%d approvals and %d deliveries, want 1 and 3", a, d)
	}
}

// Covers: FR-APR-03
func TestApprove_RepeatWithSameHashReturnsSameApproval(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	first := h.approved(c)
	// A retry, even one that names other channels, answers the approval that was made.
	again := decode[approveAnswer](t, h.approve(c.ID, approveBody(c.ContentHash, n(9), nil)))
	if again.Approval.ID != first.Approval.ID || strings.Join(again.Approval.Channels, ",") != "sms,email" {
		t.Errorf("repeat %+v, first %+v", again.Approval, first.Approval)
	}
	if n := h.count("SELECT count(*) FROM deliveries"); n != 3 {
		t.Errorf("%d deliveries after a repeat, want 3", n)
	}
}

// Covers: FR-APR-03
func TestApprove_StaleHashReturns409WithCurrentContent(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	rec := h.approve(c.ID, approveBody(strings.Repeat("0", 64), n(2), n(1)))
	wantError(t, rec, http.StatusConflict, "content_changed")
	cur := errorDetails(t, rec)["campaign"].(map[string]any)
	if cur["content_hash"] != c.ContentHash || cur["status"] != "content_ready" || cur["content"] == nil {
		t.Errorf("409 details %v", cur)
	}
	h.approved(c)
	rec = h.approve(c.ID, approveBody(strings.Repeat("0", 64), n(2), n(1)))
	wantError(t, rec, http.StatusConflict, "campaign_approved")
	if cur := errorDetails(t, rec)["campaign"].(map[string]any); cur["status"] != "approved" || cur["content_hash"] != c.ContentHash {
		t.Errorf("409 after approval %v", cur)
	}
}

// Covers: FR-APR-05
// A user who matches only at the approval makes the frozen audience larger than the count
// the marketer saw: nothing is approved, and the answer has both counts.
func TestApprove_LargerFrozenCountReturns409AndEnqueuesNothing(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.exec(`INSERT INTO users (id, first_name, phone, email, city, birth_date, sms_consent, email_consent)
VALUES (5, 'Beş', '+905550000005', 'u5@example.com', 'İstanbul', '1990-01-01', true, false)`)
	h.exec("INSERT INTO user_events (user_id, kind, occurred_at) VALUES (5, 'cart_add', $1)", now)

	rec := h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1)))
	wantError(t, rec, http.StatusConflict, "audience_changed")
	d := errorDetails(t, rec)
	if p, f := d["preview_counts"].(map[string]any), d["frozen_counts"].(map[string]any); p["sms"] != 2.0 || f["sms"] != 3.0 || p["email"] != 1.0 || f["email"] != 1.0 {
		t.Errorf("details %v", d)
	}
	// When it was counted, so the screen can say so beside the new counts.
	if d["counted_at"] != "2026-11-29T12:00:00+03:00" {
		t.Errorf("counted_at %v", d["counted_at"])
	}
	if n := h.count("SELECT count(*) FROM deliveries") + h.count("SELECT count(*) FROM approvals"); n != 0 {
		t.Fatalf("%d rows written for a widened audience", n)
	}
	if got := h.campaign(c.ID); got.Status != campaign.ContentReady {
		t.Fatalf("status %s", got.Status)
	}
	// With the new count the marketer has now seen, it passes.
	if rec := h.approve(c.ID, approveBody(c.ContentHash, n(3), n(1))); rec.Code != http.StatusOK {
		t.Fatalf("approve again: %d %s", rec.Code, rec.Body)
	}
}

// Covers: FR-APR-05
func TestApprove_SmallerOrEqualFrozenCountPassesAndStoresBoth(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	// User 2 revokes SMS consent: the SMS audience narrows from 2 to 1.
	h.exec("UPDATE users SET sms_consent = false WHERE id = 2")
	rec := h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1)))
	if rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	a := decode[approveAnswer](t, rec).Approval
	if a.PreviewCounts["sms"] != 2 || a.FrozenCounts["sms"] != 1 || a.PreviewCounts["email"] != 1 || a.FrozenCounts["email"] != 1 {
		t.Errorf("counts: preview %v, frozen %v", a.PreviewCounts, a.FrozenCounts)
	}
	if n := h.count("SELECT count(*) FROM approvals WHERE preview_sms = 2 AND frozen_sms = 1 AND preview_email = 1 AND frozen_email = 1"); n != 1 {
		t.Errorf("the record does not keep both counts")
	}
}

// Covers: FR-CNT-03
// A longer name that entered the audience after the preview takes the SMS over 160 with
// the frozen audience: nothing is approved, and the answer says which field and how
// long.
func TestApprove_RevalidatesLimitsOnFrozenSnapshot(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.exec("UPDATE users SET first_name = $1 WHERE id = 2", strings.Repeat("a", 60))
	rec := h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1)))
	wantError(t, rec, http.StatusUnprocessableEntity, "content_too_long")
	d := errorDetails(t, rec)
	errs := d["errors"].([]any)
	first := errs[0].(map[string]any)
	if len(errs) != 1 || first["field"] != content.FieldSMSBody || first["code"] != content.CodeTooLong {
		t.Errorf("errors %v", errs)
	}
	if l := d["lengths"].(map[string]any); l[content.FieldSMSBody].(float64) <= content.SMSLimit {
		t.Errorf("lengths %v", l)
	}
	if n := h.count("SELECT count(*) FROM deliveries") + h.count("SELECT count(*) FROM approvals"); n != 0 {
		t.Fatalf("%d rows written for copy over the limit", n)
	}
}

// Covers: FR-CNT-03
// Only the selected channels' fields are counted again, each with its own channel's
// longest name (the user's decision 3A): user 2 gets SMS only.
func TestApprove_RevalidatesOnlyTheSelectedChannels(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.exec("UPDATE users SET first_name = $1 WHERE id = 2", strings.Repeat("a", 70))
	wantError(t, h.approve(c.ID, approveBody(c.ContentHash, n(2), nil)), http.StatusUnprocessableEntity, "content_too_long")
	// Both selected: the SMS fails, and the email, counted with its own longest name, does
	// not appear.
	rec := h.approve(c.ID, approveBody(c.ContentHash, n(2), n(1)))
	wantError(t, rec, http.StatusUnprocessableEntity, "content_too_long")
	for _, e := range errorDetails(t, rec)["errors"].([]any) {
		if f := e.(map[string]any)["field"]; f != content.FieldSMSBody {
			t.Errorf("a problem on %v, which user 2 does not get", f)
		}
	}
	if rec := h.approve(c.ID, approveBody(c.ContentHash, nil, n(1))); rec.Code != http.StatusOK {
		t.Fatalf("email only: %d %s", rec.Code, rec.Body)
	}
}
