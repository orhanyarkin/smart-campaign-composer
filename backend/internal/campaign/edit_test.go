package campaign_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/config"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
)

func copyOf(t *testing.T, raw string) content.Content {
	t.Helper()
	c, err := content.Decode([]byte(raw))
	if err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return c
}

func editBody(base string, c content.Content) string {
	b, _ := json.Marshal(map[string]any{"base_content_hash": base, "content": c})
	return string(b)
}

func (h *harness) edit(id, body string) *httptest.ResponseRecorder {
	h.t.Helper()
	return h.do(h.t.Context(), http.MethodPut, "/api/campaigns/"+id+"/content", body)
}

// editCodes returns the field:code pairs of a refused edit.
func editCodes(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	wantError(t, rec, http.StatusUnprocessableEntity, "invalid_content")
	var out []string
	for _, e := range errorDetails(t, rec)["errors"].([]any) {
		m := e.(map[string]any)
		out = append(out, m["field"].(string)+":"+m["code"].(string))
	}
	return out
}

// withSMS is validCopy with another SMS body.
func withSMS(t *testing.T, body string) content.Content {
	c := copyOf(t, validCopy)
	c.SMS.Body = body
	return c
}

// Covers: FR-CNT-11
// An edit is refused for exactly what the generation's validator refuses, rule A aside:
// the same codes on the same fields.
func TestEditContent_RunsSameValidatorAsGeneration(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	v := decode[campaign.View](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID+"/content", ""))
	chk := content.Check{Brief: content.ExtractFacts(contentBrief), Render: v.RenderContext}
	validate := campaign.ContentTask(config.LLMCall{}, prompts.FormOnePart, contentBrief, "", chk).Validate
	for _, bad := range []content.Content{
		withSMS(t, "{{first_name}}, sepetin seni bekliyor: %35 indirim! {{campaign_url}}"),
		withSMS(t, "{{first_name}}'nin sepeti seni bekliyor: %30 indirim! {{campaign_url}}"),
		withSMS(t, "{{first_name}}, sepetin seni bekliyor: %30 indirim! evil.com"),
		withSMS(t, "{{first_name}}, {{coupon}} ile %30 indirim! {{campaign_url}}"),
		withSMS(t, "{{first_name}}, "+strings.Repeat("sepetin seni bekliyor ", 6)+"%30 indirim! {{campaign_url}}"),
	} {
		raw, _ := json.Marshal(bad)
		var want []string
		for _, e := range validate(raw) {
			want = append(want, e.Field+":"+e.Code)
		}
		got := editCodes(t, h.edit(c.ID, editBody(c.ContentHash, bad)))
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("%q: the edit was refused for %v, the generation for %v", bad.SMS.Body, got, want)
		}
	}
}

// Covers: FR-CNT-11
// A valid edit is saved with a new hash and marked as edited. A circumflex and an emoji
// are the marketer's to write (rule A binds generated copy only).
func TestEditContent_AcceptsValidEditWithNewHash(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	edited := withSMS(t, "{{first_name}}, sepetin hâlâ seni bekliyor: %30 indirim "+string(rune(0x1F6D2))+" {{campaign_url}}")
	rec := h.edit(c.ID, editBody(c.ContentHash, edited))
	if rec.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body)
	}
	got := decode[campaign.Campaign](t, rec)
	if got.ContentHash != content.Hash(edited) || got.ContentHash == c.ContentHash || !got.ContentEdited ||
		got.Content == nil || got.Content.SMS.Body != edited.SMS.Body || got.Status != campaign.ContentReady {
		t.Errorf("after the edit %+v", got)
	}
	if again := h.campaign(c.ID); again.ContentHash != got.ContentHash {
		t.Errorf("the edit was not saved: %s", again.ContentHash)
	}
}

// Covers: FR-CNT-11
func TestEditContent_RejectsInvalidEditWithoutSaving(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	got := editCodes(t, h.edit(c.ID, editBody(c.ContentHash, withSMS(t, "{{first_name}}, %35 indirim! {{campaign_url}}"))))
	if !slices.Equal(got, []string{"sms.body:" + content.CodePercentNotInBrief}) {
		t.Errorf("codes %v", got)
	}
	// A body that is not the copy's shape is a request the screen never sends.
	wantError(t, h.edit(c.ID, `{"base_content_hash":"`+c.ContentHash+`","content":{"sms":{"body":"x"}}}`), http.StatusBadRequest, "invalid_body")
	if after := h.campaign(c.ID); after.ContentHash != c.ContentHash || after.ContentEdited {
		t.Errorf("a refused edit changed the campaign: %+v", after)
	}
}

// Covers: FR-CNT-11
func TestEditContent_StaleBaseHashReturns409(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	first := withSMS(t, "{{first_name}}, %30 indirim seni bekliyor! {{campaign_url}}")
	if rec := h.edit(c.ID, editBody(c.ContentHash, first)); rec.Code != http.StatusOK {
		t.Fatalf("first edit: %d %s", rec.Code, rec.Body)
	}
	// A second tab still has the generated copy.
	rec := h.edit(c.ID, editBody(c.ContentHash, withSMS(t, "{{first_name}}, %30 indirim! {{campaign_url}}")))
	wantError(t, rec, http.StatusConflict, "content_changed")
	cur := errorDetails(t, rec)["campaign"].(map[string]any)
	if cur["content_hash"] != content.Hash(first) || cur["content"].(map[string]any)["sms"].(map[string]any)["body"] != first.SMS.Body {
		t.Errorf("409 details %v", cur)
	}
}

// Covers: FR-CNT-11, NFR-CON-02
func TestEditContent_ParallelEditsWithSameBaseHashOnlyOneWins(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	const parallel = 10
	var wg sync.WaitGroup
	recs := make([]*httptest.ResponseRecorder, parallel)
	copies := make([]content.Content, parallel)
	start := make(chan struct{})
	for i := range parallel {
		copies[i] = withSMS(t, "{{first_name}}, %30 indirim"+strings.Repeat("!", i+1)+" {{campaign_url}}")
		wg.Go(func() {
			<-start
			recs[i] = h.do(t.Context(), http.MethodPut, "/api/campaigns/"+c.ID+"/content", editBody(c.ContentHash, copies[i]))
		})
	}
	close(start)
	wg.Wait()
	winner := -1
	for i, rec := range recs {
		switch rec.Code {
		case http.StatusOK:
			if winner >= 0 {
				t.Fatalf("edits %d and %d both won", winner, i)
			}
			winner = i
		case http.StatusConflict:
			wantError(t, rec, http.StatusConflict, "content_changed")
		default:
			t.Fatalf("a parallel edit answered %d: %s", rec.Code, rec.Body)
		}
	}
	if winner < 0 {
		t.Fatal("no edit won")
	}
	if got := h.campaign(c.ID); got.ContentHash != content.Hash(copies[winner]) {
		t.Errorf("stored %s, the winner was %s", got.ContentHash, content.Hash(copies[winner]))
	}
}

// Covers: FR-CNT-11
func TestEditContent_RejectedAfterApproval(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	h.approved(c)
	rec := h.edit(c.ID, editBody(c.ContentHash, withSMS(t, "{{first_name}}, %30 indirim! {{campaign_url}}")))
	wantError(t, rec, http.StatusConflict, "campaign_approved")
	// It carries the campaign as it is now, so the screen can show the approval.
	if cur := errorDetails(t, rec)["campaign"].(map[string]any); cur["status"] != "approved" {
		t.Errorf("409 details %v", cur)
	}
	if got := h.campaign(c.ID); got.ContentHash != c.ContentHash || got.ContentEdited {
		t.Errorf("the approved copy changed: %+v", got)
	}
}

// Covers: FR-CNT-11
// A campaign with no checked copy has nothing to edit.
func TestEditContent_RejectsCampaignWithoutCopy(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule))
	c := h.readyCampaign()
	wantError(t, h.edit(c.ID, editBody("x", copyOf(t, validCopy))), http.StatusConflict, "content_required")
	if got := h.campaign(c.ID); got.Content != nil || got.Status != campaign.AudienceReady {
		t.Errorf("the edit wrote copy into a campaign without one: %+v", got)
	}
}

// Covers: FR-CNT-11
// The edited mark stays until a new generation replaces the copy; saving the same copy
// again is no edit.
func TestEditContent_MarksCopyEditedUntilRegenerated(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy), llmtest.Answer(validCopy))
	c := h.contentReady()
	if got := decode[campaign.Campaign](t, h.edit(c.ID, editBody(c.ContentHash, copyOf(t, validCopy)))); got.ContentEdited {
		t.Error("the unchanged copy was marked as edited")
	}
	if got := decode[campaign.Campaign](t, h.edit(c.ID, editBody(c.ContentHash, withSMS(t, "{{first_name}}, %30 indirim! {{campaign_url}}")))); !got.ContentEdited {
		t.Fatal("the edit is not marked")
	}
	if events := readEvents(t, h.generate(t.Context(), c.ID).Body.String()); events[len(events)-1].Name != "validated" {
		t.Fatalf("regenerate ended %s", events[len(events)-1].Name)
	}
	if got := h.campaign(c.ID); got.ContentEdited {
		t.Error("new generated copy is still marked as edited")
	}
}

// Covers: FR-CNT-06
func TestEditContent_RejectsRawURL(t *testing.T) {
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(validCopy))
	c := h.contentReady()
	for _, link := range []string{"https://evil.example", "evil.com", "bit.ly/x", "a@evil.com"} {
		got := editCodes(t, h.edit(c.ID, editBody(c.ContentHash, withSMS(t, "{{first_name}}, %30 indirim: "+link))))
		if !slices.Contains(got, "sms.body:"+content.CodeRawLink) {
			t.Errorf("%s: codes %v", link, got)
		}
	}
}
