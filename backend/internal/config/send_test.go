package config

import (
	"strings"
	"testing"
)

// Covers: FR-SND-03
// The sender IDs of real marketing SMS pass: capitals, up to 11, and the rules also allow
// lower case, digits and a space (D-25, A-43).
func TestConfig_AcceptsAnAlphanumericSMSSenderID(t *testing.T) {
	cfg, err := Load(envMap(minimalEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Send.SMSSenderID != DefaultSMSSenderID || len(DefaultSMSSenderID) > 11 {
		t.Fatalf("default sender ID = %q", cfg.Send.SMSSenderID)
	}
	for _, id := range []string{"A", "ABCDEFGHIJK", "Ornek Magaz", "SHOP24", "7 GUN ACIK"} {
		cfg, err := Load(envMap(with(minimalEnv(), "SMS_SENDER_ID", id)))
		if err != nil {
			t.Errorf("SMS_SENDER_ID=%q: %v", id, err)
			continue
		}
		if cfg.Send.SMSSenderID != id {
			t.Errorf("SMS_SENDER_ID=%q read as %q", id, cfg.Send.SMSSenderID)
		}
	}
}

// Covers: FR-SND-03
// SENDER_NAME's default is no sender ID: too long, with Turkish letters (D-25).
func TestConfig_RejectsSMSSenderIDOutsideTheAlphanumericRules(t *testing.T) {
	for _, id := range []string{
		"Örnek Mağaza", // the sender's name: 12 characters, Ö and ğ
		"ABCDEFGHIJKL", // 12
		"İSTANBUL",     // a Turkish capital
		"12345",        // no letter
		"SHOP-24",      // a mark outside the rules
		"SHOP\t24",
	} {
		_, err := Load(envMap(with(minimalEnv(), "SMS_SENDER_ID", id)))
		if err == nil || !strings.Contains(err.Error(), "SMS_SENDER_ID") {
			t.Errorf("SMS_SENDER_ID=%q: err = %v, want a startup error naming the key", id, err)
		}
	}
}

// Covers: FR-SND-03
func TestConfig_RejectsEmailFromAddressThatIsNotOnePlainAddress(t *testing.T) {
	for _, v := range []string{"bilgi", "Örnek <bilgi@shop.example.com>", "a@b.com, c@d.com"} {
		_, err := Load(envMap(with(minimalEnv(), "EMAIL_FROM_ADDRESS", v)))
		if err == nil || !strings.Contains(err.Error(), "EMAIL_FROM_ADDRESS") {
			t.Errorf("EMAIL_FROM_ADDRESS=%q: err = %v", v, err)
		}
	}
}

// Covers: FR-MCK-01
// The failure profile comes from the environment, with the defaults of A-21, and a
// profile that cannot work stops the mock at startup.
func TestConfig_MockProfileHasTheA21DefaultsAndRejectsRatesOverOne(t *testing.T) {
	cfg, err := LoadMockProvider(envMap(minimalEnv()))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Profile
	if p.Rate5xx != 0.05 || p.Rate429 != 0.01 || p.RetryAfter.Seconds() != 1 || p.RateDrop != 0.01 || p.Rate400 != 0.01 ||
		p.RateSlow != 0.02 || p.RatePerChannel != 100 || p.Burst != 10 || p.ControlEnabled {
		t.Fatalf("defaults = %+v, want A-21's", p)
	}
	for _, kv := range [][]string{
		{"MOCK_RATE_5XX", "0.7", "MOCK_RATE_429", "0.4"},
		{"MOCK_RATE_429", "1.5"},
		{"MOCK_LATENCY_MIN", "2s", "MOCK_LATENCY_MAX", "1s"},
		{"APP_ENV", "production", "MOCK_CONTROL_ENABLED", "true"},
		{"MOCK_RETRY_AFTER", "1500ms"},
	} {
		if _, err := LoadMockProvider(envMap(with(minimalEnv(), kv...))); err == nil {
			t.Errorf("%v: no startup error", kv)
		}
	}
}
