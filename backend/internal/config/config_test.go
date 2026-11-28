package config

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// envMap is a Lookup over a fixed map.
func envMap(m map[string]string) Lookup {
	return func(key string) (string, bool) {
		v, ok := m[key]
		return v, ok
	}
}

// minimalEnv holds the keys that have no default.
func minimalEnv() map[string]string {
	return map[string]string{
		"APP_ENV":           "test",
		"POSTGRES_PASSWORD": "a-password-only-for-this-test",
	}
}

func with(m map[string]string, kv ...string) map[string]string {
	out := maps.Clone(m)
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

// readEnvExample parses KEY=VALUE lines from the repo's .env.example.
func readEnvExample(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile("../../../.env.example")
	if err != nil {
		t.Fatalf("reading .env.example: %v", err)
	}
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf(".env.example line %d is not KEY=VALUE: %q", n, line)
		}
		if _, dup := out[key]; dup {
			t.Fatalf(".env.example lists %s twice", key)
		}
		out[key] = value
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("reading .env.example: %v", err)
	}
	return out
}

// Covers: DEL-05
func TestConfig_EveryKeyIsDocumentedInEnvExample(t *testing.T) {
	example := readEnvExample(t)

	// Record every key Load asks for. Load reads all keys even after an error.
	read := map[string]bool{}
	recording := func(key string) (string, bool) {
		read[key] = true
		return envMap(example)(key)
	}
	if _, err := Load(recording); err != nil {
		t.Fatalf(".env.example is not a valid local configuration: %v", err)
	}
	// The mock provider reads a subset, which must be listed too.
	if _, err := LoadMockProvider(recording); err != nil {
		t.Fatalf(".env.example is not a valid mock provider configuration: %v", err)
	}

	for _, key := range slices.Sorted(maps.Keys(read)) {
		if _, ok := example[key]; !ok {
			t.Errorf("config reads %s, but .env.example does not list it", key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(example)) {
		if !read[key] {
			t.Errorf(".env.example lists %s, but config never reads it", key)
		}
	}
	if v := example["ANTHROPIC_API_KEY"]; v != "" {
		t.Errorf(".env.example must not hold an API key, got a %d-character value", len(v))
	}
	if example["APP_ENV"] != string(EnvLocal) {
		t.Errorf(".env.example APP_ENV = %q, want %q", example["APP_ENV"], EnvLocal)
	}
}

// Covers: NFR-TST-01
func TestTestEnv_RunsWithoutAPIKey(t *testing.T) {
	if v, ok := os.LookupEnv("ANTHROPIC_API_KEY"); ok && v != "" {
		t.Fatal("ANTHROPIC_API_KEY is set in the test environment; tests must run without a key (run them through make test)")
	}
	// Whatever else the environment holds, the LLM settings it gives resolve to the mock.
	lookup := func(key string) (string, bool) {
		if v, ok := minimalEnv()[key]; ok {
			return v, true
		}
		return os.LookupEnv(key)
	}
	cfg, err := Load(lookup)
	if err != nil {
		t.Fatalf("Load with the test environment: %v", err)
	}
	if cfg.LLMProvider != LLMMock {
		t.Fatalf("LLM provider in the test environment = %q, want %q", cfg.LLMProvider, LLMMock)
	}
}

// Covers: FR-LLM-01
func TestConfig_DefaultsToMockLLMWithoutKey(t *testing.T) {
	cfg, err := Load(envMap(minimalEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LLMProvider != LLMMock {
		t.Errorf("LLMProvider = %q, want %q", cfg.LLMProvider, LLMMock)
	}
	if cfg.AnthropicAPIKey.IsSet() {
		t.Error("AnthropicAPIKey is set without ANTHROPIC_API_KEY")
	}

	// A key alone does not switch the provider (A-06).
	cfg, err = Load(envMap(with(minimalEnv(), "ANTHROPIC_API_KEY", "a-key-that-is-never-used")))
	if err != nil {
		t.Fatalf("Load with a key: %v", err)
	}
	if cfg.LLMProvider != LLMMock {
		t.Errorf("with only a key, LLMProvider = %q, want %q", cfg.LLMProvider, LLMMock)
	}
}

// Covers: FR-LLM-01
func TestConfig_AnthropicProviderWithoutKeyFailsFast(t *testing.T) {
	_, err := Load(envMap(with(minimalEnv(), "LLM_PROVIDER", "anthropic")))
	if err == nil {
		t.Fatal("Load accepted LLM_PROVIDER=anthropic without ANTHROPIC_API_KEY")
	}
	if !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
		t.Errorf("error does not name the missing key: %v", err)
	}

	cfg, err := Load(envMap(with(minimalEnv(), "LLM_PROVIDER", "anthropic", "ANTHROPIC_API_KEY", "k")))
	if err != nil || cfg.LLMProvider != LLMAnthropic {
		t.Errorf("with a key: provider %q, err %v; want anthropic and no error", cfg.LLMProvider, err)
	}
}

// Covers: NFR-SEC-04
func TestConfig_RejectsLocalDevDatabasePasswordInProduction(t *testing.T) {
	for _, env := range []Env{EnvLocal, EnvTest} {
		if _, err := Load(envMap(with(minimalEnv(), "APP_ENV", string(env), "POSTGRES_PASSWORD", LocalDevDatabasePassword))); err != nil {
			t.Errorf("APP_ENV=%s refused the local dev password: %v", env, err)
		}
	}

	_, err := Load(envMap(with(minimalEnv(), "APP_ENV", "production", "POSTGRES_PASSWORD", LocalDevDatabasePassword)))
	if err == nil {
		t.Fatal("APP_ENV=production started with the local dev database password")
	}
	if !strings.Contains(err.Error(), "POSTGRES_PASSWORD") {
		t.Errorf("error does not name POSTGRES_PASSWORD: %v", err)
	}
	if strings.Contains(err.Error(), LocalDevDatabasePassword) {
		t.Errorf("error echoes the password: %v", err)
	}

	if _, err := Load(envMap(with(minimalEnv(), "APP_ENV", "production"))); err != nil {
		t.Errorf("APP_ENV=production with a real password failed: %v", err)
	}
}

// Covers: NFR-SEC-04
func TestConfig_SecretsAndAppEnvHaveNoDefault(t *testing.T) {
	_, err := Load(envMap(map[string]string{}))
	if err == nil {
		t.Fatal("Load succeeded with an empty environment")
	}
	for _, key := range []string{"APP_ENV", "POSTGRES_PASSWORD"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error does not name the required key %s: %v", key, err)
		}
	}
	// Blank counts as unset.
	if _, err := Load(envMap(with(minimalEnv(), "POSTGRES_PASSWORD", "   "))); err == nil {
		t.Error("Load accepted a blank POSTGRES_PASSWORD")
	}
}

// Covers: NFR-SEC-04
func TestConfig_RejectsInvalidValuesWithoutEchoingSecrets(t *testing.T) {
	const key = "sk-ant-not-a-real-key-but-never-print-it"
	base := with(minimalEnv(), "ANTHROPIC_API_KEY", key)
	cases := map[string][]string{
		"APP_ENV":                    {"APP_ENV", "staging"},
		"LOG_LEVEL":                  {"LOG_LEVEL", "verbose"},
		"API_HTTP_ADDR":              {"API_HTTP_ADDR", "8081"},
		"POSTGRES_PORT":              {"POSTGRES_PORT", "70000"},
		"POSTGRES_SSLMODE":           {"POSTGRES_SSLMODE", "allow"},
		"POSTGRES_STATEMENT_TIMEOUT": {"POSTGRES_STATEMENT_TIMEOUT", "forever"},
		"POSTGRES_MAX_CONNS":         {"POSTGRES_MAX_CONNS", "0"},
		"LLM_PROVIDER":               {"LLM_PROVIDER", "openai"},
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(envMap(with(base, kv...)))
			if err == nil {
				t.Fatalf("Load accepted %s=%q", kv[0], kv[1])
			}
			if !strings.Contains(err.Error(), kv[0]) {
				t.Errorf("error does not name %s: %v", kv[0], err)
			}
			for _, secret := range []string{key, base["POSTGRES_PASSWORD"]} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error echoes a secret: %v", err)
				}
			}
		})
	}
}

// Covers: NFR-SEC-04
func TestSecret_NeverPrintsItsValue(t *testing.T) {
	const value = "s3cr3t-value"
	s := NewSecret(value)
	if s.Reveal() != value {
		t.Fatalf("Reveal = %q", s.Reveal())
	}

	holder := struct {
		Name string
		Key  Secret
	}{"x", s}
	var printed []string
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		printed = append(printed, fmt.Sprintf(verb, s), fmt.Sprintf(verb, holder))
	}
	printed = append(printed, s.String(), fmt.Sprint(s), fmt.Sprintln(holder))

	js, err := json.Marshal(holder)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	printed = append(printed, string(js))
	text, err := s.MarshalText()
	if err != nil || string(text) != "[redacted]" {
		t.Fatalf("MarshalText = %q, %v; want [redacted]", text, err)
	}
	printed = append(printed, string(text))

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("startup", "secret", s, "holder", holder)
	slog.New(slog.NewTextHandler(&buf, nil)).Info("startup", "secret", s, "holder", holder)
	cfg, err := Load(envMap(with(minimalEnv(), "POSTGRES_PASSWORD", value, "ANTHROPIC_API_KEY", value)))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	logger.Info("config", "config", cfg)
	printed = append(printed, buf.String(), fmt.Sprintf("%+v", cfg))

	for _, out := range printed {
		if strings.Contains(out, value) || strings.Contains(out, fmt.Sprintf("%x", value)) {
			t.Errorf("the secret value leaked: %s", out)
		}
	}
	if !strings.Contains(buf.String(), `"postgres_password":"[redacted]"`) {
		t.Errorf("config log line does not show the redacted password: %s", buf.String())
	}
}
