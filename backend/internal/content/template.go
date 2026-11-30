package content

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// The template variables (FR-CNT-02, A-12). Nothing else in braces is allowed.
const (
	VarFirstName   = "{{first_name}}"
	VarCampaignURL = "{{campaign_url}}"
)

// checkTemplate reports unknown or malformed placeholders, {{campaign_url}} in the
// subject (FR-CNT-02) and a suffix glued to {{first_name}} (FR-CNT-04). A brace that is
// not part of an exact variable is malformed, so `{first_name}`, `{{ first_name }}` and
// `{{FIRST_NAME}}` are all refused.
func checkTemplate(c Content) []Problem {
	var out []Problem
	for _, f := range Fields {
		text := c.Text(f)
		if !placeholdersWellFormed(text) {
			out = append(out, Problem{f, CodePlaceholder, "yalnızca {{first_name}} ve {{campaign_url}} yer tutucuları, tam bu yazımla kullanılabilir; başka bir süslü parantez olamaz"})
		}
		if f == FieldEmailSubject && strings.Contains(text, VarCampaignURL) {
			out = append(out, Problem{f, CodeLinkInSubject, "konuda {{campaign_url}} kullanılamaz; bağlantı yalnızca gövdede olabilir"})
		}
		if suffixAfterFirstName(text) {
			out = append(out, Problem{f, CodeNameSuffix, "{{first_name}} yalnızca hitap olarak kullanılabilir; hemen ardından ek, kesme işareti ya da harf gelemez (\"{{first_name}},\" gibi yazın)"})
		}
	}
	return out
}

func placeholdersWellFormed(text string) bool {
	for text != "" {
		i := strings.IndexAny(text, "{}")
		if i < 0 {
			return true
		}
		rest := text[i:]
		switch {
		case strings.HasPrefix(rest, VarFirstName):
			text = rest[len(VarFirstName):]
		case strings.HasPrefix(rest, VarCampaignURL):
			text = rest[len(VarCampaignURL):]
		default:
			return false
		}
	}
	return true
}

// suffixAfterFirstName reports a letter, a combining mark or an apostrophe right after
// {{first_name}}: Turkish suffixes change with the name's vowels, so "{{first_name}}'nin"
// would be wrong for half of the audience. Punctuation and spaces are fine.
func suffixAfterFirstName(text string) bool {
	for {
		i := strings.Index(text, VarFirstName)
		if i < 0 {
			return false
		}
		text = text[i+len(VarFirstName):]
		r, _ := utf8.DecodeRuneInString(text)
		if unicode.IsLetter(r) || unicode.Is(unicode.M, r) || strings.ContainsRune("'’ʼ‘", r) {
			return true
		}
	}
}
