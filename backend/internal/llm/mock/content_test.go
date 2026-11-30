package mock_test

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/mock"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
)

var settings = content.Settings{
	Footer:          content.Footer{SMS: "RET:ORNEK->0000 MERSIS:0000000000000000", Email: "Örnek Gönderici (örnek veri) · MERSİS 0000000000000000", Sender: "Örnek Mağaza"},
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
		// The form the app sends (D-09): it gives the single-part budget too.
		Prefix: prompts.ContentPrefixFor(prompts.FormOnePart), Data: prompts.ContentDataFor(prompts.FormOnePart, brief, "kullanıcılar", rc),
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

// The demo writes to the copy principles of the prompt (the user's points,
// 2026-11-30): the benefit right after the name, a verb in the imperative right before
// the link, the customer's words and no closing, and only the brief's facts. The CASE
// sample gives a discount and no date or amount, so the copy has neither.
//
// Covers: FR-CNT-18, FR-LLM-01
func TestMockLLM_DemoCopyLeadsWithTheBenefitAndEndsWithAnAction(t *testing.T) {
	for _, name := range []string{"", "Ayşe", seed.LongestName} {
		_, c, chk := askContent(t, sampleBrief, name)
		if !strings.HasPrefix(c.SMS.Body, "{{first_name}}, sepetinde %30 indirim") ||
			!strings.HasPrefix(c.Email.Subject, "{{first_name}}, sepetinde %30 indirim") {
			t.Errorf("name %q: the benefit does not come first: %+v", name, c)
		}
		if ok, read := eval.ActionBeforeLink(c.SMS.Body); !ok {
			t.Errorf("name %q: no action before the SMS link (read %q): %q", name, read.Lead, c.SMS.Body)
		}
		if !strings.HasSuffix(c.Email.Body, ": {{campaign_url}}") {
			t.Errorf("name %q: the email does not end with its action and link: %q", name, c.Email.Body)
		}
		// The body adds to the subject instead of repeating it (the ux-reviewer's U9).
		if !strings.Contains(c.Email.Body, "Beğendiğin ürünleri şimdi daha uygun fiyata alabilirsin.") {
			t.Errorf("name %q: the email body adds nothing to its subject: %q", name, c.Email.Body)
		}
		for _, text := range []string{c.SMS.Body, c.Email.Subject, c.Email.Body} {
			lower := strings.ToLowerSpecial(unicode.TurkishCase, text)
			for _, word := range []string{"kampanya", "sevgiler", "son gün", " tl"} {
				if strings.Contains(lower, word) {
					t.Errorf("name %q: %q holds %q, which the brief does not ask for", name, text, word)
				}
			}
		}
		// The app sends the one-part form, and the demo SMS goes out as one part even
		// for the seed's longest name.
		if p := chk.Render.SMSParts(c); p.Parts != 1 {
			t.Errorf("name %q: the SMS goes out as %d parts: %q", name, p.Parts, c.SMS.Body)
		}
	}
	// With a date and an amount in the brief, the SMS keeps the deadline when there is
	// room, and the email adds the condition.
	brief := "Ankara'daki 25-40 yaş kullanıcılara 5 Aralık'a kadar 250 TL üzeri siparişlerde %15 indirim duyur. SMS ve e-posta."
	_, c, _ := askContent(t, brief, "Ayşe")
	if !strings.Contains(c.SMS.Body, "Son gün 5 Aralık.") || !strings.Contains(c.Email.Body, "250 TL ve üzeri alışverişte geçerli.") {
		t.Errorf("the brief's date and amount: %+v", c)
	}
}

// The sentence goes on after "{{first_name}}, ", so the demo writes its next word in
// lower case in the SMS and the subject ("Ayşe, sepetinde %30 indirim ...").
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
