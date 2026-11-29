package mock_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/mock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/segment"
)

const sampleBrief = "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

// cities are the seed's canonical names, as the app loads them.
var cities = seed.Generate(seed.DefaultRNGSeed, time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)).Cities

func intp(n int) *int { return &n }

// ask sends a brief the way the app does and decodes and validates the answer.
func ask(t *testing.T, brief string) segment.Rule {
	t.Helper()
	cat := segment.Catalog{Cities: cities}
	resp, err := mock.NewDemo(cities).Complete(context.Background(), llm.Request{
		Stage: llm.StageAudience, Model: "demo", Effort: "low", MaxTokens: 1024,
		Prefix: prompts.AudiencePrefix(cat), Data: prompts.AudienceData(brief),
		Schema: segment.Schema(cat), Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("Complete(%q): %v", brief, err)
	}
	if resp.StopReason != llm.StopEndTurn {
		t.Errorf("stop reason %q, want end_turn", resp.StopReason)
	}
	r, err := segment.Decode([]byte(resp.Text))
	if err != nil {
		t.Fatalf("the demo answer does not decode: %v\n%s", err, resp.Text)
	}
	if errs := segment.Validate(r, cat); errs != nil {
		t.Fatalf("the demo answer is not valid: %v\n%s", errs, resp.Text)
	}
	return r
}

// Covers: FR-LLM-01
func TestMockLLM_DemoModeHandlesSampleBrief(t *testing.T) {
	got := ask(t, sampleBrief)
	want := segment.Rule{
		Version: 1,
		Conditions: []segment.Condition{
			{Field: segment.FieldCity, Op: segment.OpIn, Values: []string{"İstanbul"}},
			{Field: segment.FieldCartAdd, Op: segment.OpAtLeast, Count: intp(1), WithinDays: intp(30)},
			{Field: segment.FieldPurchase, Op: segment.OpNone, WithinDays: intp(30)},
		},
		RequestedChannels:   []segment.Channel{},
		UnsupportedCriteria: []string{},
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("demo rule for the sample brief:\n got %s\nwant %s", g, w)
	}
	// The same brief always gets the same rule.
	if again := ask(t, sampleBrief); !reflect.DeepEqual(again, got) {
		t.Error("the demo answered the same brief twice differently")
	}
}

// Covers: FR-LLM-01
func TestMockLLM_DemoModeReadsItsVocabulary(t *testing.T) {
	cases := []struct {
		brief string
		want  segment.Rule
	}{
		{
			"Ankara ve İzmir'de yaşayan 25-40 yaş arası, son 2 haftada en az 3 kez ürün görüntüleyen kullanıcılara SMS ve e-posta gönder.",
			segment.Rule{Version: 1, Conditions: []segment.Condition{
				{Field: segment.FieldCity, Op: segment.OpIn, Values: []string{"Ankara", "İzmir"}},
				{Field: segment.FieldAge, Op: segment.OpBetween, Min: intp(25), Max: intp(40)},
				{Field: segment.FieldProductView, Op: segment.OpAtLeast, Count: intp(3), WithinDays: intp(14)},
			}, RequestedChannels: []segment.Channel{segment.ChannelSMS, segment.ChannelEmail}, UnsupportedCriteria: []string{}},
		},
		{
			"Son 90 günde satın alma yapan 30 yaş üstü müşterilere mail at.",
			segment.Rule{Version: 1, Conditions: []segment.Condition{
				{Field: segment.FieldAge, Op: segment.OpGte, Min: intp(30)},
				{Field: segment.FieldPurchase, Op: segment.OpAtLeast, Count: intp(1), WithinDays: intp(90)},
			}, RequestedChannels: []segment.Channel{segment.ChannelEmail}, UnsupportedCriteria: []string{}},
		},
		{
			// What the whitelist cannot express is listed, never approximated.
			"Geliri yüksek kadın müşterilere özel teklif.",
			segment.Rule{Version: 1, Conditions: []segment.Condition{}, RequestedChannels: []segment.Channel{},
				UnsupportedCriteria: []string{"gelir düzeyi", "cinsiyet"}},
		},
		{
			"Herkese merhaba de.",
			segment.Rule{Version: 1, Conditions: []segment.Condition{}, RequestedChannels: []segment.Channel{},
				UnsupportedCriteria: []string{"brief'te desteklenen bir ölçüt bulunamadı"}},
		},
	}
	for _, c := range cases {
		if got := ask(t, c.brief); !reflect.DeepEqual(got, c.want) {
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(c.want)
			t.Errorf("%q:\n got %s\nwant %s", c.brief, g, w)
		}
	}

	// The content stage is not the demo's yet (slice 2), and a cancelled call returns.
	d := mock.NewDemo(cities)
	if _, err := d.Complete(context.Background(), llm.Request{Stage: llm.StageContent, Data: prompts.AudienceData("x")}); err == nil {
		t.Error("the demo answered the content stage")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.Complete(ctx, llm.Request{Stage: llm.StageAudience, Data: prompts.AudienceData(sampleBrief)}); err == nil {
		t.Error("the demo answered a cancelled call")
	}
}
