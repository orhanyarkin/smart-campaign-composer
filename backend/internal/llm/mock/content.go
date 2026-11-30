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

var (
	smsBudgetRe  = regexp.MustCompile(`sms\.body: at most (\d+) characters of your own text with \{\{campaign_url\}\}`)
	smsOnePartRe = regexp.MustCompile(`sms\.body as one SMS: at most (\d+) units of your own text with \{\{campaign_url\}\}`)
)

func (d *Demo) content(req llm.Request) (llm.Response, error) {
	brief, ok := prompts.BriefFromData(req.Data)
	if !ok {
		return llm.Response{}, errors.New("mock: the request carries no <brief> block")
	}
	budget := Budget{Runes: content.SMSLimit}
	if m := smsBudgetRe.FindStringSubmatch(req.Data); m != nil {
		budget.Runes, _ = strconv.Atoi(m[1])
	}
	if m := smsOnePartRe.FindStringSubmatch(req.Data); m != nil {
		budget.Units, _ = strconv.Atoi(m[1])
	}
	text, err := json.Marshal(Content(brief, budget))
	if err != nil {
		return llm.Response{}, err
	}
	return llm.Response{Text: string(text), StopReason: llm.StopEndTurn}, nil
}

// Budget is the SMS room the prompt gives, with a link: Runes always, and Units when
// the one-part form asks for one SMS (0 otherwise).
type Budget struct {
	Runes, Units int
}

func (b Budget) fits(sms string) bool {
	own := strings.NewReplacer(content.VarFirstName, "", content.VarCampaignURL, "").Replace(sms)
	return utf8.RuneCountInString(own) <= b.Runes && (b.Units == 0 || content.CountSMS(own).Units <= b.Units)
}

// upperFirst makes the first letter a capital, the Turkish way ("i" becomes "İ").
func upperFirst(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	return string(unicode.TurkishCase.ToUpper(first)) + s[size:]
}

// Content writes the demo copy for a brief to the copy principles of the content prompt
// (FR-CNT-18): the benefit right after the name, one action with a verb right before
// the link, short everyday words, no "kampanya" and no closing, since the system signs
// the email. It uses only the brief's own facts: its percentage, amount and date, each
// only when the brief gives it, so the numbers check passes (FR-CNT-07) and nothing is
// invented. The SMS is the first of a few variants, the deadline dropped first, whose
// own text fits the budget; conditions such as the amount go to the email only. It
// writes no circumflex and no typographic punctuation.
func Content(brief string, budget Budget) content.Content {
	facts := content.ExtractFacts(brief)
	percent, amount, date := facts.Percent(), facts.Amount(), facts.Date()
	cart := strings.Contains(strings.ToLowerSpecial(unicode.TurkishCase, brief), "sepet")

	// The benefit goes on after "{{first_name}}, ", so it starts in lower case. The email
	// adds one sentence to it, so its body does not repeat its subject (the ux-reviewer's
	// U9, 07b); the sentence claims no fact the brief does not give.
	var benefit, more, action string
	switch {
	case cart && percent != "":
		benefit, more, action = "sepetinde "+percent+" indirim seni bekliyor", "Beğendiğin ürünleri şimdi daha uygun fiyata alabilirsin.", "Hemen al"
	case cart:
		benefit, more, action = "sepetin seni bekliyor", "Kaldığın yerden devam edebilirsin.", "Sepetini tamamla"
	case percent != "":
		benefit, more, action = percent+" indirim seni bekliyor", "Beğendiğin ürünleri şimdi daha uygun fiyata alabilirsin.", "Hemen incele"
	default:
		benefit, more, action = "sana özel yenilikler var", "Göz atmak için güzel bir zaman.", "Hemen incele"
	}
	deadline := ""
	if date != "" {
		deadline = " Son gün " + date + "."
	}

	// The deadline goes first, then the link with its action, when a long name leaves
	// too little room.
	variants := []string{
		"{{first_name}}, " + benefit + "." + deadline + " " + action + ": {{campaign_url}}",
		"{{first_name}}, " + benefit + ". " + action + ": {{campaign_url}}",
		"{{first_name}}, " + benefit + ".",
	}
	sms := variants[len(variants)-1]
	for _, v := range variants {
		if budget.fits(v) {
			sms = v
			break
		}
	}

	var body strings.Builder
	body.WriteString("Merhaba {{first_name}},\n\n" + upperFirst(benefit) + ".")
	if amount != "" {
		body.WriteString(" " + amount + " ve üzeri alışverişte geçerli.")
	}
	body.WriteString(deadline + " " + more + "\n\n" + action + ": {{campaign_url}}")

	return content.Content{
		SMS:   content.SMS{Body: sms},
		Email: content.Email{Subject: "{{first_name}}, " + benefit, Body: body.String()},
	}
}
