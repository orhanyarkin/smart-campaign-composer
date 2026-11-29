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
}

// Covers: FR-CNT-14
func TestConfig_RejectsSMSConfigLeavingUnder60RunesForCopy(t *testing.T) {
	// The defaults leave 70 (§4.5): 160 - 40 footer - 32 link - 18 fallback.
	if _, err := Load(envMap(with(minimalEnv(), "LEGAL_SMS_FOOTER", DefaultSMSFooter+strings.Repeat("ş", 10)))); err != nil {
		t.Fatalf("exactly 60 left: %v", err)
	}
	for _, kv := range [][]string{
		{"LEGAL_SMS_FOOTER", DefaultSMSFooter + strings.Repeat("ş", 11)},
		{"FALLBACK_FIRST_NAME", strings.Repeat("ş", 29)},
		{"PUBLIC_BASE_URL", "https://campaign-links.example.com"},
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

// Covers: FR-CNT-17
func TestConfig_RejectsSMSFooterOutsideSMSTables(t *testing.T) {
	for _, v := range []string{"RET:ÖRNEK->0000 MERSİS:0000000000000000", "Ret için 0000'a yazın, şimdi ğ ı ç"} {
		if _, err := Load(envMap(with(minimalEnv(), "LEGAL_SMS_FOOTER", v))); err != nil {
			t.Errorf("%q fits the tables: %v", v, err)
		}
	}
	for _, v := range []string{"RET:ÖRNEK->0000 MERSİS:0000000000000000 kâr", "RET “ORNEK” 0000", "RET ₺0000"} {
		_, err := Load(envMap(with(minimalEnv(), "LEGAL_SMS_FOOTER", v)))
		if err == nil || !strings.Contains(err.Error(), "LEGAL_SMS_FOOTER has a character outside GSM-7") {
			t.Errorf("%q: err %v", v, err)
		}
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
