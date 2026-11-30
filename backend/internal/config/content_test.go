package config

import (
	"strings"
	"testing"
)

// Covers: FR-CNT-14
// A-39: nothing real is sent by accident, so every default reads as an example.
func TestConfig_DefaultFooterValuesAreObviousPlaceholders(t *testing.T) {
	cfg, err := Load(envMap(minimalEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	c := cfg.Content
	if !strings.Contains(c.SMSFooter, "ORNEK") || !strings.Contains(c.SMSFooter, "MERSIS:0000000000000000") {
		t.Errorf("SMS footer %q does not read as a placeholder", c.SMSFooter)
	}
	if !strings.Contains(c.EmailFooter, "örnek veri") || !strings.Contains(c.EmailFooter, "MERSİS 0000000000000000") {
		t.Errorf("email footer %q does not read as a placeholder", c.EmailFooter)
	}
	if c.CampaignBaseURL != "https://shop.example.com" {
		t.Errorf("campaign base URL %q is not an example domain", c.CampaignBaseURL)
	}
	if c.SenderName != "Örnek Mağaza" {
		t.Errorf("sender name %q does not read as a placeholder", c.SenderName)
	}
	// The sender signs every email, above the legal footer (FR-CNT-14).
	if f := c.Settings().Footer; f.Sender != c.SenderName {
		t.Errorf("the footer signs with %q, want %q", f.Sender, c.SenderName)
	}
}

// Covers: FR-CNT-14
func TestConfig_RejectsSMSConfigLeavingUnder60RunesForCopy(t *testing.T) {
	// The defaults leave 88 for the name and the copy (§4.5): 160 - 40 footer - 32 link.
	if _, err := Load(envMap(with(minimalEnv(), "LEGAL_SMS_FOOTER", DefaultSMSFooter+strings.Repeat("ş", 28)))); err != nil {
		t.Fatalf("exactly 60 left: %v", err)
	}
	for _, kv := range [][]string{
		{"LEGAL_SMS_FOOTER", DefaultSMSFooter + strings.Repeat("ş", 29)},
		{"PUBLIC_BASE_URL", "https://campaign-links-for-customers-of-the-shop.example.com"},
	} {
		_, err := Load(envMap(with(minimalEnv(), kv...)))
		if err == nil || !strings.Contains(err.Error(), "leave 59 characters") && !strings.Contains(err.Error(), "at least 60") {
			t.Errorf("%s: err %v", kv[0], err)
		}
	}
}

// Covers: FR-CNT-16
func TestConfig_RejectsInvalidCampaignBaseURL(t *testing.T) {
	for _, v := range []string{
		"shop.example.com", "ftp://shop.example.com", "https://user:pw@shop.example.com", "https://shop.example.com/path",
		"https://shop.example.com?next=x", "https://shop.example.com#x", "https://", "javascript:alert(1)", "https://:443",
	} {
		_, err := Load(envMap(with(minimalEnv(), "CAMPAIGN_BASE_URL", v)))
		if err == nil || !strings.Contains(err.Error(), "CAMPAIGN_BASE_URL") {
			t.Errorf("%q: err %v", v, err)
		}
	}
	cfg, err := Load(envMap(with(minimalEnv(), "CAMPAIGN_BASE_URL", "https://shop.example.com:8443/")))
	if err != nil || cfg.Content.CampaignBaseURL != "https://shop.example.com:8443" {
		t.Fatalf("a host with a port and a trailing slash: %q, %v", cfg.Content.CampaignBaseURL, err)
	}
}

// Covers: FR-CNT-15
// RFC 8058 §3.1 asks for an HTTPS link in the List-Unsubscribe header; local and test
// runs keep http://localhost.
func TestConfig_RejectsPlainHTTPPublicBaseURLInProduction(t *testing.T) {
	prod := with(minimalEnv(), "APP_ENV", "production")
	_, err := Load(envMap(with(prod, "PUBLIC_BASE_URL", "http://kampanya.example.com")))
	if err == nil || !strings.Contains(err.Error(), "PUBLIC_BASE_URL") || !strings.Contains(err.Error(), "RFC 8058") {
		t.Fatalf("plain http in production: %v", err)
	}
	if _, err := Load(envMap(with(prod, "PUBLIC_BASE_URL", "https://kampanya.example.com"))); err != nil {
		t.Errorf("https in production: %v", err)
	}
	for _, env := range []string{"local", "test"} {
		if _, err := Load(envMap(with(minimalEnv(), "APP_ENV", env, "PUBLIC_BASE_URL", "http://localhost:8080"))); err != nil {
			t.Errorf("http in %s: %v", env, err)
		}
	}
}

// Covers: FR-CNT-17
func TestConfig_RejectsSMSFooterOutsideSMSTables(t *testing.T) {
	for _, kv := range [][]string{
		{"LEGAL_SMS_FOOTER", "RET:ÖRNEK->0000 MERSİS:0000000000000000"},
		{"LEGAL_SMS_FOOTER", "Ret için 0000'a yazın, şimdi ğ ı ç"},
	} {
		if _, err := Load(envMap(with(minimalEnv(), kv...))); err != nil {
			t.Errorf("%s=%q fits the tables: %v", kv[0], kv[1], err)
		}
	}
	for _, kv := range [][]string{
		{"LEGAL_SMS_FOOTER", "RET:ÖRNEK->0000 MERSİS:0000000000000000 kâr"},
		{"LEGAL_SMS_FOOTER", "RET “ORNEK” 0000"},
		{"LEGAL_SMS_FOOTER", "RET ₺0000"},
	} {
		_, err := Load(envMap(with(minimalEnv(), kv...)))
		if err == nil || !strings.Contains(err.Error(), kv[0]+" has a character outside GSM-7") {
			t.Errorf("%s=%q: err %v", kv[0], kv[1], err)
		}
	}
	if _, err := Load(envMap(minimalEnv())); err != nil {
		t.Fatalf("the defaults fit the tables: %v", err)
	}
}

// The sender's name signs every email and opens the customer pages: one line of at most
// 60 characters, with no control character and no brace (A-39).
//
// Covers: FR-CNT-14
func TestConfig_RejectsSenderNameThatIsLongOrNotOneLine(t *testing.T) {
	for _, v := range []string{strings.Repeat("a", 61), "Örnek\nMağaza", "Örnek {{first_name}}", "Örnek\tMağaza"} {
		if _, err := Load(envMap(with(minimalEnv(), "SENDER_NAME", v))); err == nil || !strings.Contains(err.Error(), "SENDER_NAME") {
			t.Errorf("%q: err %v", v, err)
		}
	}
	cfg, err := Load(envMap(with(minimalEnv(), "SENDER_NAME", strings.Repeat("ş", 60))))
	if err != nil || cfg.Content.SenderName != strings.Repeat("ş", 60) {
		t.Fatalf("60 characters: %q, %v", cfg.Content.SenderName, err)
	}
}

// Covers: FR-CNT-14
func TestConfig_RejectsFooterWithControlCharactersOrBraces(t *testing.T) {
	for _, v := range []string{"RET\nMERSIS", "RET {{first_name}}", "RET\tX"} {
		if _, err := Load(envMap(with(minimalEnv(), "LEGAL_SMS_FOOTER", v))); err == nil || !strings.Contains(err.Error(), "LEGAL_SMS_FOOTER") {
			t.Errorf("%q: err %v", v, err)
		}
	}
}
