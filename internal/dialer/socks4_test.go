package dialer

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var s4ok = []byte{0x00, 0x5A, 0, 0, 0, 0, 0, 0}

func TestSOCKS4IPv4(t *testing.T) {
	want := []byte{0x04, 0x01, 0x01, 0xBB, 0x5D, 0xB8, 0xD8, 0x22, 0x00}
	ap, got := scripted(t, want, append(append([]byte{}, s4ok...), "HELLO"...))
	c, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS4, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, want)
	buf := make([]byte, 5)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err = io.ReadFull(c, buf)
	require.NoError(t, err)
	require.Equal(t, "HELLO", string(buf))
}

func TestSOCKS4UserID(t *testing.T) {
	want := []byte{0x04, 0x01, 0x01, 0xBB, 0x5D, 0xB8, 0xD8, 0x22, 0x62, 0x6F, 0x62, 0x00}
	ap, got := scripted(t, want, s4ok)
	c, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS4, Addr: ap, Username: "bob"}, DefaultOptions(), "tcp", "93.184.216.34:443")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, want)
}

func TestSOCKS4aHostname(t *testing.T) {
	want := append([]byte{0x04, 0x01, 0x00, 0x50, 0x00, 0x00, 0x00, 0x01, 0x00}, "example.com\x00"...)
	ap, got := scripted(t, want, s4ok)
	c, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS4A, Addr: ap}, DefaultOptions(), "tcp", "example.com:80")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, want)
}

// TestSOCKS4HostnameResolvesLocally: plain SOCKS4 servers cannot take a
// hostname, so Scheme SOCKS4 resolves locally even with RemoteDNS on (T2.4
// lists RemoteDNS for SOCKS4a/5 and CONNECT only).
func TestSOCKS4HostnameResolvesLocally(t *testing.T) {
	want := []byte{0x04, 0x01, 0x00, 0x50, 0x7F, 0x00, 0x00, 0x01, 0x00}
	ap, got := scripted(t, want, s4ok)
	c, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS4, Addr: ap}, DefaultOptions(), "tcp", "localhost:80")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, want)
}

func TestSOCKS4LocalDNS(t *testing.T) {
	want := []byte{0x04, 0x01, 0x00, 0x50, 0x7F, 0x00, 0x00, 0x01, 0x00}
	ap, got := scripted(t, want, s4ok)
	o := DefaultOptions()
	o.RemoteDNS = false
	c, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS4, Addr: ap}, o, "tcp", "localhost:80")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, want)
}

func TestSOCKS4Replies(t *testing.T) {
	cases := []struct {
		name  string
		reply []byte
		want  Code
	}{
		{"vn0 granted", []byte{0x00, 0x5A, 0, 0, 0, 0, 0, 0}, ""},
		{"vn4 granted", []byte{0x04, 0x5A, 0, 0, 0, 0, 0, 0}, ""},
		{"bad vn", []byte{0x05, 0x5A, 0, 0, 0, 0, 0, 0}, CodeProtocolMismatch},
		{"5B", []byte{0x00, 0x5B, 0, 0, 0, 0, 0, 0}, CodeProxyRefused},
		{"5C", []byte{0x00, 0x5C, 0, 0, 0, 0, 0, 0}, CodeProxyRefused},
		{"5D", []byte{0x00, 0x5D, 0, 0, 0, 0, 0, 0}, CodeAuthFailed},
		{"unknown cd", []byte{0x00, 0x42, 0, 0, 0, 0, 0, 0}, CodeProtocolMismatch},
		{"short", []byte{0x00, 0x5A, 0}, CodeProtocolMismatch},
		{"http server", []byte("HTTP/1.1 400 Bad Request\r\n\r\n"), CodeProtocolMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ap := fakeProxy(t, func(c net.Conn) {
				buf := make([]byte, 9)
				_, _ = io.ReadFull(c, buf)
				_, _ = c.Write(tc.reply)
			})
			c, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS4, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
			if tc.want == "" {
				require.NoError(t, err)
				_ = c.Close()
				return
			}
			requireCode(t, err, StageConnect, tc.want)
		})
	}
}

func TestSOCKS4HTTPServer(t *testing.T) {
	ap := fakeProxy(t, func(c net.Conn) {
		buf := make([]byte, 64)
		_, _ = c.Read(buf)
		_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
		_, _ = io.Copy(io.Discard, c)
	})
	_, err := DialContext(testCtx(t), Proxy{Scheme: SOCKS4, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	requireCode(t, err, StageConnect, CodeProtocolMismatch)
}

func TestSOCKS4Cancel(t *testing.T) {
	assertCancelReturnsFast(t, SOCKS4, "bob")
}
