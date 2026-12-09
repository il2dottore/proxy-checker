package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"proxyprobe/internal/netguard"
)

func loopbackFetcher() *Fetcher {
	g := netguard.New(nil, []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, nil)
	return NewFetcher(g, "proxyprobe-test")
}

func serve(t *testing.T, ctype, body string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctype != "" {
			w.Header().Set("Content-Type", ctype)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func TestFetchOK(t *testing.T) {
	var ua, ae string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua, ae = r.UserAgent(), r.Header.Get("Accept-Encoding")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("1.1.1.1:80\n2.2.2.2:81\n3.3.3.3:82\nnot a proxy\n"))
	}))
	defer s.Close()
	res, err := loopbackFetcher().Fetch(context.Background(), s.URL, 100)
	require.NoError(t, err)
	assert.Len(t, res.Valid, 3)
	assert.Len(t, res.Bad, 1)
	assert.Equal(t, "proxyprobe-test", ua)
	assert.Equal(t, "gzip", ae)
}

func TestFetchGzip(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte("1.1.1.1:80\n2.2.2.2:81\n"))
	require.NoError(t, zw.Close())
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(buf.Bytes())
	}))
	defer s.Close()
	res, err := loopbackFetcher().Fetch(context.Background(), s.URL, 100)
	require.NoError(t, err)
	assert.Len(t, res.Valid, 2)
}

func TestFetchGzipBomb(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(strings.Repeat("1.1.1.1:80\n", MaxBytes/11+100)))
	require.NoError(t, zw.Close())
	require.Less(t, buf.Len(), MaxBytes)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(buf.Bytes())
	}))
	defer s.Close()
	_, err := loopbackFetcher().Fetch(context.Background(), s.URL, 100)
	assert.ErrorIs(t, err, ErrTooLarge)
}

func TestFetchHTML(t *testing.T) {
	s := serve(t, "text/html; charset=utf-8", "<html></html>")
	_, err := loopbackFetcher().Fetch(context.Background(), s.URL, 100)
	assert.ErrorIs(t, err, ErrInvalidContent)
}

func TestFetchJSON(t *testing.T) {
	s := serve(t, "application/json", `{"a":1}`)
	_, err := loopbackFetcher().Fetch(context.Background(), s.URL, 100)
	assert.ErrorIs(t, err, ErrInvalidContent)
}

func TestFetchTooLarge(t *testing.T) {
	s := serve(t, "text/plain", strings.Repeat("a", MaxBytes+1))
	_, err := loopbackFetcher().Fetch(context.Background(), s.URL, 100)
	assert.ErrorIs(t, err, ErrTooLarge)
}

func TestFetchRedirectLimit(t *testing.T) {
	var hops atomic.Int32
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hops.Add(1)
		if n <= 4 {
			http.Redirect(w, r, s.URL+"/next", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("1.1.1.1:80\n"))
	}))
	defer s.Close()
	_, err := loopbackFetcher().Fetch(context.Background(), s.URL, 100)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrFetch)
	// The initial request plus three followed redirects; the fourth redirect is refused.
	assert.Equal(t, int32(4), hops.Load())
}

func TestFetchRedirectWithinLimit(t *testing.T) {
	var hops atomic.Int32
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hops.Add(1) <= 3 {
			http.Redirect(w, r, s.URL+"/next", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("1.1.1.1:80\n"))
	}))
	defer s.Close()
	res, err := loopbackFetcher().Fetch(context.Background(), s.URL, 100)
	require.NoError(t, err)
	assert.Len(t, res.Valid, 1)
}

func TestFetchRedirectToPrivate(t *testing.T) {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("IPv6 loopback unavailable")
	}
	var hit atomic.Int32
	second := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("1.1.1.1:80\n"))
	}))
	second.Listener.Close()
	second.Listener = l
	second.Start()
	defer second.Close()

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, second.URL, http.StatusFound)
	}))
	defer first.Close()

	_, err = loopbackFetcher().Fetch(context.Background(), first.URL, 100)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrFetch)
	assert.ErrorIs(t, err, netguard.ErrBlocked)
	assert.Zero(t, hit.Load())
}

func TestFetchBlockedDirect(t *testing.T) {
	s := serve(t, "text/plain", "1.1.1.1:80\n")
	f := NewFetcher(netguard.New(nil, nil, nil), "ua")
	_, err := f.Fetch(context.Background(), s.URL, 100)
	assert.ErrorIs(t, err, ErrFetch)
	assert.ErrorIs(t, err, netguard.ErrBlocked)
}

func TestFetchBadURL(t *testing.T) {
	f := loopbackFetcher()
	for _, u := range []string{"file:///etc/passwd", "ftp://example.com/x", "gopher://x", "http://", "::bad", ""} {
		_, err := f.Fetch(context.Background(), u, 100)
		assert.ErrorIs(t, err, ErrBadURL, u)
	}
}

func TestFetchErrorHidesUserinfo(t *testing.T) {
	f := loopbackFetcher()
	_, err := f.Fetch(context.Background(), "http://bob:s3cret@127.0.0.1:1/list", 100)
	require.ErrorIs(t, err, ErrFetch)
	assert.NotContains(t, err.Error(), "s3cret")
	assert.NotContains(t, err.Error(), "bob")
}
