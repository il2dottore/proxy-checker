package dialer

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const ok200 = "HTTP/1.1 200 Connection established\r\n\r\n"

func TestConnectIPv4(t *testing.T) {
	want := "CONNECT 93.184.216.34:443 HTTP/1.1\r\nHost: 93.184.216.34:443\r\n\r\n"
	ap, got := scripted(t, []byte(want), []byte(ok200))
	c, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, []byte(want))
}

func TestConnectIPv6Dest(t *testing.T) {
	want := "CONNECT [2001:db8::1]:443 HTTP/1.1\r\nHost: [2001:db8::1]:443\r\n\r\n"
	ap, got := scripted(t, []byte(want), []byte(ok200))
	c, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "[2001:db8::1]:443")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, []byte(want))
}

func TestConnectHostname(t *testing.T) {
	want := "CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n\r\n"
	ap, got := scripted(t, []byte(want), []byte(ok200))
	c, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "example.com:443")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, []byte(want))
}

func TestConnectAuth(t *testing.T) {
	want := "CONNECT 93.184.216.34:443 HTTP/1.1\r\nHost: 93.184.216.34:443\r\nProxy-Authorization: Basic dXNlcjpwYXNz\r\n\r\n"
	ap, got := scripted(t, []byte(want), []byte(ok200))
	c, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap, Username: "user", Password: "pass"}, DefaultOptions(), "tcp", "93.184.216.34:443")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, []byte(want))
}

func TestConnectRejectsControlCharsInHost(t *testing.T) {
	ap, n := fakeProxyCount(t, func(c net.Conn) {})
	_, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "evil.com\r\nX-Injected: 1:443")
	requireCode(t, err, StageConnect, CodeUnsupportedAddress)
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, int32(0), n.Load())
}

func TestConnectLeftoverBytes(t *testing.T) {
	want := "CONNECT 93.184.216.34:443 HTTP/1.1\r\nHost: 93.184.216.34:443\r\n\r\n"
	ap, _ := scripted(t, []byte(want), []byte("HTTP/1.1 200 OK\r\n\r\nHELLO"))
	c, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	require.NoError(t, err)
	defer c.Close()
	buf := make([]byte, 5)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err = io.ReadFull(c, buf)
	require.NoError(t, err)
	require.Equal(t, "HELLO", string(buf))
}

func TestConnectStatusCodes(t *testing.T) {
	cases := []struct {
		name  string
		user  string
		reply string
		close bool
		want  Code
	}{
		{"407 no creds", "", "HTTP/1.1 407 Proxy Authentication Required\r\n\r\n", false, CodeAuthRequired},
		{"407 creds", "user", "HTTP/1.1 407 Proxy Authentication Required\r\n\r\n", false, CodeAuthFailed},
		{"403", "", "HTTP/1.1 403 Forbidden\r\n\r\n", false, CodeForbidden},
		{"502", "", "HTTP/1.1 502 Bad Gateway\r\n\r\n", false, CodeProxyRefused},
		{"ssh", "", "SSH-2.0-OpenSSH\r\n", false, CodeProtocolMismatch},
		{"close", "", "", true, CodeProtocolMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ap := fakeProxy(t, func(c net.Conn) {
				buf := make([]byte, 512)
				_, _ = c.Read(buf)
				if tc.close {
					return
				}
				_, _ = c.Write([]byte(tc.reply))
				_, _ = io.Copy(io.Discard, c)
			})
			_, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap, Username: tc.user, Password: "pw"}, DefaultOptions(), "tcp", "93.184.216.34:443")
			requireCode(t, err, StageConnect, tc.want)
		})
	}
}

func TestConnectHeaderFlood(t *testing.T) {
	ap := fakeProxy(t, func(c net.Conn) {
		buf := make([]byte, 512)
		_, _ = c.Read(buf)
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\n"))
		line := []byte("X-Flood: " + strings.Repeat("a", 80) + "\r\n")
		for sent := 0; sent < 9000; sent += len(line) {
			if _, err := c.Write(line); err != nil {
				return
			}
		}
		_, _ = io.Copy(io.Discard, c)
	})
	start := time.Now()
	_, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	requireCode(t, err, StageConnect, CodeProtocolMismatch)
	require.Less(t, time.Since(start), time.Second)
}

func TestConnectHeaderFloodOneLine(t *testing.T) {
	ap := fakeProxy(t, func(c net.Conn) {
		buf := make([]byte, 512)
		_, _ = c.Read(buf)
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nX-Long: " + strings.Repeat("a", 20000)))
		_, _ = io.Copy(io.Discard, c)
	})
	_, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	requireCode(t, err, StageConnect, CodeProtocolMismatch)
}

func TestConnectSlowDrip(t *testing.T) {
	ap := fakeProxy(t, func(c net.Conn) {
		buf := make([]byte, 512)
		_, _ = c.Read(buf)
		for {
			if _, err := c.Write([]byte("H")); err != nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := DialContext(ctx, Proxy{Scheme: HTTP, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	requireCode(t, err, "", CodeTimeout)
	require.Less(t, time.Since(start), time.Second)
}

func TestConnectCancel(t *testing.T) {
	assertCancelReturnsFast(t, HTTP, "")
}

func TestHTTPSProxy(t *testing.T) {
	want := "CONNECT 93.184.216.34:443 HTTP/1.1\r\nHost: 93.184.216.34:443\r\n\r\n"
	srvCfg := selfSigned(t)
	got := make(chan []byte, 1)
	ap := fakeProxy(t, func(c net.Conn) {
		tc := tls.Server(c, srvCfg)
		serveScript(tc, []byte(want), []byte(ok200+"HI"), got)
	})
	c, err := DialContext(testCtx(t), Proxy{Scheme: HTTPS, Addr: ap}, DefaultOptions(), "tcp", "93.184.216.34:443")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, []byte(want))
	buf := make([]byte, 2)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, err = io.ReadFull(c, buf)
	require.NoError(t, err)
	require.Equal(t, "HI", string(buf))
}

func TestConnectNoRemoteDNS(t *testing.T) {
	want := "CONNECT 127.0.0.1:443 HTTP/1.1\r\nHost: 127.0.0.1:443\r\n\r\n"
	ap, got := scripted(t, []byte(want), []byte(ok200))
	o := DefaultOptions()
	o.RemoteDNS = false
	c, err := DialContext(testCtx(t), Proxy{Scheme: HTTP, Addr: ap}, o, "tcp4", "localhost:443")
	require.NoError(t, err)
	defer c.Close()
	requireGot(t, got, []byte(want))
}
