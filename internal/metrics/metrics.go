// Package metrics holds the Prometheus metrics of the api and worker and serves them.
package metrics

import (
	"math"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry holds every ProxyProbe metric plus the Go and process collectors.
var Registry = prometheus.NewRegistry()

var (
	// ProbesTotal counts protocol probes by protocol and result ("ok" or the
	// error code), so success rates per protocol can be derived.
	ProbesTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "proxyprobe_probes_total",
		Help: "Protocol probes by protocol and result (ok or error code).",
	}, []string{"protocol", "result"})

	// ServiceProbesTotal counts service probes by service code and result.
	ServiceProbesTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "proxyprobe_service_probes_total",
		Help: "Service reachability probes by service and result (ok or fail).",
	}, []string{"service", "result"})

	// QueueDepth is the number of queued or in-progress items over all
	// active checks, as last measured by this worker.
	QueueDepth = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "proxyprobe_queue_depth",
		Help: "Items queued or in progress over all active checks.",
	})

	// ProbeLatency is the latency of successful protocol probes.
	ProbeLatency = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "proxyprobe_probe_latency_seconds",
		Help:    "Latency of successful protocol probes.",
		Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2, 3, 5, 10, 20, 30, 60},
	})

	// OpenStreams is the number of result streams the API is serving.
	OpenStreams = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "proxyprobe_open_streams",
		Help: "Result streams currently open.",
	})

	// ItemPanics counts queue items whose processing panicked; each one is
	// finished as a dead, unrated row instead of crashing the worker.
	ItemPanics = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "proxyprobe_item_panics_total",
		Help: "Queue items whose processing panicked and was finished as failed.",
	})

	blacklistSynced atomic.Pointer[func() time.Time]

	blacklistSyncAge = prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "proxyprobe_blacklist_sync_age_seconds",
		Help: "Seconds since the least recently synced blacklist source last synced; NaN before any sync.",
	}, func() float64 {
		f := blacklistSynced.Load()
		if f == nil {
			return math.NaN()
		}
		t := (*f)()
		if t.IsZero() {
			return math.NaN()
		}
		return time.Since(t).Seconds()
	})
)

func init() {
	Registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		ProbesTotal, ServiceProbesTotal, QueueDepth, ProbeLatency, blacklistSyncAge, OpenStreams,
		ItemPanics,
	)
}

// SetBlacklistSynced sets the function that reports the time the blacklist
// age is measured from; a zero time means no sync yet.
func SetBlacklistSynced(f func() time.Time) { blacklistSynced.Store(&f) }

// Handler serves Registry in the Prometheus text format.
func Handler() http.Handler {
	return promhttp.HandlerFor(Registry, promhttp.HandlerOpts{Registry: Registry})
}
