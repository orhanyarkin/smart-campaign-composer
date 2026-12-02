package sender

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/orhanyarkin/smart-campaign-composer/backend/internal/queue"
)

// Metrics are the worker's send series (FR-OBS-02). Every label comes from a fixed set
// (the channels, the delivery states, the answer classes), and every value of each set
// is there from the start, at zero.
type Metrics struct {
	deliveries *prometheus.CounterVec
	requests   *prometheus.CounterVec
	duration   *prometheus.HistogramVec
	queueDepth *prometheus.GaugeVec
	paused     *prometheus.GaugeVec
}

// statusAccepted is the end of a delivery the provider took.
const statusAccepted = "accepted"

// endStates are the states a delivery ends in (SPEC §4.3).
var endStates = []string{
	statusAccepted, queue.StatusFailed, queue.StatusFailedValidation,
	queue.StatusSkippedNoConsent, queue.StatusUnknown,
}

// NewMetrics creates the series and registers them on reg. It panics if a series is
// already registered, like prometheus.MustRegister, so call it once per registry.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		deliveries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "scc_deliveries_total",
			Help: "Deliveries that ended, by channel and the state they ended in.",
		}, []string{"channel", "status"}),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "scc_provider_requests_total",
			Help: "Provider calls by channel and what the answer meant (FR-SND-06).",
		}, []string{"channel", "result"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "scc_provider_request_duration_seconds",
			Help: "Duration of one provider call, by channel.",
			// From the mock's fastest answer to the call timeout (A-19, A-21).
			Buckets: []float64{0.025, 0.05, 0.1, 0.2, 0.3, 0.5, 1, 2, 3, 5},
		}, []string{"channel"}),
		queueDepth: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "scc_queue_depth",
			Help: "Deliveries waiting to be sent, by channel, retries included and a send scheduled for later only once its time has come, read with each heartbeat.",
		}, []string{"channel"}),
		paused: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "scc_channel_paused",
			Help: "1 while a 429 pauses the channel (FR-SND-07), else 0.",
		}, []string{"channel"}),
	}
	for _, ch := range Channels {
		for _, st := range endStates {
			m.deliveries.WithLabelValues(ch, st)
		}
		for c := Accepted; c <= Unknown; c++ {
			m.requests.WithLabelValues(ch, c.String())
		}
		m.duration.WithLabelValues(ch)
		m.queueDepth.WithLabelValues(ch)
		m.paused.WithLabelValues(ch)
	}
	reg.MustRegister(m.deliveries, m.requests, m.duration, m.queueDepth, m.paused)
	return m
}

// ended counts a delivery that ended in status. It is safe on a nil *Metrics.
func (m *Metrics) ended(channel, status string) {
	if m == nil {
		return
	}
	m.deliveries.WithLabelValues(channel, status).Inc()
}

// called counts one provider call and times it. It is safe on a nil *Metrics.
func (m *Metrics) called(channel string, c Class, took time.Duration) {
	if m == nil {
		return
	}
	m.requests.WithLabelValues(channel, c.String()).Inc()
	m.duration.WithLabelValues(channel).Observe(took.Seconds())
}

// pause says whether the channel is paused. It is safe on a nil *Metrics.
func (m *Metrics) pause(channel string, paused bool) {
	if m == nil {
		return
	}
	v := 0.0
	if paused {
		v = 1
	}
	m.paused.WithLabelValues(channel).Set(v)
}
