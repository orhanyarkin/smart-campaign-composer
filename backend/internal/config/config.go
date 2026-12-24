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
	"maps"
	"net"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	// The zone database is built into the binary, so DISPLAY_TZ works in an image
	// without tzdata.
	_ "time/tzdata"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/content"
	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/mockprovider"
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
	LLM             LLM

	// DisplayZone formats times for the marketer (FR-AUD-08). It never changes what is
	// counted: windows are computed in UTC.
	DisplayZone *time.Location

	Content Content
	Send    Send
}

// Send holds what the worker needs to send (FR-SND, A-19, A-20, A-43, A-44).
type Send struct {
	// SMSSenderID is the alphanumeric sender ID every SMS names (D-25).
	SMSSenderID string
	// EmailFromAddress is the address every email is from, with SenderName as its
	// display name (A-43).
	EmailFromAddress string
	// RatePerChannel caps the messages a second of each channel (CASE, FR-SND-02).
	RatePerChannel int
	// ProviderURL is the provider's base URL, and ProviderTimeout bounds every call
	// (A-19, NFR-REL-01).
	ProviderURL     string
	ProviderTimeout time.Duration
}

// DefaultSMSSenderID is an obvious placeholder, in capitals like the sender IDs of real
// marketing SMS (A-43, D-25).
const DefaultSMSSenderID = "ORNEKMAGAZA"

// Content holds what the backend adds to every message and the links it builds
// (FR-CNT-05, FR-CNT-14, FR-CNT-16, A-13, A-39, A-40).
type Content struct {
	// The legal footers. The defaults are obviously fake (A-39).
	SMSFooter   string
	EmailFooter string
	// SenderName is the name customers know the sender by: it signs every email and
	// opens the pages a customer reaches from a link (FR-CNT-14, FR-CNT-15).
	SenderName string
	// PublicBaseURL is where recipients reach this app: the SMS short link and the
	// unsubscribe link. CampaignBaseURL is the shop's site a campaign links to. Both are
	// http(s) with a host only.
	PublicBaseURL   string
	CampaignBaseURL string
}

// The default footers and sender name (A-39): obviously placeholders, so nothing real
// is ever sent by accident. A recipient without a first name gets no stand-in name: the
// message leaves out the form of address (D-23).
const (
	DefaultSMSFooter   = "RET:ORNEK->0000 MERSIS:0000000000000000"
	DefaultEmailFooter = "Örnek Gönderici (örnek veri) · MERSİS 0000000000000000"
	DefaultSenderName  = "Örnek Mağaza"
)

// Settings returns the content settings in the form the content checks use.
func (c Content) Settings() content.Settings {
	return content.Settings{
		Footer:          content.Footer{SMS: c.SMSFooter, Email: c.EmailFooter, Sender: c.SenderName},
		PublicBaseURL:   c.PublicBaseURL,
		CampaignBaseURL: c.CampaignBaseURL,
	}
}

// LLM holds the model, effort and time limits of the two LLM calls (FR-LLM-01,
// FR-LLM-03, D-09, D-11).
type LLM struct {
	Audience LLMCall
	Content  LLMCall

	// MaxRetries is the SDK's retry count inside one attempt. One stage makes at most
	// 3 × (1 + MaxRetries) HTTP requests (FR-LLM-01).
	MaxRetries int
	// StageTimeout caps the total time of one stage across all repair attempts.
	StageTimeout time.Duration
}

// LLMCall is the setting of one LLM call.
type LLMCall struct {
	// Model is one of SupportedModels, and Effort one the model supports.
	Model  string
	Effort string
	// Timeout is the deadline of one attempt, including its SDK retries.
	Timeout time.Duration
}

// The effort levels (output_config.effort). The Claude effort page lists all five for
// every model in SupportedModels, so today an effort is unsupported only when it is not
// one of these (checked 2026-11-29, the 5.6 models 2026-12-24).
// https://platform.claude.com/docs/en/build-with-claude/effort
var allEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// modelEfforts maps each supported model id to the effort levels it accepts. The
// candidates are the models of D-09; the ids are exact, with no date suffix.
var modelEfforts = map[string][]string{
	"claude-opus-5-6":   allEfforts,
	"claude-sonnet-5-6": allEfforts,
	"claude-opus-5-5":   allEfforts,
	"claude-sonnet-5-5": allEfforts,
	"claude-haiku-5-5":  allEfforts,
}

// SupportedModels lists the model ids that LLM_AUDIENCE_MODEL and LLM_CONTENT_MODEL
// accept, sorted.
func SupportedModels() []string { return slices.Sorted(maps.Keys(modelEfforts)) }

// CheckModelEffort reports whether model is supported and accepts effort, by the same
// table as the startup check in llmCall. Its messages name the model and the effort, not
// an env key, since the eval checks its MODELS and EFFORTS with it.
func CheckModelEffort(model, effort string) error {
	supported, known := modelEfforts[model]
	switch {
	case !known:
		return fmt.Errorf("model %q is not supported (one of %s)", model, strings.Join(SupportedModels(), ", "))
	case !slices.Contains(supported, effort):
		return fmt.Errorf("effort %q is not supported by %s (one of %s)", effort, model, strings.Join(supported, ", "))
	}
	return nil
}

// modelDefaultEffort is the effort each model uses when a request sets none: medium on
// all but Sonnet 5.5, which uses high (the effort page of the Claude docs,
// https://platform.claude.com/docs/en/build-with-claude/effort, SPEC §13, checked
// 2026-11-28, the 5.6 models 2026-12-24). Phase 1 of the eval runs each model at it
// (EVAL-01).
var modelDefaultEffort = map[string]string{
	"claude-opus-5-6":   "medium",
	"claude-sonnet-5-6": "medium",
	"claude-opus-5-5":   "medium",
	"claude-sonnet-5-5": "high",
	"claude-haiku-5-5":  "medium",
}

// DefaultEffort returns the effort a supported model uses by default, or "" for a model
// that is not supported.
func DefaultEffort(model string) string { return modelDefaultEffort[model] }

// The defaults of D-09, one model and effort per call, chosen from the eval (EVAL-03,
// A-41). TestConfig_DefaultModelsMatchDecisionsRecord checks them against the table in
// DECISIONS.md.
const (
	defaultAudienceModel  = "claude-sonnet-5-5"
	defaultAudienceEffort = "medium"
	defaultContentModel   = "claude-opus-5-5"
	defaultContentEffort  = "low"
)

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
		LLM: LLM{
			Audience:     r.llmCall("LLM_AUDIENCE", defaultAudienceModel, defaultAudienceEffort, 60*time.Second),
			Content:      r.llmCall("LLM_CONTENT", defaultContentModel, defaultContentEffort, 120*time.Second),
			MaxRetries:   r.intIn("LLM_MAX_RETRIES", 2, 0, 5),
			StageTimeout: r.durationIn("LLM_STAGE_TIMEOUT", 180*time.Second, time.Second, 30*time.Minute),
		},
		DisplayZone: r.zone("DISPLAY_TZ", "Europe/Istanbul"),
		Content: Content{
			SMSFooter:       r.line("LEGAL_SMS_FOOTER", DefaultSMSFooter, 100),
			EmailFooter:     r.line("LEGAL_EMAIL_FOOTER", DefaultEmailFooter, 300),
			SenderName:      r.line("SENDER_NAME", DefaultSenderName, 60),
			PublicBaseURL:   r.baseURL("PUBLIC_BASE_URL", "http://localhost:8080"),
			CampaignBaseURL: r.baseURL("CAMPAIGN_BASE_URL", "https://shop.example.com"),
		},
		Send: Send{
			SMSSenderID:      r.senderID("SMS_SENDER_ID", DefaultSMSSenderID),
			EmailFromAddress: r.emailAddress("EMAIL_FROM_ADDRESS", "bilgi@shop.example.com"),
			// CASE caps each channel at 100 messages a second.
			RatePerChannel:  r.intIn("SEND_RATE_PER_CHANNEL", 100, 1, 100),
			ProviderURL:     r.baseURL("PROVIDER_URL", "http://mock-provider:8090"),
			ProviderTimeout: r.durationIn("PROVIDER_TIMEOUT", 2*time.Second, 100*time.Millisecond, time.Minute),
		},
	}
	r.checkSMSRoom(cfg.Content)

	if cfg.LLMProvider == LLMAnthropic && !cfg.AnthropicAPIKey.IsSet() {
		r.fail("LLM_PROVIDER=anthropic needs ANTHROPIC_API_KEY; leave LLM_PROVIDER unset to use the mock LLM")
	}
	if cfg.AppEnv == EnvProduction && cfg.Postgres.Password.Reveal() == LocalDevDatabasePassword {
		r.fail("POSTGRES_PASSWORD is the local development default, which is refused when APP_ENV=production; set a real password")
	}
	// Every email names the unsubscribe link in its List-Unsubscribe header, and RFC 8058
	// §3.1 asks for one HTTPS URI there (FR-CNT-15).
	if cfg.AppEnv == EnvProduction && !strings.HasPrefix(cfg.Content.PublicBaseURL, "https://") {
		r.fail("PUBLIC_BASE_URL=%q must be https when APP_ENV=production: the one-click unsubscribe header needs an HTTPS link (RFC 8058)", cfg.Content.PublicBaseURL)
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
	// Profile is its behaviour: the failures, delays and 429s it answers with now and
	// then, and its own rate limit (FR-MCK-01, FR-MCK-02, A-21).
	Profile mockprovider.Profile
}

// LoadMockProvider reads and validates the mock provider's configuration.
func LoadMockProvider(lookup Lookup) (MockProvider, error) {
	r := &reader{lookup: lookup}
	cfg := MockProvider{
		AppEnv:   Env(r.oneOf("APP_ENV", "", string(EnvLocal), string(EnvTest), string(EnvProduction))),
		LogLevel: r.logLevel("LOG_LEVEL", slog.LevelInfo),
		Addr:     r.addr("MOCK_PROVIDER_HTTP_ADDR", ":8090"),
		// The defaults of A-21: failures, delays and 429s now and then.
		Profile: mockprovider.Profile{
			Seed:           int64(r.intIn("MOCK_SEED", 1, 0, 1<<31-1)),
			Rate5xx:        r.share("MOCK_RATE_5XX", 0.05),
			Rate429:        r.share("MOCK_RATE_429", 0.01),
			RetryAfter:     r.durationIn("MOCK_RETRY_AFTER", time.Second, 0, time.Minute),
			RateDrop:       r.share("MOCK_RATE_DROP", 0.01),
			Rate400:        r.share("MOCK_RATE_400", 0.01),
			LatencyMin:     r.durationIn("MOCK_LATENCY_MIN", 50*time.Millisecond, 0, time.Minute),
			LatencyMax:     r.durationIn("MOCK_LATENCY_MAX", 300*time.Millisecond, 0, time.Minute),
			RateSlow:       r.share("MOCK_RATE_SLOW", 0.02),
			SlowMin:        r.durationIn("MOCK_SLOW_MIN", 2*time.Second, 0, time.Minute),
			SlowMax:        r.durationIn("MOCK_SLOW_MAX", 3*time.Second, 0, time.Minute),
			RatePerChannel: r.intIn("MOCK_RATE_PER_CHANNEL", 100, 1, 10000),
			Burst:          r.intIn("MOCK_BURST", 10, 1, 10000),
			ControlEnabled: r.boolean("MOCK_CONTROL_ENABLED", false),
		},
	}
	if err := cfg.Profile.Check(); err != nil {
		r.fail("the MOCK_* settings: %v", err)
	}
	if cfg.AppEnv == EnvProduction && cfg.Profile.ControlEnabled {
		r.fail("MOCK_CONTROL_ENABLED is refused when APP_ENV=production")
	}
	if err := errors.Join(r.errs...); err != nil {
		return MockProvider{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// Eval is the configuration of `make eval` (EVAL-01): the key, the LLM time limits and
// retries, and the content settings of the worst-case render, as the api reads them. It
// reads no database key, so the eval never holds a credential it does not use. The
// models and efforts it compares are run parameters, not configuration.
type Eval struct {
	AnthropicAPIKey Secret
	// MaxRetries, the timeouts of each call and the stage cap, as the app has them.
	MaxRetries      int
	AudienceTimeout time.Duration
	ContentTimeout  time.Duration
	StageTimeout    time.Duration
	Content         Content
}

// LoadEval reads and validates the eval's configuration. A missing key is not an error
// here: the eval prints its estimate first, then refuses to run without one.
func LoadEval(lookup Lookup) (Eval, error) {
	r := &reader{lookup: lookup}
	cfg := Eval{
		AnthropicAPIKey: r.secret("ANTHROPIC_API_KEY", false),
		MaxRetries:      r.intIn("LLM_MAX_RETRIES", 2, 0, 5),
		AudienceTimeout: r.durationIn("LLM_AUDIENCE_TIMEOUT", 60*time.Second, time.Second, 10*time.Minute),
		ContentTimeout:  r.durationIn("LLM_CONTENT_TIMEOUT", 120*time.Second, time.Second, 10*time.Minute),
		StageTimeout:    r.durationIn("LLM_STAGE_TIMEOUT", 180*time.Second, time.Second, 30*time.Minute),
		Content: Content{
			SMSFooter:       r.line("LEGAL_SMS_FOOTER", DefaultSMSFooter, 100),
			EmailFooter:     r.line("LEGAL_EMAIL_FOOTER", DefaultEmailFooter, 300),
			SenderName:      r.line("SENDER_NAME", DefaultSenderName, 60),
			PublicBaseURL:   r.baseURL("PUBLIC_BASE_URL", "http://localhost:8080"),
			CampaignBaseURL: r.baseURL("CAMPAIGN_BASE_URL", "https://shop.example.com"),
		},
	}
	r.checkSMSRoom(cfg.Content)
	if err := errors.Join(r.errs...); err != nil {
		return Eval{}, fmt.Errorf("invalid configuration: %w", err)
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
		slog.String("display_tz", c.DisplayZone.String()),
		slog.String("llm_audience_model", c.LLM.Audience.Model),
		slog.String("llm_audience_effort", c.LLM.Audience.Effort),
		slog.Duration("llm_audience_timeout", c.LLM.Audience.Timeout),
		slog.String("llm_content_model", c.LLM.Content.Model),
		slog.String("llm_content_effort", c.LLM.Content.Effort),
		slog.Duration("llm_content_timeout", c.LLM.Content.Timeout),
		slog.Int("llm_max_retries", c.LLM.MaxRetries),
		slog.Duration("llm_stage_timeout", c.LLM.StageTimeout),
		slog.String("public_base_url", c.Content.PublicBaseURL),
		slog.String("campaign_base_url", c.Content.CampaignBaseURL),
		slog.String("sms_sender_id", c.Send.SMSSenderID),
		slog.Int("send_rate_per_channel", c.Send.RatePerChannel),
		slog.String("provider_url", c.Send.ProviderURL),
		slog.Duration("provider_timeout", c.Send.ProviderTimeout),
	)
}

// line reads one line of text of at most maxRunes runes, with no control character and
// no brace, which the message templates use (FR-CNT-02).
func (r *reader) line(key, def string, maxRunes int) string {
	v := r.str(key, def)
	switch {
	case utf8.RuneCountInString(v) > maxRunes:
		r.fail("%s is longer than %d characters", key, maxRunes)
	case strings.ContainsFunc(v, unicode.IsControl) || strings.ContainsAny(v, "{}"):
		r.fail("%s must be one line without control characters or braces", key)
	}
	return v
}

// senderID reads an alphanumeric SMS sender ID (D-25, A-43): 1 to 11 ASCII letters,
// digits and spaces, with at least one letter.
func (r *reader) senderID(key, def string) string {
	v := r.str(key, def)
	letter := false
	ok := len(v) <= 11
	for _, c := range v {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
			letter = true
		case c >= '0' && c <= '9', c == ' ':
		default:
			ok = false
		}
	}
	if !ok || !letter {
		r.fail("%s=%q must be 1 to 11 ASCII letters, digits and spaces with at least one letter, the rules of an alphanumeric SMS sender ID", key, v)
		return def
	}
	return v
}

// emailAddress reads one plain email address, with no display name.
func (r *reader) emailAddress(key, def string) string {
	v := r.str(key, def)
	a, err := mail.ParseAddress(v)
	if err != nil || a.Name != "" || a.Address != v {
		r.fail("%s=%q must be one plain email address, such as bilgi@shop.example.com", key, v)
		return def
	}
	return v
}

// share reads a rate from 0 to 1.
func (r *reader) share(key string, def float64) float64 {
	v, ok := r.get(key)
	if !ok {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || f > 1 {
		r.fail("%s=%q must be a number from 0 to 1", key, v)
		return def
	}
	return f
}

// boolean reads true or false.
func (r *reader) boolean(key string, def bool) bool {
	v, ok := r.get(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.fail("%s=%q must be true or false", key, v)
		return def
	}
	return b
}

// baseURL reads an http(s) URL with a host and nothing else: no user info, path, query
// or fragment, so a link built from it can only go to that host (FR-CNT-16).
func (r *reader) baseURL(key, def string) string {
	v := strings.TrimSuffix(r.str(key, def), "/")
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		r.fail("%s=%q must be an http or https URL with only a host and an optional port, such as https://shop.example.com", key, v)
		return def
	}
	return v
}

// checkSMSRoom fails when the SMS footer and the short link leave fewer than
// content.MinSMSRoom runes of the SMS for the name and the copy (FR-CNT-14, §4.5). The
// name is each audience's own, so the generation checks the rest (sms_budget_too_small).
func (r *reader) checkSMSRoom(c Content) {
	s := c.Settings()
	room := content.SMSLimit - s.Footer.SMSLength() -
		utf8.RuneCountInString(content.ShortLink(s.PublicBaseURL, content.SampleCode))
	if room < content.MinSMSRoom {
		r.fail("LEGAL_SMS_FOOTER and PUBLIC_BASE_URL leave %d characters of the %d-character SMS for the name and the copy; at least %d are needed",
			room, content.SMSLimit, content.MinSMSRoom)
	}
	// Rule A keeps generated SMS copy inside the GSM-7 tables (FR-CNT-17); a footer
	// outside them would still turn the SMS into UCS-2 (the user's decision, 2026-11-29).
	if strings.IndexFunc(s.Footer.SMS, func(ch rune) bool { return !content.InSMSTables(ch) }) >= 0 {
		r.fail("LEGAL_SMS_FOOTER has a character outside GSM-7 and the Turkish single shift table, which would send the SMS as Unicode (UCS-2); write â, î and û as a, i and u, and use plain punctuation")
	}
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

// zone reads an IANA time zone name, such as Europe/Istanbul.
func (r *reader) zone(key, def string) *time.Location {
	name, ok := r.get(key)
	if !ok {
		name = def
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" || name == "Local" {
		r.fail("%s=%q must be an IANA time zone name such as Europe/Istanbul", key, name)
		loc, _ = time.LoadLocation(def)
	}
	return loc
}

// llmCall reads <prefix>_MODEL, <prefix>_EFFORT and <prefix>_TIMEOUT. A model outside
// SupportedModels, and an effort that model does not support, are startup errors.
func (r *reader) llmCall(prefix, defModel, defEffort string, defTimeout time.Duration) LLMCall {
	modelKey, effortKey := prefix+"_MODEL", prefix+"_EFFORT"
	call := LLMCall{
		Model:   r.oneOf(modelKey, defModel, SupportedModels()...),
		Effort:  r.str(effortKey, defEffort),
		Timeout: r.durationIn(prefix+"_TIMEOUT", defTimeout, time.Second, 10*time.Minute),
	}
	// With an unsupported model there is no per-model list to check, so the effort is
	// held to the known levels; the model error is already reported.
	supported, known := modelEfforts[call.Model]
	if !known {
		supported = allEfforts
	}
	if !slices.Contains(supported, call.Effort) {
		if known {
			r.fail("%s=%q is not supported by %s (one of %s)", effortKey, call.Effort, call.Model, strings.Join(supported, ", "))
		} else {
			r.fail("%s=%q is not one of %s", effortKey, call.Effort, strings.Join(supported, ", "))
		}
	}
	return call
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
