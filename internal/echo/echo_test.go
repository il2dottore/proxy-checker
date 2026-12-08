package echo

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func serve(t *testing.T, trusted []string, method, path, remote, xff string) *httptest.ResponseRecorder {
	t.Helper()
	pfx, err := ParsePrefixes(trusted)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, nil)
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	Handler(pfx).ServeHTTP(rec, req)
	return rec
}

func ipOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct{ IP string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body.IP
}

func TestEchoDirect(t *testing.T) {
	rec := serve(t, nil, "GET", "/", "203.0.113.7:5555", "")
	assert.JSONEq(t, `{"ip":"203.0.113.7"}`, rec.Body.String())
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
}

func TestEchoMapped(t *testing.T) {
	assert.Equal(t, "1.2.3.4", ipOf(t, serve(t, nil, "GET", "/", "[::ffff:1.2.3.4]:5555", "")))
}

func TestEchoIPv6(t *testing.T) {
	assert.Equal(t, "2001:db8::5", ipOf(t, serve(t, nil, "GET", "/", "[2001:db8::5]:1", "")))
}

func TestEchoSpoofUntrusted(t *testing.T) {
	assert.Equal(t, "203.0.113.7", ipOf(t, serve(t, []string{"127.0.0.1/32"}, "GET", "/", "203.0.113.7:5555", "9.9.9.9")))
}

func TestEchoTrustedXFF(t *testing.T) {
	assert.Equal(t, "198.51.100.4", ipOf(t, serve(t, []string{"127.0.0.1/32"}, "GET", "/", "127.0.0.1:1", "9.9.9.9, 198.51.100.4")))
}

func TestEchoTrustedXFFMapped(t *testing.T) {
	assert.Equal(t, "1.2.3.4", ipOf(t, serve(t, []string{"::1/128"}, "GET", "/", "[::1]:1", " ::ffff:1.2.3.4 ")))
}

func TestEchoTrustedViaMappedRemote(t *testing.T) {
	assert.Equal(t, "198.51.100.4", ipOf(t, serve(t, []string{"127.0.0.1/32"}, "GET", "/", "[::ffff:127.0.0.1]:1", "198.51.100.4")))
}

func TestEchoTrustedMissingXFF(t *testing.T) {
	assert.Equal(t, http.StatusInternalServerError, serve(t, []string{"127.0.0.1/32"}, "GET", "/", "127.0.0.1:1", "").Code)
	assert.Equal(t, http.StatusInternalServerError, serve(t, []string{"127.0.0.1/32"}, "GET", "/", "127.0.0.1:1", "garbage").Code)
}

func TestEchoPaths(t *testing.T) {
	assert.Equal(t, http.StatusNotFound, serve(t, nil, "GET", "/x", "203.0.113.7:1", "").Code)
	assert.Equal(t, http.StatusMethodNotAllowed, serve(t, nil, "POST", "/", "203.0.113.7:1", "").Code)
	rec := serve(t, nil, "HEAD", "/", "203.0.113.7:1", "")
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestNoTrustedProxiesReturnsPeer(t *testing.T) {
	assert.Equal(t, "127.0.0.1", ipOf(t, serve(t, nil, "GET", "/", "127.0.0.1:1", "")))
	assert.Equal(t, "::1", ipOf(t, serve(t, nil, "GET", "/", "[::1]:1", "9.9.9.9")))
}

func TestParsePrefixes(t *testing.T) {
	p, err := ParsePrefixes([]string{" 127.0.0.1/32 ", "::1/128", ""})
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}, p)
	_, err = ParsePrefixes([]string{"nope"})
	assert.Error(t, err)
}

func TestEchoHTTP2(t *testing.T) {
	srv := httptest.NewUnstartedServer(Handler(nil))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, 2, resp.ProtoMajor)
	b, _ := io.ReadAll(resp.Body)
	assert.JSONEq(t, `{"ip":"127.0.0.1"}`, string(b))
}
