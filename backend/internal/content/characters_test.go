package content

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// decomposed writes a letter followed by U+0302, the circumflex as a combining mark.
func decomposed(letter rune) string { return string([]rune{letter, combiningCircumflex}) }

func characterCopy(sms, subject, body string) Content {
	return Content{SMS: SMS{Body: sms}, Email: Email{Subject: subject, Body: body}}
}

// Covers: FR-CNT-17
func TestCharacters_AcceptsTurkishLettersAndPlainPunctuationInSMS(t *testing.T) {
	c := characterCopy("{{first_name}}, çğışĞİŞöüÖÜÇ fırsat: %30 indirim! 5 Aralık'a kadar \"sepetin\" seni bekliyor... {{campaign_url}}",
		"Kışlık ürünlerde indirim", "Merhaba {{first_name}},\n\nGüzel günler.")
	if r := CheckCharacters(c, "brief"); r != (CharacterReport{}) {
		t.Fatalf("report %+v", r)
	}
	if p := CheckCharacters(c, "brief").Problems(); p != nil {
		t.Fatalf("problems %v", p)
	}
}

// Covers: FR-CNT-17
func TestCharacters_RejectsCircumflexInSMSEvenWhenTheBriefWritesIt(t *testing.T) {
	brief := "Lâl Butik'te %30 indirim. SMS ve e-posta."
	for _, sms := range []string{"{{first_name}}, Lâl Butik'te %30 indirim", "{{first_name}}, L" + decomposed('a') + "l Butik'te %30 indirim"} {
		r := CheckCharacters(characterCopy(sms, "Konu", "Metin"), brief)
		if r.SMSCircumflex != 1 || r.SMSOutside() != 1 {
			t.Errorf("%q: report %+v", sms, r)
		}
		p := r.Problems()
		if len(p) != 1 || p[0].Field != FieldSMSBody || !strings.Contains(p[0].Message, "Unicode") || !strings.Contains(p[0].Message, "a, i, u") {
			t.Errorf("%q: problems %v", sms, p)
		}
	}
}

// Covers: FR-CNT-17
func TestCharacters_RejectsTypographicPunctuationAndSymbolsInSMS(t *testing.T) {
	r := CheckCharacters(characterCopy("“Süper” fırsat – 250₺… 😀\tbitti", "Konu", "Metin"), "")
	want := CharacterReport{SMSPunctuation: 4, SMSOther: 3}
	if r != want {
		t.Fatalf("report %+v, want %+v", r, want)
	}
	p := r.Problems()
	if len(p) != 2 || !strings.Contains(p[0].Message, "4 tipografik") || !strings.Contains(p[1].Message, "3 karakter") {
		t.Fatalf("problems %v", p)
	}
	for _, hint := range []string{"tipografik", "TL", "emoji", "Unicode"} {
		if !strings.Contains(p[0].Message+p[1].Message, hint) {
			t.Errorf("the messages lack %q: %v", hint, p)
		}
	}
}

// Covers: FR-CNT-17
func TestCharacters_RejectsEachKindInAMessageShortEnoughForTheRepairNotice(t *testing.T) {
	// Every kind at once: each gets its own message, and none is longer than the 300
	// runes that llm's repair notice keeps of a message (maxNoticeTextLen).
	c := characterCopy("Lâl “Butik” ₺", "Hâlâ", "Kâr")
	p := CheckCharacters(c, "").Problems()
	if len(p) != 5 {
		t.Fatalf("problems %v", p)
	}
	for _, q := range p {
		if n := utf8.RuneCountInString(q.Message); n > 300 {
			t.Errorf("%s: %d runes would be cut: %s", q.Field, n, q.Message)
		}
	}
}

// Covers: FR-CNT-17
func TestCharacters_RejectsCircumflexWordsTheBriefDoesNotWriteInEmail(t *testing.T) {
	brief := "Sepette %30 indirim. SMS ve e-posta."
	c := characterCopy("{{first_name}}, %30 indirim", "Hâlâ düşünüyor musun?",
		"Merhaba {{first_name}},\n\nKâr senin, "+"k"+decomposed('a')+"ğıt bizden.")
	r := CheckCharacters(c, brief)
	if r.SubjectWords != 1 || r.BodyWords != 2 || r.SMSOutside() != 0 {
		t.Fatalf("report %+v", r)
	}
	p := r.Problems()
	if len(p) != 2 || p[0].Field != FieldEmailSubject || p[1].Field != FieldEmailBody || !strings.Contains(p[1].Message, "2 kelime") {
		t.Fatalf("problems %v", p)
	}
}

// Covers: FR-CNT-17
func TestCharacters_AcceptsCircumflexWordsTheBriefWritesInEmail(t *testing.T) {
	brief := "LÂL BUTİK'te ve Kâmil Usta'nın dükkanında %30 indirim. SMS ve e-posta."
	c := characterCopy("{{first_name}}, Lal Butik'te %30 indirim",
		"Lâl Butik'te %30 indirim",
		"Merhaba {{first_name}},\n\nL"+decomposed('a')+"l Butik'in ve kâmil ustanın fırsatları seni bekliyor.")
	if r := CheckCharacters(c, brief); r != (CharacterReport{}) {
		t.Fatalf("report %+v", r)
	}
}

// Covers: FR-CNT-17
func TestCharacters_RejectsWithoutQuotingTheCopy(t *testing.T) {
	c := characterCopy("{{first_name}}, “Zümrütlü” Kâmilcan fırsatı 😀", "Kâmilcan seni bekliyor", "Merhaba, Kâmilcan'ın fırsatı.")
	p := CheckCharacters(c, "").Problems()
	if len(p) != 5 { // three SMS kinds, the subject and the body
		t.Fatalf("problems %v", p)
	}
	for _, q := range p {
		for _, word := range []string{"Zümrüt", "Kâmilcan", "kâmilcan", "😀", "“"} {
			if strings.Contains(q.Message, word) {
				t.Errorf("message quotes %q: %s", word, q.Message)
			}
		}
	}
}

// Covers: FR-CNT-17, FR-CNT-10
func TestCharacters_AcceptsSMSExactlyWhenTheSharedVectorsAvoidUCS2(t *testing.T) {
	for _, c := range readLimitVectors(t).SMS {
		text := c.Text
		for _, p := range c.Pieces {
			text += strings.Repeat(p.Text, p.Times)
		}
		ok := CheckCharacters(characterCopy(text, "", ""), "").SMSOutside() == 0
		if ok != (c.Encoding != EncodingUCS2) {
			t.Errorf("%s: rule A passes %v, encoding %s", c.Name, ok, c.Encoding)
		}
	}
}
