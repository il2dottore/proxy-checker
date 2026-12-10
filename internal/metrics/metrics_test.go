package metrics

import (
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandlerExposesMetrics(t *testing.T) {
	ProbesTotal.WithLabelValues("socks5", "ok").Inc()
	ServiceProbesTotal.WithLabelValues("google", "ok").Inc()
	ProbeLatency.Observe(0.2)
	QueueDepth.Set(3)
	SetBlacklistSynced(func() time.Time { return time.Now().Add(-time.Minute) })

	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body, err := io.ReadAll(rec.Body)
	require.NoError(t, err)
	for _, name := range []string{
		`proxyprobe_probes_total{protocol="socks5",result="ok"}`,
		`proxyprobe_service_probes_total{result="ok",service="google"}`,
		"proxyprobe_queue_depth 3",
		"proxyprobe_blacklist_sync_age_seconds 6",
		"proxyprobe_probe_latency_seconds_bucket",
	} {
		assert.Contains(t, string(body), name)
	}
}
