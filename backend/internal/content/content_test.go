package content

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// settings are the defaults of the configuration (A-13, A-39).
func settings() Settings {
	return Settings{
		Footer: Footer{
			SMS:    "RET:ORNEK->0000 MERSIS:0000000000000000",
			Email:  "Örnek Gönderici (örnek veri) · MERSİS 0000000000000000",
			Sender: "Örnek Mağaza",
		},
		PublicBaseURL:   "http://localhost:8080",
		CampaignBaseURL: "https://shop.example.com",
	}
}

const brief = "İstanbul'da son 30 günde sepete ürün ekleyip almayanlara %30 indirim, 5 Aralık'a kadar, 100 TL üzeri siparişlerde. SMS ve e-posta."

func check(longestName string) Check {
	return Check{Brief: ExtractFacts(brief), Render: NewRenderContext(settings(), longestName)}
}

func good() Content {
	return Content{
		SMS: SMS{Body: "{{first_name}}, sepetindekiler seni bekliyor: %30 indirim 5 Aralık'a kadar! {{campaign_url}}"},
		Email: Email{
			Subject: "{{first_name}}, sepetinde %30 indirim var",
			Body:    "Merhaba {{first_name}},\n\nSepetine eklediğin ürünlerde 100 TL üzeri siparişlerde %30 indirim seni bekliyor.\nKampanya 5 Aralık'a kadar sürüyor: {{campaign_url}}",
		},
	}
}

func problemsOf(t *testing.T, c Content, chk Check) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, p := range Validate(c, chk) {
		out[p.Field] = append(out[p.Field], p.Message)
	}
	return out
}

func mustProblem(t *testing.T, c Content, chk Check, field, contains string) {
	t.Helper()
	got := problemsOf(t, c, chk)
	for _, m := range got[field] {
		if strings.Contains(m, contains) {
			return
		}
	}
	t.Fatalf("no problem on %s containing %q; got %v", field, contains, got)
}

// Covers: FR-CNT-01
func TestContentDecode_RejectsUnknownField(t *testing.T) {
	for _, raw := range []string{
		`{"sms":{"body":"a"},"email":{"subject":"b","body":"c"},"audience":"all"}`,
		`{"sms":{"body":"a","to":"all"},"email":{"subject":"b","body":"c"}}`,
	} {
		if _, err := Decode([]byte(raw)); !errors.Is(err, ErrShape) {
			t.Errorf("%s: err %v", raw, err)
		}
	}
}

// Covers: FR-CNT-01
// encoding/json would keep the last of two keys and match a key in any case, so the
// streamed text and the decoded text could differ.
func TestContentDecode_RejectsDuplicateMissingOrRecasedKey(t *testing.T) {
	for _, raw := range []string{
		`{"sms":{"body":"a","body":"b"},"email":{"subject":"b","body":"c"}}`,
		`{"sms":{"body":"a"},"email":{"subject":"b"}}`,
		`{"SMS":{"body":"a"},"email":{"subject":"b","body":"c"}}`,
		`{"sms":{"body":1},"email":{"subject":"b","body":"c"}}`,
		`{"sms":{"body":"a"},"email":{"subject":"b","body":"c"}} {}`,
	} {
		if _, err := Decode([]byte(raw)); !errors.Is(err, ErrShape) {
			t.Errorf("%s: err %v", raw, err)
		}
	}
	c, err := Decode([]byte(`{"email":{"body":"c","subject":"b"},"sms":{"body":"a"}}`))
	if err != nil || c.SMS.Body != "a" || c.Email.Subject != "b" || c.Email.Body != "c" {
		t.Fatalf("keys in another order: %+v, %v", c, err)
	}
}

// Covers: FR-CNT-01
func TestContentValidate_RejectsEmptyField(t *testing.T) {
	c := good()
	c.Email.Subject = "  \n "
	mustProblem(t, c, check(""), FieldEmailSubject, "boş olamaz")
	c = good()
	c.SMS.Body = ""
	mustProblem(t, c, check(""), FieldSMSBody, "boş olamaz")
}

// Covers: FR-CNT-01
func TestContentValidate_RejectsMultilineSubject(t *testing.T) {
	for _, sep := range []string{"\n", "\r", string(rune(0x2028)), string(rune(0x2029))} {
		c := good()
		c.Email.Subject = "Sepetinde" + sep + "%30 indirim"
		if got := problemsOf(t, c, check(""))[FieldEmailSubject]; len(got) == 0 {
			t.Errorf("%q in the subject passed", sep)
		}
	}
	c := good()
	c.Email.Subject = "Sepetinde\n%30 indirim"
	mustProblem(t, c, check(""), FieldEmailSubject, "tek satır")
}

// Covers: FR-CNT-01
func TestContentValidate_RejectsControlCharacters(t *testing.T) {
	bad := []string{"\t", "\r", "\x00", "\u0085"}
	// The bidirectional controls, the invisible format characters (zero-width space, word
	// joiner, byte order mark, soft hyphen) and the line and paragraph separators.
	for _, r := range []rune{0x061C, 0x200E, 0x200F, 0x202A, 0x202E, 0x2066, 0x2069, 0x200B, 0x2060, 0xFEFF, 0x00AD, 0x2028, 0x2029} {
		bad = append(bad, string(r))
	}
	for _, b := range bad {
		c := good()
		c.Email.Body = "Merhaba" + b + "dünya"
		mustProblem(t, c, check(""), FieldEmailBody, "görünmez biçim karakteri")
	}
	// A zero-width space cannot hide a suffix after the name or a link from the checks.
	c := good()
	c.SMS.Body = "{{first_name}}" + string(rune(0x200B)) + "'nin sepeti: %30 indirim {{campaign_url}}"
	mustProblem(t, c, check(""), FieldSMSBody, "görünmez biçim karakteri")
	// A no-break space is a space, not a control character.
	c = good()
	c.Email.Body = "Merhaba" + string(rune(0x00A0)) + "dünya, %30 indirim seni bekliyor."
	if got := problemsOf(t, c, check("")); len(got) != 0 {
		t.Fatalf("a no-break space: %v", got)
	}
}

// The pieces of emoji sequences, written as code points: an editor shows the joiner and
// the selectors as nothing.
var (
	zwj, zwnj        = string(rune(0x200D)), string(rune(0x200C))
	vs15, vs16       = string(rune(0xFE0E)), string(rune(0xFE0F))
	tone, keycapMark = string(rune(0x1F3FD)), string(rune(0x20E3))
	heart            = string(rune(0x2764))
	man, woman       = string(rune(0x1F468)), string(rune(0x1F469))
)

// Covers: FR-CNT-01
// A marketer may type emoji (the user's decision 5A, 2026-11-30): a family joined by
// zero-width joiners, a heart with its selector, a flag sequence, skin tones, keycaps.
func TestContentValidate_AcceptsJoinerAndSelectorsInsideEmojiSequences(t *testing.T) {
	girl, fire, flag, rainbow := string(rune(0x1F467)), string(rune(0x1F525)), string(rune(0x1F3F3)), string(rune(0x1F308))
	thumbs, laptop := string(rune(0x1F44D)), string(rune(0x1F4BB))
	for _, emoji := range []string{
		man + zwj + woman + zwj + girl,
		heart + vs16,
		heart + vs15,
		heart + vs16 + zwj + fire,
		flag + vs16 + zwj + rainbow,
		thumbs + tone,
		man + tone + zwj + laptop,
		"1" + vs16 + keycapMark,
		"#" + keycapMark,
		// Emoji outside the "Symbol, other" category, as a phone keyboard sends them.
		string(rune(0x203C)) + vs16,
		string(rune(0x2194)) + vs16,
		string(rune(0x2139)) + vs16,
		string(rune(0x3030)) + vs16,
		string(rune(0x1F642)) + zwj + string(rune(0x2194)) + vs16,
	} {
		c := good()
		c.SMS.Body = "{{first_name}}, %30 indirim " + emoji + " {{campaign_url}}"
		c.Email.Body = "Merhaba {{first_name}} " + emoji + "\n\n%30 indirim seni bekliyor: {{campaign_url}}"
		if got := problemsOf(t, c, check("")); len(got) != 0 {
			t.Errorf("%+q: %v", emoji, got)
		}
	}
}

// Covers: FR-CNT-01
// Outside an emoji sequence the joiner and the selectors are invisible characters that
// could hide a suffix after the name, a link or a number, so each is refused there. The
// zero-width non-joiner is refused everywhere.
func TestContentValidate_RejectsJoinerOrSelectorOutsideEmojiSequences(t *testing.T) {
	for _, body := range []string{
		"{{first_name}}" + zwj + "'nin sepeti",
		"evil" + zwj + ".com",
		"%3" + zwj + "0",
		heart + zwj + " indirim",
		"indirim " + zwj + heart,
		heart + zwj,
		"indirim" + vs16,
		"{{first_name}}" + vs15,
		"Ayşe" + tone,
		"a" + keycapMark,
		heart + zwnj + heart,
	} {
		c := good()
		c.Email.Body = "Merhaba, " + body + " %30 indirim: {{campaign_url}}"
		mustProblem(t, c, check(""), FieldEmailBody, "görünmez biçim karakteri")
	}
}

// Covers: FR-CNT-01, FR-CNT-06
// A combining mark draws nothing of its own between two letters, so it cannot hide a
// domain from the link check; a decomposed Turkish letter in a word is still no link.
func TestContentValidate_RejectsMarksThatSplitALink(t *testing.T) {
	for _, mark := range []rune{0x0301, 0x0327, 0xFE0F, 0x20E3} {
		c := good()
		c.Email.Body = "Detaylar: evil" + string(mark) + ".com %30 indirim"
		mustProblem(t, c, check(""), FieldEmailBody, "bağlantı")
	}
	c := good()
	c.Email.Body = "Kis" + string(rune(0x0327)) + " fırsatı başladı. %30 indirim: {{campaign_url}}"
	if got := problemsOf(t, c, check("")); len(got) != 0 {
		t.Fatalf("a decomposed ş: %v", got)
	}
}

// Covers: FR-CNT-15
// RFC 8058 §3.1: the link in angle brackets, one HTTPS URI and nothing else, and the
// one-click key/value pair exactly.
func TestUnsubscribeHeaders_FollowRFC8058(t *testing.T) {
	got := UnsubscribeHeaders("https://ex.co", "AbCdEfGhIjKlMnOpQrStUv")
	want := map[string]string{
		"List-Unsubscribe":      "<https://ex.co/api/unsubscribe/AbCdEfGhIjKlMnOpQrStUv>",
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
	}
	if len(got) != len(want) {
		t.Fatalf("headers %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
}

// Covers: FR-CNT-01, FR-CNT-02, FR-CNT-06, FR-CNT-07
func TestContentValidate_AcceptsWellFormedContent(t *testing.T) {
	if got := problemsOf(t, good(), check("Ayşe")); len(got) != 0 {
		t.Fatalf("problems: %v", got)
	}
}

// Covers: FR-CNT-02
func TestTemplate_RejectsUnknownVariable(t *testing.T) {
	c := good()
	c.SMS.Body = "{{last_name}} bey, %30 indirim"
	mustProblem(t, c, check(""), FieldSMSBody, "yer tutucu")
}

// Covers: FR-CNT-02
func TestTemplate_RejectsMalformedPlaceholder(t *testing.T) {
	for _, bad := range []string{"{first_name}", "{{ first_name }}", "{{first_name}", "{{FIRST_NAME}}", "{{campaign_url}}}", "fiyat {50}"} {
		c := good()
		c.Email.Body = "Merhaba " + bad + ", %30 indirim"
		mustProblem(t, c, check(""), FieldEmailBody, "yer tutucu")
	}
}

// Covers: FR-CNT-02
func TestTemplate_RejectsCampaignURLInSubject(t *testing.T) {
	c := good()
	c.Email.Subject = "İndirim burada: {{campaign_url}}"
	mustProblem(t, c, check(""), FieldEmailSubject, "konuda {{campaign_url}}")
}

// Covers: FR-CNT-02
func TestTemplate_AcceptsWhitelistedVariables(t *testing.T) {
	c := good()
	c.SMS.Body = "{{first_name}} {{first_name}}! {{campaign_url}} {{campaign_url}}"
	c.Email.Subject = "{{first_name}}"
	if got := problemsOf(t, c, check("")); len(got) != 0 {
		t.Fatalf("problems: %v", got)
	}
}

// Covers: FR-CNT-04
func TestTemplate_RejectsSuffixAfterFirstName(t *testing.T) {
	for _, bad := range []string{"{{first_name}}'nin", "{{first_name}}’e", "{{first_name}}ciğim", "{{first_name}}\xcc\x87"} {
		c := good()
		c.Email.Subject = bad + " sepeti"
		mustProblem(t, c, check(""), FieldEmailSubject, "hitap")
	}
}

// Covers: FR-CNT-04
func TestTemplate_AcceptsPunctuationOrSpaceAfterFirstName(t *testing.T) {
	for _, ok := range []string{"{{first_name}},", "{{first_name}}!", "{{first_name}} ", "{{first_name}}.", "{{first_name}}"} {
		c := good()
		c.Email.Subject = "Merhaba " + ok
		if got := problemsOf(t, c, check("")); len(got) != 0 {
			t.Errorf("%q: %v", ok, got)
		}
	}
}

// Covers: FR-CNT-05
func TestRenderName_TitleCasesWithTurkishRules(t *testing.T) {
	for in, want := range map[string]string{
		"ayşe": "Ayşe", "ışıl": "Işıl", "ismail": "İsmail", "AYŞE NUR": "Ayşe Nur", "IŞIL": "Işıl",
		"  çağrı  ": "Çağrı", "ali\t veli": "Ali Veli",
	} {
		if got := NormalizeName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// Covers: FR-CNT-05
func TestRenderName_LeavesEmptyOrWhitespaceNameEmpty(t *testing.T) {
	for _, in := range []string{"", "   ", "\t\n", "\xc2\xa0"} {
		if got := NormalizeName(in); got != "" {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

// A recipient without a name gets no stand-in name: the form of address goes, with
// what ties it to the sentence (D-23). The screen reads the same vectors.
//
// Covers: FR-CNT-05
func TestRenderName_DropsTheAddressWithoutAName(t *testing.T) {
	raw, err := os.ReadFile("../../../web/src/testdata/name_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Cases []struct {
			Name     string `json:"name"`
			Text     string `json:"text"`
			Nameless string `json:"nameless"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Cases) == 0 {
		t.Fatalf("the vector file: %v, %d cases", err, len(v.Cases))
	}
	for _, c := range v.Cases {
		if got := DropName(c.Text); got != c.Nameless {
			t.Errorf("%s: DropName(%q) = %q, want %q", c.Name, c.Text, got, c.Nameless)
		}
		got := Render(c.Text, "", "L")
		if want := strings.ReplaceAll(c.Nameless, VarCampaignURL, "L"); got != want {
			t.Errorf("%s: Render with no name = %q, want %q", c.Name, got, want)
		}
		// It never adds a rune, even against the shortest name.
		if named := Render(c.Text, "A", "L"); utf8.RuneCountInString(got) > utf8.RuneCountInString(named) {
			t.Errorf("%s: %q is longer than %q", c.Name, got, named)
		}
	}
}

// Covers: FR-CNT-06
func TestContentValidate_RejectsRawURLOrDomain(t *testing.T) {
	for _, bad := range []string{"https://evil.example", "www.firsat", "evil.com", "bit.ly/x", "a@evil.com", "HTTP://X", "kampanya.com.tr", "şirket.net"} {
		c := good()
		c.Email.Body = "Detaylar: " + bad + " %30 indirim"
		mustProblem(t, c, check(""), FieldEmailBody, "bağlantı")
	}
}

// Covers: FR-CNT-06
func TestContentValidate_AcceptsOrdinaryPunctuationAndCampaignURL(t *testing.T) {
	c := good()
	c.Email.Body = "Saat 10.30'da başlıyor! 1.500 adet ürün, A.Ş. güvencesiyle; v2.0 uygulamada... %30 indirim: {{campaign_url}}."
	if got := problemsOf(t, c, check("")); len(got) != 0 {
		t.Fatalf("problems: %v", got)
	}
}

// Covers: FR-CNT-06
func TestCampaignURL_BuiltFromConfigWithUTM(t *testing.T) {
	got := CampaignURL("https://shop.example.com", "Ab3dE9xQ", "email")
	want := "https://shop.example.com/c/Ab3dE9xQ?utm_source=scc&utm_medium=email&utm_campaign=Ab3dE9xQ"
	if got != want || utf8.RuneCountInString(got) != 89 {
		t.Fatalf("got %q (%d runes)", got, utf8.RuneCountInString(got))
	}
}

// Covers: FR-CNT-16
func TestRender_SMSUsesShortLinkEmailUsesFullURL(t *testing.T) {
	links := Links{SMS: ShortLink("http://localhost:8080", "Ab3dE9xQ"), Email: CampaignURL("https://shop.example.com", "Ab3dE9xQ", "email")}
	m := RenderMessage(good(), "Ayşe", links, settings().Footer, UnsubscribeURL("http://localhost:8080", SampleToken))
	if !strings.Contains(m.SMS, "http://localhost:8080/r/Ab3dE9xQ") || strings.Contains(m.SMS, "utm_") {
		t.Fatalf("SMS: %q", m.SMS)
	}
	if !strings.Contains(m.EmailBody, links.Email) || strings.Contains(m.EmailBody, "/r/") {
		t.Fatalf("email: %q", m.EmailBody)
	}
}

// Covers: FR-CNT-07
func TestFacts_RejectsPercentNotInBrief(t *testing.T) {
	c := good()
	c.SMS.Body = "{{first_name}}, %35 indirim! {{campaign_url}}"
	mustProblem(t, c, check(""), FieldSMSBody, "%35")
	// Spacing, invisible characters and other forms of the same signs do not hide a
	// changed number (the email has no rule A to fall back on).
	nbsp, zwsp, fullwidth := string(rune(0x00A0)), string(rune(0x200B)), string(rune(0xFF05))
	for _, form := range []string{"%  35", "%" + nbsp + "35", "35" + nbsp + "%", "%" + zwsp + "35", "yüzde35", "YUZDE 35", fullwidth + "35"} {
		c := good()
		c.Email.Body = "Merhaba {{first_name}}, " + form + " indirim seni bekliyor: {{campaign_url}}"
		mustProblem(t, c, check(""), FieldEmailBody, "%35")
	}
	// Digits the check cannot read (Arabic-Indic, Persian) are refused, not skipped.
	for _, digits := range []string{string([]rune{0x0663, 0x0665}), string([]rune{0x06F3, 0x06F5})} {
		for _, form := range []string{"%" + digits, digits + " TL"} {
			c := good()
			c.Email.Body = "Merhaba {{first_name}}, " + form + " indirim seni bekliyor: {{campaign_url}}"
			mustProblem(t, c, check(""), FieldEmailBody, "0-9 dışında rakam")
		}
	}
}

// Covers: FR-CNT-07
func TestFacts_AcceptsBriefAndCopyFactsAfterNormalisingOnlyForTheComparison(t *testing.T) {
	nbsp := string(rune(0x00A0))
	// A brief pasted with a no-break space and a soft hyphen states the same facts.
	pasted := "İstanbul'da %" + nbsp + "30 indirim, 5" + nbsp + "Aralık'a kadar, 100" + nbsp + nbsp + "TL üzeri." + string(rune(0x00AD))
	chk := Check{Brief: ExtractFacts(pasted), Render: NewRenderContext(settings(), "")}
	c := good()
	c.Email.Body = "Merhaba {{first_name}},\n\n%30 indirim 05.12.26'ya, yani 5 Aralik'a kadar, 100  TL üzeri: {{campaign_url}}"
	before := c
	if got := problemsOf(t, c, chk); len(got) != 0 {
		t.Fatalf("the brief's facts in other spacing and forms: %v", got)
	}
	// The check reads a normalised copy; the copy itself is what gets saved and sent.
	if c != before {
		t.Fatal("checking the facts changed the copy")
	}
}

// Covers: FR-CNT-07
func TestFacts_AcceptsSamePercentInOtherNotation(t *testing.T) {
	for _, form := range []string{"%30", "30%", "% 30", "yüzde 30", "YÜZDE 30", "%30,0"} {
		c := good()
		c.SMS.Body = "{{first_name}}, " + form + " indirim! {{campaign_url}}"
		if got := problemsOf(t, c, check("")); len(got) != 0 {
			t.Errorf("%q: %v", form, got)
		}
	}
}

// Covers: FR-CNT-07
func TestFacts_RejectsAmountNotInBrief(t *testing.T) {
	for _, bad := range []string{"150 TL", "₺150", "100,50 TL", "1.000 TL", "50 lira", "150  TL", "150" + string(rune(0x00A0)) + "TL"} {
		c := good()
		c.Email.Body = "Siparişlerde " + bad + " üzeri %30 indirim"
		mustProblem(t, c, check(""), FieldEmailBody, "tutar")
	}
	c := good()
	c.Email.Body = "₺100 ve 100,00 TL ve 100TL üzeri %30 indirim"
	if got := problemsOf(t, c, check("")); len(got) != 0 {
		t.Fatalf("the brief's 100 TL in other forms: %v", got)
	}
}

// Covers: FR-CNT-07
func TestFacts_RejectsDateNotInBrief(t *testing.T) {
	for _, bad := range []string{"6 Aralık", "5 Kasım", "05.11.2026", "6 ARALIK'a", "6 Aralik", "5 Kasim", "6Aralık", "06.12.26"} {
		c := good()
		c.Email.Body = "%30 indirim " + bad + " tarihine kadar"
		mustProblem(t, c, check(""), FieldEmailBody, "tarih")
	}
	c := good()
	c.Email.Body = "%30 indirim 05.12.2026 tarihine, yani 5 ARALIK'a kadar"
	if got := problemsOf(t, c, check("")); len(got) != 0 {
		t.Fatalf("the brief's 5 Aralık in other forms: %v", got)
	}
}

// smsOf returns an SMS body whose worst-case render is exactly n runes: a name, a
// filler of ş (two bytes each) and the link.
func smsOf(t *testing.T, chk Check, n int) string {
	t.Helper()
	rc := chk.Render
	fixed := utf8.RuneCountInString(rc.LongestName+" "+" "+rc.SMSLink) + utf8.RuneCountInString(rc.SMSFooter)
	if n < fixed {
		t.Fatalf("cannot build %d runes", n)
	}
	return VarFirstName + " " + strings.Repeat("ş", n-fixed) + " " + VarCampaignURL
}

// Covers: FR-CNT-03
func TestSMS_RejectsBodyOver160RunesAfterRender(t *testing.T) {
	chk := check("Ayşe")
	c := good()
	c.SMS.Body = smsOf(t, chk, 161)
	mustProblem(t, c, chk, FieldSMSBody, "161 karakter; sınır 160, 1 karakter kısaltın")
}

// Covers: FR-CNT-03
func TestSMS_AcceptsExactly160RunesAfterRender(t *testing.T) {
	chk := check("Ayşe")
	c := good()
	c.SMS.Body = smsOf(t, chk, 160)
	if got := problemsOf(t, c, chk); len(got) != 0 {
		t.Fatalf("problems: %v", got)
	}
	if n := chk.Render.Lengths(c).SMS; n != 160 {
		t.Fatalf("length %d", n)
	}
}

// Covers: FR-CNT-03
func TestEmailSubject_RejectsOver80RunesAfterRender(t *testing.T) {
	chk := check("Ayşe")
	c := good()
	name := utf8.RuneCountInString(chk.Render.LongestName)
	c.Email.Subject = "{{first_name}} " + strings.Repeat("ğ", 80-name)
	mustProblem(t, c, chk, FieldEmailSubject, "81 karakter; sınır 80")
}

// Covers: FR-CNT-03
func TestLimits_CountRunesNotBytes(t *testing.T) {
	chk := check("Ayşe")
	c := good()
	c.SMS.Body = smsOf(t, chk, 160)
	if len(chk.Render.Render(c).SMS) <= 160 {
		t.Fatal("the fixture must be longer than 160 bytes")
	}
	if got := problemsOf(t, c, chk); len(got) != 0 {
		t.Fatalf("160 runes in more bytes counted as over: %v", got)
	}
}

// Covers: FR-CNT-03
func TestLimits_CountTheLongestNameAndTheNamelessRender(t *testing.T) {
	s := settings()
	long := NewRenderContext(s, "muhammed mustafa kemal")
	if got := long.Names(); len(got) != 2 || got[0] != "Muhammed Mustafa Kemal" || got[1] != "" {
		t.Fatalf("names %q", got)
	}
	if got := NewRenderContext(s, "").Names(); len(got) != 1 || got[0] != "" {
		t.Fatalf("an audience without names: %q", got)
	}
	// The budgets leave room for the longest name, and for none without one.
	short, longer, none := NewRenderContext(s, "ali").SMSBudget(), long.SMSBudget(), NewRenderContext(s, "").SMSBudget()
	if longer.WithLink != short.WithLink-(22-3) || none.WithLink != 160-40-32 {
		t.Fatalf("budgets %+v, %+v and %+v", short, longer, none)
	}

	// The nameless render is shorter, but its capital İ moves a text in the default
	// alphabet to the Turkish table: here it costs one part more than the name's. The
	// screen vectors pin the same case.
	ali := NewRenderContext(s, "ali")
	c := good()
	c.SMS.Body = "{{first_name}}, indirim seni bekliyor! Sepetinde bu hafta %30 indirim var, kargo bedava. Hemen al: {{campaign_url}}"
	if p := CountSMS(ali.Render(c).SMS); p.Parts != 1 || p.Units != 160 {
		t.Fatalf("with the name: %+v, want one part of 160", p)
	}
	if p := ali.SMSParts(c); p.Parts != 2 || p.Encoding != EncodingGSM7Turkish || p.Units != 156 {
		t.Fatalf("worst case %+v, want the nameless render's two parts", p)
	}
	if n := ali.Lengths(c).SMS; n != 160 {
		t.Fatalf("worst-case length %d, want the name's 160", n)
	}
}

// Covers: FR-CNT-03
func TestLimits_CountRealCampaignURLLength(t *testing.T) {
	rc := NewRenderContext(settings(), "")
	if n := utf8.RuneCountInString(rc.SMSLink); n != 32 {
		t.Fatalf("SMS link %q is %d runes", rc.SMSLink, n)
	}
	if n := utf8.RuneCountInString(rc.EmailLink); n != 89 {
		t.Fatalf("email link %q is %d runes", rc.EmailLink, n)
	}
	c := good()
	c.SMS.Body = "a {{campaign_url}}"
	if got, want := rc.Lengths(c).SMS, 2+32+40; got != want {
		t.Fatalf("SMS length %d, want %d", got, want)
	}
	// §4.5: 58 runes with a link and 90 without, for a 30-rune name.
	b := NewRenderContext(settings(), strings.Repeat("a", 30)).SMSBudget()
	if b.WithLink != 58 || b.WithoutLink != 90 {
		t.Fatalf("budget %+v", b)
	}
}

// Covers: FR-CNT-03, FR-CNT-14
func TestLimits_IncludeLegalFooter(t *testing.T) {
	rc := NewRenderContext(settings(), "")
	c := good()
	m := rc.Render(c)
	if !strings.HasSuffix(m.SMS, "\nRET:ORNEK->0000 MERSIS:0000000000000000") {
		t.Fatalf("SMS: %q", m.SMS)
	}
	got := rc.Lengths(c)
	if want := utf8.RuneCountInString(Render(c.SMS.Body, rc.LongestName, rc.SMSLink)) + 40; got.SMS != want {
		t.Fatalf("SMS length %d, want %d with the footer", got.SMS, want)
	}
	if !strings.Contains(m.EmailBody, "MERSİS 0000000000000000\n"+UnsubscribeLead+"http://localhost:8080/api/unsubscribe/"+SampleToken) {
		t.Fatalf("email: %q", m.EmailBody)
	}
}

// Covers: FR-CNT-03, FR-CNT-10
func TestLimits_SinglePartBudgetCountsWorstCaseRenderInUnits(t *testing.T) {
	// The seed's longest name (A-09): 30 runes, but Ş, ç, ç and ş count 2, so 34 units.
	// Footer 40 and link 32 are in the default alphabet: 155 - 34 - 40 - 32 = 49.
	rc := NewRenderContext(settings(), "Şükriye Gülçiçek Ayşegül Özlem")
	b, ok := rc.SinglePartBudget()
	if !ok || b.WithLink != 49 || b.WithoutLink != 81 {
		t.Fatalf("budget %+v, %v; want 49 with the link and 81 without", b, ok)
	}
	if runes := rc.SMSBudget(); runes.WithLink != 58 {
		t.Fatalf("rune budget %+v; the units must be tighter than the runes here", runes)
	}

	// Copy that uses the budget exactly goes out as one part; one unit more does not.
	fill := func(units int) Content {
		c := good()
		c.SMS.Body = "{{first_name}}" + strings.Repeat("a", units) + "{{campaign_url}}"
		return c
	}
	if p := CountSMS(rc.Render(fill(b.WithLink)).SMS); p.Parts != 1 || p.Units != 155 {
		t.Fatalf("copy at the budget: %+v, want one part of 155 units", p)
	}
	if p := CountSMS(rc.Render(fill(b.WithLink + 1)).SMS); p.Parts != 2 {
		t.Fatalf("copy one unit over: %+v, want two parts", p)
	}

	// An audience without names leaves the name's units to the copy.
	if fb, _ := NewRenderContext(settings(), "").SinglePartBudget(); fb.WithLink != 83 {
		t.Fatalf("budget without names %+v, want 83 with the link", fb)
	}
	// A name outside both tables makes every SMS of that recipient UCS-2: no budget.
	if _, ok := NewRenderContext(settings(), "Lâle Gülçiçek Ayşegül").SinglePartBudget(); ok {
		t.Fatal("a name with a circumflex got a single-part budget")
	}
}

// Covers: FR-CNT-14
func TestRender_AppendsLegalFooterToEverySMSAndEmail(t *testing.T) {
	f := settings().Footer
	m := RenderMessage(good(), "Ayşe", Links{SMS: ShortLink("http://localhost:8080", SampleCode), Email: CampaignURL("https://shop.example.com", SampleCode, "email")}, f, "U")
	if !strings.HasSuffix(m.SMS, "\n"+f.SMS) {
		t.Fatalf("SMS: %q", m.SMS)
	}
	if !strings.HasSuffix(m.EmailBody, "\n\n"+f.Email+"\n"+UnsubscribeLead+"U") {
		t.Fatalf("email: %q", m.EmailBody)
	}
	if strings.Contains(m.EmailSubject, f.Email) {
		t.Fatalf("the subject got the footer: %q", m.EmailSubject)
	}
}

// The copy has no closing of its own: the system signs every email with the sender's
// name, after a blank line and above the legal footer, and the limits count it.
//
// Covers: FR-CNT-14
func TestRender_SignsEveryEmailWithTheSenderAboveTheLegalFooter(t *testing.T) {
	f := settings().Footer
	links := Links{SMS: ShortLink("http://localhost:8080", SampleCode), Email: CampaignURL("https://shop.example.com", SampleCode, "email")}
	for _, name := range []string{"Ayşe", ""} {
		m := RenderMessage(good(), name, links, f, "U")
		if want := "\n\nÖrnek Mağaza\n\n" + f.Email + "\n" + UnsubscribeLead + "U"; !strings.HasSuffix(m.EmailBody, want) {
			t.Fatalf("name %q: email %q, want it to end with %q", name, m.EmailBody, want)
		}
		if strings.Contains(m.SMS, f.Sender) || strings.Contains(m.EmailSubject, f.Sender) {
			t.Fatalf("name %q: the SMS or the subject got the signature: %+v", name, m)
		}
	}
	rc := NewRenderContext(settings(), "")
	if !strings.HasPrefix(rc.EmailFooter, "\n\nÖrnek Mağaza\n\n") {
		t.Fatalf("the counted footer %q does not start with the signature", rc.EmailFooter)
	}
	// Without a configured name there is no empty signature line.
	f.Sender = ""
	if got := f.AppendEmail("Metin", "U"); got != "Metin\n\n"+f.Email+"\n"+UnsubscribeLead+"U" {
		t.Fatalf("no sender: %q", got)
	}
}
