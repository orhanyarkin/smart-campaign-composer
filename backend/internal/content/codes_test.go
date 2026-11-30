package content

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// Covers: FR-CNT-09
func TestProblemCodes_MatchTheListTheWebAppWordsForTheMarketer(t *testing.T) {
	raw, err := os.ReadFile("../../../web/src/testdata/problem_codes.json")
	if err != nil {
		t.Fatal(err)
	}
	var shared struct {
		Codes []string `json:"codes"`
	}
	if err := json.Unmarshal(raw, &shared); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(shared.Codes, Codes) {
		t.Errorf("web/src/testdata/problem_codes.json lists %v; content.Codes is %v", shared.Codes, Codes)
	}
}

// Every check names its problem with a known code (D-21): the screen shows a sentence for
// the code and never the repair note, so a problem without one would reach the marketer
// as a bare general sentence. Each case breaks one rule of good().
//
// Covers: FR-CNT-09
func TestProblems_EveryCheckCarriesAKnownCode(t *testing.T) {
	sms := func(body string) Content { c := good(); c.SMS.Body = body; return c }
	subject := func(s string) Content { c := good(); c.Email.Subject = s; return c }
	body := func(s string) Content { c := good(); c.Email.Body = s; return c }
	cases := map[string]Content{
		CodeEmpty:               sms(""),
		CodeMultilineSubject:    subject("Merhaba\n{{first_name}}"),
		CodeControlCharacter:    sms("{{first_name}}, %30 indirim" + string(rune(0x200B)) + " {{campaign_url}}"),
		CodePlaceholder:         sms("{{name}}, %30 indirim {{campaign_url}}"),
		CodeLinkInSubject:       subject("%30 indirim {{campaign_url}}"),
		CodeNameSuffix:          sms("{{first_name}}'cim, %30 indirim {{campaign_url}}"),
		CodeRawLink:             sms("{{first_name}}, %30 indirim: ornek.com {{campaign_url}}"),
		CodeOtherDigit:          sms("{{first_name}}, %" + string(rune(0x0663)) + "0 indirim {{campaign_url}}"),
		CodePercentNotInBrief:   sms("{{first_name}}, %45 indirim {{campaign_url}}"),
		CodeAmountNotInBrief:    sms("{{first_name}}, 250 TL indirim {{campaign_url}}"),
		CodeDateNotInBrief:      sms("{{first_name}}, %30 indirim 9 Ocak'a kadar {{campaign_url}}"),
		CodeTooLong:             sms("{{first_name}}, %30 indirim " + strings.Repeat("a", 160) + " {{campaign_url}}"),
		CodeSMSCircumflex:       sms("{{first_name}}, %30 indirim hâlâ seni bekliyor {{campaign_url}}"),
		CodeSMSTypographicMark:  sms("{{first_name}}, %30 indirim… {{campaign_url}}"),
		CodeSMSOutsideTables:    sms("{{first_name}}, %30 indirim ₺ {{campaign_url}}"),
		CodeEmailCircumflexWord: body("Merhaba {{first_name}},\n\nİndirim hâlâ sürüyor: %30. {{campaign_url}}"),
	}
	seen := map[string]bool{}
	for want, c := range cases {
		problems := append(Validate(c, check("Ayşe")), CheckCharacters(c, brief).Problems()...)
		if len(problems) == 0 {
			t.Errorf("%s: the case gives no problem", want)
		}
		gave := false
		for _, p := range problems {
			if !slices.Contains(Codes, p.Code) {
				t.Errorf("%s: problem %q has the unknown code %q", want, p.Message, p.Code)
			}
			seen[p.Code] = true
			gave = gave || p.Code == want
		}
		if !gave {
			t.Errorf("%s: the case did not give its code", want)
		}
	}
	// The shape code comes from Decode, not from a check of decoded copy.
	for _, code := range Codes {
		if code != CodeShape && !seen[code] {
			t.Errorf("no case gives the code %q", code)
		}
	}
}
