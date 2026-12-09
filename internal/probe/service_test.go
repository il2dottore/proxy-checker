package probe

import (
	"bytes"
	"compress/gzip"
	"context"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxyprobe/internal/dialer"
	"proxyprobe/internal/store/pg"
	"proxyprobe/internal/testutil/redistest"
)

const testMarker = "<title>Marker</title>"

// serviceRun serves h over TLS, probes it through a CONNECT proxy and returns the result.
func serviceRun(t *testing.T, h http.Handler, path string) ServiceResult {
	t.Helper()
	srv := newEchoHandler(t, true, h)
	env := newEnv(t, srv)
	svc := pg.ServiceTarget{Code: "svc", ProbeURL: srv.URL + path, Marker: testMarker}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return env.ProbeService(ctx, target(newConnectProxy(t), dialer.HTTP), svc, false, nil)
}

func TestServiceMarkerFound(t *testing.T) {
	var hdr http.Header
	r := serviceRun(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header.Clone()
		_, _ = w.Write([]byte("<html>" + testMarker + "</html>"))
	}), "/")
	require.True(t, r.OK)
	require.Nil(t, r.Err)
	require.GreaterOrEqual(t, r.LatencyMs, 0)
	require.Equal(t, "svc", r.Code)
	require.Equal(t, 200, r.Status)
	require.Equal(t, "HTTP/1.1", r.HTTPVersion)
	require.Contains(t, hdr.Get("User-Agent"), "Chrome")
	require.Contains(t, hdr.Get("Accept"), "text/html")
	require.Equal(t, "en-US,en;q=0.9", hdr.Get("Accept-Language"))
	require.Equal(t, "gzip", hdr.Get("Accept-Encoding"))
}

func TestServiceMarkerMissing(t *testing.T) {
	r := serviceRun(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("nothing here"))
	}), "/")
	require.False(t, r.OK)
	require.Equal(t, 200, r.Status)
	require.Nil(t, r.Err)
}

func TestService403(t *testing.T) {
	r := serviceRun(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(403)
		_, _ = w.Write([]byte(testMarker))
	}), "/")
	require.False(t, r.OK)
	require.Equal(t, 403, r.Status)
}

func TestServiceMarkerPast8KiB(t *testing.T) {
	r := serviceRun(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", 9000) + testMarker))
	}), "/")
	require.False(t, r.OK)
	require.Equal(t, 8192, r.BytesRead)
}

func TestServiceEndlessBody(t *testing.T) {
	start := time.Now()
	r := serviceRun(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		chunk := bytes.Repeat([]byte("x"), 1024)
		for req.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}), "/")
	require.Less(t, time.Since(start), time.Second)
	require.False(t, r.OK)
	require.LessOrEqual(t, r.BytesRead, 8192)
}

func TestServiceRedirects(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/r"))
		if n > 0 {
			http.Redirect(w, r, "/r"+strconv.Itoa(n-1), http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(testMarker))
	})
	r := serviceRun(t, h, "/r3")
	require.True(t, r.OK)
	require.Equal(t, 200, r.Status)

	r = serviceRun(t, h, "/r4")
	require.False(t, r.OK)
	require.Equal(t, 302, r.Status)
	require.Nil(t, r.Err)
}

func TestServiceGzip(t *testing.T) {
	r := serviceRun(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !strings.Contains(req.Header.Get("Accept-Encoding"), "gzip") {
			_, _ = w.Write([]byte("plain, no marker"))
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = zw.Write([]byte("<html>" + testMarker + "</html>"))
		_ = zw.Close()
	}), "/")
	require.True(t, r.OK)
	require.Equal(t, len("<html>"+testMarker+"</html>"), r.BytesRead)
}

// A marker straddling the 2048-byte read chunk must still be found; the
// server flushes between the halves so they arrive in separate reads.
func TestServiceMarkerSplitAcrossReads(t *testing.T) {
	r := serviceRun(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", 2040) + testMarker[:8]))
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write([]byte(testMarker[8:]))
	}), "/")
	require.True(t, r.OK)
	require.Equal(t, 2040+len(testMarker), r.BytesRead)
}

func TestServiceTransportError(t *testing.T) {
	srv := newEcho(t, false)
	env := newEnv(t, srv)
	// A proxy address nothing listens on: connection refused.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := netip.MustParseAddrPort(ln.Addr().String())
	require.NoError(t, ln.Close())
	dead := target(addr, dialer.HTTP)
	svc := pg.ServiceTarget{Code: "svc", ProbeURL: srv.URL, Marker: "x"}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r := env.ProbeService(ctx, dead, svc, false, nil)
	require.False(t, r.OK)
	require.Equal(t, 0, r.Status)
	require.Equal(t, 0, r.BytesRead)
	require.NotNil(t, r.Err)
	require.Equal(t, string(dialer.CodeConnRefused), r.Err.Code)
	require.Equal(t, ErrorFor(dialer.CodeConnRefused).Text, r.Err.Text)
}

type countThrottle struct{ keys []string }

func (c *countThrottle) Wait(_ context.Context, s string) error {
	c.keys = append(c.keys, s)
	return nil
}

func TestServiceThrottleCalled(t *testing.T) {
	srv := newEchoHandler(t, false, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(testMarker))
	}))
	th := &countThrottle{}
	svc := pg.ServiceTarget{Code: "svc", ProbeURL: srv.URL, Marker: testMarker}
	r := newEnv(t, srv).ProbeService(context.Background(), target(newConnectProxy(t), dialer.HTTP), svc, false, th)
	require.True(t, r.OK)
	require.Equal(t, []string{"svc"}, th.keys)
}

func TestRedisThrottle(t *testing.T) {
	rdb := redistest.Start(t)
	th := NewRedisThrottle(rdb, 2)
	require.NotNil(t, th)
	require.Nil(t, NewRedisThrottle(rdb, 0))
	require.NoError(t, th.Wait(context.Background(), "google"))
	require.NoError(t, th.Wait(context.Background(), "google"))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	require.Error(t, th.Wait(ctx, "google"))
	// another service has its own budget
	require.NoError(t, th.Wait(context.Background(), "youtube"))
}
