package mock

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
)

// pieceRunes is how many characters one streamed piece of the demo answer holds.
const pieceRunes = 8

// Stream answers like Complete and hands the answer out in pieces, with Pace between
// them, so the screen fills the way it does with Claude. The audience call does not
// stream; asking for it here works all the same.
func (d *Demo) Stream(ctx context.Context, req llm.Request, onText func(string)) (llm.Response, error) {
	resp, err := d.Complete(ctx, req)
	if err != nil || onText == nil {
		return resp, err
	}
	text := []rune(resp.Text)
	for len(text) > 0 {
		n := min(pieceRunes, len(text))
		if err := d.pause(ctx); err != nil {
			return llm.Response{}, err
		}
		onText(string(text[:n]))
		text = text[n:]
	}
	return resp, nil
}

func (d *Demo) pause(ctx context.Context) error {
	if d.Pace <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d.Pace)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

var smsBudgetRe = regexp.MustCompile(`sms\.body: at most (\d+) characters of your own text with \{\{campaign_url\}\}`)

func (d *Demo) content(req llm.Request) (llm.Response, error) {
	brief, ok := prompts.BriefFromData(req.Data)
	if !ok {
		return llm.Response{}, errors.New("mock: the request carries no <brief> block")
	}
	budget := content.SMSLimit
	if m := smsBudgetRe.FindStringSubmatch(req.Data); m != nil {
		budget, _ = strconv.Atoi(m[1])
	}
	text, err := json.Marshal(Content(brief, budget))
	if err != nil {
		return llm.Response{}, err
	}
	return llm.Response{Text: string(text), StopReason: llm.StopEndTurn}, nil
}

// lowerFirst lowers the first letter, the Turkish way ("İ" becomes "i").
func lowerFirst(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	return string(unicode.TurkishCase.ToLower(first)) + s[size:]
}

// Content writes the demo copy for a brief: a few fixed Turkish sentences around the
// brief's own percentage, amount and date, so the numbers check passes (FR-CNT-07). The
// SMS is the longest of a few variants whose own text fits smsBudget, the budget with a
// link that the prompt gives. It writes no circumflex and no typographic punctuation.
func Content(brief string, smsBudget int) content.Content {
	facts := content.ExtractFacts(brief)
	percent, amount, date := facts.Percent(), facts.Amount(), facts.Date()
	lower := strings.ToLowerSpecial(unicode.TurkishCase, brief)

	topic, short := "Sana özel bir fırsat seni bekliyor", "Fırsatı kaçırma"
	if strings.Contains(lower, "sepet") {
		topic, short = "Sepetindeki ürünler seni bekliyor", "Sepetin seni bekliyor"
	}
	offer := ""
	if percent != "" {
		offer = percent + " indirim"
	}

	var variants []string
	for _, v := range [][]string{{topic, offer, "son gün " + date}, {short, offer, "son gün " + date}, {short, offer}, {short}} {
		parts := []string{}
		for _, p := range v {
			if p != "" && p != "son gün " {
				parts = append(parts, p)
			}
		}
		// The sentence goes on after the name and its comma, so it starts lower case.
		variants = append(variants, "{{first_name}}, "+lowerFirst(strings.Join(parts, ", "))+": {{campaign_url}}")
	}
	sms := variants[len(variants)-1]
	for _, v := range variants {
		if ownRunes(v) <= smsBudget {
			sms = v
			break
		}
	}

	subject := "{{first_name}}, " + lowerFirst(topic)
	if offer != "" {
		subject = "{{first_name}}, " + offer + " seni bekliyor"
	}

	var body strings.Builder
	body.WriteString("Merhaba {{first_name}},\n\n" + topic + ".")
	if offer != "" {
		body.WriteString(" Bu kampanyada " + offer)
		if amount != "" {
			body.WriteString(", " + amount + " ve üzeri alışverişlerde")
		}
		body.WriteString(" geçerli.")
	}
	if date != "" {
		body.WriteString(" Kampanya " + date + " tarihinde sona eriyor.")
	}
	body.WriteString("\n\nHemen göz at: {{campaign_url}}\n\nSevgiler")

	return content.Content{
		SMS:   content.SMS{Body: sms},
		Email: content.Email{Subject: subject, Body: body.String()},
	}
}

// ownRunes counts the text of a template without its variables, as the prompt's budget
// does.
func ownRunes(s string) int {
	return utf8.RuneCountInString(strings.NewReplacer(content.VarFirstName, "", content.VarCampaignURL, "").Replace(s))
}
