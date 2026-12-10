//go:build integration

// End-to-end check through the api, the queue and a worker, against the
// real proxies of testenv/compose.yaml. It runs in the tester container.
package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/probe"
)

// proxy rows are keyed by the host:port the stream reports.
const (
	gostHTTP      = "172.31.72.20:8080"
	gostHTTPAuth  = "172.31.72.20:8081"
	gostHTTPS     = "172.31.72.20:8443"
	gostSocks5    = "172.31.72.20:1081"
	gostSocks5V6  = "[fd00:7072::20]:1081"
	tinyproxyHTTP = "172.31.72.22:8888"
	danteSocks5   = "172.31.72.23:1080"
	mitmHTTP      = "172.31.72.24:8080"
	blackholeSock = "172.31.72.30:9000"
	echoAsProxy   = "172.31.72.10:8080"
)

var submitted = []string{
	"http://" + gostHTTP,
	"http://tester:s3cret@" + gostHTTPAuth,
	// gost serves its own self-signed certificate, as real HTTPS proxies do.
	"https://" + gostHTTPS,
	"socks5://" + gostSocks5,
	"socks5://" + gostSocks5V6,
	"http://" + tinyproxyHTTP,
	"socks5://" + danteSocks5,
	"http://" + mitmHTTP,
	"socks5://" + blackholeSock,
	// An HTTP server answering a SOCKS greeting is a protocol mismatch, but
	// only after it gives up waiting for a request, hence the long timeout; as
	// an HTTP proxy the echo would refuse CONNECT instead.
	"socks5://" + echoAsProxy,
}

// seedService makes the testsvc service point at the echo front. The api
// caches the service list for minutes, so the row is written before the
// first check is submitted; the upsert keeps reruns idempotent.
func seedService(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `
		INSERT INTO service_target (code, display_name, probe_url, marker, enabled, sort)
		VALUES ('testsvc', 'Test service', 'https://echo.test/', '"ip"', true, 1000)
		ON CONFLICT (code) DO UPDATE
		SET probe_url = EXCLUDED.probe_url, marker = EXCLUDED.marker, enabled = true`)
	require.NoError(t, err)
}

// waitAPI waits until the api listens, which it does only after migrating.
// It asks for an unknown check, so the service list is not loaded yet.
func waitAPI(t *testing.T, base string) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		resp, err := http.Get(base + "/api/v1/checks/" + uuid.NewString())
		if err == nil {
			_ = resp.Body.Close()
			return
		}
		require.True(t, time.Now().Before(deadline), "api not ready: %v", err)
		time.Sleep(500 * time.Millisecond)
	}
}

func TestIntegrationCheckEndToEnd(t *testing.T) {
	base := os.Getenv("API_URL")
	if base == "" || os.Getenv("DATABASE_URL") == "" {
		t.Skip("API_URL and DATABASE_URL not set: run inside testenv")
	}
	waitAPI(t, base)
	seedService(t)

	id, err := uuid.NewV7()
	require.NoError(t, err)
	body, err := json.Marshal(map[string]any{
		"proxies": submitted, "start": true, "mode": "custom",
		"services": []string{"testsvc"}, "timeoutSec": 15, "useHttp2": false,
	})
	require.NoError(t, err)
	resp, err := http.Post(fmt.Sprintf("%s/api/v1/checks/%s", base, id), "application/json", bytes.NewReader(body))
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Less(t, resp.StatusCode, 300, "create check")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/checks/%s/stream", base, id), nil)
	require.NoError(t, err)
	sresp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer sresp.Body.Close()
	require.Equal(t, http.StatusOK, sresp.StatusCode)

	rows := map[string]probe.Row{}
	var raw strings.Builder
	var done bool
	sc := bufio.NewScanner(sresp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() && !done {
		line := sc.Text()
		raw.WriteString(line + "\n")
		var head struct{ Type string }
		require.NoError(t, json.Unmarshal([]byte(line), &head))
		switch head.Type {
		case "result":
			var r probe.Row
			require.NoError(t, json.Unmarshal([]byte(line), &r))
			rows[r.Proxy] = r // a later line for the same proxy is the final stage
		case "done":
			done = true
		}
	}
	require.True(t, done, "stream ended before done: %v", sc.Err())
	assert.NotContains(t, raw.String(), "s3cret", "credentials must never reach the stream")

	row := func(key string) probe.Row {
		r, ok := rows[key]
		require.True(t, ok, "no result for %s; got %v", key, keys(rows))
		return r
	}
	alive := func(key string) {
		r := row(key)
		assert.True(t, r.Alive, "%s should be alive: %+v", key, r.Protocols)
		require.NotNil(t, r.Score, "%s has no score", key)
		require.NotNil(t, r.Services, "%s has no service results", key)
		var ok bool
		for _, it := range r.Services.Items {
			if it.Code == "testsvc" {
				ok = it.OK
			}
		}
		assert.True(t, ok, "%s: testsvc probe failed: %+v", key, r.Services)
	}
	for _, k := range []string{gostHTTP, gostSocks5, gostHTTPAuth, gostHTTPS, gostSocks5V6, tinyproxyHTTP, danteSocks5} {
		alive(k)
	}
	hp, ok := row(gostHTTPS).Protocols["https"]
	require.True(t, ok, "no https protocol result for gost: %+v", row(gostHTTPS).Protocols)
	assert.True(t, hp.OK, "gost https: %+v", hp.Error)
	assert.False(t, row(gostHTTPS).TLSIntercepted)

	assert.True(t, row(mitmHTTP).TLSIntercepted, "mitmproxy must be flagged as intercepting TLS")

	bh := row(blackholeSock)
	assert.False(t, bh.Alive)
	assert.Equal(t, "timeout", firstErrCode(bh))

	echoRow := row(echoAsProxy)
	assert.False(t, echoRow.Alive)
	assert.Equal(t, "protocol_mismatch", firstErrCode(echoRow))
}

func firstErrCode(r probe.Row) string {
	for _, p := range r.Protocols {
		if p.Error != nil {
			return p.Error.Code
		}
	}
	return ""
}

func keys(m map[string]probe.Row) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
