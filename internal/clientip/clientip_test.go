package clientip

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func from(t *testing.T, trusted []string, remote, xff string) (string, bool) {
	t.Helper()
	pfx, err := ParsePrefixes(trusted)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	ip, ok := From(req, pfx)
	if !ok {
		return "", false
	}
	return ip.String(), true
}

func TestDirect(t *testing.T) {
	ip, ok := from(t, nil, "203.0.113.7:5555", "")
	assert.True(t, ok)
	assert.Equal(t, "203.0.113.7", ip)
}

func TestMapped(t *testing.T) {
	ip, _ := from(t, nil, "[::ffff:1.2.3.4]:5555", "")
	assert.Equal(t, "1.2.3.4", ip)
}

func TestIPv6(t *testing.T) {
	ip, _ := from(t, nil, "[2001:db8::5]:1", "")
	assert.Equal(t, "2001:db8::5", ip)
}

func TestSpoofUntrusted(t *testing.T) {
	ip, _ := from(t, []string{"127.0.0.1/32"}, "203.0.113.7:5555", "9.9.9.9")
	assert.Equal(t, "203.0.113.7", ip)
}

func TestTrustedXFF(t *testing.T) {
	ip, _ := from(t, []string{"127.0.0.1/32"}, "127.0.0.1:1", "9.9.9.9, 198.51.100.4")
	assert.Equal(t, "198.51.100.4", ip)
}

func TestTrustedXFFMapped(t *testing.T) {
	ip, _ := from(t, []string{"::1/128"}, "[::1]:1", " ::ffff:1.2.3.4 ")
	assert.Equal(t, "1.2.3.4", ip)
}

func TestTrustedViaMappedRemote(t *testing.T) {
	ip, _ := from(t, []string{"127.0.0.1/32"}, "[::ffff:127.0.0.1]:1", "198.51.100.4")
	assert.Equal(t, "198.51.100.4", ip)
}

func TestTrustedMissingXFF(t *testing.T) {
	_, ok := from(t, []string{"127.0.0.1/32"}, "127.0.0.1:1", "")
	assert.False(t, ok)
	_, ok = from(t, []string{"127.0.0.1/32"}, "127.0.0.1:1", "garbage")
	assert.False(t, ok)
}

func TestNoTrustedProxiesReturnsPeer(t *testing.T) {
	ip, _ := from(t, nil, "127.0.0.1:1", "")
	assert.Equal(t, "127.0.0.1", ip)
	ip, _ = from(t, nil, "[::1]:1", "9.9.9.9")
	assert.Equal(t, "::1", ip)
}

func TestParsePrefixes(t *testing.T) {
	p, err := ParsePrefixes([]string{" 127.0.0.1/32 ", "::1/128", ""})
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}, p)
	_, err = ParsePrefixes([]string{"nope"})
	assert.Error(t, err)
}
