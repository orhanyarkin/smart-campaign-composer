package content

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"
)

// The fixed lengths of what approval generates (FR-CNT-16, A-40), so a link's length is
// known before it exists.
const (
	// CodeLength is the campaign's base62 code, used in both links.
	CodeLength = 8
	// UnsubscribeTokenLength is the base64url form of a 128-bit token.
	UnsubscribeTokenLength = 22
)

// Placeholders with the real lengths. Previews and worst-case counts use them before
// approval makes the real code and tokens.
var (
	SampleCode  = strings.Repeat("x", CodeLength)
	SampleToken = strings.Repeat("x", UnsubscribeTokenLength)
)

// ShortLink is what {{campaign_url}} renders to in an SMS: our own redirect (FR-CNT-16).
func ShortLink(publicBaseURL, code string) string { return publicBaseURL + "/r/" + code }

// CampaignURL is the campaign's full link with its UTM parameters (A-13). Email uses it
// with medium "email"; the SMS short link redirects to it with medium "sms".
func CampaignURL(campaignBaseURL, code, medium string) string {
	return campaignBaseURL + "/c/" + code + "?utm_source=scc&utm_medium=" + medium + "&utm_campaign=" + code
}

// UnsubscribeURL is the email unsubscribe link (A-40, FR-CNT-15). A GET of it shows a
// page that asks; a POST unsubscribes.
func UnsubscribeURL(publicBaseURL, token string) string {
	return publicBaseURL + "/api/unsubscribe/" + token
}

// The one-click unsubscribe headers of RFC 8058 §3.1 (FR-CNT-15). A mailbox that shows
// its own unsubscribe button POSTs OneClickBody to the link in ListUnsubscribe.
const (
	HeaderListUnsubscribe     = "List-Unsubscribe"
	HeaderListUnsubscribePost = "List-Unsubscribe-Post"
	OneClickBody              = "List-Unsubscribe=One-Click"
)

// UnsubscribeHeaders are the headers an email to the holder of token carries: the link
// in angle brackets, and the one-click marker. Slice 5 puts them in the provider
// payload (FR-SND-03).
func UnsubscribeHeaders(publicBaseURL, token string) map[string]string {
	return map[string]string{
		HeaderListUnsubscribe:     "<" + UnsubscribeURL(publicBaseURL, token) + ">",
		HeaderListUnsubscribePost: OneClickBody,
	}
}

// SampleLinks returns the per-channel links with the sample code.
func SampleLinks(publicBaseURL, campaignBaseURL string) Links {
	return Links{SMS: ShortLink(publicBaseURL, SampleCode), Email: CampaignURL(campaignBaseURL, SampleCode, "email")}
}

var (
	schemeRe = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://`)
	wwwRe    = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])www\.`)
	emailRe  = regexp.MustCompile(`[\p{L}\p{N}._%+-]+@[\p{L}\p{N}-]+(?:\.[\p{L}\p{N}-]+)+`)
	// hostRe finds label.label tokens; the last label decides whether it is a domain.
	hostRe = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{N}-]*(?:\.[\p{L}\p{N}-]+)+`)
)

// checkLinks refuses any link the copy writes itself (FR-CNT-06, A-15): a scheme, a
// "www.", an email address, or a token like "evil.com" or "bit.ly/x" whose last label is
// a top-level domain on the public suffix list. The only link is {{campaign_url}},
// which the backend renders from its own configuration.
func checkLinks(c Content) []Problem {
	var out []Problem
	for _, f := range Fields {
		if hasRawLink(c.Text(f)) {
			out = append(out, Problem{f, CodeRawLink, "bağlantı, alan adı ya da e-posta adresi yazılamaz; bağlantı için yalnızca {{campaign_url}} kullanın (noktadan sonra boşluk bırakın)"})
		}
	}
	return out
}

func hasRawLink(text string) bool {
	text = strings.NewReplacer(VarCampaignURL, " ", VarFirstName, " ").Replace(text)
	// Read past what draws nothing between two letters: a combining mark, a joiner, a
	// selector, a skin tone. "evil" + U+0301 + ".com" is still evil.com to a phone that
	// links it (FR-CNT-01).
	text = strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) || isSkinTone(r) {
			return -1
		}
		return r
	}, text)
	if schemeRe.MatchString(text) || wwwRe.MatchString(text) || emailRe.MatchString(text) {
		return true
	}
	for _, host := range hostRe.FindAllString(text, -1) {
		host = strings.ToLower(host)
		tld := host[strings.LastIndexByte(host, '.')+1:]
		if _, icann := publicsuffix.PublicSuffix(tld); icann {
			return true
		}
	}
	return false
}
