package mock_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/mock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
)

var settings = content.Settings{
	Footer:          content.Footer{SMS: "RET:ORNEK->0000 MERSIS:0000000000000000", Email: "Örnek Gönderici (örnek veri) · MERSİS 0000000000000000"},
	Fallback:        "Değerli müşterimiz",
	PublicBaseURL:   "http://localhost:8080",
	CampaignBaseURL: "https://shop.example.com",
}

// askContent sends a brief the way the app does, streamed, and returns the pieces and
// the decoded answer.
func askContent(t *testing.T, brief, longestName string) ([]string, content.Content, content.Check) {
	t.Helper()
	rc := content.NewRenderContext(settings, longestName)
	var pieces []string
	resp, err := mock.NewDemo(cities).Stream(context.Background(), llm.Request{
		Stage: llm.StageContent, Model: "demo", Effort: "low", MaxTokens: 1024,
		Prefix: prompts.ContentPrefix, Data: prompts.ContentData(brief, "kullanıcılar", rc.Budgets()),
		Schema: content.Schema(), Timeout: time.Second,
	}, func(s string) { pieces = append(pieces, s) })
	if err != nil {
		t.Fatalf("Stream(%q): %v", brief, err)
	}
	if strings.Join(pieces, "") != resp.Text || len(pieces) < 10 {
		t.Fatalf("the pieces do not make up the answer: %d pieces", len(pieces))
	}
	c, err := content.Decode([]byte(resp.Text))
	if err != nil {
		t.Fatalf("the demo answer does not decode: %v\n%s", err, resp.Text)
	}
	return pieces, c, content.Check{Brief: content.ExtractFacts(brief), Render: rc}
}

// Covers: FR-LLM-01, FR-CNT-17
// Without a key the whole flow runs on the demo, so its copy must pass every check, for
// the sample brief and for the seed's longest name, which leaves the least SMS room.
func TestMockLLM_DemoContentPassesEveryCheck(t *testing.T) {
	briefs := []string{
		sampleBrief,
		"Ankara'daki 25-40 yaş kullanıcılara 5 Aralık'a kadar 250 TL üzeri siparişlerde %15 indirim duyur. SMS ve e-posta.",
		"Son 7 günde ürün görüntüleyenlere yeni sezonu anlat.",
	}
	for _, brief := range briefs {
		for _, name := range []string{"", "Ayşe", seed.LongestName} {
			_, c, chk := askContent(t, brief, name)
			if problems := content.Validate(c, chk); problems != nil {
				t.Errorf("brief %q, name %q: %v\n%+v", brief, name, problems, c)
			}
			// Rule A, which only generation runs (FR-CNT-17).
			if problems := content.CheckCharacters(c, brief).Problems(); problems != nil {
				t.Errorf("brief %q, name %q: %v\n%+v", brief, name, problems, c)
			}
		}
	}
	// The same brief always gets the same copy.
	_, a, _ := askContent(t, sampleBrief, "Ayşe")
	_, b, _ := askContent(t, sampleBrief, "Ayşe")
	if a != b {
		t.Fatal("the demo copy is not deterministic")
	}
	if !strings.Contains(a.SMS.Body, "%30") {
		t.Errorf("the SMS does not carry the brief's discount: %q", a.SMS.Body)
	}
}

// The sentence goes on after "{{first_name}}, ", so the demo writes its next word in
// lower case in the SMS and the subject ("Ayşe, sepetindeki ürünler ...").
//
// Covers: FR-LLM-01
func TestMockLLM_DemoCopyContinuesInLowerCaseAfterTheName(t *testing.T) {
	for _, brief := range []string{sampleBrief, "Son 7 günde ürün görüntüleyenlere yeni sezonu anlat."} {
		for _, name := range []string{"Ayşe", seed.LongestName} {
			_, c, _ := askContent(t, brief, name)
			for _, text := range []string{c.SMS.Body, c.Email.Subject} {
				rest, ok := strings.CutPrefix(text, "{{first_name}}, ")
				if !ok {
					t.Fatalf("brief %q: %q does not open with the name", brief, text)
				}
				if first, _ := utf8.DecodeRuneInString(rest); unicode.IsUpper(first) {
					t.Errorf("brief %q, name %q: %q goes on in upper case", brief, name, text)
				}
			}
		}
	}
}
