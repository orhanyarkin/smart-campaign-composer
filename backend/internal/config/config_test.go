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
	"time"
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
	// The mock provider and the eval read subsets, which must be listed too.
	if _, err := LoadMockProvider(recording); err != nil {
		t.Fatalf(".env.example is not a valid mock provider configuration: %v", err)
	}
	if _, err := LoadEval(recording); err != nil {
		t.Fatalf(".env.example is not a valid eval configuration: %v", err)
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

// Covers: FR-LLM-01, FR-LLM-03
func TestConfig_EachCallUsesItsOwnModelAndEffort(t *testing.T) {
	// The defaults are the ones D-09 records from the eval, and the limits of FR-LLM-03.
	cfg, err := Load(envMap(minimalEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := LLM{
		Audience:     LLMCall{Model: "claude-sonnet-5-5", Effort: "medium", Timeout: 60 * time.Second},
		Content:      LLMCall{Model: "claude-opus-5-5", Effort: "low", Timeout: 120 * time.Second},
		MaxRetries:   2,
		StageTimeout: 180 * time.Second,
	}
	if cfg.LLM != want {
		t.Errorf("default LLM settings = %+v, want %+v", cfg.LLM, want)
	}

	// Each call reads its own keys: changing one leaves the other alone.
	cfg, err = Load(envMap(with(minimalEnv(),
		"LLM_AUDIENCE_MODEL", "claude-haiku-5-5",
		"LLM_AUDIENCE_EFFORT", "low",
		"LLM_AUDIENCE_TIMEOUT", "30s",
		"LLM_CONTENT_MODEL", "claude-sonnet-5-5",
		"LLM_CONTENT_EFFORT", "xhigh",
		"LLM_CONTENT_TIMEOUT", "90s",
		"LLM_MAX_RETRIES", "0",
		"LLM_STAGE_TIMEOUT", "150s",
	)))
	if err != nil {
		t.Fatalf("Load with explicit LLM settings: %v", err)
	}
	want = LLM{
		Audience:     LLMCall{Model: "claude-haiku-5-5", Effort: "low", Timeout: 30 * time.Second},
		Content:      LLMCall{Model: "claude-sonnet-5-5", Effort: "xhigh", Timeout: 90 * time.Second},
		MaxRetries:   0,
		StageTimeout: 150 * time.Second,
	}
	if cfg.LLM != want {
		t.Errorf("explicit LLM settings = %+v, want %+v", cfg.LLM, want)
	}

	cfg, err = Load(envMap(with(minimalEnv(), "LLM_CONTENT_MODEL", "claude-haiku-5-5", "LLM_CONTENT_EFFORT", "max")))
	if err != nil {
		t.Fatalf("Load with only the content call set: %v", err)
	}
	if cfg.LLM.Audience.Model != "claude-sonnet-5-5" || cfg.LLM.Audience.Effort != "medium" {
		t.Errorf("setting the content call changed the audience call: %+v", cfg.LLM.Audience)
	}
}

// Covers: EVAL-03
func TestConfig_DefaultModelsMatchDecisionsRecord(t *testing.T) {
	// D-09's table records each call's model and effort as the eval chose them. The
	// config defaults, .env.example and the compose defaults must say the same.
	rows := decisionsModelTable(t)
	cfg, err := Load(envMap(minimalEnv()))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	example := readEnvExample(t)
	compose, err := os.ReadFile("../../../compose.yaml")
	if err != nil {
		t.Fatalf("reading compose.yaml: %v", err)
	}
	calls := map[string]LLMCall{"audience": cfg.LLM.Audience, "content": cfg.LLM.Content}
	for name, call := range calls {
		row, ok := rows[name]
		if !ok {
			t.Errorf("D-09's table has no %s row", name)
			continue
		}
		if row.status != "accepted" {
			t.Errorf("D-09's %s row has status %q, want accepted", name, row.status)
		}
		if call.Model != row.model || call.Effort != row.effort {
			t.Errorf("the %s call defaults to %s at %s; D-09 records %s at %s", name, call.Model, call.Effort, row.model, row.effort)
		}
		for key, value := range map[string]string{row.modelEnv: row.model, row.effortEnv: row.effort} {
			if example[key] != value {
				t.Errorf(".env.example sets %s=%q; D-09 records %q", key, example[key], value)
			}
			if line := fmt.Sprintf("%s: ${%s:-%s}", key, key, value); !strings.Contains(string(compose), line) {
				t.Errorf("compose.yaml lacks %q", line)
			}
		}
	}
	if len(rows) != len(calls) {
		t.Errorf("D-09's table has %d rows, want one per call (%d)", len(rows), len(calls))
	}
}

type modelRow struct{ modelEnv, model, effortEnv, effort, status string }

// decisionsModelTable reads the table of D-09 in DECISIONS.md: | Call | Model env |
// Model | Effort env | Effort | Status |, one row per call.
func decisionsModelTable(t *testing.T) map[string]modelRow {
	t.Helper()
	data, err := os.ReadFile("../../../DECISIONS.md")
	if err != nil {
		t.Fatalf("reading DECISIONS.md: %v", err)
	}
	_, entry, ok := strings.Cut(string(data), "\n## D-09 ")
	if !ok {
		t.Fatal("DECISIONS.md has no D-09 entry")
	}
	entry, _, _ = strings.Cut(entry, "\n## ")
	rows := map[string]modelRow{}
	for line := range strings.SplitSeq(entry, "\n") {
		cells := strings.Split(strings.TrimSpace(line), "|")
		if len(cells) != 8 || cells[0] != "" || cells[7] != "" {
			continue
		}
		for i := range cells {
			cells[i] = strings.Trim(strings.TrimSpace(cells[i]), "`")
		}
		if cells[1] != "audience" && cells[1] != "content" {
			continue
		}
		if _, dup := rows[cells[1]]; dup {
			t.Fatalf("D-09's table lists %s twice", cells[1])
		}
		rows[cells[1]] = modelRow{modelEnv: cells[2], model: cells[3], effortEnv: cells[4], effort: cells[5], status: cells[6]}
	}
	return rows
}

// Covers: FR-LLM-01, FR-LLM-03
func TestConfig_RejectsUnsupportedModelOrEffort(t *testing.T) {
	cases := map[string][]string{
		"unknown model":                 {"LLM_AUDIENCE_MODEL", "gpt-5"},
		"date-suffixed model id":        {"LLM_CONTENT_MODEL", "claude-opus-5-5-20260401"},
		"retired model":                 {"LLM_CONTENT_MODEL", "claude-opus-4-1"},
		"model id in another case":      {"LLM_AUDIENCE_MODEL", "Claude-Opus-5-5"},
		"unknown effort":                {"LLM_AUDIENCE_EFFORT", "ultra"},
		"thinking mode as effort":       {"LLM_CONTENT_EFFORT", "adaptive"},
		"effort in another case":        {"LLM_CONTENT_EFFORT", "High"},
		"retries below zero":            {"LLM_MAX_RETRIES", "-1"},
		"retries above the cap":         {"LLM_MAX_RETRIES", "6"},
		"attempt timeout is not a time": {"LLM_AUDIENCE_TIMEOUT", "forever"},
		"zero attempt timeout":          {"LLM_CONTENT_TIMEOUT", "0s"},
		"zero stage timeout":            {"LLM_STAGE_TIMEOUT", "0s"},
		"attempt timeout above 10 min":  {"LLM_AUDIENCE_TIMEOUT", "10m1s"},
		"content timeout above 10 min":  {"LLM_CONTENT_TIMEOUT", "11m"},
		"stage timeout above 30 min":    {"LLM_STAGE_TIMEOUT", "31m"},
		"display zone that is no zone":  {"DISPLAY_TZ", "Mars/Olympus"},
		"display zone Local":            {"DISPLAY_TZ", "Local"},
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(envMap(with(minimalEnv(), kv...)))
			if err == nil {
				t.Fatalf("Load accepted %s=%q", kv[0], kv[1])
			}
			if !strings.Contains(err.Error(), kv[0]) {
				t.Errorf("error does not name %s: %v", kv[0], err)
			}
		})
	}

	// Every supported model accepts every effort level of the effort page.
	for _, model := range SupportedModels() {
		for _, effort := range allEfforts {
			env := with(minimalEnv(), "LLM_AUDIENCE_MODEL", model, "LLM_AUDIENCE_EFFORT", effort)
			if _, err := Load(envMap(env)); err != nil {
				t.Errorf("model %s at effort %s was refused: %v", model, effort, err)
			}
		}
	}
	if got, want := strings.Join(SupportedModels(), ","), "claude-haiku-5-5,claude-opus-5-5,claude-opus-5-6,claude-sonnet-5-5,claude-sonnet-5-6"; got != want {
		t.Errorf("SupportedModels() = %s, want %s", got, want)
	}

	// An effort that one model does not support fails even though another model accepts
	// it. Every supported model takes all five levels today, so the table is narrowed
	// for the test.
	narrowed := modelEfforts["claude-haiku-5-5"]
	modelEfforts["claude-haiku-5-5"] = []string{"low", "medium", "high"}
	t.Cleanup(func() { modelEfforts["claude-haiku-5-5"] = narrowed })

	_, err := Load(envMap(with(minimalEnv(), "LLM_CONTENT_MODEL", "claude-haiku-5-5", "LLM_CONTENT_EFFORT", "xhigh")))
	if err == nil {
		t.Fatal("Load accepted an effort the model does not support")
	}
	for _, part := range []string{"LLM_CONTENT_EFFORT", "xhigh", "claude-haiku-5-5"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error does not mention %q: %v", part, err)
		}
	}
	if _, err := Load(envMap(with(minimalEnv(), "LLM_CONTENT_MODEL", "claude-opus-5-5", "LLM_CONTENT_EFFORT", "xhigh"))); err != nil {
		t.Errorf("another model should still accept xhigh: %v", err)
	}

	// Both calls are checked, and every problem is reported at once.
	_, err = Load(envMap(with(minimalEnv(), "LLM_AUDIENCE_MODEL", "gpt-5", "LLM_CONTENT_EFFORT", "ultra")))
	if err == nil || !strings.Contains(err.Error(), "LLM_AUDIENCE_MODEL") || !strings.Contains(err.Error(), "LLM_CONTENT_EFFORT") {
		t.Errorf("want one error naming both bad keys, got %v", err)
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

	if _, err := Load(envMap(with(minimalEnv(), "APP_ENV", "production", "PUBLIC_BASE_URL", "https://kampanya.example.com"))); err != nil {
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
