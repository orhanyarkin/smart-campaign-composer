package content

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Rule A (FR-CNT-17, D-19, the user's decision of 2026-11-29) keeps generated copy to
// characters that send cheaply. The SMS has no rune outside the GSM-7 tables with the
// Turkish single shift table, so it never turns into UCS-2 (FR-CNT-10), even for a name
// the brief writes. The email has no word with a circumflex (â, î, û) unless the brief
// writes the same word, such as a brand or a person's name. It binds generation only: a
// marketer's edit may write either (FR-CNT-11). Its messages never quote the copy.

// combiningCircumflex is U+0302, the mark that the decomposed form of â, î and û carries.
const combiningCircumflex = rune(0x0302)

// CharacterReport is what rule A finds in one copy, counted per field so that the eval
// can count first attempts (EVAL-02).
type CharacterReport struct {
	// The SMS runes outside the tables: circumflex letters or marks, punctuation such
	// as typographic quotes and dashes, and everything else (emoji, ₺, other scripts).
	SMSCircumflex, SMSPunctuation, SMSOther int
	// The email words with a circumflex that the brief does not write.
	SubjectWords, BodyWords int
}

// SMSOutside is how many SMS runes are outside the tables.
func (r CharacterReport) SMSOutside() int { return r.SMSCircumflex + r.SMSPunctuation + r.SMSOther }

// CheckCharacters applies rule A to c. The SMS is checked rune by rune as written, so a
// decomposed letter counts too; the email words are compared with the brief's after
// NFC and Turkish lower-casing.
func CheckCharacters(c Content, brief string) CharacterReport {
	var r CharacterReport
	for _, ch := range c.SMS.Body {
		switch {
		case InSMSTables(ch):
		case HasCircumflex(string(ch)):
			r.SMSCircumflex++
		case unicode.IsPunct(ch):
			r.SMSPunctuation++
		default:
			r.SMSOther++
		}
	}
	briefWords := map[string]bool{}
	for _, w := range circumflexWords(brief) {
		briefWords[w] = true
	}
	count := func(text string) int {
		n := 0
		for _, w := range circumflexWords(text) {
			if !briefWords[w] {
				n++
			}
		}
		return n
	}
	r.SubjectWords = count(c.Email.Subject)
	r.BodyWords = count(c.Email.Body)
	return r
}

// unicodeCost ends each SMS message: why one such character matters.
const unicodeCost = "; tek biri bile SMS'i Unicode'a çevirip parça sayısını artırır"

// Problems are the repair messages: fixed text and counts, never a rune of the copy.
// Each kind gets its own message, so none is cut by the repair notice's length limit.
func (r CharacterReport) Problems() []Problem {
	var out []Problem
	sms := func(n int, code, msg string) {
		if n > 0 {
			out = append(out, Problem{FieldSMSBody, code, "SMS'te " + strconv.Itoa(n) + " " + msg + unicodeCost})
		}
	}
	sms(r.SMSCircumflex, CodeSMSCircumflex, "şapkalı harf var; â, î, û yerine a, i, u yazın, brief'teki adlarda da")
	sms(r.SMSPunctuation, CodeSMSTypographicMark, "tipografik işaret var; tırnak, tire ve üç nokta yerine düz ' \" - ve ... kullanın")
	sms(r.SMSOther, CodeSMSOutsideTables, "karakter GSM-7 ve Türkçe tabloda yok; emoji, simge ve başka alfabelerin harflerini kullanmayın, ₺ yerine TL yazın")
	words := func(field string, n int) {
		if n > 0 {
			out = append(out, Problem{field, CodeEmailCircumflexWord, "brief'te geçmeyen, şapkalı harfli " + strconv.Itoa(n) +
				" kelime var; â, î, û yerine a, i, u yazın (brief'te böyle yazılan adlar kalabilir)"})
		}
	}
	words(FieldEmailSubject, r.SubjectWords)
	words(FieldEmailBody, r.BodyWords)
	return out
}

// circumflexWords returns the words of text that carry a circumflex, in NFC and Turkish
// lower case. A word is a run of letters and combining marks, so an apostrophe or a digit
// ends it ("Kâğıthane'de" gives "kâğıthane" and "de").
func circumflexWords(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(norm.NFC.String(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.Is(unicode.Mn, r)
	}) {
		if HasCircumflex(w) {
			out = append(out, strings.ToLowerSpecial(unicode.TurkishCase, w))
		}
	}
	return out
}

// HasCircumflex reports whether s carries a circumflex, written as one letter or as a
// letter followed by the combining mark. The eval counts it per field (EVAL-02).
func HasCircumflex(s string) bool {
	return strings.ContainsRune(norm.NFD.String(s), combiningCircumflex)
}
