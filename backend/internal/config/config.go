// Package config reads the process configuration from the environment once, at
// startup, and fails fast on anything invalid.
//
// Secrets have no default in code (NFR-SEC-04). For local runs compose supplies every
// value with ${VAR:-default}, so `docker compose up` needs no .env (A-07). Every key
// read here is listed in .env.example (DEL-05).
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Env says where the process runs.
type Env string

// The environments the code knows.
const (
	EnvLocal      Env = "local"      // docker compose on a developer machine or CI runner
	EnvTest       Env = "test"       // the make test containers
	EnvProduction Env = "production" // anything real
)

// LLMProvider selects the LLM adapter.
type LLMProvider string

// The LLM providers. mock is the default, so nothing is spent by accident (A-06).
const (
	LLMMock      LLMProvider = "mock"
	LLMAnthropic LLMProvider = "anthropic"
)

// LocalDevDatabasePassword is the database password that compose uses when none is
// given (D-12). It is not a secret: the database is only reachable on the compose
// network. Outside local and test it is refused, so a real deployment cannot start
// with it.
//
//nolint:gosec // G101: a published local-only default, held here so it can be refused.
const LocalDevDatabasePassword = "scc-local-dev-only"

// Lookup reads one environment variable. Production code passes os.LookupEnv.
type Lookup func(key string) (string, bool)

// Config is the validated configuration shared by every process.
type Config struct {
	AppEnv   Env
	LogLevel slog.Level

	// Listen addresses (A-31). Each process uses its own.
	APIAddr          string
	WorkerAddr       string
	MockProviderAddr string

	Postgres Postgres

	LLMProvider     LLMProvider
	AnthropicAPIKey Secret
}

// Postgres holds the database connection settings.
type Postgres struct {
	Host     string
	Port     int
	Database string
	User     string
	Password Secret
	SSLMode  string

	// ConnectTimeout bounds a new connection; StatementTimeout is set on every session,
	// so no query runs unbounded (NFR-REL-01).
	ConnectTimeout   time.Duration
	StatementTimeout time.Duration
	MaxConns         int
}

// Load reads and validates the configuration. It reads every key even after an error,
// and reports all problems at once. Error messages name keys, never secret values.
func Load(lookup Lookup) (Config, error) {
	r := &reader{lookup: lookup}
	cfg := Config{
		AppEnv:           Env(r.oneOf("APP_ENV", "", string(EnvLocal), string(EnvTest), string(EnvProduction))),
		LogLevel:         r.logLevel("LOG_LEVEL", slog.LevelInfo),
		APIAddr:          r.addr("API_HTTP_ADDR", ":8081"),
		WorkerAddr:       r.addr("WORKER_HTTP_ADDR", ":8082"),
		MockProviderAddr: r.addr("MOCK_PROVIDER_HTTP_ADDR", ":8090"),
		Postgres: Postgres{
			Host:             r.str("POSTGRES_HOST", "db"),
			Port:             r.intIn("POSTGRES_PORT", 5432, 1, 65535),
			Database:         r.str("POSTGRES_DB", "scc"),
			User:             r.str("POSTGRES_USER", "scc"),
			Password:         r.secret("POSTGRES_PASSWORD", true),
			SSLMode:          r.oneOf("POSTGRES_SSLMODE", "disable", "disable", "require", "verify-ca", "verify-full"),
			ConnectTimeout:   r.durationIn("POSTGRES_CONNECT_TIMEOUT", 5*time.Second, time.Second, time.Minute),
			StatementTimeout: r.durationIn("POSTGRES_STATEMENT_TIMEOUT", 10*time.Second, 100*time.Millisecond, 5*time.Minute),
			MaxConns:         r.intIn("POSTGRES_MAX_CONNS", 10, 1, 100),
		},
		LLMProvider:     LLMProvider(r.oneOf("LLM_PROVIDER", string(LLMMock), string(LLMMock), string(LLMAnthropic))),
		AnthropicAPIKey: r.secret("ANTHROPIC_API_KEY", false),
	}

	if cfg.LLMProvider == LLMAnthropic && !cfg.AnthropicAPIKey.IsSet() {
		r.fail("LLM_PROVIDER=anthropic needs ANTHROPIC_API_KEY; leave LLM_PROVIDER unset to use the mock LLM")
	}
	if cfg.AppEnv == EnvProduction && cfg.Postgres.Password.Reveal() == LocalDevDatabasePassword {
		r.fail("POSTGRES_PASSWORD is the local development default, which is refused when APP_ENV=production; set a real password")
	}

	if err := errors.Join(r.errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// MockProvider is the mock provider's configuration. It reads no database or LLM keys,
// so that process never holds a credential it does not use.
type MockProvider struct {
	AppEnv   Env
	LogLevel slog.Level
	Addr     string
}

// LoadMockProvider reads and validates the mock provider's configuration.
func LoadMockProvider(lookup Lookup) (MockProvider, error) {
	r := &reader{lookup: lookup}
	cfg := MockProvider{
		AppEnv:   Env(r.oneOf("APP_ENV", "", string(EnvLocal), string(EnvTest), string(EnvProduction))),
		LogLevel: r.logLevel("LOG_LEVEL", slog.LevelInfo),
		Addr:     r.addr("MOCK_PROVIDER_HTTP_ADDR", ":8090"),
	}
	if err := errors.Join(r.errs...); err != nil {
		return MockProvider{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// LogValue lists the settings for the startup log line. Secrets show as "[redacted]".
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("app_env", string(c.AppEnv)),
		slog.String("log_level", c.LogLevel.String()),
		slog.String("postgres_host", c.Postgres.Host),
		slog.Int("postgres_port", c.Postgres.Port),
		slog.String("postgres_db", c.Postgres.Database),
		slog.String("postgres_sslmode", c.Postgres.SSLMode),
		slog.Any("postgres_password", c.Postgres.Password),
		slog.String("llm_provider", string(c.LLMProvider)),
		slog.Any("anthropic_api_key", c.AnthropicAPIKey),
	)
}

// reader collects every problem instead of stopping at the first.
type reader struct {
	lookup Lookup
	errs   []error
}

func (r *reader) fail(format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf(format, args...))
}

// get returns the trimmed value; an empty value counts as unset.
func (r *reader) get(key string) (string, bool) {
	v, ok := r.lookup(key)
	v = strings.TrimSpace(v)
	return v, ok && v != ""
}

func (r *reader) str(key, def string) string {
	if v, ok := r.get(key); ok {
		return v
	}
	return def
}

// oneOf returns the value if it is allowed. An empty def makes the key required.
func (r *reader) oneOf(key, def string, allowed ...string) string {
	v, ok := r.get(key)
	switch {
	case !ok && def == "":
		r.fail("%s is required (one of %s)", key, strings.Join(allowed, ", "))
		return ""
	case !ok:
		return def
	case !slices.Contains(allowed, v):
		r.fail("%s=%q is not one of %s", key, v, strings.Join(allowed, ", "))
		return ""
	}
	return v
}

func (r *reader) secret(key string, required bool) Secret {
	v, ok := r.get(key)
	if !ok && required {
		r.fail("%s is required and has no default", key)
	}
	return NewSecret(v)
}

func (r *reader) intIn(key string, def, lo, hi int) int {
	v, ok := r.get(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		r.fail("%s=%q must be an integer from %d to %d", key, v, lo, hi)
		return def
	}
	return n
}

func (r *reader) durationIn(key string, def, lo, hi time.Duration) time.Duration {
	v, ok := r.get(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < lo || d > hi {
		r.fail("%s=%q must be a duration from %s to %s", key, v, lo, hi)
		return def
	}
	return d
}

func (r *reader) addr(key, def string) string {
	v := r.str(key, def)
	if _, port, err := net.SplitHostPort(v); err != nil || port == "" {
		r.fail("%s=%q must be host:port or :port", key, v)
	}
	return v
}

func (r *reader) logLevel(key string, def slog.Level) slog.Level {
	v, ok := r.get(key)
	if !ok {
		return def
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(v)); err != nil {
		r.fail("%s=%q must be debug, info, warn or error", key, v)
		return def
	}
	return l
}
