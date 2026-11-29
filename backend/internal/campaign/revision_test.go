package campaign_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/campaign"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/llmtest"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

// actOnCall runs act when the LLM call starts, as a second request would while the
// first one waits for Claude.
type actOnCall struct {
	llm.Client
	act *func()
}

func (c actOnCall) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	(*c.act)()
	return c.Client.Complete(ctx, req)
}

// Covers: FR-BRF-02, NFR-CON-02
func TestAudience_BriefEditedDuringRunIsNotOverwritten(t *testing.T) {
	blocked := strings.Replace(sampleRule, `"unsupported_criteria":[]`, `"unsupported_criteria":["gelir düzeyi"]`, 1)
	for name, answer := range map[string]string{"a usable rule": sampleRule, "a blocked rule": blocked} {
		t.Run(name, func(t *testing.T) {
			var act func()
			h := newHarness(t, options{wrap: func(c llm.Client) llm.Client { return actOnCall{c, &act} }}, llmtest.Answer(answer))
			c := h.create("İstanbul")
			act = func() {
				if rec := h.do(context.Background(), http.MethodPut, "/api/campaigns/"+c.ID+"/brief", briefJSON("Ankara")); rec.Code != http.StatusOK {
					t.Errorf("the edit during the run: %d %s", rec.Code, rec.Body)
				}
			}

			wantError(t, h.audience(c.ID), http.StatusConflict, "brief_changed")
			got := decode[campaign.Campaign](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+c.ID, ""))
			if got.Brief != "Ankara" || got.BriefRevision != 2 || got.Status != campaign.Draft || got.Rule != nil {
				t.Errorf("after the stale run: %+v; want the new brief, revision 2, draft, no rule", got)
			}
			// The stale run's attempt is still on record.
			if n := h.count("SELECT count(*) FROM generations WHERE campaign_id = $1::uuid", c.ID); n != 1 {
				t.Errorf("%d attempts recorded, want 1", n)
			}
		})
	}
}

// Covers: FR-AUD-08
func TestAudienceAPI_ShowsTheStoredRuleAfterReload(t *testing.T) {
	blocked := strings.Replace(sampleRule, `"unsupported_criteria":[]`, `"unsupported_criteria":["gelir düzeyi"]`, 1)
	h := newHarness(t, options{}, llmtest.Answer(sampleRule), llmtest.Answer(blocked))

	// Before any run there is nothing to show.
	fresh := h.create("Taslak")
	wantError(t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+fresh.ID+"/audience", ""), http.StatusNotFound, "no_audience")

	// After a run, the stored rule is described and counted again, with no LLM call.
	ready := h.create("İstanbul")
	if rec := h.audience(ready.ID); rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	rec := h.do(t.Context(), http.MethodGet, "/api/campaigns/"+ready.ID+"/audience", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("show: %d %s", rec.Code, rec.Body)
	}
	p := decode[campaign.Preview](t, rec)
	if p.Counts == nil || *p.Counts != (segment.Counts{SMS: 2, Email: 1}) || p.Description == nil || p.Attempts != 0 || p.Blocked {
		t.Errorf("shown preview = %+v; want the counts and the description, with no attempts", p)
	}
	if p.Campaign.ID != ready.ID || p.Campaign.AudienceStageSeconds != 180 || len(p.Windows) != 1 {
		t.Errorf("shown campaign %+v, windows %+v", p.Campaign, p.Windows)
	}

	// A blocked rule is shown as blocked, with the catalog.
	stopped := h.create("Geliri yüksek")
	if rec := h.audience(stopped.ID); rec.Code != http.StatusOK {
		t.Fatalf("audience: %d %s", rec.Code, rec.Body)
	}
	b := decode[campaign.Preview](t, h.do(t.Context(), http.MethodGet, "/api/campaigns/"+stopped.ID+"/audience", ""))
	if !b.Blocked || len(b.Catalog) == 0 || b.Counts != nil {
		t.Errorf("shown blocked preview = %+v", b)
	}
	if calls := len(h.llm.Calls()); calls != 2 {
		t.Errorf("%d LLM calls, want 2: showing must not call the LLM", calls)
	}
}
