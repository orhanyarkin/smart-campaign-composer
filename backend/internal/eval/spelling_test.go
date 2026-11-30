package eval_test

import (
	"slices"
	"testing"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/eval"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/seed"
)

const spellBrief = "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara Black Friday için %30 indirim gönder."

func kinds(findings []eval.Finding) []eval.SpellingKind {
	var out []eval.SpellingKind
	for _, f := range findings {
		out = append(out, f.Kind)
	}
	return out
}

// check runs the speller of spellBrief over text and wants exactly the kinds given.
func check(t *testing.T, text string, want ...eval.SpellingKind) {
	t.Helper()
	got := kinds(eval.NewSpeller(spellBrief, seed.Cities()).Check(text))
	if !slices.Equal(got, want) {
		t.Errorf("%q: findings %v, want %v", text, got, want)
	}
}

// Covers: EVAL-02
func TestEvalSpelling_AcceptsCorrectTurkish(t *testing.T) {
	for _, text := range []string{
		"{{first_name}}, sepetindeki ürünlerde %30 indirim seni bekliyor: {{campaign_url}}",
		"Merhaba {{first_name}},\n\nSepetine eklediğin ürünler hala orada. İstanbul'daki mağazamızda da geçerli!\n\n{{campaign_url}}",
		"Kampanya 5 Aralık'ta bitiyor, 15.12.2026'ya kadar kargo ücretsiz.",
		"99,90 TL'lik ürünlerde 2 al 1 öde. Yüzde 40'a varan indirim.",
		"İstanbullu ve Bursalı müşterilerimize özel.",
		"Teşekkür ederiz, {{first_name}}",
		"Kaçırma... sepetin seni bekliyor.",
	} {
		check(t, text)
	}
}

// Covers: EVAL-02
func TestEvalSpelling_FlagsCapitalAfterNameComma(t *testing.T) {
	check(t, "{{first_name}}, Sepetindeki ürünler seni bekliyor.", eval.SpellCapitalAfterName)
	check(t, "Merhaba {{first_name}}, İndirim başladı.", eval.SpellCapitalAfterName)
	// A new paragraph after the address starts with a capital, as a letter does.
	check(t, "Merhaba {{first_name}},\n\nİndirim başladı.")
}

// Covers: EVAL-02
func TestEvalSpelling_SkipsProperNounAfterComma(t *testing.T) {
	// A city, a name the brief writes inside a sentence, and an abbreviation.
	check(t, "{{first_name}}, İstanbul'daki mağazamız seni bekliyor.")
	check(t, "{{first_name}}, Black Friday indirimleri başladı.")
	check(t, "Sepetinde ürün var, TL bazında %30 indirim.")
	// A name the brief writes first, with an apostrophe, is a proper noun too; a
	// capitalised first word without one is not.
	sp := eval.NewSpeller("Trabzon'daki kullanıcılara bayram indirimini duyur.", seed.Cities())
	if got := sp.Check("{{first_name}}, Trabzon'da bayram indirimi başladı."); len(got) != 0 {
		t.Errorf("a city outside the catalog, written with a suffix in the brief: %v", got)
	}
	sp = eval.NewSpeller("Sadık müşterilerimize özel indirim gönder.", seed.Cities())
	if got := kinds(sp.Check("{{first_name}}, Sadık müşterimiz olduğun için teşekkürler.")); !slices.Equal(got, []eval.SpellingKind{eval.SpellCapitalAfterName}) {
		t.Errorf("a capital the brief has only at its start: %v", got)
	}
}

// Covers: EVAL-02
func TestEvalSpelling_FlagsCapitalAfterCommaMidSentence(t *testing.T) {
	check(t, "Sepetin hazır, Hemen al.", eval.SpellCapitalAfterComma)
	check(t, "Sepetin hazır, hemen al.")
}

// Covers: EVAL-02
func TestEvalSpelling_FlagsCapitalAfterTheCommaOfACampaignLinkOrAWrittenLink(t *testing.T) {
	// EVAL-02 exempts only the name's comma, which check (a) covers: the comma after
	// {{campaign_url}}, or after a link the copy writes itself, is any other comma.
	check(t, "Linke bak {{campaign_url}}, Hemen al.", eval.SpellCapitalAfterComma)
	check(t, "Bak: https://shop.example.com/c/x, Hemen al.", eval.SpellCapitalAfterComma)
	check(t, "Linke bak {{campaign_url}}, hemen al.")
	// The name's comma stays (a)'s alone, and is not counted twice.
	check(t, "{{first_name}}, Hemen al.", eval.SpellCapitalAfterName)
}

// Covers: EVAL-02
func TestEvalSpelling_FlagsLowercaseSentenceStart(t *testing.T) {
	check(t, "indirim başladı.", eval.SpellLowercaseStart)
	check(t, "İndirim başladı. sepetini unutma!", eval.SpellLowercaseStart)
	check(t, "Merhaba {{first_name}}! sepetin hazır.", eval.SpellLowercaseStart)
	check(t, "Merhaba {{first_name}},\n\nsepetin hazır.", eval.SpellLowercaseStart)
	// Turkish case: ı and i are lower case, I and İ upper case.
	check(t, "ılık bir kış.", eval.SpellLowercaseStart)
	check(t, "Işıklı vitrin. İndirim başladı.")
}

// Covers: EVAL-02
func TestEvalSpelling_FlagsPercentSignAfterOrApartFromNumber(t *testing.T) {
	check(t, "Tüm ürünlerde 30% indirim.", eval.SpellPercent)
	check(t, "Tüm ürünlerde % 30 indirim.", eval.SpellPercent)
	check(t, "Tüm ürünlerde %30 indirim.")
}

// Covers: EVAL-02
func TestEvalSpelling_FlagsLowercaseMonthInDate(t *testing.T) {
	check(t, "Kampanya 5 aralık'ta bitiyor.", eval.SpellLowercaseMonth)
	check(t, "Kampanya 20 Aralık'ta bitiyor.")
	// A month without a date is written in lower case (TDK): no finding.
	check(t, "Aralık ayı boyunca, aralıkta da geçerli.")
}

// Covers: EVAL-02
func TestEvalSpelling_FlagsSpacingAroundPunctuation(t *testing.T) {
	check(t, "İndirim başladı !", eval.SpellPunctuationSpace)
	check(t, "İndirim başladı ,hemen al.", eval.SpellPunctuationSpace, eval.SpellPunctuationSpace)
	check(t, "İndirim başladı.Hemen al.", eval.SpellPunctuationSpace)
	check(t, "Fiyat 99,90 TL, tarih 15.12.2026.")
}

// Covers: EVAL-02
func TestEvalSpelling_FlagsCitySuffixWithoutApostrophe(t *testing.T) {
	check(t, "Ankarada yeni mağaza açıldı.", eval.SpellCityApostrophe)
	check(t, "Bu fırsat İzmirdeki müşterilere.", eval.SpellCityApostrophe)
	check(t, "Ankara'da yeni mağaza açıldı.")
	// A derivational suffix takes no apostrophe (TDK): "Ankaralı" is right.
	check(t, "Ankaralı müşterilerimize özel.")
}

// Covers: EVAL-02
func TestEvalSpelling_IgnoresPlaceholdersNumbersAndLinks(t *testing.T) {
	check(t, "Bağlantı: {{campaign_url}}. Hemen bak.")
	check(t, "Bak: https://shop.example.com/c/Ab3dE9xQ?utm_source=scc. Tıkla.")
	check(t, "Fiyatlar 1.299,90 TL'den başlıyor.")
}
