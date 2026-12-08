package dialer

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSchemeString(t *testing.T) {
	want := map[Scheme]string{HTTP: "http", HTTPS: "https", SOCKS4: "socks4", SOCKS4A: "socks4a", SOCKS5: "socks5"}
	for s, w := range want {
		require.Equal(t, w, s.String())
	}
}

func TestCancelMidHandshake(t *testing.T) {
	assertCancelReturnsFast(t, HTTPS, "")
}

func TestDialRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ap := netip.MustParseAddrPort(ln.Addr().String())
	require.NoError(t, ln.Close())
	_, err = DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	requireCode(t, err, StageDial, CodeConnRefused)
}

func TestHTTPSProxyGarbageTLS(t *testing.T) {
	ap := fakeProxy(t, func(c net.Conn) {
		buf := make([]byte, 1024)
		_, _ = c.Read(buf)
		_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
	})
	_, err := DialContext(testCtx(t), Proxy{Scheme: HTTPS, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	requireCode(t, err, StageTLS, CodeProtocolMismatch)
}

func TestSOCKS4IPv6Dest(t *testing.T) {
	ap, n := fakeProxyCount(t, func(c net.Conn) {})
	_, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS4, Addr: ap}, DefaultOptions(), "tcp", "[2001:db8::1]:443")
	requireCode(t, err, "", CodeUnsupportedAddress)
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, int32(0), n.Load())
}
