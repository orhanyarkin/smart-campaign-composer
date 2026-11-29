package llm

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Outcome is the result of one attempt. It is a metric label, so the set is fixed.
type Outcome string

// The outcomes of an attempt.
const (
	// OutcomeValid: the validator accepted the answer.
	OutcomeValid Outcome = "valid"
	// OutcomeInvalid: an answer came back and was rejected; another attempt may follow.
	OutcomeInvalid Outcome = "invalid"
	// OutcomeRefused: the model declined; the stage ends.
	OutcomeRefused Outcome = "refused"
	// OutcomeError: no answer came back (timeout or LLM unreachable); the stage ends.
	OutcomeError Outcome = "error"
	// OutcomeCanceled: the caller canceled the call; the stage ends.
	OutcomeCanceled Outcome = "canceled"
)

// Reason says why an attempt did not succeed. It is a metric label, so the set is
// fixed, and the refusal category (an open set) is deliberately not a reason.
type Reason string

// The reasons. ReasonNone goes with OutcomeValid.
const (
	ReasonNone            Reason = "none"
	ReasonInvalidJSON     Reason = "invalid_json"
	ReasonSchemaViolation Reason = "schema_violation"
	ReasonRuleViolation   Reason = "rule_violation"
	ReasonMaxTokens       Reason = "max_tokens"
	ReasonUnexpectedStop  Reason = "unexpected_stop"
	ReasonRefusal         Reason = "refusal"
	ReasonTimeout         Reason = "timeout"
	ReasonUnavailable     Reason = "unavailable"
	ReasonRequestRejected Reason = "request_rejected"
	ReasonCanceled        Reason = "canceled"
)

// outcomeReasons lists the combinations an attempt can end in. NewMetrics creates these
// series at zero, so /metrics shows them from startup.
var outcomeReasons = []struct {
	outcome Outcome
	reason  Reason
}{
	{OutcomeValid, ReasonNone},
	{OutcomeInvalid, ReasonInvalidJSON},
	{OutcomeInvalid, ReasonSchemaViolation},
	{OutcomeInvalid, ReasonRuleViolation},
	{OutcomeInvalid, ReasonMaxTokens},
	{OutcomeInvalid, ReasonUnexpectedStop},
	{OutcomeRefused, ReasonRefusal},
	{OutcomeError, ReasonTimeout},
	{OutcomeError, ReasonUnavailable},
	{OutcomeError, ReasonRequestRejected},
	{OutcomeCanceled, ReasonCanceled},
}

// Metrics are the LLM series (FR-OBS-02). They are registered on a registry that the
// caller passes in; there is no global registry.
type Metrics struct {
	attempts *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

// NewMetrics creates the series and registers them on reg. It panics if a series is
// already registered, like prometheus.MustRegister, so call it once per registry.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		attempts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "scc_llm_attempts_total",
			Help: "LLM attempts by stage, outcome and reason.",
		}, []string{"stage", "outcome", "reason"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "scc_llm_request_duration_seconds",
			Help: "Duration of one LLM attempt, SDK retries included, by stage.",
			// From a fast audience call to the longest content attempt (120 s by default).
			Buckets: []float64{0.5, 1, 2, 3, 5, 8, 12, 20, 30, 60, 90, 120, 180},
		}, []string{"stage"}),
	}
	for _, stage := range []Stage{StageAudience, StageContent} {
		for _, c := range outcomeReasons {
			m.attempts.WithLabelValues(string(stage), string(c.outcome), string(c.reason))
		}
		m.duration.WithLabelValues(string(stage))
	}
	reg.MustRegister(m.attempts, m.duration)
	return m
}

// record counts one attempt and times it. It is safe on a nil *Metrics.
func (m *Metrics) record(stage Stage, outcome Outcome, reason Reason, took time.Duration) {
	if m == nil {
		return
	}
	m.attempts.WithLabelValues(string(stage), string(outcome), string(reason)).Inc()
	m.duration.WithLabelValues(string(stage)).Observe(took.Seconds())
}
