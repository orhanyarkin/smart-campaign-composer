package eval

import (
	"strings"
	"testing"
	"unicode"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/llm/prompts"
)

// The user's point (2026-11-30): a link that just stands there asks for nothing. The
// measure finds a verb in the imperative in the sentence that leads to the link, in the
// "sen" and both "siz" forms, and misses the weak forms on purpose.
//
// Covers: EVAL-02, FR-CNT-18
func TestEvalAction_FindsAnImperativeVerbRightBeforeTheLink(t *testing.T) {
	for sms, want := range map[string]bool{
		"{{first_name}}, sepetinde %30 indirim seni bekliyor. Hemen al: {{campaign_url}}": true,
		"Sepetinde %30 indirim var. Sepetini tamamla: {{campaign_url}}":                   true,
		"Yeni sezon geldi. İnceleyin: {{campaign_url}}":                                   true,
		"Yeni sezon geldi. İnceleyiniz {{campaign_url}}":                                  true,
		"Yeni sezon burada, keşfedin {{campaign_url}}":                                    true,
		"Yeni sezon burada. Göz at: {{campaign_url}}":                                     true,
		"Son gün bugün, hemen al! {{campaign_url}}":                                       true,
		"%30 indirim seni bekliyor. ŞİMDİ İNCELE: {{campaign_url}}":                       true,
		"Yerini ayır: {{campaign_url}} RET bilgisi":                                       true,
		// A polite "you may", a phrase without a verb, a warning not to miss it, an
		// infinitive, and a link after the benefit alone are not actions.
		"Uygulamayı ziyaret edebilirsiniz: {{campaign_url}}":                               false,
		"8 aya varan taksit. Detaylı bilgi: {{campaign_url}}":                              false,
		"Bu fırsatı kaçırma: {{campaign_url}}":                                             false,
		"Hemen katılmak için: {{campaign_url}}":                                            false,
		"{{first_name}}, sepetindeki ürünler seni bekliyor, %30 indirim: {{campaign_url}}": false,
		// No link, nothing to point at.
		"Sepetinde %30 indirim seni bekliyor. Hemen al.": false,
		// Only the clause right before the link counts, and a noun that looks like a stem
		// ("ara" sezon) is not on the list (the slice-reviewer, 07b).
		"Hemen al, sepetinde %30 indirim var: {{campaign_url}}": false,
		"Ara sezon indirimi: {{campaign_url}}":                  false,
		"Yeni dükkanımız açıldı. Gez: {{campaign_url}}":         true,
		"Siteye gir: {{campaign_url}}":                          true,
	} {
		if got, read := ActionBeforeLink(sms); got != want {
			t.Errorf("%q: %v (read %q, found %q), want %v", sms, got, read.Lead, read.Verb, want)
		}
	}
	// It says which verb it found, for the report.
	if _, read := ActionBeforeLink("Sepetinde indirim var. Göz atın: {{campaign_url}}"); read.Verb != "göz atın" {
		t.Errorf("found %q, want the two-word form", read.Verb)
	}
}

// The prompt states the principle in general words; the verbs this measure counts are
// not in it, so the eval does not measure what the prompt dictates (FR-CNT-18).
//
// Covers: FR-CNT-18
func TestEvalAction_TheVerbListIsNotInThePrompt(t *testing.T) {
	prompt := strings.ToLowerSpecial(unicode.TurkishCase, prompts.ContentPrefixFor(prompts.FormOnePart))
	words := strings.FieldsFunc(prompt, func(r rune) bool { return !unicode.IsLetter(r) })
	for i := range words {
		for n := 1; n <= 3 && i+n <= len(words); n++ {
			if w := strings.Join(words[i:i+n], " "); actionForms[w] {
				t.Errorf("the prompt holds the measured verb %q", w)
			}
		}
	}
}

// Every stem has its "sen" form and both "siz" forms, with the vowel and the softening
// Turkish asks for.
//
// Covers: EVAL-02
func TestEvalAction_KnowsBothFormsOfAddress(t *testing.T) {
	for _, form := range []string{
		"al", "alın", "alınız", "incele", "inceleyin", "inceleyiniz", "dokun", "dokunun", "dön", "dönün",
		"keşfet", "keşfedin", "keşfediniz", "git", "gidin", "göz at", "göz atın", "ziyaret edin", "üye olun",
	} {
		if !actionForms[form] {
			t.Errorf("%q is not an action form", form)
		}
	}
	for _, notAction := range []string{"kaçırma", "kaçırmayın", "indirim", "keşfetin", "ziyaret et edin"} {
		if actionForms[notAction] {
			t.Errorf("%q counts as an action", notAction)
		}
	}
}
