package eval

import "testing"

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
	} {
		if got, lead := ActionBeforeLink(sms); got != want {
			t.Errorf("%q: %v (read %q), want %v", sms, got, lead, want)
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
